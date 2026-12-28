package main

// The page on this computer where someone fills in the code and chooses where
// new titles go. Only this computer reaches it, and it never shows a key.

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed page.html
var pageHTML []byte

type page struct {
	store  *store
	worker *worker
	port   string
}

// What the page knows of one program.
type found struct {
	// How it is doing: off, on, away or key.
	State     string   `json:"state"`
	URL       string   `json:"url"`
	Folders   []string `json:"folders"`
	Qualities []choice `json:"qualities"`
	Folder    string   `json:"folder"`
	Quality   int      `json:"quality"`
}

// What the page sends back for one program. An empty key means the one that is known already.
type wish struct {
	Use     bool   `json:"use"`
	URL     string `json:"url"`
	Key     string `json:"key"`
	Folder  string `json:"folder"`
	Quality int    `json:"quality"`
}

var programs = map[string]string{"shows": "Sonarr", "films": "Radarr"}

func (c *config) program(kind string) **app {
	if kind == "films" {
		return &c.Films
	}
	return &c.Shows
}

func lookAt(ctx context.Context, name string, a *app) found {
	seen := found{State: appOff, Folders: []string{}, Qualities: []choice{}}
	if a == nil {
		return seen
	}
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	seen.URL, seen.Folder, seen.Quality = a.URL, a.Folder, a.Quality
	called, folders, qualities, err := a.look(ctx)
	switch {
	case errors.Is(err, errKey):
		seen.State = appKey
	case err != nil || called != name:
		seen.State = appAway
	default:
		seen.State = appOn
		seen.Folders = append(seen.Folders, folders...)
		seen.Qualities = append(seen.Qualities, qualities...)
	}
	return seen
}

func (p *page) state(ctx context.Context) map[string]any {
	conf := p.store.get()
	answer := map[string]any{"linked": conf.Token != "", "name": computerName(), "version": version}
	var all sync.WaitGroup
	var mu sync.Mutex
	for kind, name := range programs {
		a := *conf.program(kind)
		if a == nil {
			a = findApp(name)
		}
		all.Go(func() {
			seen := lookAt(ctx, name, a)
			mu.Lock()
			answer[kind] = seen
			mu.Unlock()
		})
	}
	all.Wait()
	return answer
}

// The program as it is from now on, checked with the program itself.
func (p *page) take(ctx context.Context, kind string, asked wish) (*app, error) {
	if !asked.Use {
		return nil, nil
	}
	name := programs[kind]
	conf := p.store.get()
	known := *conf.program(kind)
	if known == nil {
		known = findApp(name)
	}
	address := strings.TrimRight(strings.TrimSpace(asked.URL), "/")
	next := &app{URL: address, Key: strings.TrimSpace(asked.Key), Folder: asked.Folder, Quality: asked.Quality}
	if next.Key == "" {
		// A known key only goes to the address it belongs to.
		if known == nil || known.URL != address {
			return nil, refusal("Fill in the key of " + name + " too. You find it there under Settings, General.")
		}
		next.Key = known.Key
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, refusal("The address of " + name + " starts with http://, such as http://localhost:8989.")
	}
	seen := lookAt(ctx, name, next)
	switch {
	case seen.State == appKey:
		return nil, refusal(name + " does not take this key. You find the right one there under Settings, General.")
	case seen.State != appOn:
		return nil, refusal(name + " does not answer at " + address + ". Is it running?")
	case len(seen.Folders) == 0:
		return nil, refusal(name + " has no folder yet. Add one there under Settings, Media Management, Root Folders.")
	}
	if !slices.Contains(seen.Folders, next.Folder) {
		next.Folder = seen.Folders[0]
	}
	if !slices.ContainsFunc(seen.Qualities, func(one choice) bool { return one.ID == next.Quality }) {
		if len(seen.Qualities) == 0 {
			return nil, refusal(name + " has no quality profile yet. Add one there under Settings, Profiles.")
		}
		next.Quality = seen.Qualities[0].ID
	}
	return next, nil
}

func (p *page) save(ctx context.Context, asked struct {
	Code  string `json:"code"`
	Shows wish   `json:"shows"`
	Films wish   `json:"films"`
}) error {
	shows, err := p.take(ctx, "shows", asked.Shows)
	if err != nil {
		return err
	}
	films, err := p.take(ctx, "films", asked.Films)
	if err != nil {
		return err
	}
	if shows == nil && films == nil {
		return refusal("Choose Sonarr, Radarr or both.")
	}
	conf := p.store.get()
	token := conf.Token
	if token == "" {
		if token, err = linkSite(ctx, conf, asked.Code); err != nil {
			return err
		}
	}
	err = p.store.change(func(c *config) { c.Token, c.Shows, c.Films = token, shows, films })
	p.worker.nudge()
	return err
}

// Another page in the browser may not use this one: not by its address, and not
// by a name of its own that points at this computer.
func (p *page) fromHere(request *http.Request) bool {
	hosts := []string{"localhost:" + p.port, "127.0.0.1:" + p.port}
	if !slices.Contains(hosts, request.Host) {
		return false
	}
	if request.Method == http.MethodGet {
		return true
	}
	return request.Header.Get("Origin") == "http://"+request.Host && request.Header.Get("Content-Type") == "application/json"
}

func (p *page) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	header := response.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	if !p.fromHere(request) {
		http.Error(response, "Open this page on the computer itself.", http.StatusForbidden)
		return
	}
	reply := func(body any) {
		header.Set("Content-Type", "application/json")
		_ = json.NewEncoder(response).Encode(body)
	}
	read := func(into any) bool {
		return json.NewDecoder(http.MaxBytesReader(response, request.Body, 1<<16)).Decode(into) == nil
	}
	switch request.Method + " " + request.URL.Path {
	case "GET /":
		header.Set("Content-Type", "text/html; charset=utf-8")
		_, _ = response.Write(pageHTML)
	case "GET /state":
		reply(p.state(request.Context()))
	case "POST /look":
		var asked struct {
			Kind string `json:"kind"`
			wish
		}
		if !read(&asked) || programs[asked.Kind] == "" {
			http.Error(response, "", http.StatusBadRequest)
			return
		}
		asked.Use = true
		a, err := p.take(request.Context(), asked.Kind, asked.wish)
		if err != nil {
			reply(map[string]any{"error": err.Error()})
			return
		}
		reply(map[string]any{"found": lookAt(request.Context(), programs[asked.Kind], a)})
	case "POST /save":
		var asked struct {
			Code  string `json:"code"`
			Shows wish   `json:"shows"`
			Films wish   `json:"films"`
		}
		if !read(&asked) {
			http.Error(response, "", http.StatusBadRequest)
			return
		}
		if err := p.save(request.Context(), asked); err != nil {
			reply(map[string]any{"error": err.Error()})
			return
		}
		reply(map[string]any{"ok": true})
	default:
		http.NotFound(response, request)
	}
}

func (p *page) serve(ctx context.Context) error {
	line, err := net.Listen("tcp", "127.0.0.1:"+p.port)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second}
	go func() { <-ctx.Done(); server.Close() }()
	return server.Serve(line)
}
