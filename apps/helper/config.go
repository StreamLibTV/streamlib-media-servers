package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// What the helper keeps on this computer. The keys of Radarr and Sonarr are in
// here and go nowhere else: nothing in streamlib.go reads them.
type config struct {
	// The address of StreamLib, with the key for Staging behind it when it has one.
	Site string `json:"site"`
	// The secret of the link with StreamLib. Empty while there is none.
	Token  string `json:"token,omitempty"`
	Shows  *app   `json:"shows,omitempty"`
	Films  *app   `json:"films,omitempty"`
	Follow []ref  `json:"follow,omitempty"`
}

// One Sonarr or Radarr, and where new titles go in it.
type app struct {
	URL     string `json:"url"`
	Key     string `json:"key"`
	Folder  string `json:"folder"`
	Quality int    `json:"quality"`
}

type store struct {
	mu   sync.Mutex
	path string
	now  config
}

func home() string {
	if dir := os.Getenv("STREAMLIB_HELPER_HOME"); dir != "" {
		return dir
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "."
	}
	return filepath.Join(dir, "StreamLib Helper")
}

func openStore(dir string) (*store, error) {
	s := &store{path: filepath.Join(dir, "config.json")}
	text, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	return s, json.Unmarshal(text, &s.now)
}

func (s *store) get() config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now
}

// Only this user may read the file, and a crash halfway leaves the old one.
func (s *store) change(edit func(*config)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.now
	edit(&next)
	text, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(s.path+".new", text, 0o600); err != nil {
		return err
	}
	if err := os.Rename(s.path+".new", s.path); err != nil {
		return err
	}
	s.now = next
	return nil
}
