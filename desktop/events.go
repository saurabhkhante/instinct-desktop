package main

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sort"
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
	Icon          string          `json:"icon"` // chat.run "working": the kind of work, e.g. "search"
}

type streamAction int

const (
	actIgnore   streamAction = iota
	actSync                  // new conversation events: fetch them
	actActivity              // typing / turn running changed
	actFailed                // a turn ended badly: sync and clear the status line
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
		// A send that Instinct gave up on, or a desktop task that failed or
		// went unanswered: stop saying it is working and fetch what it left.
		switch ev.Reason {
		case "chat_send_refused", "chat_send_exhausted", "desktop_chat_failed", "desktop_chat_no_response":
			return ev, actFailed
		}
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
		// Anything else that changed the conversation (a reaction, an edit):
		// a sync is cheap and also refreshes reactions and read state.
		if ev.Reason != "chat_wake_changed" && ev.Channel == "app" {
			return ev, actSync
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
	At     int64  `json:"at,omitempty"`    // for "read": when, unix ms
	Doing  string `json:"doing,omitempty"` // for "run": what kind of work, as Instinct names it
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
	if kind == "run" {
		// "started" and "working" both mean a reply is under way; only "stopped" ends it.
		a := Activity{Kind: kind, Active: ev.State != "stopped", TTLMs: ttl}
		if ev.State == "working" {
			a.Doing = ev.Icon
		}
		return a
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
		Reactions       *struct {
			User     string `json:"user"`
			Instinct string `json:"instinct"`
		} `json:"reactions"`
		ThreadID         string `json:"threadId"`
		ThreadTitle      string `json:"threadTitle"`
		ThreadReplyCount int    `json:"threadReplyCount"`
		ReplyTo          *struct {
			Preview         string `json:"preview"`
			FromAgent       bool   `json:"fromAgent"`
			EventID         string `json:"eventId"`
			AttachmentIndex *int   `json:"attachmentIndex"`
		} `json:"replyTo"`
		Location *struct {
			Lat float64 `json:"lat"`
			Lng float64 `json:"lng"`
		} `json:"location"`
		SentDraftEdits []struct {
			Label string `json:"label"`
		} `json:"sentDraftEdits"`
		AttachmentReactions []struct {
			AttachmentIndex int    `json:"attachmentIndex"`
			User            string `json:"user"`
			Instinct        string `json:"instinct"`
		} `json:"attachmentReactions"`
		LinkPreview *struct {
			URL         string `json:"url"`
			Title       string `json:"title"`
			Description string `json:"description"`
			ImageURL    string `json:"imageUrl"`
			Place       *struct {
				Name string `json:"name"`
			} `json:"place"`
		} `json:"linkPreview"`
		Origin *struct {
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
			Waveform   string `json:"waveform"`
			Thumbhash  string `json:"thumbhash"`
			FailCode   string `json:"uploadFailureCode"`
		} `json:"attachments"`
	} `json:"message"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	ToolInvocation *struct {
		ToolName  string          `json:"toolName"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"toolInvocation"`
	// Instinct asking for a decision, and the answer it got.
	Interaction *struct {
		Title         string          `json:"title"`
		Body          string          `json:"body"`
		Question      string          `json:"question"`
		Options       json.RawMessage `json:"options"`
		ActionSummary string          `json:"actionSummary"`
		Type          string          `json:"interactionType"`
		TargetMode    string          `json:"targetMode"`
		DeviceName    string          `json:"deviceName"`
		Plan          string          `json:"plan"`
	} `json:"interaction"`
	InteractionResponse *struct {
		Approved  *bool           `json:"approved"`
		Selected  json.RawMessage `json:"selected"`
		Text      string          `json:"text"`
		Summary   string          `json:"summary"`
		Dismissed bool            `json:"dismissed"`
	} `json:"interactionResponse"`
	// Something Instinct drafted for us (an email, a message).
	DraftField *struct {
		Label     string         `json:"label"`
		Content   string         `json:"content"`
		UserValue string         `json:"userValue"` // our own edit of the draft, if any
		Reactions *cardReactions `json:"reactions"`
	} `json:"draftField"`
	// A card asking us to connect a service (calendar, mail and so on).
	ConnectorCard *struct {
		Kind      string         `json:"kind"`
		Connector string         `json:"connector"`
		Title     string         `json:"title"`
		Reactions *cardReactions `json:"reactions"`
	} `json:"connectorCard"`
}

// toolArgs turns what a step was asked to do into a few readable lines.
func toolArgs(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil { // sometimes JSON inside a string
		raw = json.RawMessage(s)
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil {
		return truncate([]byte(strings.TrimSpace(string(raw))), 400)
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		v := obj[k]
		text, ok := v.(string)
		if !ok {
			j, _ := json.Marshal(v)
			text = string(j)
		}
		if text = strings.TrimSpace(text); text == "" {
			continue
		}
		fmt.Fprintf(&b, "%s: %s\n", k, truncate([]byte(text), 200))
	}
	return strings.TrimSpace(b.String())
}

// cardReactions are the emoji on a draft or a connector card.
type cardReactions struct {
	User     string `json:"user"`
	Instinct string `json:"instinct"`
}

// stringList reads a JSON value that may be a list of strings, a list of
// objects with a label, a single string, or missing.
func stringList(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var ss []string
	if json.Unmarshal(raw, &ss) == nil {
		return ss
	}
	ss = nil // a failed decode can leave blanks behind
	var objs []map[string]any
	if json.Unmarshal(raw, &objs) == nil {
		for _, o := range objs {
			for _, k := range []string{"label", "title", "text", "name", "value", "id"} {
				if v, ok := o[k].(string); ok && v != "" {
					ss = append(ss, v)
					break
				}
			}
		}
		return ss
	}
	var one string
	if json.Unmarshal(raw, &one) == nil && one != "" {
		return []string{one}
	}
	return nil
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

// UIMessage is what the frontend renders.
type UIMessage struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"` // user | assistant | tool | error
	Who        string   `json:"who,omitempty"`
	Content    string   `json:"content"`
	At         int64    `json:"at"` // unix ms
	ClientID   string   `json:"clientId,omitempty"`
	Files      []UIFile `json:"files,omitempty"`
	ReadAt     int64    `json:"readAt,omitempty"`     // unix ms; when Instinct read a message of ours
	Reaction   string   `json:"reaction,omitempty"`   // Instinct's emoji reaction to this message
	MyReaction string   `json:"myReaction,omitempty"` // ours
	Link       *UILink  `json:"link,omitempty"`
	Thread     string   `json:"thread,omitempty"` // topic Instinct filed this under
	ThreadID   string   `json:"threadId,omitempty"`
	Queued     bool     `json:"queued,omitempty"`    // sent, but Instinct has not picked it up yet
	Replies    int      `json:"replies,omitempty"`   // on the message that starts a thread: how many messages it holds
	ReplyTo    string   `json:"replyTo,omitempty"`   // preview of the message this answers
	ReplyToID  string   `json:"replyToId,omitempty"` // that message's id, to jump to it
	Detail     string   `json:"detail,omitempty"`    // prompt: the longer explanation
	Note       string   `json:"note,omitempty"`      // a small remark under the bubble
	Options    []string `json:"options,omitempty"`   // prompt: the choices offered
}

// UILink is the preview Instinct attached to a message that shares a link.
type UILink struct {
	URL         string `json:"url"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Image       string `json:"image,omitempty"`
	Place       string `json:"place,omitempty"`
}

// UIPatch updates details of a message already on screen.
type UIPatch struct {
	ID         string `json:"id"`
	ReadAt     int64  `json:"readAt,omitempty"`
	Reaction   string `json:"reaction,omitempty"`
	MyReaction string `json:"myReaction,omitempty"`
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
	Waveform   string `json:"waveform,omitempty"`   // voice note: its loudness over time, as sent
	Failed     bool   `json:"failed,omitempty"`     // Instinct could not take this upload
	Thumbhash  string `json:"thumbhash,omitempty"`  // a tiny blurred stand-in for a picture, base64
	Reaction   string `json:"reaction,omitempty"`   // Instinct's emoji on this one attachment
	MyReaction string `json:"myReaction,omitempty"` // ours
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
		reactions { user instinct }
		linkPreview { url title description imageUrl place { name } }
		threadId threadTitle threadReplyCount replyTo { preview fromAgent eventId attachmentIndex } location { lat lng }
		attachmentReactions { attachmentIndex user instinct }
		sentDraftEdits { label }
		origin { agentDisplayName }
		attachments { kind filename mimeType byteSize width height signedUrl thumbUrl screenUrl durationMs waveform thumbhash uploadFailureCode }
	}
	error { message }
	toolInvocation { toolName arguments }
	interaction { title body question options actionSummary interactionType targetMode deviceName plan }
	interactionResponse { approved selected text summary dismissed }
	draftField { label content userValue reactions { user instinct } }
	connectorCard { kind connector title reactions { user instinct } }`

func toUIMessage(e historyEvent) (UIMessage, bool) {
	m, ok := toUIMessageBase(e)
	if !ok {
		return m, false
	}
	if e.Message != nil {
		labels := []string{}
		for _, d := range e.Message.SentDraftEdits {
			if l := strings.TrimSpace(d.Label); l != "" {
				labels = append(labels, l)
			}
		}
		if len(labels) > 0 {
			m.Note = "Sent with your edits to " + strings.Join(labels, ", ")
		} else if len(e.Message.SentDraftEdits) > 0 {
			m.Note = "Sent with your edits"
		}
	}
	if d := e.DraftField; d != nil && d.Reactions != nil {
		m.Reaction, m.MyReaction = d.Reactions.Instinct, d.Reactions.User
	}
	if c := e.ConnectorCard; c != nil && c.Reactions != nil {
		m.Reaction, m.MyReaction = c.Reactions.Instinct, c.Reactions.User
	}
	return m, true
}

func toUIMessageBase(e historyEvent) (UIMessage, bool) {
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
				Width: a.Width, Height: a.Height, DurationMs: a.DurationMs, Waveform: a.Waveform, Thumbhash: a.Thumbhash, Failed: a.FailCode != "",
			})
		}
		if r := e.Message.Reactions; r != nil {
			m.Reaction, m.MyReaction = r.Instinct, r.User
		}
		// A reaction to one attachment sits on that attachment; if the index is
		// off, it falls back to the message so it is never lost.
		for _, ar := range e.Message.AttachmentReactions {
			if ar.AttachmentIndex >= 0 && ar.AttachmentIndex < len(m.Files) {
				m.Files[ar.AttachmentIndex].Reaction, m.Files[ar.AttachmentIndex].MyReaction = ar.Instinct, ar.User
				continue
			}
			if m.Reaction == "" {
				m.Reaction = ar.Instinct
			}
			if m.MyReaction == "" {
				m.MyReaction = ar.User
			}
		}
		m.Thread, m.ThreadID = e.Message.ThreadTitle, e.Message.ThreadID
		if e.ID == e.Message.ThreadID {
			m.Replies = e.Message.ThreadReplyCount
		}
		if e.Message.ReplyTo != nil {
			m.ReplyTo = strings.TrimSpace(e.Message.ReplyTo.Preview)
			m.ReplyToID = e.Message.ReplyTo.EventID
			if m.ReplyTo == "" && m.ReplyToID != "" {
				m.ReplyTo = "Attachment"
			}
		}
		if loc := e.Message.Location; loc != nil && (loc.Lat != 0 || loc.Lng != 0) {
			m.Link = &UILink{
				URL:   fmt.Sprintf("https://www.google.com/maps/search/?api=1&query=%.6f,%.6f", loc.Lat, loc.Lng),
				Place: "Shared location",
			}
		}
		if lp := e.Message.LinkPreview; lp != nil && strings.HasPrefix(lp.URL, "http") {
			m.Link = &UILink{URL: lp.URL, Title: lp.Title, Description: lp.Description}
			if strings.HasPrefix(lp.ImageURL, "https://") {
				m.Link.Image = lp.ImageURL
			}
			if lp.Place != nil {
				m.Link.Place = lp.Place.Name
			}
		}
		if content == "" && len(m.Files) == 0 && m.Link == nil {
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
	case e.Interaction != nil:
		in := e.Interaction
		m.Kind = "prompt"
		m.Content = firstNonEmpty(in.Question, in.Title, in.ActionSummary)
		if t := strings.TrimSpace(in.Title); t != m.Content {
			m.Who = t
		}
		m.Detail = firstNonEmpty(in.Body, in.ActionSummary)
		if m.Detail == m.Content {
			m.Detail = ""
		}
		m.Options = stringList(in.Options)
		// A plan to approve, and the device it would run on, are part of the ask.
		if p := strings.TrimSpace(in.Plan); p != "" && p != m.Detail {
			m.Detail = strings.TrimSpace(m.Detail + "\n\n" + p)
		}
		if d := strings.TrimSpace(in.DeviceName); d != "" {
			m.Who = strings.TrimSpace(firstNonEmpty(m.Who, "Instinct") + ", on " + d)
		}
		// An approval with no listed choices is still a yes or no.
		if len(m.Options) == 0 && m.Content != "" && (in.Plan != "" || strings.Contains(strings.ToLower(in.Type), "approv")) {
			m.Options = []string{"Approve", "Don't"}
		}
		return m, m.Content != ""
	case e.InteractionResponse != nil:
		r := e.InteractionResponse
		m.Kind = "answer"
		switch {
		case r.Summary != "":
			m.Content = r.Summary
		case r.Dismissed:
			m.Content = "Dismissed"
		case r.Text != "":
			m.Content = r.Text
		case len(stringList(r.Selected)) > 0:
			m.Content = strings.Join(stringList(r.Selected), ", ")
		case r.Approved != nil && *r.Approved:
			m.Content = "Approved"
		case r.Approved != nil:
			m.Content = "Declined"
		}
		return m, m.Content != ""
	case e.DraftField != nil && strings.TrimSpace(e.DraftField.Content+e.DraftField.UserValue) != "":
		m.Kind, m.Who, m.Content = "draft", e.DraftField.Label, strings.TrimSpace(firstNonEmpty(e.DraftField.UserValue, e.DraftField.Content))
		return m, true
	case e.ConnectorCard != nil && firstNonEmpty(e.ConnectorCard.Title, e.ConnectorCard.Connector) != "":
		m.Kind = "connector"
		m.Content = firstNonEmpty(e.ConnectorCard.Title, e.ConnectorCard.Connector)
		m.Who = e.ConnectorCard.Connector
		return m, true
	case e.ToolInvocation != nil && e.ToolInvocation.ToolName != "":
		m.Kind, m.Content = "tool", e.ToolInvocation.ToolName
		m.Detail = toolArgs(e.ToolInvocation.Arguments)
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
