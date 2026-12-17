package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
	tls_client "github.com/bogdanfinn/tls-client"
	"github.com/bogdanfinn/tls-client/profiles"
)

const (
	apiOrigin = "https://api.instinct.com"
	webOrigin = "https://app.instinct.com"

	sessionCookie = "__Host-instinct_session"
	gatedCookie   = "instinct_gated_code"

	// chromeMajor must match the TLS profile below so the TLS fingerprint and
	// the User-Agent describe the same browser.
	chromeMajor = "154"
)

var chromeProfile = profiles.Chrome_154

// The cookies we forward. Anything else a browser holds for instinct.com is
// never sent.
var forwardedCookies = []string{sessionCookie, gatedCookie}

var (
	// ErrAuth means the session is no longer valid; the user must reconnect.
	ErrAuth = errors.New("your Instinct session has expired — sign in at app.instinct.com, then reconnect")
	// ErrBlocked means Cloudflare refused the request.
	ErrBlocked = errors.New("Instinct's edge blocked the request (HTTP 403). Try again in a minute")
)

func platformUA() (ua, platform string) {
	switch runtime.GOOS {
	case "windows":
		return "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" + chromeMajor + ".0.0.0 Safari/537.36", `"Windows"`
	case "linux":
		return "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" + chromeMajor + ".0.0.0 Safari/537.36", `"Linux"`
	default:
		return "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" + chromeMajor + ".0.0.0 Safari/537.36", `"macOS"`
	}
}

// apiClient talks to Instinct's GraphQL API and event stream. It owns the
// session cookies and keeps them current when the server rotates them.
type apiClient struct {
	origin   string // https://api.instinct.com (overridable in tests)
	mu       sync.Mutex
	cookies  map[string]string
	onRotate func(map[string]string) // called (without the lock) when cookies change

	short tls_client.HttpClient // GraphQL
	long  tls_client.HttpClient // event stream (no overall timeout; a watchdog guards it)
}

func newAPIClient(cookies map[string]string, onRotate func(map[string]string)) (*apiClient, error) {
	short, err := newHTTPClient(30)
	if err != nil {
		return nil, err
	}
	long, err := newHTTPClient(0)
	if err != nil {
		return nil, err
	}
	c := &apiClient{origin: apiOrigin, cookies: map[string]string{}, onRotate: onRotate, short: short, long: long}
	for _, n := range forwardedCookies {
		if v := cookies[n]; v != "" {
			c.cookies[n] = v
		}
	}
	if c.cookies[sessionCookie] == "" {
		return nil, errors.New("no Instinct session cookie")
	}
	return c, nil
}

func newHTTPClient(timeoutSec int) (tls_client.HttpClient, error) {
	// A timeout of 0 means none: the stream client relies on its watchdog.
	return tls_client.NewHttpClient(tls_client.NewNoopLogger(),
		tls_client.WithClientProfile(chromeProfile),
		tls_client.WithNotFollowRedirects(),
		tls_client.WithTimeoutSeconds(timeoutSec),
	)
}

func (c *apiClient) snapshot() map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]string, len(c.cookies))
	for k, v := range c.cookies {
		out[k] = v
	}
	return out
}

func (c *apiClient) cookieHeader() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cookieHeader(c.cookies)
}

func cookieHeader(m map[string]string) string {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		// session cookie first, then alphabetical
		if names[i] == sessionCookie || names[j] == sessionCookie {
			return names[i] == sessionCookie
		}
		return names[i] < names[j]
	})
	parts := make([]string, 0, len(names))
	for _, n := range names {
		parts = append(parts, n+"="+m[n])
	}
	return strings.Join(parts, "; ")
}

// absorb applies Set-Cookie headers for the cookies we track.
func (c *apiClient) absorb(resp *fhttp.Response) {
	changed := false
	c.mu.Lock()
	for _, ck := range resp.Cookies() {
		tracked := false
		for _, n := range forwardedCookies {
			if ck.Name == n {
				tracked = true
			}
		}
		if !tracked {
			continue
		}
		deleted := ck.MaxAge < 0 || ck.Value == "" ||
			(!ck.Expires.IsZero() && ck.Expires.Before(time.Now()))
		if deleted {
			if _, ok := c.cookies[ck.Name]; ok && ck.Name != sessionCookie {
				delete(c.cookies, ck.Name)
				changed = true
			}
			// A cleared session cookie surfaces as an auth error on the next call.
			continue
		}
		if c.cookies[ck.Name] != ck.Value {
			c.cookies[ck.Name] = ck.Value
			changed = true
		}
	}
	var snap map[string]string
	if changed {
		snap = make(map[string]string, len(c.cookies))
		for k, v := range c.cookies {
			snap[k] = v
		}
	}
	c.mu.Unlock()
	if changed && c.onRotate != nil {
		c.onRotate(snap)
	}
}

// browserHeaders sets the headers Chrome sends for a cross-site fetch from
// app.instinct.com, in Chrome's order.
func (c *apiClient) browserHeaders(req *fhttp.Request, accept string) {
	ua, platform := platformUA()
	h := req.Header
	h.Set("sec-ch-ua", `"Chromium";v="`+chromeMajor+`", "Google Chrome";v="`+chromeMajor+`", "Not-A.Brand";v="99"`)
	h.Set("sec-ch-ua-mobile", "?0")
	h.Set("sec-ch-ua-platform", platform)
	h.Set("user-agent", ua)
	h.Set("accept", accept)
	h.Set("origin", webOrigin)
	h.Set("sec-fetch-site", "same-site")
	h.Set("sec-fetch-mode", "cors")
	h.Set("sec-fetch-dest", "empty")
	h.Set("referer", webOrigin+"/")
	h.Set("accept-language", "en-US,en;q=0.9")
	h.Set("cookie", c.cookieHeader())
	h[fhttp.HeaderOrderKey] = []string{
		"content-length", "sec-ch-ua-platform", "user-agent", "sec-ch-ua", "content-type",
		"sec-ch-ua-mobile", "authorization", "accept", "x-instinct-client", "x-request-id",
		"origin", "sec-fetch-site", "sec-fetch-mode", "sec-fetch-dest", "referer",
		"accept-encoding", "accept-language", "cookie",
	}
}

type gqlError struct {
	Message string `json:"message"`
}

// gql runs a GraphQL operation and decodes data into out (if non-nil).
func (c *apiClient) gql(ctx context.Context, query string, vars map[string]any, out any) error {
	if vars == nil {
		vars = map[string]any{}
	}
	payload, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return err
	}
	req, err := fhttp.NewRequestWithContext(ctx, "POST", c.origin+"/-/api/graphql", strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	c.browserHeaders(req, "application/json")
	req.Header.Set("content-type", "application/json")
	req.Header.Set("x-instinct-client", "web")
	req.Header.Set("x-request-id", randHex(16))

	resp, err := c.short.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("can't reach Instinct: %w", err)
	}
	defer resp.Body.Close()
	c.absorb(resp)
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}
	switch {
	case resp.StatusCode == 401:
		return ErrAuth
	case resp.StatusCode == 403:
		return ErrBlocked
	case resp.StatusCode != 200:
		return fmt.Errorf("Instinct returned HTTP %d: %s", resp.StatusCode, truncate(body, 200))
	}
	var env struct {
		Data   json.RawMessage `json:"data"`
		Errors []gqlError      `json:"errors"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return fmt.Errorf("unexpected response from Instinct: %w", err)
	}
	if len(env.Errors) > 0 {
		return classifyGQLError(env.Errors[0].Message)
	}
	if out != nil {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("unexpected response shape: %w", err)
		}
	}
	return nil
}

func classifyGQLError(msg string) error {
	m := strings.ToLower(msg)
	if strings.Contains(m, "authentication required") || strings.Contains(m, "unauthenticated") ||
		strings.Contains(m, "not authenticated") {
		return ErrAuth
	}
	return errors.New(msg)
}

func truncate(b []byte, n int) string {
	s := string(b)
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
