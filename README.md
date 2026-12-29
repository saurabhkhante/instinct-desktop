<p align="center">
  <img src="desktop/build/appicon.png" width="112" alt="Instinct Desktop icon: three inked orbits">
</p>

<h1 align="center">Instinct Desktop (unofficial)</h1>

<p align="center">
  Your <a href="https://instinct.com">Instinct</a> assistant, on your computer.<br>
  A small, fast, open-source desktop app for macOS, Windows and Linux, plus a terminal client.<br>
  Built by reverse engineering how the official apps talk to Instinct.
</p>

<p align="center">
  <a href="../../releases/latest"><img alt="Download for macOS" src="https://img.shields.io/badge/Download-macOS-6b4f3f?style=for-the-badge"></a>
  <a href="../../releases/latest"><img alt="Download for Windows" src="https://img.shields.io/badge/Download-Windows-6b4f3f?style=for-the-badge"></a>
  <a href="../../releases/latest"><img alt="Download for Linux" src="https://img.shields.io/badge/Download-Linux-6b4f3f?style=for-the-badge"></a>
</p>

<p align="center">
  <a href="../../releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/saurabhkhante/instinct-desktop?label=release"></a>
  <a href="LICENSE"><img alt="MIT licence" src="https://img.shields.io/badge/license-MIT-6b4f3f"></a>
  <img alt="No telemetry" src="https://img.shields.io/badge/telemetry-none-6b4f3f">
</p>

<!-- Add a screenshot here: docs/screenshot.png -->

**Install in a minute:** download above, open it, click **Connect**. It reuses the Instinct session
already in your browser: no password, no new account. The builds aren't signed yet, so the first
launch needs one extra click ([how](#first-launch-on-macos)).

> **Unofficial.** Not made by, affiliated with, or endorsed by Instinct. It talks to the same private API
> the official apps use, which can change at any time. Use it with your own account, at your own
> risk, and in line with Instinct's terms.

⭐ If this saves you picking up your phone, a star helps other Instinct users find it.

## Why this exists

Instinct lives on the phone. Most of the day is spent at a computer, and picking up the phone to
ask something, paste a link or drop a file breaks the flow. There was no desktop app and no public
API, so this started as a weekend experiment: could the same conversation sit in a small window or
the menu bar?

It could. We took the Instinct apps apart from the outside, worked out how they talk to Instinct's
servers, and rebuilt the conversation as a native desktop app. It signs in with the session your
browser already has, so there's no password to type and no extra account.

It was built in the open with an AI coding assistant, one feature at a time, each one checked
against a real account. The full story, mistakes included, is in
[`docs/HOW-WE-BUILT-IT.md`](docs/HOW-WE-BUILT-IT.md).

## What it does

**The conversation, as on the phone**
- Replies appear as they arrive, with a status line that says what Instinct is doing ("Searching",
  "Working on it, 3 steps").
- Read receipts, reactions (on a message or on one picture of several), and replies with quotes
  that jump to the original.
- Threads drawn as a rail you can fold, and a drawer with every topic, its icon, and the files
  Instinct made for you.
- Link previews with the page's image, map cards for places, and cards for connecting a service.
  Prompts and editable drafts are supported when Instinct sends them as such (it often just asks in
  plain text).
- Edits and deletions show up in place. Messages waiting their turn are marked "Queued".

**Sending**
- Text, pictures, files, pasted screenshots and drag-and-drop, up to 25 MB each.
- Voice notes recorded in the app, with a waveform. Videos. Your current location.
- A preview of the link you're typing before you send it.

**On your desktop**
- A normal window, or a small popup from the menu bar (macOS) or tray (Windows, lightly tested).
- A global shortcut to show or hide it from anywhere: ⌃⌥I on macOS, Ctrl+Alt+I on Windows.
- Notifications when a reply lands while the window is hidden. Light and dark themes.
- Search across your topics and files.

**Small and private**
- A 7 to 16 MB download. No Electron, no analytics, no servers of ours. The desktop app keeps your
  session in your system keychain.

## Download

Get the latest build from the [**Releases**](../../releases/latest) page:

| System | File |
|---|---|
| macOS 13+ (Apple silicon & Intel) | `Instinct-Desktop-<version>-macos.dmg` |
| Windows 10/11 | `Instinct-Desktop-<version>-windows-installer.exe` (or `-windows-portable.zip`: unzip and run) |
| Linux (x86-64, needs WebKitGTK 4.1) | `Instinct-Desktop-<version>-linux-amd64.tar.gz` |

Each release lists SHA-256 checksums in `SHA256SUMS.txt`.

> **Trust, but verify.**
> - Only Instinct's two session cookies are read from your browser, and they're only ever sent to
>   `api.instinct.com`.
> - The desktop app stores your session in the system keychain. No analytics, no server of ours.
> - Every release is built by the public [Release workflow](../../actions) from this source, and
>   `SHA256SUMS.txt` lets you check the file you downloaded.
> - Why unsigned? Signing and notarising needs a paid Apple developer account, which this project
>   doesn't have yet. If that bothers you (fair), [build it yourself](#build-it-yourself).

### First launch on macOS

The app isn't signed by an Apple developer account, so the first time macOS says it can't check it:

1. Open the DMG and drag **Instinct Desktop** into **Applications**.
2. Open it. When macOS warns you, click **Done** (or **Cancel**).
3. Go to **System Settings → Privacy & Security**, scroll down, and click **Open Anyway** next to
   Instinct Desktop. Confirm with your password or Touch ID.

You only do this once.

<details><summary>Prefer the terminal?</summary>

```bash
xattr -dr com.apple.quarantine "/Applications/Instinct Desktop.app"
```
</details>

### First launch on Windows

SmartScreen may say "Windows protected your PC". Click **More info → Run anyway**. The Windows
build has had far less real use than the Mac one; if something breaks, please open an issue.

## Use it

1. Sign in to Instinct in your browser at **app.instinct.com**: Chrome, Arc, Brave, Edge, Vivaldi,
   Chromium or Opera.
2. Open Instinct Desktop and click **Connect**. On macOS you'll be asked to let the app use your
   browser's "Safe Storage" key; click **Allow**. That's how it reads your Instinct login.
3. Chat. Next time, the app signs you back in by itself.

Just signed in? Browsers take up to a minute to save a new sign-in, so Connect may show
**Waiting for you to sign in…**. Leave it open: it connects by itself once the browser has saved it.

Can't use a browser import (for example, Chrome on Windows)? Choose **Paste a session cookie instead** on
the connect screen and follow the steps shown.

**Shortcuts:** Enter sends · Shift-Enter for a new line · ⌘R reconnect · ⌃⌥I (macOS) or Ctrl+Alt+I (Windows) show/hide from anywhere · right-click a message to react, reply or copy.

**In the chat:** the ☰ button opens your topics and files, Search finds them, and + attaches a photo or file, records a voice note or shares your location. Click an option on a prompt from Instinct to answer it.

**Menu bar and tray:** on macOS and Windows the app keeps an icon in the menu bar or notification area. Click it to open the chat; choose Layout in the menu to make it a small popup by the icon.

**Docked:** Layout can also dock the chat to the left or right edge of the screen.

**Keep on top:** the popup and the docked chat stay above other windows. Turn off **Keep on top** in the menu to let other windows cover them.

## How we reverse engineered it

Instinct has no public API and no developer docs. Everything here was worked out from the outside,
in four steps:

1. **Watched the web app.** The browser's developer tools showed a single GraphQL endpoint and one
   live event stream. That was enough for a first version: sign in, load the chat, send a message.
2. **Read the phone app.** The official mobile app ships with the text of every query it sends.
   Searching those strings gave the exact names for things the web app never showed: reactions,
   threads, link previews, drafts, queued messages, voice notes.
3. **Let the server correct us.** Schema introspection is switched off, but the server's error
   messages still name the fields it knows. Asking for a real guess next to a made-up one tells you
   which guesses exist, and nothing runs, because the query fails validation first.
4. **Checked every feature against a real account.** Tests in `desktop/live_test.go` run against
   the real service when you opt in. Nothing was called done until it worked there.

A few things the server taught us the hard way:

- A reaction is an ordinary "send message" with an empty message, and it's refused if it carries a
  client message id.
- Every message is "queued" for a moment, even when Instinct is idle. Showing that straight away
  made every bubble flicker.
- A voice note's length is only accepted together with its waveform, and the waveform must be 1 to
  64 bytes.
- The live stream never carries message text. It only says "something changed", and the app fetches
  the rest.

The API as we understand it is written up in [`docs/API.md`](docs/API.md).

## How it works

```
 ┌───────────────────────── Instinct Desktop ─────────────────────────┐
 │                                                                    │
 │   Frontend (plain JS)  ◄── events ───  Go backend                  │
 │   draws the chat       ─── calls ───►  sign-in, history, sync,     │
 │                                        uploads, tray, shortcut     │
 └───────────────────────────────────────────┬────────────────────────┘
                                             │  your own session
                          ┌──────────────────┴──────────────────┐
                          │ GraphQL             live event      │
                          │ (load, send,        stream          │
                          │  react, upload)     ("changed")     │
                          └───────────── api.instinct.com ──────┘
```

- **[Wails](https://wails.io)**: a Go backend and a web frontend in one small native binary, using
  the system's own web view.
- **Go backend** ([`desktop/`](desktop/)): reads your session from the browser, keeps it in the
  keychain, loads history, listens to the live stream, sends, reacts and uploads.
- **Frontend** ([`desktop/frontend/`](desktop/frontend/)): no framework, one script and one
  stylesheet. It never talks to Instinct itself; it calls the Go side and listens for its events.
- **Sync** treats the live stream as a doorbell. On every ring it asks for everything newer than
  the last message it has, so nothing is missed when the stream drops.

## Terminal client

Prefer the terminal? A small Python client lives in [`cli/`](cli/). It was the first thing we built:
it proved the API worked before there was a window.

```bash
python3 -m venv .venv && .venv/bin/pip install -r cli/requirements.txt
.venv/bin/python cli/instinct.py login        # reads your Instinct session from Chrome
.venv/bin/python cli/instinct.py whoami       # checks who you're signed in as
.venv/bin/python cli/instinct.py chat         # chat in the terminal
.venv/bin/python cli/instinct.py chat --raw   # also print the raw live stream
```

Unlike the desktop app, the terminal client keeps your session in a plain file,
`secrets/session.json`, readable only by your user (mode 600). Delete it to sign out.

## Build it yourself

You don't need to build anything to use the app; the downloads above are ready to run.

<details><summary>Build from source</summary>

You need [Go](https://go.dev/dl/) 1.27+, [Node.js](https://nodejs.org) 20+, and the Wails CLI:

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.3
git clone https://github.com/saurabhkhante/instinct-desktop && cd instinct-desktop/desktop
wails build            # → build/bin/Instinct Desktop.app (or .exe)
go test ./...          # the offline tests
```

Linux also needs `libgtk-3-dev libwebkit2gtk-4.1-dev` and `wails build -tags webkit2_41`.
More in [`desktop/README.md`](desktop/README.md).

</details>

## Privacy

- Only Instinct's two session cookies are read from your browser, and they're only sent to
  `api.instinct.com`.
- The desktop app stores your session in your system keychain; the terminal client stores it in
  `secrets/session.json` (mode 600). No analytics, no other servers.
- **Never post your session cookie** in an issue or anywhere else: it's as good as your password.

## FAQ

**Is this an official Instinct app?** No. It's an independent open-source project.

**Do I need a separate account?** No. It uses the Instinct account you're already signed into in
your browser.

**Will it keep working?** It depends on a private API that Instinct can change at any time. If
something breaks, open an issue.

**Why not Electron?** Wails uses the web view already on your system, so the app is a few megabytes
instead of a hundred, and starts fast.

**What doesn't it do yet?** See the list at the end of
[`docs/HOW-WE-BUILT-IT.md`](docs/HOW-WE-BUILT-IT.md#what-is-not-built-yet). Windows support builds
and passes its checks but hasn't had much real use yet; reports are welcome.

## Contributing

Issues and pull requests are welcome, especially from Windows and Linux users. Every PR gets a
security read and must pass the tests on macOS, Windows and Linux before it merges. See
[CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE)

⭐ Found it useful? A star helps other Instinct users find it.
