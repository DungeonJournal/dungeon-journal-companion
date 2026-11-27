package main

// The small recorder addon the app puts into WoW Forever. It is only there for
// players who run the app; it isn't part of Dungeon Journal itself.

import (
	"bytes"
	"embed"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
)

const (
	addonName   = "ForeverDungeonJournalCompanion"
	journalName = "ForeverDungeonJournal"
)

//go:embed addon
var addonFiles embed.FS

var tocVersion = regexp.MustCompile(`(?m)^## Version:\s*(\S+)`)

func embeddedAddonVersion() string {
	toc, err := addonFiles.ReadFile("addon/" + addonName + "/" + addonName + ".toc")
	if err != nil {
		return ""
	}
	if m := tocVersion.FindSubmatch(toc); m != nil {
		return string(m[1])
	}
	return ""
}

// AddonState is what the app's page shows for one WoW folder.
type AddonState struct {
	Root    string `json:"root"`
	Journal bool   `json:"journal"`         // Dungeon Journal is installed there
	JustNow bool   `json:"justNow"`         // the recorder was added or updated in this run
	Error   string `json:"error,omitempty"` // it couldn't be added
}

// installAddon puts the recorder next to Dungeon Journal, or brings it up to
// date. Files that are already the same are left alone.
func installAddon(root string) AddonState {
	st := AddonState{Root: root}
	addons := filepath.Join(root, flavor, "Interface", "AddOns")
	if !isDir(filepath.Join(addons, journalName)) {
		return st
	}
	st.Journal = true
	dest := filepath.Join(addons, addonName)
	err := fs.WalkDir(addonFiles, "addon/"+addonName, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		want, err := addonFiles.ReadFile(p)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, path.Base(p))
		if have, err := os.ReadFile(target); err == nil && bytes.Equal(have, want) {
			return nil
		}
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, want, 0o644); err != nil {
			return err
		}
		st.JustNow = true
		return nil
	})
	if err != nil {
		st.Error = err.Error()
	}
	return st
}

// removeAddon takes the recorder out of a WoW folder (on uninstall).
func removeAddon(root string) error {
	return os.RemoveAll(filepath.Join(root, flavor, "Interface", "AddOns", addonName))
}
