# How we built Instinct Desktop

Notes on how this app came together and what we learned on the way. It is written for
anyone who wants to work on it, or build an unofficial client for some other service.
The API details live in [API.md](API.md); this file is the story and the lessons.

## What it is

An unofficial desktop app for the Instinct assistant. Instinct ships a phone app and a
web app; this puts the same conversation in a small window, a menu-bar popup or a
tray popup on your computer. It is not affiliated with Instinct.

## The shape of the app

- **Wails v2**: a Go backend and a plain JavaScript frontend in one binary. No
  framework on the frontend, one `main.js`, one `style.css`.
- **Go backend** (`desktop/`): signs in, loads history, listens to the live feed,
  sends messages and uploads files.
- **Frontend** (`desktop/frontend/`): draws the conversation and nothing else. It
  never talks to Instinct directly; it calls Go methods and listens for Go events.
- **Per-platform code**: `tray_darwin.go/.m` (menu bar, ⌃⌥I), `tray_windows.go`
  (tray icon, Ctrl+Alt+I), `tray_other.go` (Linux: just a window).

Keeping the frontend dumb paid off. Every feature below was a Go change that could be
tested without a window, plus a small drawing change.

## How we learned the API

Instinct has no public API. Everything here was learned from the outside.

1. **Watch the web app.** Browser dev tools showed one GraphQL endpoint and one
   event stream. That was enough for the first version: sign in, load, send.
2. **Read the phone app's bundle.** The strings inside the official app contain every
   GraphQL query it sends. Grepping those gave us exact field names for things the web
   traffic had not shown yet: reactions, link previews, threads, drafts, queued
   messages, the changes feed.
3. **Let the server correct us.** Introspection is turned off, but validation errors
   still name the fields. Sending a query with a made-up field such as `zzz` next to a
   guess tells you which guesses are real, and nothing runs because validation fails
   first. This is how we found the reaction input (`targetEventId`, `emoji`) and
   `replyToEventId`.
4. **Check against a real account.** `live_test.go` holds tests that run against the
   real service when you set an environment variable. Every feature was confirmed
   there before it was called done.

Things the server taught us the hard way:

- The upload checksum is base64 of the SHA-256, not hex.
- A reaction is a normal "send message" with an empty message and no client id. With a
  client id, the server refuses it.
- Every message is "queued" for a moment, even when Instinct is idle. Showing
  "Queued" straight away made every message flicker, so the app only says it when a
  message is still waiting after two seconds.
- Signed file links expire. Pictures fall back to a plain file chip when they do.
- The same thread id is on every message in a thread, but the thread's title is only
  on some of them, and the reply count belongs on the message whose id equals the
  thread id.

## Staying in step with the conversation

The live feed only says "something changed". The app never trusts it for content.

- **New messages**: on any change, ask for "everything after the newest message I
  have". Nothing is missed when several arrive together or the feed drops.
- **Changes to old messages**: reactions and read receipts are re-read for the last
  30 messages after each sync. Edits and deletions come from a separate changes feed
  with its own cursor.
- **Your own messages**: each carries a client id. When the server echoes it back, the
  pending bubble is confirmed instead of drawing a second one.
- **What Instinct is doing**: "run started/stopped", "typing" and a count of
  behind-the-scenes steps drive the status line under the conversation.

## Design decisions

- **Paper and cocoa.** Warm off-white, dark brown ink, a serif for names and a
  grotesk for text. Close in spirit to Instinct's own look without using its logo or
  its commercial fonts. The fonts are open ones bundled with the app: Instrument Serif
  for names and headings, Hanken Grotesk for text.
- **The icon** is three hand-inked orbits with a world on each. `scripts/make_icon.py`
  draws it. The same mark, simplified, is used in the header and the menu bar.
- **Nothing appears on hover.** Hover reveals made the bubbles jump. Times are always
  visible, Copy is a small icon inside the bubble, and everything else (react, reply)
  is on right-click.
- **Threads are a rail.** A thin line down the left joins the messages of one thread,
  with its name on top. Click the name to fold the thread away.
- **The drawer matches the phone**: it opens from the left with topics and their icons,
  then files, and a search field at the bottom. The Search button on the right is
  search only, so the two are never confused.
- **Cards never run wider than bubbles**, and the conversation never scrolls sideways.

## Security choices

- You never type a password. The app reads the Instinct session your browser already
  has, or you paste the session cookie once.
- The session is kept in the system keychain, not in a file.
- Uploads go to the storage address with only the headers the server asked for. The
  session cookie is never sent there.
- Links from the conversation are only opened if they are http or https, and preview
  pictures only if they are https.
- The page has a strict content security policy and message text is sanitised.

## How we checked things

- `go test -race` with a fake Instinct server: sign-in, paging, sync, uploads,
  reactions, topics, the changes feed.
- `live_test.go` against the real service, behind environment variables so it never
  runs by accident.
- A throwaway stub of the Go side so the frontend can run in a normal browser with
  made-up messages. Every visual change was looked at this way, including at the
  narrow popup width.
- GitHub Actions: tests on macOS and Windows, and a job that launches the built app
  on Windows and Linux and takes a screenshot.

## Mistakes worth remembering

- **Shipping the framework's default icon.** The first two releases went out with the
  Wails "W". Look at the built app, not only the source.
- **Building only on our own machine.** A fresh clone failed because the frontend had
  not been built before the Go tests. The release script now builds it first.
- **Windows needed NSIS** installed on the build machine before it could make an
  installer.
- **macOS caches app icons.** After changing the icon the Dock kept the old one until
  the app was re-registered with the system.
- **A menu-bar window placed too early lands off screen.** At launch the status item
  has no position yet, so placement retries until it does.
- **One wide card made the whole chat scroll sideways.** Every block in the
  conversation now has a maximum width tied to the column.
- **The web view can't ask macOS for your location.** Wails doesn't answer WebKit's
  geolocation request, so "Share my location" failed without ever showing a prompt.
  The app now asks Core Location itself (`location_darwin.m`).
- **Right-clicking a word selects it first on macOS.** The app kept the normal text menu
  whenever something was selected, so right-clicking message text never showed react
  or reply. It now checks for a selection made before the click.
- **Your own map pin and links rendered as nothing.** Cards were only drawn for
  Instinct's messages, so a location you shared showed as an empty bubble.

## What is not built yet

- A still frame for a video you send. The app makes one and uploads it when Instinct
  offers a place for it, but Instinct offered none for the clip we tried.
- What a failed send looks like. The app stops the status line and refetches on
  `chat_send_refused`, `chat_send_exhausted`, `desktop_chat_failed` and
  `desktop_chat_no_response`, but none of these has been seen live.
- Publishing, sharing or deleting a file Instinct made. The app lists files and opens
  them; changing them is left to the phone, because those requests change your account
  and their inputs are not known.
- Typed prompts are shown from their text, plan and device name, with Approve and
  Don't when no choices are listed. The structured `payloadJson` is not read, and no
  plan or device prompt has been seen live.
- A step can be opened to see what it was asked to do (`toolInvocation.arguments`), and a
  message sent with edited drafts says so (`sentDraftEdits`). Both are tested with sample
  data only. In a live run (sending an email, seven steps) the steps showed while
  Instinct worked, but none were left in the history afterwards, so there was nothing
  to open.
- The Windows tray, shortcut and popup compile and pass a launch check, but have not
  been tried by a person on a real Windows machine.
