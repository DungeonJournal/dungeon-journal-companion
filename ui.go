package main

// The app's page, served only to this computer on http://127.0.0.1:47811.

import (
	_ "embed"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"strings"
	"time"
)

//go:embed ui/index.html
var indexHTML []byte

const uiAddr = "127.0.0.1:47811"

var uiURL = "http://" + uiAddr + "/"

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

// guard lets in only this computer's browser on the app's own address (so no
// web page can drive the app), and only the page's own POSTs, which carry the
// X-DJ-UI header that other sites can't send without asking first.
func guard(next http.HandlerFunc, post bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(r.Host)
		if host != uiAddr && host != "localhost:47811" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if post && (r.Method != http.MethodPost || r.Header.Get("X-DJ-UI") != "1") {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if !post && r.Method != http.MethodGet {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if post {
			r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
		}
		next(w, r)
	}
}

func (a *App) serveUI(ln net.Listener) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'")
		_, _ = w.Write(indexHTML)
	}, false))
	mux.HandleFunc("/api/version", guard(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"version": version})
	}, false))
	mux.HandleFunc("/api/status", guard(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, a.status())
	}, false))
	mux.HandleFunc("/api/last", guard(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		recs := append([]string{}, a.lastBatch...)
		a.mu.Unlock()
		writeJSON(w, map[string]any{"records": recs})
	}, false))
	mux.HandleFunc("/api/pause", guard(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Paused bool `json:"paused"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		a.setPaused(body.Paused)
		writeJSON(w, a.status())
	}, true))
	mux.HandleFunc("/api/send", guard(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		a.retryAt, a.scannedAt = time.Time{}, time.Time{}
		a.mu.Unlock()
		a.poke()
		time.Sleep(300 * time.Millisecond)
		writeJSON(w, a.status())
	}, true))
	mux.HandleFunc("/api/folder", guard(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Path string `json:"path"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		root := normalizeRoot(body.Path)
		a.mu.Lock()
		if root == "" {
			a.lastError = "No WoW Forever (_forever_ folder) in " + strings.TrimSpace(body.Path)
		} else {
			a.lastError = ""
			known := false
			for _, f := range a.cfg.Folders {
				if strings.EqualFold(f, root) {
					known = true
				}
			}
			if !known {
				a.cfg.Folders = append(a.cfg.Folders, root)
				_ = a.cfg.save()
			}
		}
		a.mu.Unlock()
		if root != "" {
			a.scanRoots()
			a.poke()
		}
		writeJSON(w, a.status())
	}, true))
	mux.HandleFunc("/api/autostart", guard(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			On bool `json:"on"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if err := setAutostart(body.On, a.exe); err != nil {
			log.Printf("autostart: %v", err)
			a.mu.Lock()
			a.lastError = "Couldn't change starting with the computer: " + err.Error()
			a.mu.Unlock()
		}
		writeJSON(w, a.status())
	}, true))
	mux.HandleFunc("/api/quit", guard(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]bool{"ok": true})
		log.Printf("stopped from the app's page")
		go func() { time.Sleep(300 * time.Millisecond); exitApp() }()
	}, true))
	mux.HandleFunc("/api/uninstall", guard(func(w http.ResponseWriter, r *http.Request) {
		if err := setAutostart(false, a.exe); err != nil {
			log.Printf("uninstall autostart: %v", err)
		}
		a.mu.Lock()
		roots := append([]string(nil), a.roots...)
		a.mu.Unlock()
		for _, root := range roots {
			if err := removeAddon(root); err != nil {
				log.Printf("uninstall addon from %s: %v", root, err)
			}
		}
		writeJSON(w, map[string]bool{"ok": true})
		go func() {
			time.Sleep(300 * time.Millisecond)
			removeAppDir(a.dir)
			exitApp()
		}()
	}, true))
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.Serve(ln); err != nil {
		log.Printf("page stopped: %v", err)
	}
}
