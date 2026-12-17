# Instinct Desktop (unofficial)

A small native desktop app for chatting with **Instinct** from your Mac (or Windows/Linux PC). Built with
[Wails](https://wails.io) — Go backend, plain-JS frontend.

> **Unofficial.** Not affiliated with, endorsed by, or supported by Instinct. It reuses the session you
> already have in your browser and talks to the same API the web app uses. Use it with your own account.

## Features

- **Your existing session** — signs in from Chrome, Arc, Brave, Edge, Vivaldi, Chromium or Opera
  (every profile is tried; the first one Instinct accepts wins). Or paste the session cookie yourself.
- **Remembers you** — the session is kept in the system keychain and kept up to date when Instinct
  refreshes it, so the app reconnects by itself on launch.
- **Full history** — your Main chat loads on connect, with "Load earlier messages" for more.
  Messages you send from your phone show up too.
- **Reliable live updates** — automatic reconnect with backoff, a watchdog that notices dead
  connections after sleep or a network change, and gap-free catch-up so nothing is missed.
- **Readable replies** — Markdown (lists, code, links), tool-use and error notes, typing indicator.
- **Desktop basics** — menu-bar icon and a global **⌃⌥I** hotkey to show/hide the app (macOS),
  notifications when the window isn't focused, standard Edit menu (copy/paste), ⌘R reconnect,
  single instance, remembers window size and position.

## Install

Download a build from the repository's **Releases** page, or build it yourself (below). First-launch
steps for unsigned builds are in the [main README](../README.md#download).

The first time you click **Connect**, macOS asks whether the app may use your browser's
"Safe Storage" key — that's how it reads the Instinct cookie. Choose **Allow** (or **Always Allow**).
After that the session is kept in the app's own keychain item and the browser isn't touched again
until you sign out or the session expires.

On Windows, Chrome 127+ encrypts cookies so that only Chrome can read them, so use
**Paste a session cookie instead** on the connect screen.

## Using it

1. Sign in at **app.instinct.com** in your browser.
2. Open Instinct Desktop and click **Connect**.
3. Chat. Enter sends, Shift-Enter adds a line.

The ⋯ menu has notifications, reconnect and sign out. **Sign out** removes the saved session from
this computer; it doesn't sign your browser out.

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
| `tray_darwin.go`, `tray_darwin.m` | macOS menu-bar icon and global hotkey |
| `frontend/` | The UI (`index.html`, `src/main.js`, `src/style.css`) |

The API itself is documented in [`../docs/API.md`](../docs/API.md).

## Privacy

- Only the two Instinct cookies (`__Host-instinct_session`, `instinct_gated_code`) are read from your
  browser, and they're only ever sent to `api.instinct.com`.
- The session is stored in the OS keychain (Linux without a keyring: a `0600` file in the app's config
  directory). Settings live in `~/Library/Application Support/Instinct Desktop/`.
- No analytics, no third-party servers. Links in replies open in your default browser.

## Known limits

- The menu-bar icon and ⌃⌥I hotkey are macOS-only (`tray_darwin.go`/`.m`); Wails v2 has no tray API on
  Windows/Linux.
- Text only: attachments show as a 📎 label; you can't send files yet.
- Release builds are unsigned, so macOS and Windows show a one-time warning (see the main README).
