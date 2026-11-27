//go:build !windows && !darwin

package main

// Only for building and testing on other systems; WoW runs on Windows and macOS.

import "os"

func registryInstallPaths() []string         { return nil }
func autostartOn() bool                      { return false }
func setAutostart(on bool, exe string) error { return nil }
func openURL(url string)                     {}
func removeAppDir(dir string)                { _ = os.RemoveAll(dir) }
