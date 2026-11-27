//go:build windows

package main

import (
	"os/exec"
	"syscall"
	"unsafe"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const runValue = "DungeonJournalCompanion"

// hidden runs a helper program without flashing a console window.
func hidden(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return cmd
}

// regString reads one text value from the registry ("" if it isn't there).
func regString(root syscall.Handle, path, name string, flags uint32) string {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	var key syscall.Handle
	if syscall.RegOpenKeyEx(root, p, 0, syscall.KEY_READ|flags, &key) != nil {
		return ""
	}
	defer syscall.RegCloseKey(key)
	n, _ := syscall.UTF16PtrFromString(name)
	var typ, size uint32
	if syscall.RegQueryValueEx(key, n, nil, &typ, nil, &size) != nil || size < 2 {
		return ""
	}
	buf := make([]uint16, size/2+1)
	if syscall.RegQueryValueEx(key, n, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &size) != nil {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// registryInstallPaths: where the Battle.net installer put World of Warcraft.
func registryInstallPaths() []string {
	const wow64_32 = 0x0200 // KEY_WOW64_32KEY
	var out []string
	for _, k := range []struct {
		path  string
		flags uint32
	}{
		{`SOFTWARE\WOW6432Node\Blizzard Entertainment\World of Warcraft`, 0},
		{`SOFTWARE\Blizzard Entertainment\World of Warcraft`, wow64_32},
		{`SOFTWARE\Blizzard Entertainment\World of Warcraft`, 0},
	} {
		if p := regString(syscall.HKEY_LOCAL_MACHINE, k.path, "InstallPath", k.flags); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func autostartOn() bool {
	return regString(syscall.HKEY_CURRENT_USER, runKey, runValue, 0) != ""
}

func setAutostart(on bool, exe string) error {
	if on {
		return hidden("reg", "add", `HKCU\`+runKey, "/v", runValue, "/t", "REG_SZ", "/d", `"`+exe+`" --background`, "/f").Run()
	}
	if !autostartOn() {
		return nil
	}
	return hidden("reg", "delete", `HKCU\`+runKey, "/v", runValue, "/f").Run()
}

func openURL(url string) {
	_ = hidden("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// removeAppDir deletes the app's folder a few seconds after it has quit (the
// running .exe can't delete itself).
func removeAppDir(dir string) {
	_ = hidden("cmd", "/d", "/c", `ping 127.0.0.1 -n 4 >nul & rmdir /s /q "`+dir+`"`).Start()
}
