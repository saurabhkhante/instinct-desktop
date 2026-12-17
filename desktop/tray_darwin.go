//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework Carbon

void instinctSetupTray(void);
void instinctActivate(void);
int instinctIsFrontmost(void);
void instinctHideApp(void);
*/
import "C"

import (
	"sync/atomic"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

var trayApp atomic.Pointer[App]

const (
	trayShow      = 1
	trayReconnect = 2
	trayQuit      = 3
	trayHotKey    = 100
)

// setupTray adds the menu-bar icon and the ⌃⌥I hotkey.
func setupTray(a *App) {
	trayApp.Store(a)
	C.instinctSetupTray()
}

//export goTrayAction
func goTrayAction(action C.int) {
	// Called on the main thread; Wails window calls must not run there
	// synchronously, so hand off.
	go handleTray(int(action))
}

func handleTray(action int) {
	a := trayApp.Load()
	if a == nil || a.ctx == nil {
		return
	}
	switch action {
	case trayShow:
		showWindow(a)
	case trayReconnect:
		showWindow(a)
		wruntime.EventsEmit(a.ctx, "menu:reconnect")
	case trayQuit:
		wruntime.Quit(a.ctx)
	case trayHotKey:
		if C.instinctIsFrontmost() == 1 {
			C.instinctHideApp()
			return
		}
		showWindow(a)
		wruntime.EventsEmit(a.ctx, "menu:focus")
	}
}

const globalHotkey = "⌃⌥I"

func hideApp(a *App) { C.instinctHideApp() }

func showWindow(a *App) {
	wruntime.WindowUnminimise(a.ctx)
	wruntime.Show(a.ctx)
	C.instinctActivate()
}
