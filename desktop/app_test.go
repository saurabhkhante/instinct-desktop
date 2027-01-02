package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tls_client "github.com/bogdanfinn/tls-client"
)

// ---- pure helpers ----------------------------------------------------------------

func TestSSEParser(t *testing.T) {
	var p sseParser
	lines := []string{": connected", "data: {\"a\":1}", "", ": ping", "", "data: x", "data: y\r", "\r", "event: foo", ""}
	var got []string
	for _, l := range lines {
		if s, ok := p.feed(l); ok {
			got = append(got, s)
		}
	}
	want := []string{`{"a":1}`, "x\ny"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		payload string
		want    streamAction
	}{
		{`{"type":"chat.changed","chatId":"c1","reason":"chat_event_created","channel":"app","latestEventId":"e"}`, actSync},
		{`{"type":"chat.changed","chatId":"c2","reason":"chat_event_created","channel":"app","latestEventId":"e"}`, actIgnore}, // other chat
		{`{"type":"chat.changed","chatId":"c1","reason":"chat_event_created","channel":"internal"}`, actActivity},
		{`{"type":"chat.changed","chatId":"c1","reason":"message_read","channel":"app"}`, actActivity},
		{`{"type":"chat.changed","chatId":"c1","reason":"chat_wake_changed"}`, actIgnore},
		{`{"type":"chat.typing","chatId":"c1","state":"started","expiresInMs":8000}`, actActivity},
		{`{"type":"chat.run","chatId":"c1","state":"stopped"}`, actActivity},
		{`not json`, actIgnore},
	}
	for _, c := range cases {
		if _, got := classify(c.payload, "c1"); got != c.want {
			t.Errorf("%s: got %v want %v", c.payload, got, c.want)
		}
	}
	ev, _ := classify(`{"type":"chat.run","state":"started","expiresInMs":5000}`, "c1")
	if a := activityOf(ev); a.Kind != "run" || !a.Active || a.TTLMs != 5000 {
		t.Errorf("activity %+v", a)
	}
	ev, act := classify(`{"type":"chat.changed","reason":"chat_event_created","channel":"internal","chatId":"c1"}`, "c1")
	if a := activityOf(ev); act != actActivity || a.Kind != "step" || !a.Active {
		t.Errorf("internal step: act %v activity %+v", act, a)
	}
	ev, _ = classify(`{"type":"chat.changed","reason":"message_read","channel":"app","readAt":"2026-12-17T11:18:00Z"}`, "c1")
	if a := activityOf(ev); a.Kind != "read" || a.At != 1797506280000 {
		t.Errorf("read receipt: %+v", a)
	}
	for raw, want := range map[string]int64{`1797506280`: 1797506280000, `1797506280000`: 1797506280000, `"2026-12-17T11:18:00Z"`: 1797506280000, `null`: 0, ``: 0, `"x"`: 0} {
		if got := parseTime(json.RawMessage(raw)); got != want {
			t.Errorf("parseTime(%s) = %d, want %d", raw, got, want)
		}
	}
	ev, _ = classify(`{"type":"chat.run","state":"working","expiresInMs":15000,"icon":"search","turn":1}`, "c1")
	if a := activityOf(ev); a.Kind != "run" || !a.Active || a.Doing != "search" {
		t.Errorf("working run: %+v", a)
	}
	ev, _ = classify(`{"type":"chat.run","state":"stopped"}`, "c1")
	if a := activityOf(ev); a.Active {
		t.Errorf("stopped run still active: %+v", a)
	}
	ev, _ = classify(`{"type":"chat.typing","state":"started"}`, "c1")
	if a := activityOf(ev); a.TTLMs != 30000 {
		t.Errorf("default ttl %+v", a)
	}
}

func TestBackoff(t *testing.T) {
	for n, base := range map[int]time.Duration{1: time.Second, 2: 2 * time.Second, 4: 8 * time.Second, 10: 60 * time.Second, 50: 60 * time.Second} {
		for i := 0; i < 20; i++ {
			d := backoff(n)
			if d < base*8/10 || d > base*12/10 {
				t.Fatalf("backoff(%d)=%v outside ±20%% of %v", n, d, base)
			}
		}
	}
}

func TestToUIMessage(t *testing.T) {
	parse := func(s string) historyEvent {
		var e historyEvent
		if err := json.Unmarshal([]byte(s), &e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	m, ok := toUIMessage(parse(`{"id":"e1","createdAt":10,"message":{"role":"USER","content":"hi","clientMessageId":"c"}}`))
	if !ok || m.Kind != "user" || m.ClientID != "c" || m.At != 10000 {
		t.Errorf("user: %+v", m)
	}
	m, _ = toUIMessage(parse(`{"id":"e2","message":{"role":"assistant","content":" yo ","origin":null}}`))
	if m.Kind != "assistant" || m.Who != "Instinct" || m.Content != "yo" {
		t.Errorf("assistant: %+v", m)
	}
	m, _ = toUIMessage(parse(`{"id":"e3","message":{"role":"assistant","content":"","origin":{"agentDisplayName":"Scout"},"attachments":[{"kind":"IMAGE","filename":"a.png"},{"kind":"AUDIO"}]}}`))
	if m.Who != "Scout" || m.Content != "" || len(m.Files) != 2 || m.Files[0] != (UIFile{Kind: "image", Name: "a.png"}) || m.Files[1].Kind != "audio" {
		t.Errorf("attachments: %+v", m)
	}
	if _, ok := toUIMessage(parse(`{"id":"e4","message":{"role":"assistant","content":"  "}}`)); ok {
		t.Error("empty message should be skipped")
	}
	if m, ok := toUIMessage(parse(`{"id":"e5","error":{"message":"boom"}}`)); !ok || m.Kind != "error" {
		t.Errorf("error: %+v", m)
	}
	if m, ok := toUIMessage(parse(`{"id":"e6","toolInvocation":{"toolName":"calendar"}}`)); !ok || m.Kind != "tool" || m.Content != "calendar" {
		t.Errorf("tool: %+v", m)
	}
	if _, ok := toUIMessage(parse(`{"id":"e7","type":"wake"}`)); ok {
		t.Error("empty event should be skipped")
	}
}

func TestParseCookieInput(t *testing.T) {
	cases := map[string]map[string]string{
		"Cookie: __Host-instinct_session=abc; instinct_gated_code=g; other=x": {sessionCookie: "abc", gatedCookie: "g"},
		"__Host-instinct_session=\"abc==\"":                                   {sessionCookie: "abc=="},
		"  abcDEF123==  ":                                                     {sessionCookie: "abcDEF123=="},
		"other=x; foo=bar":                                                    nil,
		"two words":                                                           nil,
		"":                                                                    nil,
	}
	for in, want := range cases {
		got := parseCookieInput(in)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%q: got %v want %v", in, got, want)
		}
	}
}

func TestCookieHeader(t *testing.T) {
	got := cookieHeader(map[string]string{gatedCookie: "g", sessionCookie: "s"})
	if got != sessionCookie+"=s; "+gatedCookie+"=g" {
		t.Fatal(got)
	}
}

// ---- fake Instinct server ----------------------------------------------------------

type fakeInstinct struct {
	reserved     []map[string]any
	sentUploads  []any
	stored       []byte
	storedCookie string
	storedSum    string
	mu           sync.Mutex
	events       []map[string]any
	session      string // the cookie value currently accepted
	rotateTo     string // if set, the next GraphQL call rotates the session to this
	expired      bool
	tickets      int
	streamFn     func(w http.ResponseWriter, r *http.Request, flush func())
	sent         []string
	inputs       []map[string]any
	topicQueries []string
	lastUA       string
}

func (f *fakeInstinct) addEvent(role, content, cid string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := fmt.Sprintf("chatevent-%04d", len(f.events)+1)
	f.events = append(f.events, map[string]any{
		"id": id, "type": "message", "createdAt": 1797000000 + len(f.events),
		"message": map[string]any{"role": role, "content": content, "clientMessageId": cid},
	})
	return id
}

func (f *fakeInstinct) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/storage/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.stored = b
		f.storedCookie = r.Header.Get("Cookie")
		f.storedSum = r.Header.Get("x-checksum")
		f.mu.Unlock()
	})
	mux.HandleFunc("/-/api/graphql", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.lastUA = r.Header.Get("User-Agent")
		ck, _ := r.Cookie(sessionCookie)
		authed := ck != nil && ck.Value == f.session && !f.expired
		if authed && f.rotateTo != "" {
			http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: f.rotateTo, Path: "/", Secure: true})
			f.session, f.rotateTo = f.rotateTo, ""
		}
		f.mu.Unlock()
		reply := func(data any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": data}) }
		if !authed {
			_ = json.NewEncoder(w).Encode(map[string]any{"errors": []map[string]string{{"message": "authentication required"}}})
			return
		}
		q := body.Query
		switch {
		case strings.Contains(q, "authSession"):
			reply(map[string]any{"authSession": map[string]any{"user": map[string]any{"id": "u1", "name": "Test User"}}})
		case strings.Contains(q, "getOrCreatePersistentChat"):
			reply(map[string]any{"getOrCreatePersistentChat": map[string]any{"id": "chat-1"}})
		case strings.Contains(q, "createClientEventsTicket"):
			f.mu.Lock()
			f.tickets++
			f.mu.Unlock()
			reply(map[string]any{"createClientEventsTicket": map[string]any{"ticket": "t", "streamUrl": "/client-events/ticket-stream"}})
		case strings.Contains(q, "createAppChatUpload"):
			in := body.Variables["input"].(map[string]any)
			f.mu.Lock()
			f.reserved = append(f.reserved, in)
			f.mu.Unlock()
			reply(map[string]any{"createAppChatUpload": map[string]any{
				"uploadId": "up-1", "uploadUrl": "https://" + r.Host + "/storage/up-1?sig=x", "uploadMethod": "PUT",
				"uploadHeaders":       []map[string]any{{"name": "x-checksum", "value": in["sha256"]}},
				"posterUploadUrl":     "https://" + r.Host + "/storage/poster-1?sig=y",
				"posterUploadHeaders": []map[string]any{},
			}})
		case strings.Contains(q, "appChatLinkPreview"):
			reply(map[string]any{"appChatLinkPreview": map[string]any{"url": body.Variables["url"], "title": "A page", "imageUrl": "https://img.example/a.png"}})
		case strings.Contains(q, "sendPersistentChatMessage"):
			in := body.Variables["input"].(map[string]any)
			f.mu.Lock()
			f.sent = append(f.sent, in["message"].(string))
			f.inputs = append(f.inputs, in)
			if ids, ok := in["uploadIds"].([]any); ok {
				f.sentUploads = append(f.sentUploads, ids...)
			}
			f.mu.Unlock()
			if in["reaction"] == nil {
				f.addEvent("user", in["message"].(string), in["clientMessageId"].(string))
			}
			res := map[string]any{"chatId": "chat-1"}
			if in["message"] == "while busy" {
				res["queuedMessage"] = map[string]any{"id": "q1"}
			}
			reply(map[string]any{"sendPersistentChatMessage": res})
		case strings.Contains(q, "myHostedFiles"):
			reply(map[string]any{"myHostedFiles": map[string]any{"files": []map[string]any{
				{"fileId": "f1", "title": "Trip plan", "url": "https://files.example/f1", "updatedAt": 1797508592},
				{"fileId": "f2", "title": "Bad link", "url": "javascript:alert(1)", "updatedAt": 1},
			}}})
		case strings.Contains(q, "chatHistoryChanges"):
			since, _ := body.Variables["since"].(string)
			if since != "cc-1" {
				reply(map[string]any{"chatHistoryChanges": map[string]any{"cursor": since, "hasMore": false, "changes": []any{}}})
				break
			}
			reply(map[string]any{"chatHistoryChanges": map[string]any{"cursor": "cc-2", "hasMore": false, "changes": []map[string]any{
				{"eventId": "gone", "deleted": true},
				{"eventId": "edited", "deleted": false, "event": map[string]any{"id": "edited", "createdAt": 5, "message": map[string]any{"role": "assistant", "content": "new words"}}},
				{"eventId": "never-shown", "deleted": true},
			}}})
		case strings.Contains(q, "updateDraftField"):
			reply(map[string]any{"updateDraftField": map[string]any{"content": "old", "userValue": body.Variables["value"]}})
		case strings.Contains(q, "chatThreadSearch"), strings.Contains(q, "chatThreads"):
			f.mu.Lock()
			f.topicQueries = append(f.topicQueries, fmt.Sprint(body.Variables["query"]))
			f.mu.Unlock()
			reply(map[string]any{"r": map[string]any{"threads": []map[string]any{
				{"id": "t1", "title": "Jazz", "icon": "ticket", "preview": "links", "replyCount": 3, "lastActivityAt": 1797508592},
			}}})
		case strings.Contains(q, "chatThread("):
			reply(map[string]any{"chatThread": map[string]any{"events": []map[string]any{
				{"id": "e2", "createdAt": 2, "message": map[string]any{"role": "assistant", "content": "second"}},
				{"id": "e1", "createdAt": 1, "message": map[string]any{"role": "user", "content": "first"}},
			}}})
		case strings.Contains(q, "after: $after"):
			after, _ := body.Variables["after"].(string)
			limit := int(body.Variables["limit"].(float64))
			f.mu.Lock()
			var out []map[string]any
			for _, e := range f.events {
				if e["id"].(string) > after {
					out = append(out, e)
				}
			}
			more := len(out) > limit
			if more {
				out = out[:limit]
			}
			f.mu.Unlock()
			reply(map[string]any{"chatHistory": map[string]any{"hasMoreAfter": more, "events": out}})
		case strings.Contains(q, "cursor: $cursor"):
			limit := int(body.Variables["limit"].(float64))
			f.mu.Lock()
			end := len(f.events)
			if c, ok := body.Variables["cursor"].(string); ok {
				end, _ = strconv.Atoi(strings.TrimPrefix(c, "c:"))
			}
			start := max(0, end-limit)
			out := append([]map[string]any{}, f.events[start:end]...)
			f.mu.Unlock()
			reply(map[string]any{"chatHistory": map[string]any{"cursor": fmt.Sprintf("c:%d", start), "events": out}})
		default:
			http.Error(w, "unknown op: "+q, 400)
		}
	})
	mux.HandleFunc("/client-events/ticket-stream", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		fn := f.streamFn
		f.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		fn(w, r, fl.Flush)
	})
	return mux
}

func newFake(t *testing.T) (*fakeInstinct, *httptest.Server) {
	f := &fakeInstinct{session: "s1"}
	srv := httptest.NewTLSServer(f.handler())
	t.Cleanup(srv.Close)
	return f, srv
}

func testAPI(t *testing.T, srv *httptest.Server, onRotate func(map[string]string)) *apiClient {
	mk := func(sec int) tls_client.HttpClient {
		c, err := tls_client.NewHttpClient(tls_client.NewNoopLogger(),
			tls_client.WithClientProfile(chromeProfile), tls_client.WithInsecureSkipVerify(),
			tls_client.WithTimeoutSeconds(sec), tls_client.WithNotFollowRedirects())
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	return &apiClient{origin: srv.URL, cookies: map[string]string{sessionCookie: "s1"},
		onRotate: onRotate, short: mk(10), long: mk(0)}
}

type recorder struct {
	patched  []UIPatch
	changed  []UIChanges
	mu       sync.Mutex
	statuses []string
	msgs     []UIMessage
	acts     []Activity
}

func (r *recorder) status(s Status) {
	r.mu.Lock()
	r.statuses = append(r.statuses, s.State)
	r.mu.Unlock()
}
func (r *recorder) messages(m []UIMessage) { r.mu.Lock(); r.msgs = append(r.msgs, m...); r.mu.Unlock() }
func (r *recorder) activity(a Activity)    { r.mu.Lock(); r.acts = append(r.acts, a); r.mu.Unlock() }
func (r *recorder) changes(ch UIChanges) {
	r.mu.Lock()
	r.changed = append(r.changed, ch)
	r.mu.Unlock()
}
func (r *recorder) patches(p []UIPatch) {
	r.mu.Lock()
	r.patched = append(r.patched, p...)
	r.mu.Unlock()
}
func (r *recorder) snapshot() ([]string, []UIMessage, []Activity) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string{}, r.statuses...), append([]UIMessage{}, r.msgs...), append([]Activity{}, r.acts...)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// ---- network behaviour ------------------------------------------------------------

func TestGQLHeadersRotationAndErrors(t *testing.T) {
	f, srv := newFake(t)
	var rotated atomic.Value
	api := testAPI(t, srv, func(m map[string]string) { rotated.Store(m[sessionCookie]) })
	ctx := context.Background()

	f.mu.Lock()
	f.rotateTo = "s2"
	f.mu.Unlock()
	if err := api.gql(ctx, `query { authSession { user { id } } }`, nil, nil); err != nil {
		t.Fatal(err)
	}
	if rotated.Load() != "s2" || api.snapshot()[sessionCookie] != "s2" {
		t.Fatalf("rotation not absorbed: %v", rotated.Load())
	}
	// The rotated cookie must be what we send next (the server now only accepts s2).
	if err := api.gql(ctx, `query { authSession { user { id } } }`, nil, nil); err != nil {
		t.Fatalf("after rotation: %v", err)
	}
	f.mu.Lock()
	ua := f.lastUA
	f.expired = true
	f.mu.Unlock()
	if !strings.Contains(ua, "Chrome/"+chromeMajor) {
		t.Errorf("user agent %q doesn't match the TLS profile", ua)
	}
	if err := api.gql(ctx, `query { authSession { user { id } } }`, nil, nil); !errors.Is(err, ErrAuth) {
		t.Fatalf("want ErrAuth, got %v", err)
	}
}

func TestHistoryAndCatchUp(t *testing.T) {
	f, srv := newFake(t)
	for i := 0; i < 50; i++ {
		f.addEvent("assistant", fmt.Sprintf("m%d", i), "")
	}
	rec := &recorder{}
	c := newConn(context.Background(), testAPI(t, srv, nil), rec)
	defer c.close()
	if err := c.authenticate(); err != nil || c.chatID != "chat-1" || c.user != "Test User" {
		t.Fatalf("auth: %v %q %q", err, c.chatID, c.user)
	}
	msgs, more, err := c.loadRecent()
	if err != nil || len(msgs) != historyPageSize || !more || msgs[0].Content != "m10" || msgs[len(msgs)-1].Content != "m49" {
		t.Fatalf("recent: n=%d more=%v err=%v", len(msgs), more, err)
	}
	older, more, err := c.loadOlder()
	if err != nil || len(older) != 10 || more || older[0].Content != "m0" {
		t.Fatalf("older: n=%d more=%v err=%v", len(older), more, err)
	}
	// 120 new events arrive at once: catch-up must page through all of them, in order.
	for i := 0; i < 120; i++ {
		f.addEvent("assistant", fmt.Sprintf("n%d", i), "")
	}
	if err := c.catchUp(); err != nil {
		t.Fatal(err)
	}
	if err := c.catchUp(); err != nil { // a second sync must not duplicate
		t.Fatal(err)
	}
	_, got, _ := rec.snapshot()
	if len(got) != 120 || got[0].Content != "n0" || got[119].Content != "n119" {
		t.Fatalf("catch-up: n=%d", len(got))
	}
}

func TestStreamLifecycle(t *testing.T) {
	f, srv := newFake(t)
	f.addEvent("assistant", "hello", "")
	var opens atomic.Int32
	f.streamFn = func(w http.ResponseWriter, r *http.Request, flush func()) {
		if r.Header.Get("Authorization") != "Bearer t" {
			http.Error(w, "no ticket", 401)
			return
		}
		n := opens.Add(1)
		io.WriteString(w, ": connected\n\n")
		flush()
		if n == 1 {
			io.WriteString(w, "data: {\"type\":\"chat.typing\",\"chatId\":\"chat-1\",\"state\":\"started\",\"expiresInMs\":5000}\n\n")
			f.addEvent("assistant", "reply", "")
			io.WriteString(w, "data: {\"type\":\"chat.changed\",\"chatId\":\"chat-1\",\"reason\":\"chat_event_created\",\"channel\":\"app\",\"latestEventId\":\"x\"}\n\n")
			flush()
			// Then go silent without closing: the watchdog must notice.
			<-r.Context().Done()
			return
		}
		<-r.Context().Done()
	}
	rec := &recorder{}
	c := newConn(context.Background(), testAPI(t, srv, nil), rec)
	c.idle = 400 * time.Millisecond
	if err := c.authenticate(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.loadRecent(); err != nil {
		t.Fatal(err)
	}
	go c.run()
	defer c.close()

	waitFor(t, "reply via stream", func() bool {
		_, m, _ := rec.snapshot()
		return len(m) == 1 && m[0].Content == "reply"
	})
	waitFor(t, "watchdog reconnect", func() bool { return opens.Load() >= 2 })
	st, _, acts := rec.snapshot()
	if len(acts) == 0 || acts[0].Kind != "typing" || !acts[0].Active {
		t.Errorf("activity: %+v", acts)
	}
	joined := strings.Join(st, ",")
	if !strings.HasPrefix(joined, "live") || !strings.Contains(joined, "reconnecting") || !strings.HasSuffix(joined, "live") {
		t.Errorf("statuses: %s", joined)
	}
}

func TestStreamErrorsBackOff(t *testing.T) {
	f, srv := newFake(t)
	f.streamFn = func(w http.ResponseWriter, r *http.Request, flush func()) { http.Error(w, "down", 503) }
	c := newConn(context.Background(), testAPI(t, srv, nil), &recorder{})
	c.chatID = "chat-1"
	go c.run()
	time.Sleep(2500 * time.Millisecond)
	c.close()
	f.mu.Lock()
	n := f.tickets
	f.mu.Unlock()
	// 1s, 2s backoff: about 2-3 attempts in 2.5s, never a hot loop.
	if n < 1 || n > 4 {
		t.Fatalf("%d stream attempts in 2.5s", n)
	}
}

func TestExpiryStopsStream(t *testing.T) {
	f, srv := newFake(t)
	f.expired = true
	rec := &recorder{}
	c := newConn(context.Background(), testAPI(t, srv, nil), rec)
	c.chatID = "chat-1"
	done := make(chan struct{})
	go func() { c.run(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("run kept going after the session expired")
	}
	st, _, _ := rec.snapshot()
	if len(st) == 0 || st[len(st)-1] != "expired" {
		t.Fatalf("statuses %v", st)
	}
}

func TestSendRoundTrip(t *testing.T) {
	f, srv := newFake(t)
	rec := &recorder{}
	c := newConn(context.Background(), testAPI(t, srv, nil), rec)
	defer c.close()
	if err := c.authenticate(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.loadRecent(); err != nil {
		t.Fatal(err)
	}
	if err := c.send("hi there", "cid-1"); err != nil {
		t.Fatal(err)
	}
	if err := c.catchUp(); err != nil {
		t.Fatal(err)
	}
	_, m, _ := rec.snapshot()
	if len(m) != 1 || m[0].Kind != "user" || m[0].ClientID != "cid-1" {
		t.Fatalf("echo: %+v", m)
	}
	if len(f.sent) != 1 || f.sent[0] != "hi there" {
		t.Fatalf("sent %v", f.sent)
	}
}

func TestUploadThenSend(t *testing.T) {
	f, srv := newFake(t)
	api := testAPI(t, srv, nil)
	c := newConn(context.Background(), api, &recorder{})
	defer c.close()
	if err := c.authenticate(); err != nil {
		t.Fatal(err)
	}
	name, mimeType, data, err := OutgoingFile{Name: "../cat.png", Data: base64.StdEncoding.EncodeToString([]byte("pngbytes"))}.decode()
	if err != nil || name != "cat.png" || mimeType != "image/png" {
		t.Fatalf("decode: %q %q %v", name, mimeType, err)
	}
	id, err := api.upload(c.ctx, name, mimeType, data)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.send("", "cid-1", id); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	sum := sha256.Sum256([]byte("pngbytes"))
	want := base64.StdEncoding.EncodeToString(sum[:])
	if len(f.reserved) != 1 || f.reserved[0]["sha256"] != want || f.reserved[0]["byteSize"] != float64(8) || f.reserved[0]["filename"] != "cat.png" {
		t.Errorf("reservation: %+v", f.reserved)
	}
	if string(f.stored) != "pngbytes" || f.storedSum != want {
		t.Errorf("stored %q with checksum header %q", f.stored, f.storedSum)
	}
	if f.storedCookie != "" {
		t.Errorf("session cookie leaked to storage: %q", f.storedCookie)
	}
	if len(f.sentUploads) != 1 || f.sentUploads[0] != "up-1" {
		t.Errorf("message uploads: %v", f.sentUploads)
	}
	if _, _, _, err := (OutgoingFile{Name: "x", Data: "!!"}).decode(); err == nil {
		t.Error("bad base64 accepted")
	}
	if x, _, h := panelDock("right", 1440, 900); x != 1440-panelWidth-panelMargin || h < 480 {
		t.Errorf("panelDock right: x=%d h=%d", x, h)
	}
	if x, _, _ := panelDock("left", 1440, 900); x != panelMargin {
		t.Errorf("panelDock left: x=%d", x)
	}
}

func TestReactionsAndLinkPreview(t *testing.T) {
	var e historyEvent
	_ = json.Unmarshal([]byte(`{"id":"e9","message":{"role":"assistant","content":"https://x.test/a",
		"reactions":{"user":null,"instinct":"👀"},
		"linkPreview":{"url":"https://x.test/a","title":"A page","imageUrl":"http://insecure.test/i.png","place":{"name":"Sabha"}}}}`), &e)
	m, ok := toUIMessage(e)
	if !ok || m.Reaction != "👀" || m.MyReaction != "" || m.Link == nil || m.Link.Title != "A page" || m.Link.Place != "Sabha" {
		t.Fatalf("%+v link=%+v", m, m.Link)
	}
	if m.Link.Image != "" {
		t.Errorf("non-https preview image kept: %q", m.Link.Image)
	}
	if _, act := classify(`{"type":"chat.changed","chatId":"c1","reason":"message_reaction_changed","channel":"app"}`, "c1"); act != actSync {
		t.Errorf("unknown app change should sync, got %v", act)
	}
}

func TestPromptsDraftsThreadsAndLocation(t *testing.T) {
	parse := func(raw string) (UIMessage, bool) {
		var e historyEvent
		if err := json.Unmarshal([]byte(raw), &e); err != nil {
			t.Fatal(err)
		}
		return toUIMessage(e)
	}
	m, ok := parse(`{"id":"p1","interaction":{"title":"Send email","question":"Send this to Dana?","body":"Subject: hi","options":["Send","Edit"]}}`)
	if !ok || m.Kind != "prompt" || m.Content != "Send this to Dana?" || m.Who != "Send email" || m.Detail != "Subject: hi" || len(m.Options) != 2 {
		t.Errorf("prompt: %+v", m)
	}
	m, _ = parse(`{"id":"p2","interaction":{"title":"Pick","options":[{"label":"A"},{"label":"B"}]}}`)
	if m.Content != "Pick" || m.Who != "" || len(m.Options) != 2 || m.Options[1] != "B" {
		t.Errorf("object options: %+v", m)
	}
	m, ok = parse(`{"id":"a1","interactionResponse":{"approved":true}}`)
	if !ok || m.Kind != "answer" || m.Content != "Approved" {
		t.Errorf("answer: %+v", m)
	}
	if m, _ = parse(`{"id":"a2","interactionResponse":{"approved":false}}`); m.Content != "Declined" {
		t.Errorf("declined: %+v", m)
	}
	if _, ok = parse(`{"id":"a3","interactionResponse":{}}`); ok {
		t.Error("empty answer shown")
	}
	m, ok = parse(`{"id":"d1","draftField":{"label":"Email to Dana","content":"Hi Dana"}}`)
	if !ok || m.Kind != "draft" || m.Who != "Email to Dana" || m.Content != "Hi Dana" {
		t.Errorf("draft: %+v", m)
	}
	if m, _ = parse(`{"id":"t9","message":{"role":"user","content":"x","threadId":"t9","threadReplyCount":2}}`); m.Replies != 2 {
		t.Errorf("thread root count: %+v", m)
	}
	if m, _ = parse(`{"id":"t10","message":{"role":"user","content":"x","threadId":"t9","threadReplyCount":2}}`); m.Replies != 0 {
		t.Errorf("count shown on a non-root message: %+v", m)
	}
	m, ok = parse(`{"id":"m1","message":{"role":"user","content":"","location":{"lat":12.97,"lng":77.59},
		"threadId":"t1","threadTitle":"Bengaluru events","replyTo":{"preview":" earlier words "},
		"attachmentReactions":[{"attachmentIndex":0,"user":null,"instinct":"👀"}]}}`)
	if !ok || m.Link == nil || !strings.Contains(m.Link.URL, "12.970000,77.590000") || m.Thread != "Bengaluru events" || m.ReplyTo != "earlier words" || m.Reaction != "👀" {
		t.Errorf("message extras: %+v link=%+v", m, m.Link)
	}
}

func TestTopicsReactAndReply(t *testing.T) {
	f, srv := newFake(t)
	api := testAPI(t, srv, nil)
	c := newConn(context.Background(), api, &recorder{})
	defer c.close()
	if err := c.authenticate(); err != nil {
		t.Fatal(err)
	}
	fs, err := c.hostedFiles("")
	if err != nil || len(fs) != 1 || fs[0].Title != "Trip plan" || fs[0].At != 1797508592000 {
		t.Fatalf("files (non-https must be dropped): %+v %v", fs, err)
	}
	ts, err := c.topics("")
	if err != nil || len(ts) != 1 || ts[0].Title != "Jazz" || ts[0].Replies != 3 || ts[0].At != 1797508592000 {
		t.Fatalf("topics: %+v %v", ts, err)
	}
	if _, err := c.topics(" jazz "); err != nil {
		t.Fatal(err)
	}
	msgs, err := c.topicMessages("t1")
	if err != nil || len(msgs) != 2 || msgs[0].Content != "first" {
		t.Fatalf("topic messages not oldest first: %+v %v", msgs, err)
	}
	if err := c.sendWith("", "cid-r", map[string]any{"reaction": map[string]any{"targetEventId": "e1", "emoji": "👍"}}); err != nil {
		t.Fatal(err)
	}
	if err := c.sendWith("what time?", "cid-q", map[string]any{"replyToEventId": "e2"}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.topicQueries) != 2 || f.topicQueries[1] != "jazz" {
		t.Errorf("topic queries: %q", f.topicQueries)
	}
	if len(f.inputs) != 2 {
		t.Fatalf("inputs: %v", f.inputs)
	}
	r, _ := f.inputs[0]["reaction"].(map[string]any)
	if _, has := f.inputs[0]["clientMessageId"]; has {
		t.Error("reaction sent with a client id")
	}
	if r["targetEventId"] != "e1" || r["emoji"] != "👍" {
		t.Errorf("reaction input: %v", f.inputs[0])
	}
	if f.inputs[1]["replyToEventId"] != "e2" || f.inputs[1]["message"] != "what time?" {
		t.Errorf("reply input: %v", f.inputs[1])
	}
}

func TestChangesFeedAndDraftEdit(t *testing.T) {
	_, srv := newFake(t)
	api := testAPI(t, srv, nil)
	rec := &recorder{}
	c := newConn(context.Background(), api, rec)
	defer c.close()
	if err := c.authenticate(); err != nil {
		t.Fatal(err)
	}
	c.seen["gone"], c.seen["edited"] = true, true
	c.changeCursor = "cc-1"
	c.applyChanges()
	rec.mu.Lock()
	if len(rec.changed) != 1 || len(rec.changed[0].Removed) != 1 || rec.changed[0].Removed[0] != "gone" ||
		len(rec.changed[0].Updated) != 1 || rec.changed[0].Updated[0].Content != "new words" {
		t.Errorf("changes: %+v", rec.changed)
	}
	rec.mu.Unlock()
	if c.changeCursor != "cc-2" {
		t.Errorf("cursor not advanced: %q", c.changeCursor)
	}
	c.applyChanges() // nothing new: no second event
	rec.mu.Lock()
	if len(rec.changed) != 1 {
		t.Errorf("empty change set was emitted")
	}
	rec.mu.Unlock()
	if v, err := c.updateDraft("d1", "my version"); err != nil || v != "my version" {
		t.Errorf("draft edit: %q %v", v, err)
	}
	var e historyEvent
	_ = json.Unmarshal([]byte(`{"id":"k1","connectorCard":{"kind":"connect","connector":"Google Calendar","title":"Connect your calendar"}}`), &e)
	if m, ok := toUIMessage(e); !ok || m.Kind != "connector" || m.Content != "Connect your calendar" || m.Who != "Google Calendar" {
		t.Errorf("connector card: %+v", m)
	}
	_ = json.Unmarshal([]byte(`{"id":"d2","draftField":{"label":"Email","content":"theirs","userValue":"mine"}}`), &e)
	if m, _ := toUIMessage(e); m.Content != "mine" {
		t.Errorf("edited draft shows %q", m.Content)
	}
}

func TestQueuedSend(t *testing.T) {
	_, srv := newFake(t)
	api := testAPI(t, srv, nil)
	c := newConn(context.Background(), api, &recorder{})
	defer c.close()
	if err := c.authenticate(); err != nil {
		t.Fatal(err)
	}
	if q, err := c.sendQueued("while busy", "cid-b", nil); err != nil || !q {
		t.Errorf("busy send: queued=%v err=%v", q, err)
	}
	if q, err := c.sendQueued("normal", "cid-n", nil); err != nil || q {
		t.Errorf("normal send: queued=%v err=%v", q, err)
	}
}

func TestAudit2Extras(t *testing.T) {
	f, srv := newFake(t)
	api := testAPI(t, srv, nil)
	c := newConn(context.Background(), api, &recorder{})
	defer c.close()
	if err := c.authenticate(); err != nil {
		t.Fatal(err)
	}
	// A voice note carries its length; a video carries a still frame.
	if _, err := api.uploadWith(c.ctx, "note.m4a", "audio/mp4", []byte("audio"), uploadOpts{DurationMs: 4200, Waveform: "AAEC", Poster: []byte("jpegbytes")}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	last := f.reserved[len(f.reserved)-1]
	if last["durationMs"] != float64(4200) || last["waveform"] != "AAEC" {
		t.Errorf("duration not sent: %v", last)
	}
	f.mu.Unlock()
	// A video has no waveform, so its length is not sent.
	if _, err := api.uploadWith(c.ctx, "c.mp4", "video/mp4", []byte("video"), uploadOpts{DurationMs: 2000}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	if v := f.reserved[len(f.reserved)-1]; v["durationMs"] != nil {
		t.Errorf("video length sent: %v", v)
	}
	f.mu.Unlock()
	if p, err := c.linkPreview("https://x.test/a"); err != nil || p == nil || p.Title != "A page" || p.Image == "" {
		t.Errorf("link preview: %+v %v", p, err)
	}
	if err := c.sendWith("", "cid-loc", map[string]any{"location": map[string]any{"lat": 12.97, "lng": 77.59}}); err != nil {
		t.Fatal(err)
	}
	var e historyEvent
	_ = json.Unmarshal([]byte(`{"id":"m7","message":{"role":"user","content":"two pics",
		"attachments":[{"kind":"image","filename":"a.png"},{"kind":"voice","filename":"n.m4a","waveform":"AAEC","durationMs":4200}],
		"attachmentReactions":[{"attachmentIndex":1,"user":null,"instinct":"👀"},{"attachmentIndex":9,"user":"👍","instinct":null}],
		"replyTo":{"eventId":"m3","attachmentIndex":0,"preview":""}}}`), &e)
	m, ok := toUIMessage(e)
	if !ok || len(m.Files) != 2 || m.Files[1].Reaction != "👀" || m.Files[0].Reaction != "" || m.Files[1].Waveform != "AAEC" || m.Files[1].Kind != "audio" {
		t.Errorf("per-attachment data: %+v", m.Files)
	}
	if m.MyReaction != "👍" || m.ReplyToID != "m3" || m.ReplyTo != "Attachment" {
		t.Errorf("fallbacks: my=%q replyTo=%q id=%q", m.MyReaction, m.ReplyTo, m.ReplyToID)
	}
}

func TestFailedTurnReasons(t *testing.T) {
	for _, r := range []string{"chat_send_refused", "chat_send_exhausted", "desktop_chat_failed", "desktop_chat_no_response"} {
		for _, ch := range []string{"app", "internal", ""} {
			_, act := classify(`{"type":"chat.changed","chatId":"c1","reason":"`+r+`","channel":"`+ch+`"}`, "c1")
			if act != actFailed {
				t.Errorf("%s on %q: got %v", r, ch, act)
			}
		}
	}
}

func TestCardReactionsAndFailedUpload(t *testing.T) {
	var e historyEvent
	_ = json.Unmarshal([]byte(`{"id":"d1","draftField":{"label":"Email","content":"Hi","reactions":{"user":"👍","instinct":null}}}`), &e)
	if m, ok := toUIMessage(e); !ok || m.MyReaction != "👍" {
		t.Errorf("draft reaction: %+v", m)
	}
	e = historyEvent{}
	_ = json.Unmarshal([]byte(`{"id":"m9","message":{"role":"user","content":"x","attachments":[{"kind":"image","filename":"a.png","uploadFailureCode":"too_large"}]}}`), &e)
	if m, ok := toUIMessage(e); !ok || len(m.Files) != 1 || !m.Files[0].Failed {
		t.Errorf("failed upload: %+v", m.Files)
	}
}

func TestPlanPrompt(t *testing.T) {
	var e historyEvent
	_ = json.Unmarshal([]byte(`{"id":"i1","interaction":{"title":"Approve plan","question":"Run this on your Mac?","interactionType":"plan_approval","deviceName":"Work Mac","plan":"1. Open Mail\n2. Send the draft"}}`), &e)
	m, ok := toUIMessage(e)
	if !ok || !strings.Contains(m.Detail, "Send the draft") || !strings.Contains(m.Who, "Work Mac") || len(m.Options) != 2 {
		t.Errorf("plan prompt: %+v", m)
	}
}

func TestStepDetailAndDraftNote(t *testing.T) {
	var e historyEvent
	_ = json.Unmarshal([]byte(`{"id":"t1","toolInvocation":{"toolName":"web_search","arguments":"{\"query\":\"jazz bengaluru\",\"n\":3}"}}`), &e)
	if m, ok := toUIMessage(e); !ok || m.Detail != "n: 3\nquery: jazz bengaluru" {
		t.Errorf("step detail: %q", m.Detail)
	}
	e = historyEvent{}
	_ = json.Unmarshal([]byte(`{"id":"m1","message":{"role":"user","content":"send it","sentDraftEdits":[{"label":"Email to Dana"}]}}`), &e)
	if m, ok := toUIMessage(e); !ok || m.Note != "Sent with your edits to Email to Dana" {
		t.Errorf("draft note: %q", m.Note)
	}
}

// A missing session is "go sign in" (the UI waits); a locked keychain is not.
func TestImportHintWaitable(t *testing.T) {
	if _, ok := importHint(nil); !ok {
		t.Error("no errors: want waitable")
	}
	if _, ok := importHint([]error{errors.New("chrome: keychain locked")}); ok {
		t.Error("keychain error: want not waitable")
	}
	if _, ok := importHint([]error{errors.New("edge: v20 App-Bound")}); ok {
		t.Error("app-bound error: want not waitable")
	}
}

// Only a session that is really gone may send the user back to Connect; being
// offline, or Instinct being down, is worth another try.
func TestResumeErrorRetryable(t *testing.T) {
	f, srv := newFake(t)
	attempt := func() error {
		return resumeError(newConn(context.Background(), testAPI(t, srv, nil), &recorder{}).authenticate())
	}

	if err := attempt(); err != nil {
		t.Fatalf("healthy server: %v", err)
	}

	f.mu.Lock()
	f.expired = true
	f.mu.Unlock()
	if err := attempt(); !errors.Is(err, ErrAuth) || strings.HasPrefix(err.Error(), retryPrefix) {
		t.Errorf("expired session: %v", err)
	}

	srv.Close()
	if err := attempt(); err == nil || !strings.HasPrefix(err.Error(), retryPrefix+"can't reach Instinct") {
		t.Errorf("no network: %v", err)
	}

	if err := resumeError(ErrBlocked); !errors.Is(err, ErrBlocked) || !strings.HasPrefix(err.Error(), retryPrefix) {
		t.Errorf("blocked: %v", err)
	}
	if err := resumeError(context.Canceled); err != context.Canceled {
		t.Errorf("superseded connect: %v", err)
	}
}
