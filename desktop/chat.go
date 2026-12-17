package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
)

const historyPageSize = 40

// The server sends ": ping" keepalives; silence longer than this means the
// connection is dead (e.g. after sleep or a network change).
const streamIdleTimeout = 75 * time.Second

// Status is the connection state shown in the UI.
type Status struct {
	State  string `json:"state"` // connecting | live | reconnecting | expired | offline
	Detail string `json:"detail,omitempty"`
}

// emitter is how a connection talks to the UI.
type emitter interface {
	status(Status)
	messages(msgs []UIMessage)
	activity(Activity)
}

// conn is one signed-in connection: a chat, its event stream, and what has
// been shown. Every field it needs is owned here, so a reconnect builds a new
// conn instead of mutating a live one.
type conn struct {
	api    *apiClient
	chatID string
	user   string
	ui     emitter

	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	seen   map[string]bool
	lastID string // newest event shown
	cursor string // for loading older history
	more   bool   // older history exists

	syncReq chan struct{}
	idle    time.Duration // stream watchdog
}

func newConn(parent context.Context, api *apiClient, ui emitter) *conn {
	ctx, cancel := context.WithCancel(parent)
	return &conn{api: api, ui: ui, ctx: ctx, cancel: cancel,
		seen: map[string]bool{}, syncReq: make(chan struct{}, 1), idle: streamIdleTimeout}
}

func (c *conn) close() { c.cancel() }

// ---- setup ---------------------------------------------------------------------

func (c *conn) authenticate() error {
	var d struct {
		AuthSession *struct {
			User *struct{ ID, Name string } `json:"user"`
		} `json:"authSession"`
	}
	if err := c.api.gql(c.ctx, `query { authSession { user { id name } } }`, nil, &d); err != nil {
		return err
	}
	if d.AuthSession == nil || d.AuthSession.User == nil || d.AuthSession.User.ID == "" {
		return ErrAuth
	}
	c.user = d.AuthSession.User.Name
	var ch struct {
		Chat struct{ ID string } `json:"getOrCreatePersistentChat"`
	}
	if err := c.api.gql(c.ctx, `mutation { getOrCreatePersistentChat(source: APP) { id } }`, nil, &ch); err != nil {
		return err
	}
	if ch.Chat.ID == "" {
		return errors.New("Instinct didn't return a chat")
	}
	c.chatID = ch.Chat.ID
	return nil
}

type historyPage struct {
	Cursor string         `json:"cursor"`
	Events []historyEvent `json:"events"`
}

// loadRecent fetches the newest page of history (oldest first) and marks it seen.
func (c *conn) loadRecent() ([]UIMessage, bool, error) {
	return c.loadPage("")
}

// loadOlder fetches the page before what's been loaded.
func (c *conn) loadOlder() ([]UIMessage, bool, error) {
	c.mu.Lock()
	cur, more := c.cursor, c.more
	c.mu.Unlock()
	if !more || cur == "" {
		return nil, false, nil
	}
	return c.loadPage(cur)
}

func (c *conn) loadPage(cursor string) ([]UIMessage, bool, error) {
	q := `query ($chatId: ID!, $limit: Int, $cursor: String) {
		chatHistory(chatId: $chatId, source: APP, limit: $limit, cursor: $cursor) {
			cursor events {` + historyEventFields + ` }
		}
	}`
	vars := map[string]any{"chatId": c.chatID, "limit": historyPageSize}
	if cursor != "" {
		vars["cursor"] = cursor
	}
	var d struct {
		H historyPage `json:"chatHistory"`
	}
	if err := c.api.gql(c.ctx, q, vars, &d); err != nil {
		return nil, false, err
	}
	more := d.H.Cursor != "" && len(d.H.Events) >= historyPageSize
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cursor, c.more = d.H.Cursor, more
	var out []UIMessage
	for _, e := range d.H.Events {
		if c.seen[e.ID] {
			continue
		}
		c.seen[e.ID] = true
		if cursor == "" && e.ID > c.lastID {
			c.lastID = e.ID
		}
		if m, ok := toUIMessage(e); ok {
			out = append(out, m)
		}
	}
	return out, more, nil
}

// ---- catch-up ------------------------------------------------------------------

// requestSync asks the sync worker to fetch new events. Requests coalesce.
func (c *conn) requestSync() {
	select {
	case c.syncReq <- struct{}{}:
	default:
	}
}

func (c *conn) syncWorker() {
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-c.syncReq:
			if err := c.catchUp(); err != nil {
				if errors.Is(err, ErrAuth) {
					c.expire()
					return
				}
				if c.ctx.Err() == nil {
					// Try again shortly; the stream may not have anything new to say.
					time.AfterFunc(3*time.Second, c.requestSync)
				}
			}
		}
	}
}

// catchUp fetches every event after the newest one shown, in order. Because it
// asks for "everything after X" rather than "the event that was announced", no
// event is skipped when several land at once or while the stream was down.
func (c *conn) catchUp() error {
	q := `query ($chatId: ID!, $after: ID!, $limit: Int) {
		chatHistory(chatId: $chatId, source: APP, limit: $limit, after: $after) {
			hasMoreAfter events {` + historyEventFields + ` }
		}
	}`
	for i := 0; i < 20; i++ { // at most 20 pages per sync
		c.mu.Lock()
		after := c.lastID
		c.mu.Unlock()
		if after == "" {
			msgs, _, err := c.loadRecent()
			if err == nil && len(msgs) > 0 {
				c.ui.messages(msgs)
			}
			return err
		}
		var d struct {
			H struct {
				HasMoreAfter bool           `json:"hasMoreAfter"`
				Events       []historyEvent `json:"events"`
			} `json:"chatHistory"`
		}
		err := c.api.gql(c.ctx, q, map[string]any{"chatId": c.chatID, "after": after, "limit": 50}, &d)
		if err != nil {
			return err
		}
		var out []UIMessage
		c.mu.Lock()
		for _, e := range d.H.Events {
			if e.ID > c.lastID {
				c.lastID = e.ID
			}
			if c.seen[e.ID] {
				continue
			}
			c.seen[e.ID] = true
			if m, ok := toUIMessage(e); ok {
				out = append(out, m)
			}
		}
		c.mu.Unlock()
		if len(out) > 0 {
			c.ui.messages(out)
		}
		if !d.H.HasMoreAfter || len(d.H.Events) == 0 {
			return nil
		}
	}
	return nil
}

func (c *conn) expire() {
	if c.ctx.Err() != nil {
		return
	}
	c.ui.status(Status{State: "expired", Detail: ErrAuth.Error()})
	c.cancel()
}

// ---- sending -------------------------------------------------------------------

func (c *conn) send(text, clientID string, uploadIDs ...string) error {
	q := `mutation ($input: SendPersistentChatMessageInput!) {
		sendPersistentChatMessage(input: $input) { chatId }
	}`
	v := map[string]any{"input": map[string]any{
		"source": "APP", "message": text, "draftEdits": []any{}, "clientMessageId": clientID,
	}}
	if len(uploadIDs) > 0 {
		v["input"].(map[string]any)["uploadIds"] = uploadIDs
	}
	var d struct {
		R *struct{ ChatID string } `json:"sendPersistentChatMessage"`
	}
	if err := c.api.gql(c.ctx, q, v, &d); err != nil {
		if errors.Is(err, ErrAuth) {
			c.expire()
		}
		return err
	}
	if d.R == nil {
		return errors.New("Instinct didn't accept the message")
	}
	return nil
}

// ---- event stream --------------------------------------------------------------

func (c *conn) run() {
	go c.syncWorker()
	attempt := 0
	for c.ctx.Err() == nil {
		if attempt > 0 {
			c.ui.status(Status{State: "reconnecting"})
		}
		err := c.streamOnce(func() {
			attempt = 0
			c.ui.status(Status{State: "live"})
			c.requestSync() // fill anything missed while disconnected
		})
		if c.ctx.Err() != nil {
			return
		}
		if errors.Is(err, ErrAuth) {
			c.expire()
			return
		}
		attempt++
		wait := backoff(attempt)
		detail := ""
		if err != nil {
			detail = err.Error()
		}
		if attempt >= 3 {
			c.ui.status(Status{State: "offline", Detail: fmt.Sprintf("Retrying in %ds — %s", int(wait.Seconds()+0.5), detail)})
		}
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

var errStreamIdle = errors.New("connection went quiet")

func (c *conn) streamOnce(onOpen func()) error {
	var t struct {
		T struct {
			Ticket    string `json:"ticket"`
			StreamURL string `json:"streamUrl"`
		} `json:"createClientEventsTicket"`
	}
	if err := c.api.gql(c.ctx, `mutation { createClientEventsTicket { ticket streamUrl } }`, nil, &t); err != nil {
		return err
	}
	if t.T.Ticket == "" || t.T.StreamURL == "" {
		return errors.New("no event-stream ticket")
	}

	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	req, err := fhttp.NewRequestWithContext(ctx, "GET", c.api.origin+t.T.StreamURL, nil)
	if err != nil {
		return err
	}
	c.api.browserHeaders(req, "text/event-stream")
	req.Header.Set("authorization", "Bearer "+t.T.Ticket)
	req.Header.Set("cache-control", "no-cache")

	// The stream client has no overall timeout (the body is open for hours),
	// so bound the wait for response headers here.
	connectTimer := time.AfterFunc(30*time.Second, cancel)
	resp, err := c.api.long.Do(req)
	connectTimer.Stop()
	if err != nil {
		if ctx.Err() != nil && c.ctx.Err() == nil {
			return errors.New("stream: timed out connecting")
		}
		return fmt.Errorf("stream: %w", err)
	}
	defer resp.Body.Close()
	c.api.absorb(resp)
	switch {
	case resp.StatusCode == 401:
		// The ticket was refused; the next ticket request tells us whether the
		// session itself is gone.
		return errors.New("stream refused the ticket (401)")
	case resp.StatusCode == 403:
		return ErrBlocked
	case resp.StatusCode != 200:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("stream HTTP %d: %s", resp.StatusCode, truncate(b, 120))
	}

	lines := make(chan string, 16)
	readErr := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64*1024), 8<<20)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			case <-ctx.Done():
				return
			}
		}
		err := sc.Err()
		if err == nil {
			err = io.EOF
		}
		readErr <- err
	}()

	onOpen()
	var p sseParser
	idle := time.NewTimer(c.idle)
	defer idle.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return nil
		case <-idle.C:
			return errStreamIdle
		case err := <-readErr:
			if errors.Is(err, io.EOF) {
				return errors.New("stream closed by server")
			}
			return fmt.Errorf("stream: %w", err)
		case line := <-lines:
			if !idle.Stop() {
				select {
				case <-idle.C:
				default:
				}
			}
			idle.Reset(c.idle)
			payload, ok := p.feed(line)
			if !ok {
				continue
			}
			ev, act := classify(payload, c.chatID)
			switch act {
			case actSync:
				c.requestSync()
			case actActivity:
				c.ui.activity(activityOf(ev))
			}
		}
	}
}
