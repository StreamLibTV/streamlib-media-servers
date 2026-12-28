package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A Sonarr or Radarr that answers what is in `answers` and remembers the rest.
type fakeArr struct {
	t       *testing.T
	answers map[string]any
	sent    []string
}

func (f *fakeArr) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		f.t.Errorf("the helper deleted %s", r.URL)
	}
	if r.Header.Get("X-Api-Key") != "secret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	path := strings.TrimPrefix(r.URL.RequestURI(), "/api/v3/")
	if r.Method != http.MethodGet {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		text, _ := json.Marshal(body)
		f.sent = append(f.sent, r.Method+" "+path+" "+string(text))
	}
	answer, known := f.answers[r.Method+" "+path]
	if !known && r.Method == http.MethodGet {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	_ = json.NewEncoder(w).Encode(answer)
}

func start(t *testing.T, answers map[string]any) (*fakeArr, *app) {
	fake := &fakeArr{t: t, answers: answers}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return fake, &app{URL: server.URL, Key: "secret", Folder: "/tv", Quality: 4}
}

func one(id, season, number int, days int, more map[string]any) map[string]any {
	at := time.Now().AddDate(0, 0, days)
	e := map[string]any{"id": id, "seasonNumber": season, "episodeNumber": number, "title": "x", "airDate": at.Format(time.DateOnly), "airDateUtc": at.Format(time.RFC3339)}
	for key, value := range more {
		e[key] = value
	}
	return e
}

var on = map[string]any{"monitored": true}

func show(monitored bool) []any {
	return []any{map[string]any{"id": 7, "monitored": monitored, "seasons": []any{map[string]any{"seasonNumber": 1, "monitored": false}}}}
}

func TestAsksForSingleEpisodes(t *testing.T) {
	fake, a := start(t, map[string]any{
		"GET series?tvdbId=5": show(true),
		"GET episode?seriesId=7": []any{
			one(11, 1, 1, -20, map[string]any{"hasFile": true}), one(12, 1, 2, -10, nil), one(13, 1, 3, 10, nil),
		},
	})
	// One that is there already, one to look for now, and one that is not out yet.
	if err := a.askEpisodes(t.Context(), 5, []at{{1, 1}, {1, 2}, {1, 3}}); err != nil {
		t.Fatal(err)
	}
	want := []string{`PUT episode/monitor {"episodeIds":[12,13],"monitored":true}`, `POST command {"episodeIds":[12],"name":"EpisodeSearch"}`}
	if !slices.Equal(fake.sent, want) {
		t.Errorf("sent %q", fake.sent)
	}
}

func TestLooksForAWholeSeasonAtOnce(t *testing.T) {
	fake, a := start(t, map[string]any{
		"GET series?tvdbId=5":    show(true),
		"GET episode?seriesId=7": []any{one(11, 1, 1, -20, nil), one(12, 1, 2, -10, nil), one(21, 2, 1, -5, nil), one(22, 2, 2, -4, nil)},
	})
	if err := a.askEpisodes(t.Context(), 5, []at{{1, 1}, {1, 2}, {2, 2}}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(fake.sent, `POST command {"name":"SeasonSearch","seasonNumber":1,"seriesId":7}`) || !slices.Contains(fake.sent, `POST command {"episodeIds":[22],"name":"EpisodeSearch"}`) {
		t.Errorf("sent %q", fake.sent)
	}
}

// Turning a show on may not start what was once turned on in it.
func TestTurnsAShowOnForThisAlone(t *testing.T) {
	fake, a := start(t, map[string]any{
		"GET series?tvdbId=5":    show(false),
		"GET episode?seriesId=7": []any{one(11, 1, 1, -20, on), one(12, 1, 2, -10, nil)},
	})
	if err := a.askEpisodes(t.Context(), 5, []at{{1, 2}}); err != nil {
		t.Fatal(err)
	}
	if len(fake.sent) != 4 || fake.sent[0] != `PUT episode/monitor {"episodeIds":[11],"monitored":false}` || !strings.HasPrefix(fake.sent[1], "PUT series/7") {
		t.Errorf("sent %q", fake.sent)
	}
}

// Sonarr turns the seasons of a new show off a moment after adding it, and
// sending the show back before that would turn all of its episodes on.
func TestWaitsUntilANewShowIsReady(t *testing.T) {
	season := map[string]any{"seasonNumber": 1, "monitored": true}
	added := map[string]any{"id": 7, "monitored": false, "seasons": []any{season}}
	fake, a := start(t, map[string]any{
		"GET series?tvdbId=5":             []any{},
		"GET series/lookup?term=tvdb%3A5": []any{map[string]any{"tvdbId": 5, "seasons": []any{season}}},
		"POST series":                     added,
		"GET series/7":                    added,
		"GET episode?seriesId=7":          []any{one(11, 1, 1, -20, nil), one(12, 1, 2, -10, nil)},
	})
	ctx, stop := context.WithTimeout(t.Context(), 1500*time.Millisecond)
	defer stop()
	if err := a.askEpisodes(ctx, 5, []at{{1, 2}}); !errors.Is(err, errAway) {
		t.Errorf("answered %v", err)
	}
	if len(fake.sent) != 1 || !strings.Contains(fake.sent[0], `"monitor":"none"`) || !strings.Contains(fake.sent[0], `"rootFolderPath":"/tv"`) {
		t.Errorf("sent %q", fake.sent)
	}
}

func TestStopsOnlyWhatIsNotThere(t *testing.T) {
	fake, a := start(t, map[string]any{
		"GET series?tvdbId=5":    show(true),
		"GET episode?seriesId=7": []any{one(11, 1, 1, -20, map[string]any{"hasFile": true}), one(12, 1, 2, -10, on), one(13, 1, 3, -10, on)},
		"GET movie?tmdbId=9":     []any{map[string]any{"id": 3, "monitored": true, "hasFile": true}},
	})
	if err := errors.Join(a.stopEpisodes(t.Context(), 5, []at{{1, 1}, {1, 2}}), a.stopFilm(t.Context(), 9)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(fake.sent, []string{`PUT episode/monitor {"episodeIds":[12],"monitored":false}`}) {
		t.Errorf("sent %q", fake.sent)
	}
}

func TestSaysHowAShowStands(t *testing.T) {
	_, a := start(t, map[string]any{
		"GET series?tvdbId=5":    show(true),
		"GET episode?seriesId=7": []any{one(1, 0, 1, -20, on), one(11, 1, 1, -20, map[string]any{"hasFile": true}), one(12, 1, 2, -10, on), one(13, 1, 3, -10, on), one(14, 1, 4, -10, nil)},
		"GET queue/details?seriesId=7": []any{
			// One download with two episodes in it counts once.
			map[string]any{"episodeId": 13, "downloadId": "a", "size": 100, "sizeleft": 25},
			map[string]any{"episodeId": 99, "downloadId": "a", "size": 100, "sizeleft": 25},
		},
	})
	now, err := a.stateOf(t.Context(), ref{"show", 1, 5})
	if err != nil || len(now.Seasons) != 1 {
		t.Fatalf("%+v %v", now, err)
	}
	var stands []any
	for _, one := range now.Seasons[0].Episodes {
		stands = append(stands, one[3])
	}
	if !slices.Equal(stands, []any{there, wanted, coming, none}) || *now.Progress != 75 || now.Stuck {
		t.Errorf("%v %v", stands, *now.Progress)
	}
}

func TestTellsAWrongKeyApart(t *testing.T) {
	_, a := start(t, nil)
	a.Key = "other"
	if state := appState(t.Context(), a); state != appKey {
		t.Error(state)
	}
	a.URL = "http://127.0.0.1:1"
	if state := appState(t.Context(), a); state != appAway {
		t.Error(state)
	}
}

func openPage(t *testing.T, apps map[string]any) (*page, *app) {
	_, a := start(t, apps)
	kept, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := kept.change(func(c *config) { c.Shows, c.Token = a, "link-secret" }); err != nil {
		t.Fatal(err)
	}
	return &page{store: kept, worker: newWorker(kept), port: port}, a
}

func visit(p *page, method, host, origin, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Host = host
	request.Header.Set("Content-Type", "application/json")
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	answer := httptest.NewRecorder()
	p.ServeHTTP(answer, request)
	return answer
}

func TestPageIsForThisComputerAlone(t *testing.T) {
	p, _ := openPage(t, nil)
	here := "localhost:" + port
	for _, wrong := range [][4]string{
		{"GET", "evil.example:" + port, "", "/state"},
		{"POST", here, "https://evil.example", "/save"},
		{"POST", here, "", "/save"},
		{"POST", here, "null", "/look"},
	} {
		if answer := visit(p, wrong[0], wrong[1], wrong[2], wrong[3], "{}"); answer.Code != http.StatusForbidden {
			t.Errorf("%v answered %d", wrong, answer.Code)
		}
	}
	if answer := visit(p, "GET", here, "", "/", ""); answer.Code != http.StatusOK {
		t.Errorf("answered %d", answer.Code)
	}
}

func TestPageKeepsKeysToItself(t *testing.T) {
	status := map[string]any{"GET system/status": map[string]any{"appName": "Sonarr"}, "GET rootfolder": []any{map[string]any{"path": "/tv"}}, "GET qualityprofile": []any{map[string]any{"id": 4, "name": "HD"}}}
	p, a := openPage(t, status)
	here := "localhost:" + port
	if text := visit(p, "GET", here, "", "/state", "").Body.String(); strings.Contains(text, "secret") || !strings.Contains(text, `"state":"on"`) {
		t.Error(text)
	}
	// A known key does not go to another address.
	heard := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { heard = true }))
	defer other.Close()
	answer := visit(p, "POST", here, "http://"+here, "/look", `{"kind":"shows","url":"`+other.URL+`"}`).Body.String()
	if heard || !strings.Contains(answer, "Fill in the key") {
		t.Error(answer)
	}
	if answer := visit(p, "POST", here, "http://"+here, "/look", `{"kind":"shows","url":"`+a.URL+`"}`).Body.String(); !strings.Contains(answer, `"/tv"`) {
		t.Error(answer)
	}
}

func TestKeepsItsFilePrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	kept, _ := openStore(dir)
	if err := kept.change(func(c *config) { c.Token = "x" }); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "config.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Error(info, err)
	}
	again, err := openStore(dir)
	if err != nil || again.get().Token != "x" {
		t.Error(again.get(), err)
	}
}

func TestOnlyTalksToStreamLibOverHTTPS(t *testing.T) {
	for site, fine := range map[string]bool{"https://streamlib.tv/?key=1": true, "http://localhost:3000": true, "http://streamlib.tv": false, "streamlib.tv": false} {
		if _, err := siteURL(site, "/api"); (err == nil) != fine {
			t.Error(site, err)
		}
	}
}

// What was asked while Sonarr is off stays with StreamLib, and nothing is said to be done.
func TestKeepsWhatCouldNotBePassedOn(t *testing.T) {
	var said []saying
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var heard saying
		_ = json.NewDecoder(r.Body).Decode(&heard)
		said = append(said, heard)
		_, _ = w.Write([]byte(`{"relay":{"url":"","key":""},"look":[],"follow":[],"asks":[
			{"id":"a","kind":"show","tmdb":1,"tvdb":5,"stop":false,"episodes":[[1,2]]},
			{"id":"b","kind":"movie","tmdb":2,"tvdb":0,"stop":false,"episodes":[]}]}`))
	}))
	defer site.Close()
	kept, _ := openStore(t.TempDir())
	_ = kept.change(func(c *config) {
		c.Site, c.Token, c.Shows = strings.Replace(site.URL, "127.0.0.1", "localhost", 1), "x", &app{URL: "http://127.0.0.1:1", Key: "secret"}
	})
	w := newWorker(kept)
	if err := w.sync(t.Context(), []report{}); err != nil {
		t.Fatal(err)
	}
	if !w.waiting || len(said) != 2 || !slices.Equal(said[1].Done, []done{{"b", false, "off"}}) {
		t.Errorf("%v %+v", w.waiting, said)
	}
}
