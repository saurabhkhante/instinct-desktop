package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Version is set at build time with -ldflags "-X main.Version=…".
var Version = "1.0.0"

// App is the Wails backend. The frontend calls the exported methods; live
// updates arrive as "instinct:*" events.
type App struct {
	ctx   context.Context
	store *store

	mu      sync.Mutex
	conn    *conn
	source  string
	connGen int // bumps on every connect/sign-out, so stale results are dropped

	notifyOK bool
}

func NewApp(s *store) *App { return &App{store: s} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	go cleanStaleCopies()
	setupTray(a)
	if err := wruntime.InitializeNotifications(ctx); err == nil {
		a.notifyOK = wruntime.IsNotificationAvailable(ctx)
	}
}

func (a *App) domReady(ctx context.Context) {
	w := a.store.settings().Window
	if w.Saved && onSomeScreen(ctx, w) {
		wruntime.WindowSetPosition(ctx, w.X, w.Y)
	}
}

func (a *App) beforeClose(ctx context.Context) bool {
	if !wruntime.WindowIsMinimised(ctx) && !wruntime.WindowIsFullscreen(ctx) {
		wdt, h := wruntime.WindowGetSize(ctx)
		x, y := wruntime.WindowGetPosition(ctx)
		a.store.update(func(c *config) {
			c.Window = windowState{Width: wdt, Height: h, X: x, Y: y, Saved: true}
		})
	}
	return false
}

func (a *App) shutdown(ctx context.Context) {
	a.mu.Lock()
	if a.conn != nil {
		a.conn.close()
	}
	a.mu.Unlock()
	if a.notifyOK {
		wruntime.CleanupNotifications(ctx)
	}
}

func onSomeScreen(ctx context.Context, w windowState) bool {
	screens, err := wruntime.ScreenGetAll(ctx)
	if err != nil || len(screens) == 0 {
		return false
	}
	// Positions are relative to the main screen; accept anything that overlaps
	// the combined extent of the attached screens.
	maxW, maxH := 0, 0
	for _, s := range screens {
		maxW += s.Size.Width
		if s.Size.Height > maxH {
			maxH = s.Size.Height
		}
	}
	return w.X > -w.Width+80 && w.X < maxW-80 && w.Y >= -20 && w.Y < maxH-80
}

// ---- UI events -------------------------------------------------------------------

type uiEmitter struct {
	a   *App
	gen int
}

func (u uiEmitter) live() bool {
	u.a.mu.Lock()
	defer u.a.mu.Unlock()
	return u.gen == u.a.connGen
}

func (u uiEmitter) emit(name string, data any) {
	if u.a.ctx != nil && u.live() {
		wruntime.EventsEmit(u.a.ctx, "instinct:"+name, data)
	}
}

func (u uiEmitter) status(s Status)        { u.emit("status", s) }
func (u uiEmitter) messages(m []UIMessage) { u.emit("messages", m) }
func (u uiEmitter) activity(act Activity)  { u.emit("activity", act) }

// ---- bound methods ---------------------------------------------------------------

// Boot tells the UI what it can do on launch.
type Boot struct {
	HasSession    bool   `json:"hasSession"`
	Source        string `json:"source"`
	Notifications bool   `json:"notifications"`
	CanNotify     bool   `json:"canNotify"`
	Version       string `json:"version"`
}

func (a *App) Boot() Boot {
	ss, _ := a.store.loadSession()
	b := Boot{
		Notifications: a.store.settings().Notifications,
		CanNotify:     a.notifyOK,
		Version:       Version,
	}
	if ss != nil {
		b.HasSession, b.Source = true, ss.Source
	}
	return b
}

// Connected is returned by every connect method.
type Connected struct {
	Name     string      `json:"name"`
	Source   string      `json:"source"`
	Messages []UIMessage `json:"messages"`
	HasOlder bool        `json:"hasOlder"`
}

// Resume reconnects with the session saved from last time.
func (a *App) Resume() (*Connected, error) {
	ss, err := a.store.loadSession()
	if err != nil {
		return nil, err
	}
	if ss == nil {
		return nil, errors.New("no saved session — connect first")
	}
	res, err := a.connect(ss.Cookies, ss.Source)
	if errors.Is(err, ErrAuth) {
		a.store.clearSession()
	}
	return res, err
}

// ConnectBrowser imports the Instinct session from a signed-in browser.
func (a *App) ConnectBrowser() (*Connected, error) {
	var (
		res     *Connected
		lastErr error
	)
	errs := findBrowserSessions(a.ctx, func(cand browserCandidate) bool {
		r, err := a.connect(cand.Cookies, cand.Source)
		if err != nil {
			lastErr = err
			return errors.Is(err, ErrBlocked) // no point trying other profiles
		}
		res = r
		return true
	})
	if res != nil {
		return res, nil
	}
	if lastErr != nil && !errors.Is(lastErr, ErrAuth) {
		return nil, lastErr
	}
	if lastErr != nil {
		return nil, errors.New("the Instinct sessions in your browsers have expired. Sign in again at app.instinct.com, then retry")
	}
	return nil, errors.New("no signed-in Instinct session found. " + importHint(errs))
}

// ConnectWithCookie uses a session cookie the user pasted.
func (a *App) ConnectWithCookie(raw string) (*Connected, error) {
	cookies := parseCookieInput(raw)
	if cookies == nil {
		return nil, errors.New("that doesn't look like an Instinct session cookie. Paste the value of " + sessionCookie + ", or the whole Cookie header")
	}
	return a.connect(cookies, "pasted cookie")
}

func (a *App) connect(cookies map[string]string, source string) (*Connected, error) {
	a.mu.Lock()
	a.connGen++
	gen := a.connGen
	if a.conn != nil {
		a.conn.close()
		a.conn = nil
	}
	a.mu.Unlock()

	ui := uiEmitter{a: a, gen: gen}
	ui.status(Status{State: "connecting"})

	var c *conn
	api, err := newAPIClient(cookies, func(rotated map[string]string) {
		// Keep the saved session in step with the server's rotations.
		if ui.live() {
			_ = a.store.saveSession(savedSession{Cookies: rotated, Source: source})
		}
	})
	if err != nil {
		return nil, err
	}
	c = newConn(a.ctx, api, ui)
	if err := c.authenticate(); err != nil {
		c.close()
		return nil, err
	}
	msgs, more, err := c.loadRecent()
	if err != nil {
		c.close()
		return nil, err
	}

	a.mu.Lock()
	if gen != a.connGen { // superseded while we were connecting
		a.mu.Unlock()
		c.close()
		return nil, context.Canceled
	}
	a.conn, a.source = c, source
	a.mu.Unlock()

	if err := a.store.saveSession(savedSession{Cookies: api.snapshot(), Source: source}); err != nil {
		wruntime.LogWarningf(a.ctx, "couldn't save session: %v", err)
	}
	go c.run()
	if msgs == nil {
		msgs = []UIMessage{}
	}
	return &Connected{Name: c.user, Source: source, Messages: msgs, HasOlder: more}, nil
}

func (a *App) current() (*conn, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.conn == nil || a.conn.ctx.Err() != nil {
		return nil, errors.New("not connected")
	}
	return a.conn, nil
}

// Older is a page of earlier history.
type Older struct {
	Messages []UIMessage `json:"messages"`
	HasOlder bool        `json:"hasOlder"`
}

func (a *App) LoadOlder() (*Older, error) {
	c, err := a.current()
	if err != nil {
		return nil, err
	}
	msgs, more, err := c.loadOlder()
	if err != nil {
		return nil, err
	}
	if msgs == nil {
		msgs = []UIMessage{}
	}
	return &Older{Messages: msgs, HasOlder: more}, nil
}

// Send posts a message. clientID lets the UI match the echo to its bubble and
// makes retries idempotent.
func (a *App) Send(text, clientID string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if clientID == "" {
		clientID = randHex(16)
	}
	c, err := a.current()
	if err != nil {
		return err
	}
	return c.send(text, clientID)
}

// SignOut forgets the saved session and disconnects.
func (a *App) SignOut() {
	a.mu.Lock()
	a.connGen++
	if a.conn != nil {
		a.conn.close()
		a.conn = nil
	}
	a.mu.Unlock()
	a.store.clearSession()
}

func (a *App) SetNotifications(on bool) {
	a.store.update(func(c *config) { c.Notifications = on })
	if on && a.notifyOK {
		go func() { _, _ = wruntime.RequestNotificationAuthorization(a.ctx) }()
	}
}

// Notify shows a system notification (the UI calls this when the window
// isn't focused).
func (a *App) Notify(title, body string) {
	if !a.notifyOK || !a.store.settings().Notifications {
		return
	}
	if r := []rune(body); len(r) > 240 {
		body = string(r[:240]) + "…"
	}
	go func() {
		if ok, _ := wruntime.CheckNotificationAuthorization(a.ctx); !ok {
			if ok, _ = wruntime.RequestNotificationAuthorization(a.ctx); !ok {
				return
			}
		}
		_ = wruntime.SendNotification(a.ctx, wruntime.NotificationOptions{
			ID: "msg-" + randHex(6), Title: title, Body: body,
		})
	}()
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
