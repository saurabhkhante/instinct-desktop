//go:build !darwin && !windows

package main

import wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

// Wails v2 has no tray or global-hotkey API; on Windows and Linux the app
// lives in its window and taskbar entry.
func setupTray(*App) {}

const globalHotkey = ""

func hideApp(a *App) { wruntime.WindowMinimise(a.ctx) }

const canMenubar = false

func placeUnderTray()    {}
func normalWindowLevel() {}
