package main

// The app's settings, kept in config.json next to its log:
// %AppData%\DungeonJournalCompanion on Windows,
// ~/Library/Application Support/DungeonJournalCompanion on a Mac.

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
)

const appDirName = "DungeonJournalCompanion"

type Config struct {
	Install    string           `json:"install"`              // random ID of this install, nothing else about the player
	Sent       map[string]int64 `json:"sent"`                 // saved file -> number (s) of the last record sent
	TotalSent  int64            `json:"totalSent"`            // records the site accepted
	Folders    []string         `json:"folders,omitempty"`    // World of Warcraft folders the player added
	Paused     bool             `json:"paused,omitempty"`     // nothing is sent while paused
	LastUpload int64            `json:"lastUpload,omitempty"` // unix seconds
	Version    string           `json:"version,omitempty"`    // app version that last wrote this file

	path string
}

func configDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, appDirName), nil
}

// loadConfig reads config.json, or starts a new one. fresh is true the first
// time the app runs on this computer.
func loadConfig(dir string) (cfg *Config, fresh bool, err error) {
	cfg = &Config{Sent: map[string]int64{}, path: filepath.Join(dir, "config.json")}
	data, err := os.ReadFile(cfg.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		fresh = true
	case err != nil:
		return nil, false, err
	default:
		if err := json.Unmarshal(data, cfg); err != nil {
			log.Printf("config.json unreadable, starting a new one: %v", err)
			fresh = true
		}
	}
	if cfg.Sent == nil {
		cfg.Sent = map[string]int64{}
	}
	if len(cfg.Install) < 16 {
		cfg.Install = randomID()
		fresh = true
	}
	return cfg, fresh, cfg.save()
}

// save writes the settings through a temporary file, so a crash never leaves
// a half-written config.json.
func (c *Config) save() error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

func logf(format string, v ...any) { log.Printf(format, v...) }

// exitApp stops the app (taking its tray icon away first).
func exitApp() {
	removeTray()
	os.Exit(0)
}

func randomID() string {
	b := make([]byte, 18)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		panic(fmt.Sprintf("no random numbers: %v", err))
	}
	return base64.RawURLEncoding.EncodeToString(b) // 24 characters
}

// startLog writes the log to companion.log, cut back when it gets big.
func startLog(dir string) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	path := filepath.Join(dir, "companion.log")
	if fi, err := os.Stat(path); err == nil && fi.Size() > 512*1024 {
		if data, err := os.ReadFile(path); err == nil {
			_ = os.WriteFile(path, data[len(data)-256*1024:], 0o644)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(f)
}
