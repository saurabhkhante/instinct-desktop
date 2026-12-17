package main

import (
	"embed"
	"log"
	goruntime "runtime"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

const bundleID = "io.github.instinct-desktop"

func main() {
	st := openStore()
	app := NewApp(st)

	w, h := 480, 720
	if ws := st.settings().Window; ws.Saved && ws.Width >= 380 && ws.Height >= 480 {
		w, h = ws.Width, ws.Height
	}

	err := wails.Run(&options.App{
		Title:     "Instinct",
		Width:     w,
		Height:    h,
		MinWidth:  380,
		MinHeight: 480,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		Menu:             appMenu(app),
		BackgroundColour: &options.RGBA{R: 15, G: 15, B: 18, A: 1},
		OnStartup:        app.startup,
		OnDomReady:       app.domReady,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: bundleID,
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				if app.ctx != nil {
					wruntime.WindowUnminimise(app.ctx)
					wruntime.Show(app.ctx)
				}
			},
		},
		Mac: &mac.Options{
			About: &mac.AboutInfo{
				Title:   "Instinct Desktop " + Version,
				Message: "An unofficial desktop client for Instinct.\nNot affiliated with or endorsed by Instinct.",
			},
		},
		Bind: []interface{}{app},
	})
	if err != nil {
		log.Fatal(err)
	}
}

// appMenu gives macOS the standard App/Edit/Window menus (without an Edit
// menu, Cmd-C/V/A don't work in the web view) plus a Chat menu.
func appMenu(app *App) *menu.Menu {
	m := menu.NewMenu()
	if goruntime.GOOS == "darwin" {
		m.Append(menu.AppMenu())
		m.Append(menu.EditMenu())
	}
	chat := m.AddSubmenu("Chat")
	emit := func(name string) func(*menu.CallbackData) {
		return func(*menu.CallbackData) {
			if app.ctx != nil {
				wruntime.EventsEmit(app.ctx, "menu:"+name)
			}
		}
	}
	chat.AddText("Reconnect", keys.CmdOrCtrl("r"), emit("reconnect"))
	chat.AddText("Focus Message Box", keys.CmdOrCtrl("l"), emit("focus"))
	chat.AddSeparator()
	chat.AddText("Sign Out", nil, emit("signout"))
	if goruntime.GOOS == "darwin" {
		m.Append(menu.WindowMenu())
	}
	return m
}
