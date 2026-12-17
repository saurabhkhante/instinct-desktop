package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/browserutils/kooky"
	"github.com/browserutils/kooky/browser/brave"
	"github.com/browserutils/kooky/browser/chrome"
	"github.com/browserutils/kooky/browser/chromium"
	"github.com/browserutils/kooky/browser/edge"
	_ "github.com/browserutils/kooky/browser/opera"
)

// browserCandidate is a signed-in Instinct session found in one browser profile.
type browserCandidate struct {
	Source  string // e.g. "Chrome · Profile 2"
	Cookies map[string]string
}

type readerFunc func(ctx context.Context, file string, filters ...kooky.Filter) ([]*kooky.Cookie, error)

// Readers for re-reading a copied cookie DB when the live one is locked
// (Windows) or unreadable in place.
var copyReaders = map[string]readerFunc{
	"chrome":   chrome.ReadCookies,
	"chromium": chromium.ReadCookies,
	"brave":    brave.ReadCookies,
	"edge":     edge.ReadCookies,
}

var instinctFilters = []kooky.Filter{kooky.DomainHasSuffix("instinct.com"), kooky.Valid}

// findBrowserSessions walks the installed browsers and yields every profile
// that holds an Instinct session cookie, calling try on each. It stops as soon
// as try returns true, so browsers after a working one are never opened (and
// never trigger a keychain prompt).
func findBrowserSessions(ctx context.Context, try func(browserCandidate) bool) []error {
	var errs []error
	for store, err := range kooky.TraverseCookieStores(ctx) {
		if err != nil {
			continue // a browser that isn't installed, etc.
		}
		label := browserLabel(store.Browser(), store.Profile())
		cs, rerr := store.TraverseCookies(instinctFilters...).ReadAllCookies(ctx)
		_ = store.Close()
		if !hasSession(cs) {
			if rd, ok := copyReaders[store.Browser()]; ok {
				if c2, err2 := readCopy(ctx, store.FilePath(), rd); err2 == nil {
					cs, rerr = c2, nil
				} else if rerr == nil {
					rerr = err2
				}
			}
		}
		if rerr != nil && !hasSession(cs) {
			if !isNotFound(rerr) {
				errs = append(errs, fmt.Errorf("%s: %w", label, rerr))
			}
			continue
		}
		if cand, ok := candidateFrom(label, cs); ok && try(cand) {
			return nil
		}
	}
	// Browsers kooky doesn't know (Arc, Vivaldi on macOS).
	for _, cand := range extraChromiumSessions(&errs) {
		if try(cand) {
			return nil
		}
	}
	return errs
}

func candidateFrom(label string, cs []*kooky.Cookie) (browserCandidate, bool) {
	m := map[string]string{}
	for _, c := range cs {
		for _, n := range forwardedCookies {
			if c.Name == n && c.Value != "" {
				m[n] = c.Value
			}
		}
	}
	if m[sessionCookie] == "" {
		return browserCandidate{}, false
	}
	return browserCandidate{Source: label, Cookies: m}, true
}

func hasSession(cs []*kooky.Cookie) bool {
	for _, c := range cs {
		if c.Name == sessionCookie && c.Value != "" {
			return true
		}
	}
	return false
}

func isNotFound(err error) bool {
	return errors.Is(err, os.ErrNotExist)
}

func browserLabel(browser, profile string) string {
	names := map[string]string{
		"chrome": "Chrome", "chromium": "Chromium", "brave": "Brave",
		"edge": "Edge", "opera": "Opera", "arc": "Arc", "vivaldi": "Vivaldi",
	}
	b := names[strings.ToLower(browser)]
	if b == "" {
		b = browser
	}
	if profile == "" {
		return b
	}
	return b + " · " + profile
}

// readCopy reads a cookie DB from a private temporary copy, with its SQLite
// sidecars. The copy is removed before returning.
func readCopy(ctx context.Context, file string, rd readerFunc) ([]*kooky.Cookie, error) {
	tmp, cleanup, err := copyCookieDB(file)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	return rd(ctx, tmp, instinctFilters...)
}

const tmpPrefix = "instinct-desktop-cookies-"

func copyCookieDB(f string) (string, func(), error) {
	dir, err := os.MkdirTemp("", tmpPrefix)
	if err != nil {
		return "", func() {}, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	base := filepath.Base(f)
	for _, suf := range []string{"", "-wal", "-shm"} {
		data, err := os.ReadFile(f + suf)
		if err != nil {
			if suf == "" {
				cleanup()
				return "", func() {}, err
			}
			continue // sidecars may not exist
		}
		if err := os.WriteFile(filepath.Join(dir, base+suf), data, 0o600); err != nil && suf == "" {
			cleanup()
			return "", func() {}, err
		}
	}
	return filepath.Join(dir, base), cleanup, nil
}

// cleanStaleCopies removes temp cookie copies left behind by a crash.
func cleanStaleCopies() {
	matches, _ := filepath.Glob(filepath.Join(os.TempDir(), tmpPrefix+"*"))
	old, _ := filepath.Glob(filepath.Join(os.TempDir(), "instk-*")) // from earlier builds
	for _, m := range append(matches, old...) {
		if fi, err := os.Stat(m); err == nil && time.Since(fi.ModTime()) > time.Minute {
			_ = os.RemoveAll(m)
		}
	}
}

// importHint explains a failed import in terms the user can act on.
func importHint(errs []error) string {
	for _, e := range errs {
		if strings.Contains(e.Error(), "v20") || strings.Contains(e.Error(), "App-Bound") {
			return "Your browser encrypts cookies in a way other apps can't read (Chrome 127+ on Windows). Use “Paste session cookie” instead."
		}
	}
	for _, e := range errs {
		if strings.Contains(strings.ToLower(e.Error()), "keychain") {
			return "Couldn't unlock your browser's cookie key. Click Connect again and choose “Always Allow” (or “Allow”) when macOS asks."
		}
	}
	if runtime.GOOS == "darwin" {
		return "Sign in at app.instinct.com in Chrome, Arc, Brave, Edge or Vivaldi, then try again — or use “Paste session cookie”."
	}
	return "Sign in at app.instinct.com in Chrome, Brave, Edge or Chromium, then try again — or use “Paste session cookie”."
}
