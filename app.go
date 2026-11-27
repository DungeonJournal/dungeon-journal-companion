package main

// Watching the recorder's saved files and sending new records to the site.
// WoW writes a saved file on logout, /reload or a disconnect; the app reads it
// a moment later and sends the records it hasn't sent yet, at most 300 to a
// request. If the site can't be reached it tries again later (30 seconds at
// first, up to 15 minutes), so nothing is lost.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	batchMax      = 300        // records per request (the site takes up to 500)
	batchBytesMax = 400 * 1024 // and stays under the site's 512 KB limit
	retryFirst    = 30 * time.Second
	retryMax      = 15 * time.Minute
	settle        = 2 * time.Second // let WoW finish writing a file before reading it
)

type savedFile struct {
	mod     time.Time
	size    int64
	records []Record
}

type App struct {
	mu        sync.Mutex
	cfg       *Config
	dir       string // the app's own folder (settings, log)
	exe       string // where the app runs from after installing itself
	roots     []string
	addons    []AddonState
	justAdded map[string]bool
	files     map[string]*savedFile
	waiting   int
	lastError string
	retryAt   time.Time
	backoff   time.Duration
	lastBatch []string
	scannedAt time.Time

	nudge  chan struct{}
	client *http.Client
}

func newApp(cfg *Config, dir, exe string) *App {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	a := &App{
		cfg:       cfg,
		dir:       dir,
		exe:       exe,
		justAdded: map[string]bool{},
		files:     map[string]*savedFile{},
		nudge:     make(chan struct{}, 1),
		client:    &http.Client{Timeout: 60 * time.Second, Transport: tr},
	}
	if data, err := os.ReadFile(filepath.Join(dir, "last-sent.json")); err == nil {
		_ = json.Unmarshal(data, &a.lastBatch)
	}
	return a
}

// poke asks the loop to look again right away.
func (a *App) poke() {
	select {
	case a.nudge <- struct{}{}:
	default:
	}
}

func (a *App) loop() {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		a.check()
		updateTray()
		select {
		case <-tick.C:
		case <-a.nudge:
		}
	}
}

// scanRoots finds the WoW folders and keeps the recorder installed in each.
func (a *App) scanRoots() {
	a.mu.Lock()
	extra := append([]string(nil), a.cfg.Folders...)
	a.mu.Unlock()
	roots := wowRoots(extra)
	var addons []AddonState
	for _, r := range roots {
		st := installAddon(r)
		a.mu.Lock()
		if st.JustNow {
			if !a.justAdded[r] {
				log.Printf("installed the companion addon %s into %s", embeddedAddonVersion(), filepath.Join(r, flavor, "Interface", "AddOns", addonName))
			}
			a.justAdded[r] = true
		}
		st.JustNow = a.justAdded[r]
		a.mu.Unlock()
		if st.Error != "" {
			log.Printf("couldn't add the companion addon to %s: %s", r, st.Error)
		}
		addons = append(addons, st)
	}
	a.mu.Lock()
	a.roots, a.addons, a.scannedAt = roots, addons, time.Now()
	a.mu.Unlock()
}

// check reads changed saved files and sends what is new.
func (a *App) check() {
	a.mu.Lock()
	stale := time.Since(a.scannedAt) > time.Minute
	a.mu.Unlock()
	if stale {
		a.scanRoots()
	}

	a.mu.Lock()
	roots := append([]string(nil), a.roots...)
	a.mu.Unlock()

	var paths []string
	for _, r := range roots {
		paths = append(paths, savedFiles(r)...)
	}
	for _, p := range paths {
		a.read(p)
	}

	a.mu.Lock()
	// forget files that are gone
	keep := map[string]bool{}
	for _, p := range paths {
		keep[p] = true
	}
	for p := range a.files {
		if !keep[p] {
			delete(a.files, p)
		}
	}
	waiting := 0
	todo := map[string][]Record{}
	for p, f := range a.files {
		sent := a.cfg.Sent[p]
		var maxS int64
		for _, r := range f.records {
			if r.S > maxS {
				maxS = r.S
			}
		}
		if maxS < sent {
			// The saved file was reset (deleted, or a new WoW install): its
			// numbers start again from 1.
			log.Printf("%s starts over, sending its records again", p)
			sent = 0
			a.cfg.Sent[p] = 0
		}
		for _, r := range f.records {
			if r.S > sent {
				todo[p] = append(todo[p], r)
				if r.OK {
					waiting++
				}
			}
		}
	}
	a.waiting = waiting
	ready := !a.cfg.Paused && len(todo) > 0 && !time.Now().Before(a.retryAt)
	a.mu.Unlock()

	if !ready {
		return
	}
	for p, recs := range todo {
		if !a.send(p, recs) {
			break
		}
	}
	a.countWaiting()
}

// countWaiting updates how many good records are still to be sent.
func (a *App) countWaiting() {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for p, f := range a.files {
		for _, r := range f.records {
			if r.OK && r.S > a.cfg.Sent[p] {
				n++
			}
		}
	}
	a.waiting = n
}

// read (re)reads a saved file when it has changed and WoW is done writing it.
func (a *App) read(p string) {
	fi, err := os.Stat(p)
	if err != nil {
		return
	}
	a.mu.Lock()
	f := a.files[p]
	a.mu.Unlock()
	if f != nil && fi.ModTime().Equal(f.mod) && fi.Size() == f.size {
		return
	}
	if time.Since(fi.ModTime()) < settle {
		return // WoW may still be writing it
	}
	data, err := os.ReadFile(p)
	if err != nil {
		log.Printf("read %s: %v", p, err)
		return
	}
	recs, err := parseRecords(data)
	if err != nil {
		log.Printf("%s: %v (trying again when WoW saves it next)", p, err)
		recs = nil
		if f != nil {
			recs = f.records
		}
	}
	a.mu.Lock()
	a.files[p] = &savedFile{mod: fi.ModTime(), size: fi.Size(), records: recs}
	a.mu.Unlock()
}

type uploadBody struct {
	Install string            `json:"install"`
	App     string            `json:"app"`
	Records []json.RawMessage `json:"records"`
}

type uploadReply struct {
	OK       bool   `json:"ok"`
	Accepted int64  `json:"accepted"`
	Skipped  int64  `json:"skipped"`
	Error    string `json:"error"`
}

// send uploads one file's new records in batches. false: stop for now.
func (a *App) send(p string, recs []Record) bool {
	for start := 0; start < len(recs); {
		var batch []json.RawMessage
		var shown []string
		size, end, left := 0, start, 0
		for end < len(recs) && len(batch) < batchMax {
			r := recs[end]
			if r.OK {
				if size+len(r.JSON) > batchBytesMax && len(batch) > 0 {
					break
				}
				batch = append(batch, r.JSON)
				shown = append(shown, string(r.JSON))
				size += len(r.JSON) + 1
			} else {
				left++
			}
			end++
		}
		lastS := recs[end-1].S
		if left > 0 {
			log.Printf("left out %d records that aren't the addon's", left)
		}
		if len(batch) == 0 {
			a.markSent(p, lastS, 0, nil)
			start = end
			continue
		}
		reply, err := a.post(batch)
		if err != nil {
			a.fail(err)
			return false
		}
		if reply.Skipped > 0 {
			log.Printf("the site skipped %d of %d records", reply.Skipped, len(batch))
		}
		log.Printf("sent %d records from %s", reply.Accepted, p)
		a.markSent(p, lastS, reply.Accepted, shown)
		start = end
	}
	return true
}

func (a *App) post(batch []json.RawMessage) (*uploadReply, error) {
	a.mu.Lock()
	body, err := json.Marshal(uploadBody{Install: a.cfg.Install, App: version, Records: batch})
	a.mu.Unlock()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest("POST", server+"/api/collect", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-DJ-Companion", "1")
	req.Header.Set("User-Agent", "DungeonJournalCompanion/"+version)
	res, err := a.client.Do(req)
	if err != nil {
		log.Printf("post: %v", err)
		return nil, fmt.Errorf("can't reach foreverjournal.pro right now; trying again by itself")
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	var reply uploadReply
	_ = json.Unmarshal(data, &reply)
	switch {
	case res.StatusCode == 200 && reply.OK:
		return &reply, nil
	case res.StatusCode == 429:
		return nil, fmt.Errorf("the site asked to wait a bit (too many uploads)")
	case reply.Error != "":
		return nil, fmt.Errorf("the site answered %d (%s)", res.StatusCode, reply.Error)
	default:
		return nil, fmt.Errorf("the site answered %d", res.StatusCode)
	}
}

func (a *App) markSent(p string, lastS, accepted int64, shown []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg.Sent[p] = lastS
	if accepted > 0 {
		a.cfg.TotalSent += accepted
		a.cfg.LastUpload = time.Now().Unix()
	}
	if shown != nil {
		a.lastBatch = shown
		if data, err := json.Marshal(shown); err == nil {
			_ = os.WriteFile(filepath.Join(a.dir, "last-sent.json"), data, 0o644)
		}
	}
	a.lastError, a.backoff, a.retryAt = "", 0, time.Time{}
	if err := a.cfg.save(); err != nil {
		log.Printf("save settings: %v", err)
	}
}

func (a *App) fail(err error) {
	log.Printf("upload failed: %v", err)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.backoff == 0 {
		a.backoff = retryFirst
	} else if a.backoff *= 2; a.backoff > retryMax {
		a.backoff = retryMax
	}
	a.retryAt = time.Now().Add(a.backoff)
	a.lastError = err.Error()
}

// setPaused stops or restarts sending (from the page or the tray icon).
func (a *App) setPaused(p bool) {
	a.mu.Lock()
	a.cfg.Paused = p
	if err := a.cfg.save(); err != nil {
		log.Printf("save settings: %v", err)
	}
	a.mu.Unlock()
	a.poke()
	updateTray()
}

// Status is what the app's page shows.
type Status struct {
	Version    string       `json:"version"`
	Paused     bool         `json:"paused"`
	Autostart  bool         `json:"autostart"`
	Roots      []string     `json:"roots"`
	Addons     []AddonState `json:"addons"`
	Files      int          `json:"files"`
	TotalSent  int64        `json:"totalSent"`
	Waiting    int          `json:"waiting"`
	LastUpload int64        `json:"lastUpload"`
	LastError  string       `json:"lastError"`
}

func (a *App) status() Status {
	auto := autostartOn()
	a.mu.Lock()
	defer a.mu.Unlock()
	s := Status{
		Version:    version,
		Paused:     a.cfg.Paused,
		Autostart:  auto,
		Roots:      append([]string{}, a.roots...),
		Addons:     append([]AddonState{}, a.addons...),
		Files:      len(a.files),
		TotalSent:  a.cfg.TotalSent,
		Waiting:    a.waiting,
		LastUpload: a.cfg.LastUpload,
		LastError:  a.lastError,
	}
	return s
}
