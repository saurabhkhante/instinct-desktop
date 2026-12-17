//go:build windows

package main

import (
	_ "embed"
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/energye/systray"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.design/x/hotkey"
	"golang.org/x/sys/windows"
)

// Windows gets the same extras as macOS: an icon in the notification area
// (left-click opens the chat, right-click shows a menu), a system-wide
// Ctrl+Alt+I shortcut, and a small chat that pops up above the icon.

//go:embed build/windows/icon.ico
var trayIcon []byte

var (
	trayApp   atomic.Pointer[App]
	trayReady atomic.Bool
)

const (
	trayShow      = 1
	trayReconnect = 2
	trayQuit      = 3
	trayClick     = 4
	trayHotKey    = 100
)

var hotkeyFailed atomic.Bool

// hotkeyLabel is the shortcut to tell people about, or "" when it could not be registered.
func hotkeyLabel() string {
	if hotkeyFailed.Load() {
		return ""
	}
	return "Ctrl+Alt+I"
}

const canMenubar = true

const (
	menubarWidth  = 380
	menubarHeight = 580
	windowTitle   = "Instinct"
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	procFindWindow       = user32.NewProc("FindWindowW")
	procIsWindowVisible  = user32.NewProc("IsWindowVisible")
	procIsIconic         = user32.NewProc("IsIconic")
	procGetForeground    = user32.NewProc("GetForegroundWindow")
	procSetForeground    = user32.NewProc("SetForegroundWindow")
	procSetWindowPos     = user32.NewProc("SetWindowPos")
	procSystemParameters = user32.NewProc("SystemParametersInfoW")
	procGetDpiForWindow  = user32.NewProc("GetDpiForWindow")
	hwndTopmost          = ^uintptr(0)     // HWND_TOPMOST (-1)
	hwndNoTopmost        = ^uintptr(0) - 1 // HWND_NOTOPMOST (-2)
)

const (
	swpNoSize      = 0x0001
	swpNoMove      = 0x0002
	swpNoActivate  = 0x0010
	swpShowWindow  = 0x0040
	spiGetWorkArea = 0x0030
)

type winRect struct{ Left, Top, Right, Bottom int32 }

func setupTray(a *App) {
	trayApp.Store(a)
	go func() {
		runtime.LockOSThread() // the icon's window and its message loop share this thread
		systray.Run(func() {
			systray.SetIcon(trayIcon)
			systray.SetTooltip("Instinct (right-click for more)")
			systray.SetOnClick(func(systray.IMenu) { go handleTray(trayClick) })
			systray.SetOnRClick(func(m systray.IMenu) { _ = m.ShowMenu() })
			systray.AddMenuItem("Show Instinct", "").Click(func() { go handleTray(trayShow) })
			systray.AddMenuItem("Reconnect", "").Click(func() { go handleTray(trayReconnect) })
			systray.AddSeparator()
			systray.AddMenuItem("Quit", "").Click(func() { go handleTray(trayQuit) })
			trayReady.Store(true)
		}, func() {})
	}()
	go func() {
		hk := hotkey.New([]hotkey.Modifier{hotkey.ModCtrl, hotkey.ModAlt}, hotkey.KeyI)
		if err := hk.Register(); err != nil {
			hotkeyFailed.Store(true)
			return // another program owns the shortcut; the icon still works
		}
		for range hk.Keydown() {
			handleTray(trayHotKey)
		}
	}()
}

func mainWindow() uintptr {
	title, err := windows.UTF16PtrFromString(windowTitle)
	if err != nil {
		return 0
	}
	h, _, _ := procFindWindow.Call(0, uintptr(unsafe.Pointer(title)))
	if h == 0 {
		return 0
	}
	// Only ever move or hide a window of our own.
	var pid uint32
	procGetWindowPid.Call(h, uintptr(unsafe.Pointer(&pid)))
	if pid != windows.GetCurrentProcessId() {
		return 0
	}
	return h
}

// windowUp reports whether the chat is on screen (not hidden or minimised).
func windowUp(h uintptr) bool {
	if h == 0 {
		return false
	}
	vis, _, _ := procIsWindowVisible.Call(h)
	min, _, _ := procIsIconic.Call(h)
	return vis != 0 && min == 0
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
		systray.Quit()
		wruntime.Quit(a.ctx)
	case trayHotKey, trayClick:
		h := mainWindow()
		popup := a.store.settings().Panel == "menubar"
		fg, _, _ := procGetForeground.Call()
		// The popup toggles on every click. A normal window is only put away by
		// the shortcut, and only when it is the one in front.
		if windowUp(h) && (popup || (action == trayHotKey && fg == h)) {
			hideApp(a)
			return
		}
		showWindow(a)
		wruntime.EventsEmit(a.ctx, "menu:focus")
	}
}

func hideApp(a *App) {
	if trayReady.Load() {
		wruntime.WindowHide(a.ctx)
		return
	}
	wruntime.WindowMinimise(a.ctx) // no icon to bring it back from, so stay on the taskbar
}

// popupRect is where the popup goes: the bottom-right corner of the work area
// (the screen minus the taskbar), sized for the window's display scaling.
func popupRect(work winRect, dpi int) (x, y, w, h int) {
	if dpi <= 0 {
		dpi = 96
	}
	scale := func(v int) int { return v * dpi / 96 }
	w, h = scale(menubarWidth), scale(menubarHeight)
	if maxH := int(work.Bottom-work.Top) - scale(24); h > maxH && maxH > 0 {
		h = maxH
	}
	x = int(work.Right) - w - scale(12)
	y = int(work.Bottom) - h - scale(12)
	return
}

func placeUnderTray() {
	h := mainWindow()
	if h == 0 {
		return
	}
	var work winRect
	if ok, _, _ := procSystemParameters.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&work)), 0); ok == 0 {
		return
	}
	dpi := 96
	if procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(h); d != 0 {
			dpi = int(d)
		}
	}
	x, y, w, ht := popupRect(work, dpi)
	procSetWindowPos.Call(h, hwndTopmost, uintptr(x), uintptr(y), uintptr(w), uintptr(ht), swpShowWindow)
	procSetForeground.Call(h)
}

func normalWindowLevel() {
	if h := mainWindow(); h != 0 {
		procSetWindowPos.Call(h, hwndNoTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	}
}

func showWindow(a *App) {
	wruntime.WindowShow(a.ctx)
	wruntime.WindowUnminimise(a.ctx)
	if a.store.settings().Panel == "menubar" {
		placeUnderTray()
		return
	}
	if h := mainWindow(); h != 0 {
		procSetForeground.Call(h)
	}
}

var procGetWindowPid = user32.NewProc("GetWindowThreadProcessId")
