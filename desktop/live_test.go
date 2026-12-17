package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"testing"
	"time"
)

// TestLiveSmoke checks the real API, read-only: auth, history, catch-up and a
// few seconds of the event stream. It never sends a message.
//
//	INSTINCT_LIVE=1 INSTINCT_COOKIE='<__Host-instinct_session value or Cookie header>' go test -run Live -v
//
// INSTINCT_SESSION_FILE may instead point at the CLI client's secrets/session.json.
func TestLiveSmoke(t *testing.T) {
	if os.Getenv("INSTINCT_LIVE") == "" {
		t.Skip("set INSTINCT_LIVE=1 to run against the real API")
	}
	cookies := parseCookieInput(os.Getenv("INSTINCT_COOKIE"))
	if f := os.Getenv("INSTINCT_SESSION_FILE"); cookies == nil && f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			Cookies []struct{ Name, Value string } `json:"cookies"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		cookies = map[string]string{}
		for _, c := range s.Cookies {
			cookies[c.Name] = c.Value
		}
	}
	if cookies == nil {
		t.Fatal("no cookie: set INSTINCT_COOKIE or INSTINCT_SESSION_FILE")
	}
	api, err := newAPIClient(cookies, func(map[string]string) { t.Log("server rotated the session cookie") })
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	c := newConn(context.Background(), api, rec)
	defer c.close()
	if err := c.authenticate(); err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	t.Logf("signed in as %q, chat %s", c.user, c.chatID)
	msgs, more, err := c.loadRecent()
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	t.Logf("history: %d messages, older=%v", len(msgs), more)
	read, lastRead := 0, int64(0)
	for _, m := range msgs {
		if m.ReadAt > 0 {
			read++
			lastRead = m.ReadAt
		}
	}
	c.applyChanges() // read-only: the feed of edits and deletions
	t.Logf("changes feed cursor set: %v", c.changeCursor != "")
	t.Logf("read receipts: %d of your messages marked read, latest at %s", read, time.UnixMilli(lastRead).Format(time.Kitchen))
	if more {
		older, _, err := c.loadOlder()
		if err != nil {
			t.Fatalf("older: %v", err)
		}
		t.Logf("older page: %d messages", len(older))
	}
	if err := c.catchUp(); err != nil {
		t.Fatalf("catch-up: %v", err)
	}
	go c.run()
	waitFor(t, "stream to go live", func() bool {
		st, _, _ := rec.snapshot()
		for _, s := range st {
			if s == "live" {
				return true
			}
		}
		return false
	})
	time.Sleep(3 * time.Second)
	st, _, _ := rec.snapshot()
	t.Logf("statuses: %v", st)
}

// TestLiveSend sends ONE real message and waits for Instinct's reply through
// the event stream. Opt-in only:
//
//	INSTINCT_LIVE_SEND=1 INSTINCT_COOKIE='…' go test -run LiveSend -v
func TestLiveSend(t *testing.T) {
	if os.Getenv("INSTINCT_LIVE_SEND") == "" {
		t.Skip("set INSTINCT_LIVE_SEND=1 to send a real message")
	}
	cookies := parseCookieInput(os.Getenv("INSTINCT_COOKIE"))
	if f := os.Getenv("INSTINCT_SESSION_FILE"); cookies == nil && f != "" {
		b, _ := os.ReadFile(f)
		var s struct {
			Cookies []struct{ Name, Value string } `json:"cookies"`
		}
		_ = json.Unmarshal(b, &s)
		cookies = map[string]string{}
		for _, c := range s.Cookies {
			cookies[c.Name] = c.Value
		}
	}
	api, err := newAPIClient(cookies, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	c := newConn(context.Background(), api, rec)
	defer c.close()
	if err := c.authenticate(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.loadRecent(); err != nil {
		t.Fatal(err)
	}
	go c.run()
	waitFor(t, "stream live", func() bool { st, _, _ := rec.snapshot(); return len(st) > 0 && st[len(st)-1] == "live" })
	cid := randHex(16)
	if err := c.send("test from Instinct Desktop", cid); err != nil {
		t.Fatalf("send: %v", err)
	}
	deadline := time.Now().Add(90 * time.Second)
	var echoed, replied bool
	for time.Now().Before(deadline) && !(echoed && replied) {
		_, msgs, _ := rec.snapshot()
		for _, m := range msgs {
			if m.Kind == "user" && m.ClientID == cid {
				echoed = true
			}
			if echoed && m.Kind == "assistant" {
				replied = true
				t.Logf("reply from %s: %.120s", m.Who, m.Content)
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	_, _, acts := rec.snapshot()
	t.Logf("echo=%v reply=%v activity events=%d", echoed, replied, len(acts))
	if !echoed || !replied {
		t.Fatal("didn't see the echo and a reply within 90s")
	}
}

// TestLiveUpload reserves an upload and sends a tiny PNG to storage. It does
// NOT post a message; the upload is simply never attached to anything.
//
//	INSTINCT_LIVE_UPLOAD=1 INSTINCT_COOKIE='…' go test -run LiveUpload -v
func TestLiveUpload(t *testing.T) {
	if os.Getenv("INSTINCT_LIVE_UPLOAD") == "" {
		t.Skip("set INSTINCT_LIVE_UPLOAD=1 to upload a test image to the real API")
	}
	cookies := parseCookieInput(os.Getenv("INSTINCT_COOKIE"))
	if f := os.Getenv("INSTINCT_SESSION_FILE"); cookies == nil && f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			Cookies []struct{ Name, Value string } `json:"cookies"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		cookies = map[string]string{}
		for _, c := range s.Cookies {
			cookies[c.Name] = c.Value
		}
	}
	if cookies == nil {
		t.Fatal("no cookie: set INSTINCT_COOKIE or INSTINCT_SESSION_FILE")
	}
	api, err := newAPIClient(cookies, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 1x1 transparent PNG.
	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==")
	id, err := api.upload(context.Background(), "desktop-test.png", "image/png", png)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("uploaded, id prefix %.10s…", id)
}

// TestLiveSendImage posts one message with a picture attached and waits for
// it to come back in history with its attachment.
//
//	INSTINCT_LIVE_IMAGE=/path/to.png INSTINCT_LIVE_TEXT='…' INSTINCT_COOKIE='…' go test -run LiveSendImage -v
func TestLiveSendImage(t *testing.T) {
	path := os.Getenv("INSTINCT_LIVE_IMAGE")
	if path == "" {
		t.Skip("set INSTINCT_LIVE_IMAGE to a picture to send it to the real chat")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cookies := parseCookieInput(os.Getenv("INSTINCT_COOKIE"))
	if f := os.Getenv("INSTINCT_SESSION_FILE"); cookies == nil && f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			Cookies []struct{ Name, Value string } `json:"cookies"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		cookies = map[string]string{}
		for _, c := range s.Cookies {
			cookies[c.Name] = c.Value
		}
	}
	if cookies == nil {
		t.Fatal("no cookie: set INSTINCT_COOKIE or INSTINCT_SESSION_FILE")
	}
	api, err := newAPIClient(cookies, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := newConn(context.Background(), api, &recorder{})
	defer c.close()
	if err := c.authenticate(); err != nil {
		t.Fatal(err)
	}
	id, err := api.upload(c.ctx, "picture.png", "image/png", data)
	if err != nil {
		t.Fatal(err)
	}
	cid := randHex(16)
	if err := c.send(os.Getenv("INSTINCT_LIVE_TEXT"), cid, id); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(60 * time.Second)
	var mine, reply bool
	for time.Now().Before(deadline) && !(mine && reply) {
		time.Sleep(3 * time.Second)
		msgs, _, err := c.loadRecent()
		if err != nil {
			t.Fatal(err)
		}
		seen := false
		for _, m := range msgs {
			if m.ClientID == cid {
				seen = true
				if !mine {
					mine = true
					for _, f := range m.Files {
						u, _ := url.Parse(f.URL)
						p, _ := url.Parse(f.Preview)
						t.Logf("my attachment: kind=%s name=%q mime=%s %dx%d size=%d urlHost=%s previewHost=%s", f.Kind, f.Name, f.Mime, f.Width, f.Height, f.Size, u.Host, p.Host)
					}
					if len(m.Files) == 0 {
						t.Error("message came back without its attachment")
					}
				}
			} else if seen && m.Kind == "assistant" && !reply {
				reply = true
				t.Logf("reply: %.200s", m.Content)
			}
		}
	}
	if !mine || !reply {
		t.Fatalf("mine=%v reply=%v", mine, reply)
	}
}

// TestLiveReact puts an emoji on Instinct's latest message and checks it shows
// up in history. It changes the real conversation, so it needs its own switch.
func TestLiveReact(t *testing.T) {
	emoji := os.Getenv("INSTINCT_LIVE_REACT")
	if emoji == "" {
		t.Skip("set INSTINCT_LIVE_REACT to an emoji to run")
	}
	c := liveConn(t)
	msgs, _, err := c.loadRecent()
	if err != nil {
		t.Fatal(err)
	}
	target := ""
	for _, m := range msgs {
		if m.Kind == "assistant" {
			target = m.ID
		}
	}
	if target == "" {
		t.Skip("no message from Instinct to react to")
	}
	if err := c.sendWith("", randHex(16), map[string]any{"reaction": map[string]any{"targetEventId": target, "emoji": emoji}}); err != nil {
		t.Fatalf("react: %v", err)
	}
	time.Sleep(3 * time.Second)
	c2 := liveConn(t)
	msgs, _, err = c2.loadRecent()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.ID == target {
			t.Logf("after reacting: mine=%q instinct=%q", m.MyReaction, m.Reaction)
			if m.MyReaction != emoji {
				t.Errorf("reaction not recorded")
			}
		}
	}
	ts, err := c2.topics("")
	if err != nil {
		t.Fatalf("topics: %v", err)
	}
	t.Logf("%d topics", len(ts))
	fs, ferr := c2.hostedFiles("")
	t.Logf("%d files, err=%v", len(fs), ferr)
	if len(ts) > 0 {
		tm, err := c2.topicMessages(ts[0].ID)
		t.Logf("topic %q: %d messages, err=%v", ts[0].Title, len(tm), err)
	}
}

func liveConn(t *testing.T) *conn {
	t.Helper()
	cookies := parseCookieInput(os.Getenv("INSTINCT_COOKIE"))
	if f := os.Getenv("INSTINCT_SESSION_FILE"); cookies == nil && f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			Cookies []struct{ Name, Value string } `json:"cookies"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		cookies = map[string]string{}
		for _, c := range s.Cookies {
			cookies[c.Name] = c.Value
		}
	}
	if cookies == nil {
		t.Skip("no session")
	}
	api, err := newAPIClient(cookies, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := newConn(context.Background(), api, &recorder{})
	t.Cleanup(c.close)
	if err := c.authenticate(); err != nil {
		t.Fatal(err)
	}
	return c
}

// TestLiveQueued sends two messages back to back; the second should be queued
// behind the first. It writes to the real conversation.
func TestLiveQueued(t *testing.T) {
	first, second := os.Getenv("INSTINCT_LIVE_FIRST"), os.Getenv("INSTINCT_LIVE_SECOND")
	if first == "" || second == "" {
		t.Skip("set INSTINCT_LIVE_FIRST and INSTINCT_LIVE_SECOND to run")
	}
	c := liveConn(t)
	q1, err := c.sendQueued(first, randHex(16), nil)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	cid := randHex(16)
	q2, err := c.sendQueued(second, cid, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("first queued=%v, second queued=%v", q1, q2)
	c2 := liveConn(t)
	msgs, _, err := c2.loadRecent()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.ClientID == cid {
			t.Logf("second message in history: id=%s queued=%v", m.ID, m.Queued)
		}
	}
}
