# Instinct Desktop (unofficial)

A small native desktop app for chatting with **Instinct** from your Mac (or Windows/Linux PC). Built with
[Wails](https://wails.io) — Go backend, plain-JS frontend.

> **Unofficial.** Not affiliated with, endorsed by, or supported by Instinct. It reuses the session you
> already have in your browser and talks to the same private API the official apps use. Use it with your own account.

For what the app does, downloads, first launch and how to sign in, see the
[main README](../README.md). This page is for people working on the code.

## Build from source

Requirements: Go 1.27+, Node 20+, and the Wails CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.3`).

```bash
wails dev                      # live-reloading development build
go test ./...                  # unit + fake-server tests
wails build                    # build/bin/Instinct Desktop.app (or .exe)
scripts/release-macos.sh       # tests + universal build + DMG
```

Releases are normally built by GitHub Actions when a `v*` tag is pushed (see `.github/workflows/release.yml`).
Optionally, a maintainer with an Apple Developer ID can produce a signed and notarized build:

```bash
xcrun notarytool store-credentials instinct-notary --apple-id you@example.com --team-id TEAMID
SIGN_IDENTITY="Developer ID Application: Your Name (TEAMID)" NOTARY_PROFILE=instinct-notary \
  scripts/release-macos.sh
```

Live smoke test against the real API (read-only — never sends a message):

```bash
INSTINCT_LIVE=1 INSTINCT_COOKIE='<__Host-instinct_session value>' go test -run Live -v
```

## How it works

| File | What it does |
|---|---|
| `api.go` | HTTP client with a Chrome TLS fingerprint and matching headers; GraphQL; cookie rotation |
| `chat.go` | One connection: auth, history, catch-up (`chatHistory(after:)`), the event stream and its watchdog |
| `events.go` | Pure helpers: SSE parsing, event classification, backoff, history → UI mapping, cookie parsing |
| `browsers.go`, `chromium_darwin.go` | Finding a signed-in session in installed browsers |
| `store.go` | Settings file and keychain-backed session storage |
| `app.go`, `main.go` | Methods the UI calls, window/menu/lifecycle |
| `upload.go` | Uploading pictures, files, voice notes and videos |
| `tray_darwin.go`, `tray_windows.go` | Menu-bar / tray icon and the global hotkey (macOS, Windows) |
| `location_darwin.go`, `location_darwin.m` | Asking macOS for your location (the web view can't) |
| `frontend/` | The UI (`index.html`, `src/main.js`, `src/style.css`) |

The API itself is documented in [`../docs/API.md`](../docs/API.md).

## Privacy

- Only the two Instinct cookies (`__Host-instinct_session`, `instinct_gated_code`) are read from your
  browser, and they're only ever sent to `api.instinct.com`.
- The session is stored in the OS keychain (Linux without a keyring: a `0600` file in the app's config
  directory). Settings live in `~/Library/Application Support/Instinct Desktop/`.
- No analytics, no third-party servers. Links in replies open in your default browser.

## Known limits

- No tray icon or global hotkey on Linux: Wails v2 has no tray API there.
- The Windows tray, and the voice-note and location prompts on Windows, have had little real use.
- Release builds are unsigned, so macOS and Windows show a one-time warning (see the main README).
- More in [`../docs/HOW-WE-BUILT-IT.md`](../docs/HOW-WE-BUILT-IT.md#what-is-not-built-yet).
