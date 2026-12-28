package main

// Radarr and Sonarr, over their own API on this network.
//
// SECURITY BOUNDARY: their keys may do anything there. This file is the whole of
// what is done with them: look up, add a title, turn searching on or off for it,
// and start a search. There is no DELETE here, and nothing that removes a file
// or a download.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	errAway    = errors.New("does not answer")
	errKey     = errors.New("does not take this key")
	errUnknown = errors.New("does not know this title")
)

// Nothing here is worth following somewhere else with a key in hand.
var arrClient = &http.Client{
	Timeout:       90 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport:     &http.Transport{Proxy: nil},
}

func (a *app) call(ctx context.Context, method, path string, body, into any) error {
	var send io.Reader
	if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			return err
		}
		send = bytes.NewReader(text)
	}
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(a.URL, "/")+"/api/v3/"+path, send)
	if err != nil {
		return err
	}
	request.Header.Set("X-Api-Key", a.Key)
	request.Header.Set("Content-Type", "application/json")
	response, err := arrClient.Do(request)
	if err != nil {
		return errAway
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return errKey
	case response.StatusCode >= 500:
		return errAway
	case response.StatusCode == http.StatusNotFound:
		return errUnknown
	case response.StatusCode >= 300:
		said, _ := io.ReadAll(io.LimitReader(response.Body, 500))
		return fmt.Errorf("%s %s: %d %s", method, strings.SplitN(path, "?", 2)[0], response.StatusCode, said)
	}
	if into == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(response.Body, 64<<20)).Decode(into)
}

type choice struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Which program answers there, and what someone can choose for new titles.
func (a *app) look(ctx context.Context) (name string, folders []string, qualities []choice, err error) {
	var status struct {
		AppName string `json:"appName"`
	}
	if err = a.call(ctx, "GET", "system/status", nil, &status); err != nil {
		return
	}
	var roots []struct {
		Path string `json:"path"`
	}
	if err = a.call(ctx, "GET", "rootfolder", nil, &roots); err != nil {
		return
	}
	for _, root := range roots {
		folders = append(folders, root.Path)
	}
	err = a.call(ctx, "GET", "qualityprofile", nil, &qualities)
	return status.AppName, folders, qualities, err
}

// How something stands: nothing, looked for, on its way, or there.
const (
	none = iota
	wanted
	coming
	there
)

type ref struct {
	Kind string `json:"kind"`
	TMDB int    `json:"tmdb"`
	// TheTVDB's number, which Sonarr knows a show by. 0 for a film.
	TVDB int `json:"tvdb"`
}

type season struct {
	Number int `json:"number"`
	// Number, title, the day it airs or nothing, and how it stands.
	Episodes [][4]any `json:"episodes"`
}

type state struct {
	Added bool `json:"added"`
	// Of a film.
	Film int `json:"film"`
	// Of a show, without the specials.
	Seasons []season `json:"seasons"`
	// How far the downloads are, 0 to 100, and when they should be done.
	Progress *int    `json:"progress"`
	DoneAt   *string `json:"doneAt"`
	// The download needs a look in Radarr or Sonarr.
	Stuck bool `json:"stuck"`
}

// Decoded whole and sent back whole, because their PUT takes the whole title.
type title map[string]any

func (t title) id() int          { n, _ := t["id"].(float64); return int(n) }
func (t title) is(k string) bool { yes, _ := t[k].(bool); return yes }

// Whether a season of it is turned on.
func (t title) anySeason() bool {
	seasons, _ := t["seasons"].([]any)
	return slices.ContainsFunc(seasons, func(one any) bool {
		season, _ := one.(map[string]any)
		return title(season).is("monitored")
	})
}

type episode struct {
	ID        int       `json:"id"`
	Season    int       `json:"seasonNumber"`
	Number    int       `json:"episodeNumber"`
	Title     string    `json:"title"`
	AirDate   string    `json:"airDate"`
	Airs      time.Time `json:"airDateUtc"`
	HasFile   bool      `json:"hasFile"`
	Monitored bool      `json:"monitored"`
}

type download struct {
	EpisodeID int     `json:"episodeId"`
	ID        string  `json:"downloadId"`
	Size      float64 `json:"size"`
	Left      float64 `json:"sizeleft"`
	Done      string  `json:"estimatedCompletionTime"`
	Status    string  `json:"trackedDownloadStatus"`
	State     string  `json:"trackedDownloadState"`
}

func (s *state) addDownloads(list []download) {
	var size, left float64
	seen := map[string]bool{}
	for index, one := range list {
		if one.Status == "error" || one.Status == "warning" || strings.HasPrefix(one.State, "failed") || one.State == "importBlocked" {
			s.Stuck = true
		}
		// A whole season in one download is listed once for every episode.
		key := one.ID
		if key == "" {
			key = strconv.Itoa(index)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		size += one.Size
		left += one.Left
		if one.Done != "" && (s.DoneAt == nil || one.Done > *s.DoneAt) {
			s.DoneAt = &one.Done
		}
	}
	if size > 0 {
		part := min(100, max(0, int((size-left)/size*100)))
		s.Progress = &part
	}
}

func (a *app) film(ctx context.Context, tmdb int) (title, error) {
	var found []title
	if err := a.call(ctx, "GET", fmt.Sprintf("movie?tmdbId=%d", tmdb), nil, &found); err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, nil
	}
	return found[0], nil
}

func (a *app) show(ctx context.Context, tvdb int) (title, error) {
	var found []title
	if err := a.call(ctx, "GET", fmt.Sprintf("series?tvdbId=%d", tvdb), nil, &found); err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, nil
	}
	return found[0], nil
}

func (a *app) episodes(ctx context.Context, show int) (all []episode, err error) {
	err = a.call(ctx, "GET", fmt.Sprintf("episode?seriesId=%d", show), nil, &all)
	slices.SortFunc(all, func(a, b episode) int { return (a.Season-b.Season)*100_000 + a.Number - b.Number })
	return
}

func (a *app) stateOf(ctx context.Context, about ref) (state, error) {
	now := state{Seasons: []season{}}
	if about.Kind == "movie" {
		film, err := a.film(ctx, about.TMDB)
		if film == nil || err != nil {
			return now, err
		}
		now.Added = true
		var queue []download
		if err := a.call(ctx, "GET", fmt.Sprintf("queue/details?movieId=%d", film.id()), nil, &queue); err != nil {
			return now, err
		}
		switch {
		case film.is("hasFile"):
			now.Film = there
		case len(queue) > 0:
			now.Film = coming
			now.addDownloads(queue)
		case film.is("monitored"):
			now.Film = wanted
		}
		return now, nil
	}
	show, err := a.show(ctx, about.TVDB)
	if show == nil || err != nil {
		return now, err
	}
	now.Added = true
	all, err := a.episodes(ctx, show.id())
	if err != nil {
		return now, err
	}
	var queue []download
	if err := a.call(ctx, "GET", fmt.Sprintf("queue/details?seriesId=%d", show.id()), nil, &queue); err != nil {
		return now, err
	}
	onItsWay := map[int]bool{}
	for _, one := range queue {
		onItsWay[one.EpisodeID] = true
	}
	now.addDownloads(queue)
	for _, one := range all {
		if one.Season < 1 || one.Number < 1 {
			continue
		}
		if last := len(now.Seasons) - 1; last < 0 || now.Seasons[last].Number != one.Season {
			now.Seasons = append(now.Seasons, season{Number: one.Season})
		}
		stands := none
		switch {
		case one.HasFile:
			stands = there
		case onItsWay[one.ID]:
			stands = coming
		case one.Monitored && show.is("monitored"):
			stands = wanted
		}
		var airs any
		if one.AirDate != "" {
			airs = one.AirDate
		}
		name := []rune(one.Title)
		last := &now.Seasons[len(now.Seasons)-1]
		last.Episodes = append(last.Episodes, [4]any{one.Number, string(name[:min(len(name), 200)]), airs, stands})
	}
	return now, nil
}

// Adds a title without looking for anything yet.
func (a *app) add(ctx context.Context, kind, term string, extra title) (title, error) {
	var found []title
	if err := a.call(ctx, "GET", kind+"/lookup?term="+url.QueryEscape(term), nil, &found); err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, errUnknown
	}
	adding := found[0]
	adding["qualityProfileId"] = a.Quality
	adding["rootFolderPath"] = a.Folder
	adding["monitored"] = true
	for key, value := range extra {
		adding[key] = value
	}
	var added title
	err := a.call(ctx, "POST", kind, adding, &added)
	return added, err
}

func (a *app) command(ctx context.Context, body title) error {
	return a.call(ctx, "POST", "command", body, nil)
}

func (a *app) askFilm(ctx context.Context, tmdb int) error {
	film, err := a.film(ctx, tmdb)
	if err != nil {
		return err
	}
	if film == nil {
		film, err = a.add(ctx, "movie", fmt.Sprintf("tmdb:%d", tmdb), title{"minimumAvailability": "released", "addOptions": title{"searchForMovie": false}})
		if err != nil {
			return err
		}
	} else if film.is("hasFile") {
		return nil
	}
	if !film.is("monitored") {
		film["monitored"] = true
		if err := a.call(ctx, "PUT", fmt.Sprintf("movie/%d", film.id()), film, nil); err != nil {
			return err
		}
	}
	return a.command(ctx, title{"name": "MoviesSearch", "movieIds": []int{film.id()}})
}

func (a *app) stopFilm(ctx context.Context, tmdb int) error {
	film, err := a.film(ctx, tmdb)
	if film == nil || err != nil || film.is("hasFile") {
		return err
	}
	film["monitored"] = false
	return a.call(ctx, "PUT", fmt.Sprintf("movie/%d", film.id()), film, nil)
}

type at = [2]int

func (a *app) monitor(ctx context.Context, ids []int, on bool) error {
	if len(ids) == 0 {
		return nil
	}
	return a.call(ctx, "PUT", "episode/monitor", title{"episodeIds": ids, "monitored": on}, nil)
}

// Adds a show with nothing in it turned on: only what was asked for should come.
func (a *app) addShow(ctx context.Context, tvdb int) (title, []episode, error) {
	show, err := a.add(ctx, "series", fmt.Sprintf("tvdb:%d", tvdb), title{
		"seasonFolder": true, "monitorNewItems": "none",
		"addOptions": title{"monitor": "none", "searchForMissingEpisodes": false, "searchForCutoffUnmetEpisodes": false},
	})
	if err != nil {
		return nil, nil, err
	}
	// Sonarr fetches the episodes a moment later, and turns its seasons off after
	// that. Anything sent before then is undone, or turns whole seasons on.
	for range 60 {
		all, err := a.episodes(ctx, show.id())
		if err != nil {
			return nil, nil, err
		}
		if err := a.call(ctx, "GET", fmt.Sprintf("series/%d", show.id()), nil, &show); err != nil {
			return nil, nil, err
		}
		if len(all) > 0 && !show.anySeason() {
			return show, all, nil
		}
		select {
		case <-ctx.Done():
			return nil, nil, errAway
		case <-time.After(time.Second):
		}
	}
	return nil, nil, errAway
}

func (a *app) askEpisodes(ctx context.Context, tvdb int, asked []at) error {
	show, err := a.show(ctx, tvdb)
	if err != nil {
		return err
	}
	var all []episode
	if show != nil {
		all, err = a.episodes(ctx, show.id())
	} else {
		show, all, err = a.addShow(ctx, tvdb)
	}
	if err != nil {
		return err
	}
	if len(all) == 0 {
		// Still being fetched.
		return errAway
	}
	want := map[at]bool{}
	for _, one := range asked {
		want[one] = true
	}
	now := time.Now()
	var ids []int
	search := map[int][]int{}
	// A season nothing is there of, asked for in full, may come in one download.
	whole := map[int]bool{}
	for _, one := range all {
		if _, known := whole[one.Season]; !known {
			whole[one.Season] = true
		}
		aired := !one.Airs.IsZero() && one.Airs.Before(now)
		if !want[at{one.Season, one.Number}] || one.HasFile || !aired {
			whole[one.Season] = false
		}
		if want[at{one.Season, one.Number}] && !one.HasFile {
			ids = append(ids, one.ID)
			if aired {
				search[one.Season] = append(search[one.Season], one.ID)
			}
		}
	}
	if len(ids) == 0 {
		// Already there, or numbered in another way.
		if slices.ContainsFunc(all, func(one episode) bool { return want[at{one.Season, one.Number}] }) {
			return nil
		}
		return errUnknown
	}
	if !show.is("monitored") {
		// Turning the show on would also start what was once turned on in it.
		var others []int
		for _, one := range all {
			if one.Monitored && !slices.Contains(ids, one.ID) {
				others = append(others, one.ID)
			}
		}
		if err := a.monitor(ctx, others, false); err != nil {
			return err
		}
		show["monitored"] = true
		// Seasons are left as they were, or Sonarr turns on all of their episodes.
		if err := a.call(ctx, "PUT", fmt.Sprintf("series/%d", show.id()), show, nil); err != nil {
			return err
		}
	}
	if err := a.monitor(ctx, ids, true); err != nil {
		return err
	}
	var single []int
	for number, list := range search {
		if whole[number] && len(list) > 1 {
			if err := a.command(ctx, title{"name": "SeasonSearch", "seriesId": show.id(), "seasonNumber": number}); err != nil {
				return err
			}
			continue
		}
		single = append(single, list...)
	}
	if len(single) == 0 {
		return nil
	}
	slices.Sort(single)
	return a.command(ctx, title{"name": "EpisodeSearch", "episodeIds": single})
}

func (a *app) stopEpisodes(ctx context.Context, tvdb int, asked []at) error {
	show, err := a.show(ctx, tvdb)
	if show == nil || err != nil {
		return err
	}
	all, err := a.episodes(ctx, show.id())
	if err != nil {
		return err
	}
	var ids []int
	for _, one := range all {
		if !one.HasFile && slices.Contains(asked, at{one.Season, one.Number}) {
			ids = append(ids, one.ID)
		}
	}
	return a.monitor(ctx, ids, false)
}
