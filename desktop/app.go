package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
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
	if side := a.store.settings().Panel; side != "" {
		a.applyLayout(side)
		return
	}
	w := a.store.settings().Window
	if w.Saved && onSomeScreen(ctx, w) {
		wruntime.WindowSetPosition(ctx, w.X, w.Y)
	}
}

func (a *App) beforeClose(ctx context.Context) bool {
	if a.store.settings().Panel == "" && !wruntime.WindowIsMinimised(ctx) && !wruntime.WindowIsFullscreen(ctx) {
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
func (u uiEmitter) patches(p []UIPatch)    { u.emit("patches", p) }
func (u uiEmitter) changes(ch UIChanges)   { u.emit("changes", ch) }

// ---- bound methods ---------------------------------------------------------------

// Boot tells the UI what it can do on launch.
type Boot struct {
	HasSession    bool   `json:"hasSession"`
	Source        string `json:"source"`
	Notifications bool   `json:"notifications"`
	CanNotify     bool   `json:"canNotify"`
	Version       string `json:"version"`
	Layout        string `json:"layout"` // "window", "right" or "left"
	Hotkey        string `json:"hotkey"` // global show/hide shortcut, if this platform has one
	CanMenubar    bool   `json:"canMenubar"`
	PanelOnTop    bool   `json:"panelOnTop"` // a docked panel or popup stays above other windows
}

func (a *App) Boot() Boot {
	ss, _ := a.store.loadSession()
	b := Boot{
		Notifications: a.store.settings().Notifications,
		CanNotify:     a.notifyOK,
		Version:       Version,
		Layout:        "window",
		Hotkey:        hotkeyLabel(),
		CanMenubar:    canMenubar,
		PanelOnTop:    a.store.settings().PanelOnTop,
	}
	if p := a.store.settings().Panel; p != "" && (p != "menubar" || canMenubar) {
		b.Layout = p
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
	Working  bool        `json:"working"` // Instinct is already mid-reply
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
	return res, resumeError(err)
}

// retryPrefix marks a Resume error that says nothing about the saved session
// (no network, Instinct is down). The frontend strips it and tries again
// instead of asking the user to sign in.
const retryPrefix = "[retry] "

func resumeError(err error) error {
	if err == nil || errors.Is(err, ErrAuth) || errors.Is(err, context.Canceled) {
		return err
	}
	return fmt.Errorf(retryPrefix+"%w", err)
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
		return nil, errors.New(waitPrefix + "the Instinct sessions in your browsers have expired. Sign in again at app.instinct.com")
	}
	hint, waitable := importHint(errs)
	if waitable {
		return nil, errors.New(waitPrefix + "no signed-in Instinct session found. " + hint)
	}
	return nil, errors.New("no signed-in Instinct session found. " + hint)
}

// waitPrefix marks a ConnectBrowser error the user can fix by signing in.
// The frontend strips it and keeps checking, because browsers save a fresh
// sign-in to disk only every 30 seconds or so.
const waitPrefix = "[wait] "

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
	return &Connected{Name: c.user, Source: source, Messages: msgs, HasOlder: more, Working: c.working}, nil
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

// SendFiles uploads attachments, then posts them with an optional caption.
func (a *App) SendFiles(text, clientID string, files []OutgoingFile) error {
	_, err := a.SendReply(text, clientID, "", files)
	return err
}

// React puts an emoji on a message. An empty emoji is ignored.
func (a *App) React(eventID, emoji string) error { return a.ReactTo(eventID, emoji, -1) }

// LinkPreview describes a link being typed, or returns nil when there is
// nothing to show.
func (a *App) LinkPreview(link string) *UILink {
	link = strings.TrimSpace(link)
	if !strings.HasPrefix(link, "https://") && !strings.HasPrefix(link, "http://") || len(link) > 2000 {
		return nil
	}
	c, err := a.current()
	if err != nil {
		return nil
	}
	p, _ := c.linkPreview(link)
	return p
}

var (
	errLocationDenied   = errors.New("location is turned off for Instinct Desktop. Turn it on in System Settings → Privacy & Security → Location Services")
	errNoNativeLocation = errors.New("no native location on this system")
)

// ShareMyLocation finds where the computer is and shares it with Instinct.
// It reports native=false where the system has no native lookup, so the
// window can fall back to the web view's geolocation.
func (a *App) ShareMyLocation(clientID string) (native bool, err error) {
	lat, lng, err := currentLocation()
	if errors.Is(err, errNoNativeLocation) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	return true, a.SendLocation(lat, lng, clientID)
}

// SendLocation shares a place with Instinct.
func (a *App) SendLocation(lat, lng float64, clientID string) error {
	if lat < -90 || lat > 90 || lng < -180 || lng > 180 || (lat == 0 && lng == 0) {
		return errors.New("that location doesn't look right")
	}
	if clientID == "" {
		clientID = randHex(16)
	}
	c, err := a.current()
	if err != nil {
		return err
	}
	return c.sendWith("", clientID, map[string]any{"location": map[string]any{"lat": lat, "lng": lng}})
}

// ReactTo puts an emoji on a message, or on one of its attachments when
// attachment is 0 or more.
func (a *App) ReactTo(eventID, emoji string, attachment int) error {
	eventID, emoji = strings.TrimSpace(eventID), strings.TrimSpace(emoji)
	if eventID == "" || emoji == "" || len(emoji) > 32 {
		return nil
	}
	c, err := a.current()
	if err != nil {
		return err
	}
	r := map[string]any{"targetEventId": eventID, "emoji": emoji}
	if attachment >= 0 {
		r["attachmentIndex"] = attachment
	}
	err = c.sendWith("", randHex(16), map[string]any{"reaction": r})
	if err == nil {
		c.requestSync()
	}
	return err
}

// Contact is how to reach Instinct outside the app.
type Contact struct {
	Text  string `json:"text,omitempty"`  // number to text
	Voice string `json:"voice,omitempty"` // number to call, when calls are on
	Email string `json:"email,omitempty"`
}

// Contact returns Instinct's own numbers and address for this account.
func (a *App) Contact() Contact {
	c, err := a.current()
	if err != nil {
		return Contact{}
	}
	var d struct {
		A *struct {
			Sms, Voice, Email string
			Calls             bool `json:"voiceCallsEnabled"`
		} `json:"agentContact"`
	}
	if c.api.gql(c.ctx, `query { agentContact { Sms: smsPhoneNumber Voice: voicePhoneNumber Email: email voiceCallsEnabled } }`, nil, &d) != nil || d.A == nil {
		return Contact{}
	}
	out := Contact{Text: d.A.Sms, Email: d.A.Email}
	if d.A.Calls {
		out.Voice = d.A.Voice
	}
	return out
}

// UpdateDraft saves an edit to something Instinct drafted and returns the
// saved text.
func (a *App) UpdateDraft(eventID, value string) (string, error) {
	c, err := a.current()
	if err != nil {
		return "", err
	}
	return c.updateDraft(strings.TrimSpace(eventID), value)
}

// Topics lists the topics Instinct has filed the conversation under; with a
// query it searches them.
func (a *App) Topics(query string) ([]UITopic, error) {
	c, err := a.current()
	if err != nil {
		return nil, err
	}
	return c.topics(query)
}

// Files lists the files Instinct has made for you; with a query it searches them.
func (a *App) Files(query string) ([]UIHostedFile, error) {
	c, err := a.current()
	if err != nil {
		return nil, err
	}
	return c.hostedFiles(query)
}

// TopicMessages returns the messages in one topic.
func (a *App) TopicMessages(id string) ([]UIMessage, error) {
	c, err := a.current()
	if err != nil {
		return nil, err
	}
	return c.topicMessages(id)
}

// SendReply reports true when Instinct queued the message behind an earlier one.
// SendReply posts a message, optionally with attachments and optionally as an
// answer to one earlier message (replyTo is that message's id).
func (a *App) SendReply(text, clientID, replyTo string, files []OutgoingFile) (bool, error) {
	text = strings.TrimSpace(text)
	if text == "" && len(files) == 0 {
		return false, nil
	}
	if len(files) > 10 {
		return false, errors.New("attach up to 10 files at a time")
	}
	if clientID == "" {
		clientID = randHex(16)
	}
	c, err := a.current()
	if err != nil {
		return false, err
	}
	ids := make([]string, 0, len(files))
	for _, f := range files {
		name, mimeType, data, err := f.decode()
		if err != nil {
			return false, err
		}
		id, err := c.api.uploadWith(c.ctx, name, mimeType, data, f.opts())
		if err != nil {
			if errors.Is(err, ErrAuth) {
				c.expire()
			}
			return false, err
		}
		ids = append(ids, id)
	}
	extra := map[string]any{}
	if len(ids) > 0 {
		extra["uploadIds"] = ids
	}
	// replyTo is a message id, optionally followed by "#" and which attachment.
	if replyTo = strings.TrimSpace(replyTo); replyTo != "" {
		id, idx, hasIdx := strings.Cut(replyTo, "#")
		extra["replyToEventId"] = id
		if n, err := strconv.Atoi(idx); hasIdx && err == nil && n >= 0 {
			extra["replyToAttachmentIndex"] = n
		}
	}
	return c.sendQueued(text, clientID, extra)
}

// ---- layout: a normal window, or a slim panel docked to a screen edge -------------

const (
	panelWidth  = 400
	panelMargin = 10
)

// SetLayout switches between "window", "right", "left" and (on macOS)
// "menubar", and remembers it.
func (a *App) SetLayout(layout string) string {
	side := ""
	if layout == "right" || layout == "left" || (layout == "menubar" && canMenubar) {
		side = layout
	}
	prev := a.store.settings().Panel
	if prev == "" && side != "" && !wruntime.WindowIsMinimised(a.ctx) && !wruntime.WindowIsFullscreen(a.ctx) {
		// Remember the free-floating window so we can put it back later.
		wdt, h := wruntime.WindowGetSize(a.ctx)
		x, y := wruntime.WindowGetPosition(a.ctx)
		a.store.update(func(c *config) { c.Window = windowState{Width: wdt, Height: h, X: x, Y: y, Saved: true} })
	}
	a.store.update(func(c *config) { c.Panel = side })
	a.applyLayout(side)
	if side == "" {
		return "window"
	}
	return side
}

func (a *App) applyLayout(side string) {
	ctx := a.ctx
	if side == "menubar" {
		if !canMenubar {
			side = ""
		} else {
			placeUnderTray(a.store.settings().PanelOnTop)
			return
		}
	}
	if side == "" {
		wruntime.WindowSetAlwaysOnTop(ctx, false)
		normalWindowLevel()
		w := a.store.settings().Window
		if w.Saved && w.Width >= 380 && w.Height >= 480 && onSomeScreen(ctx, w) {
			wruntime.WindowSetSize(ctx, w.Width, w.Height)
			wruntime.WindowSetPosition(ctx, w.X, w.Y)
		} else {
			wruntime.WindowSetSize(ctx, 480, 720)
			wruntime.WindowCenter(ctx)
		}
		return
	}
	sw, sh := 1440, 900
	if screens, err := wruntime.ScreenGetAll(ctx); err == nil {
		for _, s := range screens {
			if s.IsCurrent || (s.IsPrimary && sw == 1440 && sh == 900) {
				sw, sh = s.Size.Width, s.Size.Height
			}
		}
	}
	x, y, h := panelDock(side, sw, sh)
	wruntime.WindowUnfullscreen(ctx)
	wruntime.WindowSetSize(ctx, panelWidth, h)
	wruntime.WindowSetPosition(ctx, x, y)
	a.applyPanelOnTop()
}

// SetPanelOnTop chooses whether a docked panel or the menu-bar popup stays above
// other windows, and remembers it. A normal window is not affected.
func (a *App) SetPanelOnTop(on bool) {
	a.store.update(func(c *config) { c.PanelOnTop = on })
	switch a.store.settings().Panel {
	case "right", "left":
		a.applyPanelOnTop()
	case "menubar":
		// Only the level: the popup keeps its place and still follows you between desktops.
		wruntime.WindowSetAlwaysOnTop(a.ctx, on)
	}
}

func (a *App) applyPanelOnTop() {
	on := a.store.settings().PanelOnTop
	wruntime.WindowSetAlwaysOnTop(a.ctx, on)
	if !on {
		normalWindowLevel() // the menu-bar popup raises the window itself
	}
}

// panelDock places a full-height panel on one edge of a screen, clear of the
// menu bar or taskbar.
func panelDock(side string, screenW, screenH int) (x, y, h int) {
	const top, bottom = 34, 56
	h = screenH - top - bottom - 2*panelMargin
	if h < 480 {
		h = 480
	}
	y = top + panelMargin
	x = screenW - panelWidth - panelMargin
	if side == "left" {
		x = panelMargin
	}
	return x, y, h
}

// HideWindow tucks the app away; the tray icon or hotkey brings it back.
func (a *App) HideWindow() { hideApp(a) }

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
