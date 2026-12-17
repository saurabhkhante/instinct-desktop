package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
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
	patches([]UIPatch)
	changes(UIChanges)
}

// UIChanges is what happened to messages already on screen: some were
// deleted, some now read differently (an edited draft, a late link preview).
type UIChanges struct {
	Removed []string    `json:"removed"`
	Updated []UIMessage `json:"updated"`
}

// conn is one signed-in connection: a chat, its event stream, and what has
// been shown. Every field it needs is owned here, so a reconnect builds a new
// conn instead of mutating a live one.
type conn struct {
	api          *apiClient
	chatID       string
	user         string
	working      bool   // Instinct was mid-reply when we connected
	changeCursor string // where the feed of edits and deletions has been read up to
	ui           emitter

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
		Chat struct {
			ID      string          `json:"id"`
			Pending json.RawMessage `json:"pendingTurnStartedAt"`
		} `json:"getOrCreatePersistentChat"`
	}
	if err := c.api.gql(c.ctx, `mutation { getOrCreatePersistentChat(source: APP) { id pendingTurnStartedAt } }`, nil, &ch); err != nil {
		return err
	}
	if ch.Chat.ID == "" {
		return errors.New("Instinct didn't return a chat")
	}
	c.chatID = ch.Chat.ID
	// A reply already under way when we connect (started in the last few minutes).
	if at := parseTime(ch.Chat.Pending); at > 0 && time.Since(time.UnixMilli(at)) < 5*time.Minute {
		c.working = true
	}
	return nil
}

type historyPage struct {
	Cursor       string `json:"cursor"`
	ChangeCursor string `json:"changeCursor"`
	Queued       []struct {
		ID        string          `json:"id"`
		Content   string          `json:"content"`
		CreatedAt json.RawMessage `json:"createdAt"`
		ClientID  string          `json:"clientMessageId"`
	} `json:"queuedMessages"`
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
			cursor changeCursor queuedMessages { id content createdAt clientMessageId } events {` + historyEventFields + ` }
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
	if cursor == "" && d.H.ChangeCursor != "" {
		c.changeCursor = d.H.ChangeCursor
	}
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
	// Messages of ours still waiting for Instinct to get to them go last.
	if cursor == "" {
		for _, qm := range d.H.Queued {
			id := "queued-" + qm.ID
			if qm.ID == "" || c.seen[id] {
				continue
			}
			c.seen[id] = true
			out = append(out, UIMessage{ID: id, Kind: "user", Content: qm.Content, At: parseTime(qm.CreatedAt), ClientID: qm.ClientID, Queued: true})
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
				continue
			}
			c.refreshMeta()
			c.applyChanges()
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

// refreshMeta re-reads what can change on messages already shown (reactions,
// read state) for the most recent ones. Best effort: a failure just means the
// next sync tries again.
func (c *conn) refreshMeta() {
	const q = `query ($chatId: ID!, $limit: Int) {
		chatHistory(chatId: $chatId, source: APP, limit: $limit) {
			events { id message { readAt reactions { user instinct } } }
		}
	}`
	var d struct {
		H struct {
			Events []struct {
				ID      string `json:"id"`
				Message *struct {
					ReadAt    json.RawMessage `json:"readAt"`
					Reactions *struct {
						User     string `json:"user"`
						Instinct string `json:"instinct"`
					} `json:"reactions"`
				} `json:"message"`
			} `json:"events"`
		} `json:"chatHistory"`
	}
	if err := c.api.gql(c.ctx, q, map[string]any{"chatId": c.chatID, "limit": 30}, &d); err != nil {
		return
	}
	var out []UIPatch
	for _, e := range d.H.Events {
		if e.Message == nil {
			continue
		}
		p := UIPatch{ID: e.ID, ReadAt: parseTime(e.Message.ReadAt)}
		if r := e.Message.Reactions; r != nil {
			p.Reaction, p.MyReaction = r.Instinct, r.User
		}
		if p.ReadAt != 0 || p.Reaction != "" || p.MyReaction != "" {
			out = append(out, p)
		}
	}
	if len(out) > 0 {
		c.ui.patches(out)
	}
}

// applyChanges reads the feed of edits and deletions since the last look and
// passes on the ones that touch messages we have shown. Best effort.
func (c *conn) applyChanges() {
	q := `query ($chatId: ID!, $since: ID!) {
		chatHistoryChanges(chatId: $chatId, since: $since) {
			cursor hasMore changes { eventId deleted event {` + historyEventFields + ` } }
		}
	}`
	var out UIChanges
	for i := 0; i < 10; i++ {
		c.mu.Lock()
		since := c.changeCursor
		c.mu.Unlock()
		if since == "" {
			return
		}
		var d struct {
			R struct {
				Cursor  string `json:"cursor"`
				HasMore bool   `json:"hasMore"`
				Changes []struct {
					EventID string        `json:"eventId"`
					Deleted bool          `json:"deleted"`
					Event   *historyEvent `json:"event"`
				} `json:"changes"`
			} `json:"chatHistoryChanges"`
		}
		if err := c.api.gql(c.ctx, q, map[string]any{"chatId": c.chatID, "since": since}, &d); err != nil {
			break
		}
		c.mu.Lock()
		for _, ch := range d.R.Changes {
			if !c.seen[ch.EventID] {
				continue // not on screen; a normal sync will bring it if it is new
			}
			if ch.Deleted {
				out.Removed = append(out.Removed, ch.EventID)
			} else if ch.Event != nil {
				if m, ok := toUIMessage(*ch.Event); ok {
					out.Updated = append(out.Updated, m)
				}
			}
		}
		if d.R.Cursor != "" {
			c.changeCursor = d.R.Cursor
		}
		c.mu.Unlock()
		if !d.R.HasMore || d.R.Cursor == "" || d.R.Cursor == since {
			break
		}
	}
	if len(out.Removed)+len(out.Updated) > 0 {
		c.ui.changes(out)
	}
}

// updateDraft saves our edit of something Instinct drafted.
func (c *conn) updateDraft(eventID, value string) (string, error) {
	q := `mutation ($chatId: ID!, $eventId: ID!, $value: String!) {
		updateDraftField(chatId: $chatId, eventId: $eventId, value: $value) { content userValue }
	}`
	var d struct {
		R *struct {
			Content   string `json:"content"`
			UserValue string `json:"userValue"`
		} `json:"updateDraftField"`
	}
	if err := c.api.gql(c.ctx, q, map[string]any{"chatId": c.chatID, "eventId": eventID, "value": value}, &d); err != nil {
		if errors.Is(err, ErrAuth) {
			c.expire()
		}
		return "", err
	}
	if d.R == nil {
		return "", errors.New("Instinct didn't save the draft")
	}
	return firstNonEmpty(d.R.UserValue, d.R.Content, value), nil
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
	extra := map[string]any{}
	if len(uploadIDs) > 0 {
		extra["uploadIds"] = uploadIDs
	}
	return c.sendWith(text, clientID, extra)
}

// sendWith posts a message with extra input fields: uploadIds, replyToEventId
// (answer one message in particular) or reaction (an emoji on a message).
func (c *conn) sendWith(text, clientID string, extra map[string]any) error {
	_, err := c.sendQueued(text, clientID, extra)
	return err
}

// sendQueued is sendWith that also reports whether Instinct queued the message
// (it was busy with an earlier one) rather than taking it up straight away.
func (c *conn) sendQueued(text, clientID string, extra map[string]any) (bool, error) {
	q := `mutation ($input: SendPersistentChatMessageInput!) {
		sendPersistentChatMessage(input: $input) { chatId queuedMessage { id } }
	}`
	v := map[string]any{"input": map[string]any{
		"source": "APP", "message": text, "draftEdits": []any{}, "clientMessageId": clientID,
	}}
	for k, val := range extra {
		v["input"].(map[string]any)[k] = val
	}
	if extra["reaction"] != nil { // the API refuses a client id on a reaction
		delete(v["input"].(map[string]any), "clientMessageId")
	}
	var d struct {
		R *struct {
			ChatID string
			Queued *struct{ ID string } `json:"queuedMessage"`
		} `json:"sendPersistentChatMessage"`
	}
	if err := c.api.gql(c.ctx, q, v, &d); err != nil {
		if errors.Is(err, ErrAuth) {
			c.expire()
		}
		return false, err
	}
	if d.R == nil {
		return false, errors.New("Instinct didn't accept the message")
	}
	return d.R.Queued != nil && d.R.Queued.ID != "", nil
}

// UITopic is one of the topics Instinct files the conversation under.
type UITopic struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Icon    string `json:"icon,omitempty"`
	Preview string `json:"preview,omitempty"`
	Replies int    `json:"replies"`
	At      int64  `json:"at"` // last activity, unix ms
}

// topics lists the conversation's topics, newest first, or searches them.
func (c *conn) topics(query string) ([]UITopic, error) {
	const fields = `threads { id title icon preview replyCount lastActivityAt } cursor`
	q := `query ($chatId: ID!, $cursor: String) { r: chatThreads(chatId: $chatId, limit: 50, cursor: $cursor) { ` + fields + ` } }`
	vars := map[string]any{"chatId": c.chatID}
	paged := true
	if query = strings.TrimSpace(query); query != "" {
		q = `query ($chatId: ID!, $query: String!) { r: chatThreadSearch(chatId: $chatId, query: $query, limit: 30) { threads { id title icon preview replyCount lastActivityAt } } }`
		vars["query"] = query
		paged = false
	}
	out := []UITopic{}
	// Every topic, a page at a time, up to a generous cap.
	for page := 0; page < 8; page++ {
		var d struct {
			R struct {
				Threads []struct {
					ID, Title, Icon, Preview string
					ReplyCount               int             `json:"replyCount"`
					LastActivityAt           json.RawMessage `json:"lastActivityAt"`
				} `json:"threads"`
				Cursor string `json:"cursor"`
			} `json:"r"`
		}
		if err := c.api.gql(c.ctx, q, vars, &d); err != nil {
			if errors.Is(err, ErrAuth) {
				c.expire()
			}
			if page > 0 {
				break // keep what we have
			}
			return nil, err
		}
		for _, t := range d.R.Threads {
			out = append(out, UITopic{ID: t.ID, Title: t.Title, Icon: t.Icon, Preview: t.Preview, Replies: t.ReplyCount, At: parseTime(t.LastActivityAt)})
		}
		if !paged || d.R.Cursor == "" || len(d.R.Threads) == 0 {
			break
		}
		vars["cursor"] = d.R.Cursor
	}
	return out, nil
}

// linkPreview asks Instinct what a link looks like, for the message box.
func (c *conn) linkPreview(link string) (*UILink, error) {
	var d struct {
		R *struct {
			URL, Title, Description string
			ImageURL                string `json:"imageUrl"`
		} `json:"appChatLinkPreview"`
	}
	err := c.api.gql(c.ctx, `query ($url: String!) { appChatLinkPreview(url: $url) { url title description imageUrl } }`, map[string]any{"url": link}, &d)
	if err != nil || d.R == nil {
		return nil, err
	}
	out := &UILink{URL: firstNonEmpty(d.R.URL, link), Title: d.R.Title, Description: d.R.Description}
	if strings.HasPrefix(d.R.ImageURL, "https://") {
		out.Image = d.R.ImageURL
	}
	return out, nil
}

// UIHostedFile is a file Instinct made for us (a document, a page).
type UIHostedFile struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
	At    int64  `json:"at"`
}

// hostedFiles lists the files Instinct has made, newest first, or searches them.
func (c *conn) hostedFiles(query string) ([]UIHostedFile, error) {
	q := `query ($first: Int!, $query: String, $after: String) {
		myHostedFiles(first: $first, query: $query, after: $after) { files { fileId title url updatedAt } cursor }
	}`
	vars := map[string]any{"first": 30}
	if query = strings.TrimSpace(query); query != "" {
		vars["query"] = query
	}
	all := []UIHostedFile{}
	for page := 0; page < 6; page++ {
		got, next, err := c.hostedFilesPage(q, vars)
		if err != nil {
			if page > 0 {
				break
			}
			return nil, err
		}
		all = append(all, got...)
		if next == "" || len(got) == 0 {
			break
		}
		vars["after"] = next
	}
	return all, nil
}

func (c *conn) hostedFilesPage(q string, vars map[string]any) ([]UIHostedFile, string, error) {
	var d struct {
		R struct {
			Files []struct {
				FileID    string          `json:"fileId"`
				Title     string          `json:"title"`
				URL       string          `json:"url"`
				UpdatedAt json.RawMessage `json:"updatedAt"`
			} `json:"files"`
			Cursor string `json:"cursor"`
		} `json:"myHostedFiles"`
	}
	if err := c.api.gql(c.ctx, q, vars, &d); err != nil {
		if errors.Is(err, ErrAuth) {
			c.expire()
		}
		return nil, "", err
	}
	out := make([]UIHostedFile, 0, len(d.R.Files))
	for _, f := range d.R.Files {
		if !strings.HasPrefix(f.URL, "https://") {
			continue
		}
		out = append(out, UIHostedFile{ID: f.FileID, Title: f.Title, URL: f.URL, At: parseTime(f.UpdatedAt)})
	}
	return out, d.R.Cursor, nil
}

// topicMessages returns the messages filed under one topic, oldest first.
func (c *conn) topicMessages(id string) ([]UIMessage, error) {
	q := `query ($chatId: ID!, $threadId: ID!, $cursor: String) {
		chatThread(chatId: $chatId, threadId: $threadId, limit: 100, cursor: $cursor) { cursor events {` + historyEventFields + ` } }
	}`
	vars := map[string]any{"chatId": c.chatID, "threadId": id}
	out := []UIMessage{}
	seen := map[string]bool{}
	for page := 0; page < 6; page++ {
		var d struct {
			T struct {
				Cursor string         `json:"cursor"`
				Events []historyEvent `json:"events"`
			} `json:"chatThread"`
		}
		if err := c.api.gql(c.ctx, q, vars, &d); err != nil {
			if errors.Is(err, ErrAuth) {
				c.expire()
			}
			if page > 0 {
				break
			}
			return nil, err
		}
		for _, e := range d.T.Events {
			if m, ok := toUIMessage(e); ok && !seen[m.ID] {
				seen[m.ID] = true
				out = append(out, m)
			}
		}
		if d.T.Cursor == "" || len(d.T.Events) == 0 {
			break
		}
		vars["cursor"] = d.T.Cursor
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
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
			case actFailed:
				c.ui.activity(Activity{Kind: "run", Active: false})
				c.requestSync()
			}
		}
	}
}
