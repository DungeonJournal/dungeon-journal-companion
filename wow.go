package main

// Finding WoW Forever's folders and the recorder's saved files.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const flavor = "_forever_" // WoW Forever's folder inside World of Warcraft

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// normalizeRoot turns whatever folder the player gives (World of Warcraft,
// _forever_, or something inside it) into the World of Warcraft folder that
// holds _forever_. It returns "" when there is no WoW Forever there.
func normalizeRoot(p string) string {
	p = strings.TrimSpace(strings.Trim(strings.TrimSpace(p), `"'`))
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[1:])
		}
	}
	// The folder itself or the nearest folder above it that holds _forever_
	// (the registry gives ...\World of Warcraft\_retail_\, for example).
	for q := filepath.Clean(p); ; {
		if isDir(filepath.Join(q, flavor)) {
			return q
		}
		parent := filepath.Dir(q)
		if parent == q {
			return ""
		}
		q = parent
	}
}

func defaultRoots() []string {
	if runtime.GOOS == "darwin" {
		home, _ := os.UserHomeDir()
		return []string{"/Applications/World of Warcraft", filepath.Join(home, "Applications", "World of Warcraft")}
	}
	if runtime.GOOS != "windows" {
		return nil
	}
	var out []string
	for _, drive := range []string{"C", "D", "E", "F", "G"} {
		for _, dir := range []string{`Program Files (x86)\World of Warcraft`, `Program Files\World of Warcraft`, `Games\World of Warcraft`, `World of Warcraft`, `Blizzard\World of Warcraft`} {
			out = append(out, drive+`:\`+dir)
		}
	}
	return out
}

// wowRoots lists every World of Warcraft folder with WoW Forever in it.
func wowRoots(extra []string) []string {
	var out []string
	seen := map[string]bool{}
	candidates := append(append(registryInstallPaths(), defaultRoots()...), extra...)
	for _, c := range candidates {
		r := normalizeRoot(c)
		key := r
		if runtime.GOOS == "windows" {
			key = strings.ToLower(r)
		}
		if r != "" && !seen[key] {
			seen[key] = true
			out = append(out, r)
		}
	}
	return out
}

// savedFiles lists the recorder's saved file of every WoW account in a root.
func savedFiles(root string) []string {
	files, _ := filepath.Glob(filepath.Join(root, flavor, "WTF", "Account", "*", "SavedVariables", addonName+".lua"))
	return files
}
