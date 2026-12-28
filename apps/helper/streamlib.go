package main

// The talk with StreamLib. This side always calls, so nothing here has to be
// reachable. What StreamLib asks for is read as numbers and nothing else.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

var (
	errEnded = errors.New("this link was ended")
	siteHTTP = &http.Client{Timeout: 40 * time.Second}
)

// What StreamLib said was wrong, in words for the person.
type refusal string

func (r refusal) Error() string { return string(r) }

func siteURL(site, path string) (string, error) {
	base, err := url.Parse(site)
	if err != nil || base.Host == "" || (base.Scheme != "https" && base.Hostname() != "localhost" && base.Hostname() != "127.0.0.1") {
		return "", fmt.Errorf("%q is not an address of StreamLib", site)
	}
	base.Path = path
	return base.String(), nil
}

func callSite(ctx context.Context, conf config, method, path string, body, into any) error {
	address, err := siteURL(conf.Site, path)
	if err != nil {
		return err
	}
	text, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(text))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "StreamLib-Helper/"+version)
	if conf.Token != "" {
		request.Header.Set("Authorization", "Bearer "+conf.Token)
	}
	response, err := siteHTTP.Do(request)
	if err != nil {
		return errors.New("StreamLib does not answer")
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusGone {
		return errEnded
	}
	read := io.LimitReader(response.Body, 4<<20)
	if response.StatusCode >= 300 {
		var said struct {
			Error string `json:"error"`
		}
		if json.NewDecoder(read).Decode(&said) == nil && said.Error != "" {
			return refusal(said.Error)
		}
		return fmt.Errorf("StreamLib answered %d", response.StatusCode)
	}
	return json.NewDecoder(read).Decode(into)
}

func computerName() string {
	if runtime.GOOS == "darwin" {
		if name, err := exec.Command("/usr/sbin/scutil", "--get", "ComputerName").Output(); err == nil && len(bytes.TrimSpace(name)) > 0 {
			return string(bytes.TrimSpace(name))
		}
	}
	name, err := os.Hostname()
	if err != nil || name == "" {
		return "My computer"
	}
	return strings.TrimSuffix(name, ".local")
}

func linkSite(ctx context.Context, conf config, code string) (string, error) {
	conf.Token = ""
	var answer struct {
		Token string `json:"token"`
	}
	err := callSite(ctx, conf, "POST", "/api/helper/link", map[string]any{"code": code, "name": computerName(), "version": version}, &answer)
	if err == nil && answer.Token == "" {
		err = errors.New("StreamLib gave no link")
	}
	return answer.Token, err
}

// How one of the two programs is doing.
const (
	appOff  = "off"
	appOn   = "on"
	appAway = "away"
	appKey  = "key"
)

type report struct {
	ref
	State state `json:"state"`
}

type done struct {
	ID string `json:"id"`
	// Whether this was the stopping of it.
	Stop bool `json:"stop"`
	// Nothing when it worked.
	Problem string `json:"problem"`
}

type saying struct {
	Version string   `json:"version"`
	Shows   string   `json:"shows"`
	Films   string   `json:"films"`
	Titles  []report `json:"titles"`
	Done    []done   `json:"done"`
}

type ask struct {
	ID string `json:"id"`
	ref
	Stop     bool `json:"stop"`
	Episodes []at `json:"episodes"`
}

type told struct {
	Relay struct {
		URL string `json:"url"`
		Key string `json:"key"`
	} `json:"relay"`
	// Titles to look up now, and to keep an eye on.
	Look   []ref `json:"look"`
	Follow []ref `json:"follow"`
	Asks   []ask `json:"asks"`
}
