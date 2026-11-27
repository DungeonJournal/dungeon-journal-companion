//go:build darwin

package main

import (
	"html"
	"os"
	"os/exec"
	"path/filepath"
)

const agentLabel = "pro.foreverjournal.companion"

func registryInstallPaths() []string { return nil }

func agentPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", agentLabel+".plist")
}

func autostartOn() bool {
	_, err := os.Stat(agentPath())
	return err == nil
}

// setAutostart adds or removes a login item (a LaunchAgent) for the app.
func setAutostart(on bool, exe string) error {
	if !on {
		if err := os.Remove(agentPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>` + agentLabel + `</string>
<key>ProgramArguments</key><array><string>` + html.EscapeString(exe) + `</string><string>--background</string></array>
<key>RunAtLoad</key><true/>
</dict></plist>
`
	if err := os.MkdirAll(filepath.Dir(agentPath()), 0o755); err != nil {
		return err
	}
	return os.WriteFile(agentPath(), []byte(plist), 0o644)
}

func openURL(url string) { _ = exec.Command("open", url).Start() }

func removeAppDir(dir string) { _ = os.RemoveAll(dir) }
