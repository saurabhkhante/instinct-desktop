//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework Carbon

void instinctSetupTray(void);
void instinctActivate(void);
int instinctIsFrontmost(void);
void instinctHideApp(void);
void instinctPlaceUnderTray(int width, int height);
void instinctNormalLevel(void);
int instinctHotKeyOK(void);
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
	trayClick     = 4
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
	case trayHotKey, trayClick:
		if C.instinctIsFrontmost() == 1 {
			C.instinctHideApp()
			return
		}
		showWindow(a)
		wruntime.EventsEmit(a.ctx, "menu:focus")
	}
}

// hotkeyLabel is the shortcut to tell people about, or "" when another app
// already holds it and ours could not be registered.
func hotkeyLabel() string {
	if C.instinctHotKeyOK() == 0 {
		return ""
	}
	return "⌃⌥I"
}

func hideApp(a *App) { C.instinctHideApp() }

// canMenubar: this platform can drop the chat down under a menu-bar icon.
const canMenubar = true

const (
	menubarWidth  = 380
	menubarHeight = 580
)

func placeUnderTray()    { C.instinctPlaceUnderTray(menubarWidth, menubarHeight) }
func normalWindowLevel() { C.instinctNormalLevel() }

func showWindow(a *App) {
	if a.store.settings().Panel == "menubar" {
		wruntime.WindowUnminimise(a.ctx)
		placeUnderTray()
		return
	}
	wruntime.WindowUnminimise(a.ctx)
	wruntime.Show(a.ctx)
	C.instinctActivate()
}
