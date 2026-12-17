# Instinct Desktop (unofficial)

Chat with [Instinct](https://instinct.com) from your computer. Instinct only ships a phone app and
chat-app channels; this is a small, open-source desktop app (and a terminal client) that uses **your
own** Instinct login.

> **Unofficial.** Not made by, affiliated with, or endorsed by Instinct. It talks to the same private API
> the Instinct web app uses, which can change at any time. Use it with your own account, at your own
> risk, and in line with Instinct's terms.

<!-- Add a screenshot here: docs/screenshot.png -->

## Why this exists

Instinct lives on the phone. Most of the day is spent at a computer, and picking up the phone to
ask something, paste a link or drop a file breaks the flow. There was no desktop app, so this one
started as a weekend experiment: could the same conversation sit in a small window or the menu bar?

It could. The app signs in with the session your browser already has, and shows what the phone
shows: replies as they arrive, read receipts, reactions, threads and topics, attachments, voice
notes, link previews and the prompts Instinct asks you to answer.

It was built in the open with an AI coding assistant, by reading how the official apps talk to
Instinct and matching it one feature at a time. The full story, including the mistakes, is in
[`docs/HOW-WE-BUILT-IT.md`](docs/HOW-WE-BUILT-IT.md).

## Download

Get the latest build from the [**Releases**](../../releases/latest) page:

| System | File |
|---|---|
| macOS 13+ (Apple silicon & Intel) | `Instinct-Desktop-<version>-macos.dmg` |
| Windows 10/11 | `Instinct-Desktop-<version>-windows-installer.exe` (or `-windows-portable.zip`: unzip and run) |
| Linux (x86-64, needs WebKitGTK 4.1) | `Instinct-Desktop-<version>-linux-amd64.tar.gz` |

### First launch on macOS

The app isn't signed by an Apple developer account, so the first time macOS says it can't check it:

1. Open the DMG and drag **Instinct Desktop** into **Applications**.
2. Open it. When macOS warns you, click **Done** (or **Cancel**).
3. Go to **System Settings → Privacy & Security**, scroll down, and click **Open Anyway** next to
   Instinct Desktop. Confirm with your password or Touch ID.

You only do this once. (Prefer the terminal? `xattr -dr com.apple.quarantine "/Applications/Instinct Desktop.app"`.)

### First launch on Windows

SmartScreen may say "Windows protected your PC". Click **More info → Run anyway**.

## Use it

1. Sign in to Instinct in your browser at **app.instinct.com**: Chrome, Arc, Brave, Edge, Vivaldi,
   Chromium or Opera.
2. Open Instinct Desktop and click **Connect**. On macOS you'll be asked to let the app use your
   browser's "Safe Storage" key; click **Allow**. That's how it reads your Instinct login.
3. Chat. Next time, the app signs you back in by itself.

Can't use a browser import (for example, Chrome on Windows)? Choose **Paste a session cookie instead** on
the connect screen and follow the steps shown.

**Shortcuts:** Enter sends · Shift-Enter for a new line · ⌘R reconnect · ⌃⌥I (macOS) or Ctrl+Alt+I (Windows) show/hide from anywhere · right-click a message to react, reply or copy.

**In the chat:** the ☰ button opens your topics and files, Search finds them, and + attaches a photo or file, records a voice note or shares your location. Click an option on a prompt from Instinct to answer it.

**Menu bar and tray:** on macOS and Windows the app keeps an icon in the menu bar or notification area. Click it to open the chat; choose Layout in the menu to make it a small popup by the icon.

## Build it yourself

You need [Go](https://go.dev/dl/) 1.27+, [Node.js](https://nodejs.org) 20+, and the Wails CLI:

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.3
git clone <this repo> && cd <repo>/desktop
wails build            # → build/bin/Instinct Desktop.app (or .exe)
```

Linux also needs `libgtk-3-dev libwebkit2gtk-4.1-dev` and `wails build -tags webkit2_41`.
More in [`desktop/README.md`](desktop/README.md).

## Terminal client

A tiny Python client lives in [`cli/`](cli/):

```bash
python3 -m venv .venv && .venv/bin/pip install -r cli/requirements.txt
.venv/bin/python cli/instinct.py login     # reads your session from Chrome
.venv/bin/python cli/instinct.py chat
```

## Privacy

- Only Instinct's two session cookies are read from your browser, and they're only sent to
  `api.instinct.com`.
- Your session is stored in your system keychain. No analytics, no other servers.
- **Never post your session cookie** in an issue or anywhere else: it's as good as your password.

## How it works

[`docs/API.md`](docs/API.md) documents the API. [`desktop/README.md`](desktop/README.md) explains the code.
[`docs/HOW-WE-BUILT-IT.md`](docs/HOW-WE-BUILT-IT.md) tells how it was built and what we learned.

## Contributing

Issues and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE)
