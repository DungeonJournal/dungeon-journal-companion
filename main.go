// Dungeon Journal Companion: sends the dungeon and raid data that its small
// recorder addon notes in WoW Forever (loot, creature levels, quests) to
// foreverjournal.pro, so the Dungeon Journal's data can be checked against
// what players really see.
//
// What it does on your computer, and nothing else:
//   - copies itself into its own folder and, if you leave "Start with my
//     computer" on, starts from there when you log in;
//   - puts the recorder addon next to Dungeon Journal in WoW Forever's AddOns;
//   - reads the recorder's saved file after WoW writes it (logout or /reload)
//     and sends the new records to https://foreverjournal.pro/api/collect;
//   - shows its page on http://127.0.0.1:47811, for this computer only.
//
// It never touches the running game: no reading its memory, no injecting,
// no key presses or clicks.
package main

import (
	"encoding/json"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const version = "0.1.3"

// server is where records go. It is only ever changed for local tests
// (go build -ldflags "-X main.server=http://127.0.0.1:8787").
var server = "https://foreverjournal.pro"

func main() {
	background := flag.Bool("background", false, "start without opening the page (used when starting with the computer)")
	flag.Parse()

	dir, err := configDir()
	if err != nil {
		os.Exit(1)
	}
	startLog(dir)
	log.Printf("started Dungeon Journal Companion %s, server %s", version, server)

	ln, err := listen()
	if err != nil {
		// The same version is already running: just show its page.
		log.Printf("already running: %v", err)
		if !*background {
			openURL(uiURL)
		}
		return
	}

	exe := installSelf(dir)
	cfg, fresh, err := loadConfig(dir)
	if err != nil {
		log.Printf("settings: %v", err)
		os.Exit(1)
	}
	if cfg.Version == "" && !fresh {
		// 0.1.0 left out records whose IDs had long numbers (most dungeon
		// corpses). Send everything once more; the site keeps each record
		// only once, so nothing is counted twice.
		log.Printf("updated from 0.1.0: sending the saved records once more")
		for p := range cfg.Sent {
			cfg.Sent[p] = 0
		}
		cfg.TotalSent = 0
	}
	if cfg.Version != version {
		cfg.Version = version
		if err := cfg.save(); err != nil {
			log.Printf("settings: %v", err)
		}
	}
	switch {
	case fresh:
		if err := setAutostart(true, exe); err != nil {
			log.Printf("autostart: %v", err)
		}
	case autostartOn():
		_ = setAutostart(true, exe) // point it at this copy
	}

	app := newApp(cfg, dir, exe)
	app.scanRoots()
	go app.serveUI(ln)
	startTray(app)
	if !*background {
		openURL(uiURL)
	}
	app.loop()
}

// listen takes the page's address. If an older copy of the app holds it, that
// copy is asked to stop so this one takes over (an update).
func listen() (net.Listener, error) {
	ln, err := net.Listen("tcp", uiAddr)
	if err == nil {
		return ln, nil
	}
	if running := runningVersion(); running == version {
		return nil, err
	}
	log.Printf("stopping the older copy that is running")
	req, _ := http.NewRequest("POST", uiURL+"api/quit", strings.NewReader("{}"))
	req.Header.Set("X-DJ-UI", "1")
	req.Header.Set("Content-Type", "application/json")
	if res, err := (&http.Client{Timeout: 3 * time.Second}).Do(req); err == nil {
		res.Body.Close()
	}
	for i := 0; i < 30; i++ {
		time.Sleep(200 * time.Millisecond)
		if ln, err = net.Listen("tcp", uiAddr); err == nil {
			return ln, nil
		}
	}
	return nil, err
}

// runningVersion asks a copy that is already running for its version ("" if
// it is older than 0.1.1, which can't say).
func runningVersion() string {
	res, err := (&http.Client{Timeout: 2 * time.Second}).Get(uiURL + "api/version")
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	var v struct {
		Version string `json:"version"`
	}
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
	_ = json.Unmarshal(data, &v)
	return v.Version
}

// installSelf copies the app into its own folder, so it can start with the
// computer from a fixed place, and returns that copy's path.
func installSelf(dir string) string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	name := "DungeonJournalCompanion"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	target := filepath.Join(dir, name)
	if samePath(self, target) {
		return target
	}
	// The older copy may take a moment to let go of the file.
	for i := 0; i < 20; i++ {
		if err = copyFile(self, target); err == nil {
			return target
		}
		time.Sleep(250 * time.Millisecond)
	}
	log.Printf("copy to %s: %v", target, err)
	return self
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, to); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
