package main

// Keeps StreamLib and the two programs in touch: looks when the relay calls,
// passes on what was asked, and says how it goes.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

const (
	// Between two looks at a title that is on its way. Only this network hears it:
	// StreamLib is told when something changed.
	lookEvery = time.Minute
	// Without any news StreamLib still hears that the helper is there.
	greetEvery = 6 * time.Hour
	maxRounds  = 8
)

type worker struct {
	store *store
	wake  chan struct{}
	relay chan told
	// What StreamLib heard last about each title.
	said map[ref]string
	// Something could not be passed on yet.
	waiting bool
}

func newWorker(s *store) *worker {
	return &worker{store: s, wake: make(chan struct{}, 1), relay: make(chan told, 1), said: map[ref]string{}}
}

func (w *worker) nudge() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (c config) appFor(kind string) *app {
	if kind == "movie" {
		return c.Films
	}
	return c.Shows
}

func problemOf(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errUnknown):
		return "unknown"
	case errors.Is(err, errKey):
		return "key"
	default:
		return "refused"
	}
}

func appState(ctx context.Context, a *app) string {
	if a == nil {
		return appOff
	}
	err := a.call(ctx, "GET", "system/status", nil, nil)
	switch {
	case err == nil:
		return appOn
	case errors.Is(err, errKey):
		return appKey
	default:
		return appAway
	}
}

func (one ask) key() string { return fmt.Sprint(one.ID, one.Stop) }

func carryOut(ctx context.Context, a *app, one ask) error {
	switch {
	case one.Kind == "movie" && one.Stop:
		return a.stopFilm(ctx, one.TMDB)
	case one.Kind == "movie":
		return a.askFilm(ctx, one.TMDB)
	case one.Stop:
		return a.stopEpisodes(ctx, one.TVDB, one.Episodes)
	default:
		return a.askEpisodes(ctx, one.TVDB, one.Episodes)
	}
}

func (w *worker) report(ctx context.Context, conf config, titles []ref, onlyNew bool) []report {
	list := []report{}
	for _, about := range titles {
		a := conf.appFor(about.Kind)
		if a == nil {
			continue
		}
		now, err := a.stateOf(ctx, about)
		if err != nil {
			log.Printf("could not look up %s %d: %v", about.Kind, about.TMDB, err)
			continue
		}
		text, _ := json.Marshal(now)
		if onlyNew && w.said[about] == string(text) {
			continue
		}
		w.said[about] = string(text)
		list = append(list, report{about, now})
	}
	return list
}

// Talks until there is nothing left to say on either side.
func (w *worker) sync(ctx context.Context, first []report) error {
	conf := w.store.get()
	say := saying{Version: version, Titles: first, Done: []done{}}
	say.Shows, say.Films = appState(ctx, conf.Shows), appState(ctx, conf.Films)
	w.waiting = false
	tried := map[string]bool{}
	for range maxRounds {
		var hears told
		if err := callSite(ctx, conf, "POST", "/api/helper/sync", say, &hears); err != nil {
			return err
		}
		select {
		case <-w.relay:
		default:
		}
		w.relay <- hears
		if err := w.store.change(func(c *config) { c.Follow = hears.Follow }); err != nil {
			return err
		}
		say.Titles, say.Done = []report{}, []done{}
		look := hears.Look
		for _, one := range hears.Asks {
			a := conf.appFor(one.Kind)
			// Stopped while it was being passed on: that is something new.
			if tried[one.key()] {
				continue
			}
			tried[one.key()] = true
			if a == nil {
				say.Done = append(say.Done, done{one.ID, one.Stop, "off"})
				continue
			}
			err := carryOut(ctx, a, one)
			if errors.Is(err, errAway) {
				// It stays with StreamLib and is tried again in a minute.
				w.waiting = true
				continue
			}
			if err != nil {
				log.Printf("could not pass on %s %d: %v", one.Kind, one.TMDB, err)
			}
			say.Done = append(say.Done, done{one.ID, one.Stop, problemOf(err)})
			look = append(look, one.ref)
		}
		say.Titles = w.report(ctx, conf, look, false)
		if len(say.Titles) == 0 && len(say.Done) == 0 {
			return nil
		}
	}
	return nil
}

func (w *worker) run(ctx context.Context) {
	go w.listen(ctx)
	heard := time.Time{}
	wait := time.Duration(0)
	wrong := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		case <-time.After(wait):
			conf := w.store.get()
			if conf.Token != "" && !w.waiting && time.Since(heard) < greetEvery {
				news := w.report(ctx, conf, conf.Follow, true)
				if len(news) == 0 {
					wait = lookEvery
					continue
				}
				if err := w.sync(ctx, news); err == nil {
					heard = time.Now()
					continue
				}
				// Said again below, in full.
				clear(w.said)
			}
		}
		wait = lookEvery
		if w.store.get().Token == "" {
			continue
		}
		switch err := w.sync(ctx, []report{}); {
		case errors.Is(err, errEnded):
			log.Print("the link was ended in StreamLib")
			w.forget()
		case err != nil:
			// Once, not every minute the computer is offline.
			if err.Error() != wrong {
				wrong = err.Error()
				log.Print(err)
			}
			clear(w.said)
		default:
			wrong = ""
			heard = time.Now()
		}
	}
}

func (w *worker) forget() {
	if err := w.store.change(func(c *config) { c.Token, c.Follow = "", nil }); err != nil {
		log.Print(err)
	}
	clear(w.said)
	select {
	case <-w.relay:
	default:
	}
	w.relay <- told{}
}

// Holds the line to the relay. It only says that there is something to ask StreamLib.
func (w *worker) listen(ctx context.Context) {
	var where told
	pause := time.Second
	for {
		if where.Relay.URL == "" {
			select {
			case <-ctx.Done():
				return
			case where = <-w.relay:
				continue
			}
		}
		began := time.Now()
		where = w.hold(ctx, where)
		if ctx.Err() != nil {
			return
		}
		if time.Since(began) > time.Minute {
			pause = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		pause = min(pause*2, 5*time.Minute)
	}
}

func (w *worker) hold(ctx context.Context, where told) told {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	dial, cancel := context.WithTimeout(ctx, 30*time.Second)
	line, _, err := websocket.Dial(dial, where.Relay.URL, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + where.Relay.Key}}})
	cancel()
	if err != nil {
		return w.newest(where)
	}
	defer line.CloseNow()
	line.SetReadLimit(1 << 16)
	// What was said while nobody listened.
	w.nudge()
	lost := make(chan struct{})
	go func() {
		defer close(lost)
		for {
			if _, _, err := line.Read(ctx); err != nil {
				return
			}
			w.nudge()
		}
	}()
	ping := time.NewTicker(time.Minute)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return where
		case <-lost:
			return w.newest(where)
		case next := <-w.relay:
			if next.Relay != where.Relay {
				return next
			}
		case <-ping.C:
			// Without an answer the computer was asleep, or the network changed.
			alive, cancel := context.WithTimeout(ctx, 15*time.Second)
			err := line.Ping(alive)
			cancel()
			if err != nil {
				return w.newest(where)
			}
		}
	}
}

func (w *worker) newest(where told) told {
	select {
	case next := <-w.relay:
		return next
	default:
		return where
	}
}
