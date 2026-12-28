package main

// Finds Radarr and Sonarr on this computer by the settings file each keeps.

import (
	"encoding/xml"
	"os"
	"path/filepath"
)

func findApp(name string) *app {
	base, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	for _, dir := range []string{
		filepath.Join(base, ".config", name),
		filepath.Join(base, "Library", "Application Support", name),
		filepath.Join("/var/lib", name),
	} {
		text, err := os.ReadFile(filepath.Join(dir, "config.xml"))
		if err != nil {
			continue
		}
		if found := readAppConfig(text); found != nil {
			return found
		}
	}
	return nil
}

func readAppConfig(text []byte) *app {
	var kept struct {
		Port    string
		UrlBase string
		ApiKey  string
	}
	if xml.Unmarshal(text, &kept) != nil || kept.Port == "" || kept.ApiKey == "" {
		return nil
	}
	return &app{URL: "http://localhost:" + kept.Port + kept.UrlBase, Key: kept.ApiKey}
}
