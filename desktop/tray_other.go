//go:build !darwin

package main

// Wails v2 has no tray or global-hotkey API; on Windows and Linux the app
// lives in its window and taskbar entry.
func setupTray(*App) {}
