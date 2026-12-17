package main

import (
	"encoding/json"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"
)

// ---- SSE parsing --------------------------------------------------------------

// sseParser turns stream lines into complete event payloads, following the
// SSE rules: "data:" lines accumulate until a blank line; ":" lines are comments.
type sseParser struct {
	data []string
}

// feed takes one line (without its newline) and returns a payload when an
// event is complete.
func (p *sseParser) feed(line string) (payload string, ok bool) {
	line = strings.TrimSuffix(line, "\r")
	if line == "" {
		if len(p.data) == 0 {
			return "", false
		}
		payload = strings.Join(p.data, "\n")
		p.data = p.data[:0]
		return payload, true
	}
	if strings.HasPrefix(line, ":") {
		return "", false
	}
	field, value, _ := strings.Cut(line, ":")
	value = strings.TrimPrefix(value, " ")
	if field == "data" {
		p.data = append(p.data, value)
	}
	return "", false
}

// streamEvent is the union of the event shapes on the client-events stream.
type streamEvent struct {
	Type          string          `json:"type"`
	ChatID        string          `json:"chatId"`
	Reason        string          `json:"reason"`
	Channel       string          `json:"channel"`
	LatestEventID string          `json:"latestEventId"`
	State         string          `json:"state"`
	ExpiresInMs   float64         `json:"expiresInMs"`
	ReadAt        json.RawMessage `json:"readAt"`
}

type streamAction int

const (
	actIgnore   streamAction = iota
	actSync                  // new conversation events: fetch them
	actActivity              // typing / turn running changed
)

func classify(payload, chatID string) (streamEvent, streamAction) {
	var ev streamEvent
	if json.Unmarshal([]byte(payload), &ev) != nil {
		return ev, actIgnore
	}
	if ev.ChatID != "" && chatID != "" && ev.ChatID != chatID {
		return ev, actIgnore
	}
	switch ev.Type {
	case "chat.changed":
		if ev.Reason == "chat_event_created" && ev.Channel == "app" {
			return ev, actSync
		}
		// Behind-the-scenes work (thinking, tool calls): its content is not
		// ours to show, but each one is a sign Instinct is still on the job.
		if ev.Reason == "chat_event_created" && ev.Channel == "internal" {
			return ev, actActivity
		}
		// Instinct has read what we sent.
		if ev.Reason == "message_read" && ev.Channel == "app" {
			return ev, actActivity
		}
	case "chat.typing", "chat.run":
		return ev, actActivity
	}
	return ev, actIgnore
}

// Activity tells the UI whether Instinct is working on a reply.
type Activity struct {
	Kind   string `json:"kind"` // "typing", "run", "step" or "read"
	Active bool   `json:"active"`
	TTLMs  int64  `json:"ttlMs"`
	At     int64  `json:"at,omitempty"` // for "read": when, unix ms
}

// parseTime reads a timestamp the API may send as unix seconds, unix
// milliseconds or an RFC 3339 string. It returns unix ms, or 0.
func parseTime(raw json.RawMessage) int64 {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if s == "" || s == "null" {
		return 0
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		if f <= 0 {
			return 0
		}
		if f < 1e11 { // seconds
			return int64(f * 1000)
		}
		return int64(f)
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UnixMilli()
	}
	return 0
}

func activityOf(ev streamEvent) Activity {
	if ev.Type == "chat.changed" && ev.Reason == "message_read" {
		at := parseTime(ev.ReadAt)
		if at == 0 {
			at = time.Now().UnixMilli()
		}
		return Activity{Kind: "read", Active: true, At: at}
	}
	if ev.Type == "chat.changed" { // an internal step, see classify
		return Activity{Kind: "step", Active: true, TTLMs: 20_000}
	}
	kind := "typing"
	if ev.Type == "chat.run" {
		kind = "run"
	}
	ttl := int64(ev.ExpiresInMs)
	if ttl <= 0 || ttl > 120_000 {
		ttl = 30_000
	}
	return Activity{Kind: kind, Active: ev.State == "started", TTLMs: ttl}
}

// ---- reconnect backoff ---------------------------------------------------------

// backoff returns the wait before reconnect attempt n (1-based): exponential
// from 1s, capped at 60s, with ±20% jitter.
func backoff(n int) time.Duration {
	if n < 1 {
		n = 1
	}
	d := time.Second
	for i := 1; i < n && d < 60*time.Second; i++ {
		d *= 2
	}
	if d > 60*time.Second {
		d = 60 * time.Second
	}
	j := 0.8 + rand.Float64()*0.4
	return time.Duration(float64(d) * j)
}

// ---- history events -> UI messages ----------------------------------------------

type historyEvent struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	CreatedAt int64  `json:"createdAt"`
	Message   *struct {
		Role            string          `json:"role"`
		Content         string          `json:"content"`
		ClientMessageID string          `json:"clientMessageId"`
		ReadAt          json.RawMessage `json:"readAt"`
		Origin          *struct {
			AgentDisplayName string `json:"agentDisplayName"`
		} `json:"origin"`
		Attachments []struct {
			Kind       string `json:"kind"`
			Filename   string `json:"filename"`
			MimeType   string `json:"mimeType"`
			ByteSize   int64  `json:"byteSize"`
			Width      int    `json:"width"`
			Height     int    `json:"height"`
			SignedURL  string `json:"signedUrl"`
			ThumbURL   string `json:"thumbUrl"`
			ScreenURL  string `json:"screenUrl"`
			DurationMs int64  `json:"durationMs"`
		} `json:"attachments"`
	} `json:"message"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	ToolInvocation *struct {
		ToolName string `json:"toolName"`
	} `json:"toolInvocation"`
}

// UIMessage is what the frontend renders.
type UIMessage struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"` // user | assistant | tool | error
	Who      string   `json:"who,omitempty"`
	Content  string   `json:"content"`
	At       int64    `json:"at"` // unix ms
	ClientID string   `json:"clientId,omitempty"`
	Files    []UIFile `json:"files,omitempty"`
	ReadAt   int64    `json:"readAt,omitempty"` // unix ms; when Instinct read a message of ours
}

// UIFile is an attachment on a message. URLs are short-lived signed links.
type UIFile struct {
	Kind       string `json:"kind"` // image | audio | video | file
	Name       string `json:"name"`
	Mime       string `json:"mime,omitempty"`
	Size       int64  `json:"size,omitempty"`
	URL        string `json:"url,omitempty"`     // full file
	Preview    string `json:"preview,omitempty"` // screen-sized image, when there is one
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

func fileKind(kind, mimeType string) string {
	k, m := strings.ToLower(kind), strings.ToLower(mimeType)
	for _, want := range []string{"image", "audio", "video"} {
		if strings.HasPrefix(m, want+"/") || strings.Contains(k, want) {
			return want
		}
	}
	if strings.Contains(k, "voice") {
		return "audio"
	}
	return "file"
}

const historyEventFields = `
	id type createdAt
	message {
		role content clientMessageId readAt
		origin { agentDisplayName }
		attachments { kind filename mimeType byteSize width height signedUrl thumbUrl screenUrl durationMs }
	}
	error { message }
	toolInvocation { toolName }`

func toUIMessage(e historyEvent) (UIMessage, bool) {
	m := UIMessage{ID: e.ID, At: e.CreatedAt * 1000}
	switch {
	case e.Message != nil:
		content := strings.TrimSpace(e.Message.Content)
		for _, a := range e.Message.Attachments {
			name := a.Filename
			kind := fileKind(a.Kind, a.MimeType)
			if name == "" {
				name = kind
			}
			preview := a.ScreenURL
			if preview == "" {
				preview = a.ThumbURL
			}
			m.Files = append(m.Files, UIFile{
				Kind: kind, Name: name, Mime: a.MimeType, Size: a.ByteSize, URL: a.SignedURL, Preview: preview,
				Width: a.Width, Height: a.Height, DurationMs: a.DurationMs,
			})
		}
		if content == "" && len(m.Files) == 0 {
			return m, false
		}
		m.Content = content
		switch strings.ToLower(e.Message.Role) {
		case "user", "human":
			m.Kind = "user"
			m.ClientID = e.Message.ClientMessageID
			m.ReadAt = parseTime(e.Message.ReadAt)
		default:
			m.Kind = "assistant"
			m.Who = "Instinct"
			if e.Message.Origin != nil && e.Message.Origin.AgentDisplayName != "" {
				m.Who = e.Message.Origin.AgentDisplayName
			}
		}
		return m, true
	case e.Error != nil && e.Error.Message != "":
		m.Kind, m.Content = "error", e.Error.Message
		return m, true
	case e.ToolInvocation != nil && e.ToolInvocation.ToolName != "":
		m.Kind, m.Content = "tool", e.ToolInvocation.ToolName
		return m, true
	}
	return m, false
}

// ---- pasted cookies ---------------------------------------------------------------

// parseCookieInput accepts a Cookie header ("Cookie: a=b; c=d"), a list of
// pairs, or the bare value of the session cookie. Only the cookies we forward
// are kept.
func parseCookieInput(raw string) map[string]string {
	s := strings.TrimSpace(raw)
	if len(s) > 7 && strings.EqualFold(s[:7], "cookie:") {
		s = strings.TrimSpace(s[7:])
	}
	out := map[string]string{}
	for _, part := range strings.Split(s, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		for _, n := range forwardedCookies {
			if k == n {
				out[n] = strings.Trim(strings.TrimSpace(v), `"`)
			}
		}
	}
	if out[sessionCookie] != "" {
		return out
	}
	// A bare value: one token, no separators.
	if s != "" && !strings.ContainsAny(s, "; \t\n") {
		return map[string]string{sessionCookie: strings.Trim(s, `"`)}
	}
	return nil
}
