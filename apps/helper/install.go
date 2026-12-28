package main

// Starting with the Mac, and going away again. macOS only.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const label = "tv.streamlib.helper"

var plist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>` + label + `</string>
<key>ProgramArguments</key><array><string>%s</string></array>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><true/>
<key>ThrottleInterval</key><integer>30</integer>
<key>ProcessType</key><string>Background</string>
<key>StandardErrorPath</key><string>%s</string>
</dict></plist>
`

func agentPath() (string, error) {
	base, err := os.UserHomeDir()
	return filepath.Join(base, "Library", "LaunchAgents", label+".plist"), err
}

func launch(words ...string) error {
	out, err := exec.Command("/bin/launchctl", words...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %s", words[0], strings.TrimSpace(string(out)))
	}
	return nil
}

func domain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

// Stops the one that runs, and waits until it is gone.
func quit() {
	if launch("bootout", domain()+"/"+label) != nil {
		return
	}
	for range 50 {
		if launch("print", domain()+"/"+label) != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func escape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}

func install(site string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("this installs on a Mac only")
	}
	if _, err := siteURL(site, "/"); err != nil {
		return err
	}
	kept, err := openStore(home())
	if err != nil {
		return err
	}
	err = kept.change(func(c *config) {
		// Another StreamLib does not know the link of this one.
		if host(c.Site) != host(site) {
			c.Token, c.Follow = "", nil
		}
		c.Site = site
	})
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	path, err := agentPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	quit()
	text := fmt.Sprintf(plist, escape(self), escape(filepath.Join(home(), "helper.log")))
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return err
	}
	if err := launch("bootstrap", domain(), path); err != nil {
		return err
	}
	here := "http://localhost:" + port + "/"
	for range 50 {
		ctx, stop := context.WithTimeout(context.Background(), time.Second)
		request, _ := http.NewRequestWithContext(ctx, "GET", here, nil)
		response, err := (&http.Client{Transport: &http.Transport{Proxy: nil}}).Do(request)
		stop()
		if err == nil {
			response.Body.Close()
			fmt.Println("The helper is running. Go on at " + here)
			_ = exec.Command("/usr/bin/open", here).Run()
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("the helper did not start. What went wrong is in " + filepath.Join(home(), "helper.log"))
}

func host(site string) string {
	address, err := siteURL(site, "/")
	if err != nil {
		return ""
	}
	return strings.SplitN(address, "?", 2)[0]
}

// Takes away what `install` put here, after telling StreamLib.
func remove() error {
	if runtime.GOOS != "darwin" {
		return errors.New("this installs on a Mac only")
	}
	quit()
	dir := home()
	if kept, err := openStore(dir); err == nil {
		if conf := kept.get(); conf.Token != "" {
			var answer any
			if err := callSite(context.Background(), conf, "DELETE", "/api/helper/link", nil, &answer); err != nil && !errors.Is(err, errEnded) {
				fmt.Println("StreamLib did not hear it. Press Disconnect there too, under Connections.")
			}
		}
	}
	path, err := agentPath()
	if err != nil {
		return err
	}
	for _, one := range []string{path, filepath.Join(dir, "config.json"), filepath.Join(dir, "config.json.new"), filepath.Join(dir, "helper.log"), filepath.Join(dir, "streamlib-helper"), dir} {
		if err := os.Remove(one); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	fmt.Println("The helper is gone. Radarr, Sonarr and your files are as they were.")
	return nil
}
