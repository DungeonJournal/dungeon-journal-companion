//go:build !windows

package main

// No icon next to the clock outside Windows yet (a Mac menu-bar icon needs
// Apple's own libraries). The app still runs in the background there.

func startTray(a *App) {}
func updateTray()      {}
func removeTray()      {}
