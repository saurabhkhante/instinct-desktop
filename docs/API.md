# Instinct API notes

How the unofficial clients in this repo talk to Instinct. Instinct doesn't publish this API; these notes
describe what the official web app does, so they can change without warning. If something here stops
working, please open an issue.

## Authentication

- You sign in at `app.instinct.com` as usual (phone + SMS code, or passkey).
- The durable credential is an httpOnly cookie, **`__Host-instinct_session`**, set for `api.instinct.com`.
  A second cookie, `instinct_gated_code`, is sent along when present.
- That cookie alone authorizes API calls; no bearer token is needed.
- The server may send a new value with `Set-Cookie` as you use it. Clients should keep the latest value.
- An `authentication required` GraphQL error (or HTTP 401) means the session is gone: sign in again.

The clients never see your password. They read the session cookie from your browser's cookie store
(or you paste it), keep it on your computer, and send it only to `api.instinct.com`.

### Cloudflare

`api.instinct.com` is behind Cloudflare, which rejects clients whose TLS handshake doesn't look like a
browser (HTTP 403, error 1010). Both clients present a Chrome TLS fingerprint with matching
browser headers (`origin`/`referer: https://app.instinct.com`, `x-instinct-client: web`).

## GraphQL

`POST https://api.instinct.com/-/api/graphql` with `{"query": "...", "variables": {...}}`.
Plain GraphQL, not persisted queries. Introspection is disabled.

### Who am I

```graphql
query { authSession { user { id name } } }
```

### The main chat

```graphql
mutation { getOrCreatePersistentChat(source: APP) { id title status } }
```

### Send a message

```graphql
mutation ($input: SendPersistentChatMessageInput!) {
  sendPersistentChatMessage(input: $input) { chatId }
}
# variables:
# { "input": { "source": "APP", "message": "hi", "draftEdits": [], "clientMessageId": "<random hex>" } }
```

`clientMessageId` comes back on your message in history, which lets a client match the echo to the
bubble it already drew, and makes retries safe.

### History

Newest page, oldest first. `cursor` pages backwards:

```graphql
query ($chatId: ID!, $limit: Int, $cursor: String) {
  chatHistory(chatId: $chatId, source: APP, limit: $limit, cursor: $cursor) {
    cursor
    events {
      id type createdAt
      message { role content clientMessageId origin { agentDisplayName } attachments { kind filename } }
      error { message }
      toolInvocation { toolName }
    }
  }
}
```

Everything after a given event, oldest first, paged with `hasMoreAfter`:

```graphql
query ($chatId: ID!, $after: ID!, $limit: Int) {
  chatHistory(chatId: $chatId, source: APP, limit: $limit, after: $after) {
    hasMoreAfter
    events { id type createdAt message { role content clientMessageId } }
  }
}
```

- `createdAt` is Unix **seconds**.
- Event ids (`chatevent-…`) sort by time as plain strings.
- `role` is `user` or `assistant`.

## Live events (SSE)

1. Get a short-lived ticket (about 10 minutes):
   ```graphql
   mutation { createClientEventsTicket { ticket expiresAt streamUrl } }
   ```
2. `GET https://api.instinct.com<streamUrl>` (currently `/client-events/ticket-stream`) with
   `Accept: text/event-stream` and `Authorization: Bearer <ticket>`.

The stream sends comments (`: connected`, `: ping` keep-alives) and JSON `data:` events. **Message text
is not in the stream**; events tell you something changed, and you fetch it.

| `type` | Fields | Meaning |
|---|---|---|
| `chat.changed` | `reason: "chat_event_created"`, `channel: "app"`, `latestEventId` | A conversation event was added: fetch new history |
| `chat.changed` | `channel: "internal"` | Internal steps; not for display |
| `chat.changed` | `reason: "message_read"` / `"chat_wake_changed"` | Read receipts / wake state; ignore |
| `chat.typing` | `state`, `expiresInMs` | Instinct is typing |
| `chat.run` | `state: "started" \| "working" \| "stopped"`, `expiresInMs`, and on "working" an `icon` (e.g. `search`) and `turn` | A reply turn started, is doing a kind of work, or ended |

Rather than fetching only `latestEventId`, the desktop app asks for every event after the newest one it
has shown (`chatHistory(after:)`). That way nothing is missed when several events arrive at once or the
stream drops for a while.

## Not supported

- The device-code "enter a code" CLI login exists in the API but is restricted to Instinct staff, so it
  can't be used by normal accounts.
- Connectors, files and WhatsApp linking aren't implemented by these clients.

## Attachments

Sending a file takes three steps:

1. Reserve an upload. `sha256` is the **base64** (not hex) SHA-256 of the bytes.
   ```
   mutation ($input: CreateAppChatUploadInput!) {
     createAppChatUpload(input: $input) {
       uploadId uploadUrl uploadMethod uploadHeaders { name value }
     }
   }
   # input: { mimeType: String!, byteSize: Int!, sha256: String!, filename: String, durationMs: Int }
   ```
2. Send the bytes to `uploadUrl` with `uploadMethod` and exactly the `uploadHeaders` returned. This is a
   storage host, so do not send the session cookie.
3. Send the message with `uploadIds: [uploadId, …]` in `SendPersistentChatMessageInput`.

Messages in history carry `attachments { kind filename mimeType byteSize width height signedUrl thumbUrl
screenUrl durationMs }`. The URLs are signed and expire.

The stream also reports hidden work: `chat.changed` with `reason: "chat_event_created"` and
`channel: "internal"` fires once per behind-the-scenes step. The desktop app counts these for its
"Working on it, N steps" line; their content is not readable through the app channel.

Read receipts: each of your messages in history has `message.readAt`, and the stream sends
`chat.changed` with `reason: "message_read"`, `channel: "app"` and `readAt` when Instinct reads one.

Reactions, replies, link previews: a history message carries `reactions { user instinct }` (emoji),
`replyTo { preview }`, `linkPreview { url title description imageUrl place { name } }`, `location { lat lng }`
and `threadId` / `threadTitle`. To react, call `sendPersistentChatMessage` with an empty `message`,
no `clientMessageId`, and `reaction: { targetEventId, emoji }`. To answer one message, add `replyToEventId`.

Attachments: reactions to one attachment arrive as `attachmentReactions { attachmentIndex user instinct }`;
to send one add `attachmentIndex` to `reaction`. `replyTo` also has `eventId` and `attachmentIndex`; to
answer one attachment send `replyToAttachmentIndex` with `replyToEventId`. A voice attachment has
`waveform` (a string) and `durationMs`.

The send input has exactly these fields: `source`, `message`, `clientMessageId`, `uploadIds`,
`replyToEventId`, `replyToAttachmentIndex`, `reaction`, `location`, `draftEdits`
(`[{ eventId, label, originalContent, userValue }]`). There is no thread field and no prompt-answer
field, and no other mutation for either. A reply to a message that is in a thread joins that thread
(checked live). The app answers a prompt by replying to it with the chosen option's text.

Voice notes: `createAppChatUpload` takes `durationMs` only together with `waveform`, only for audio, and
`waveform` must be base64 of 1 to 64 bytes. It comes back unchanged on the attachment. A picture
attachment has `thumbhash` (base64 ThumbHash). `posterUploadUrl` came back empty for a plain mp4.

Location: send `location: { lat, lng }` with an empty `message`. It comes back as a message with `location`.

Typing a link: `appChatLinkPreview(url) { url title description imageUrl }`.

Uploads: `createAppChatUpload` input also takes `durationMs` and `waveform`; the reservation also returns
`posterUploadUrl` and `posterUploadHeaders { name value }`, where a JPEG still for a video is PUT.

Topics: `chatThreads(chatId, limit, cursor) { threads { id title icon preview replyCount lastActivityAt } }`,
`chatThreadSearch(chatId, query, limit)` with the same shape, and `chatThread(chatId, threadId, limit)`
for one topic's events. Other event kinds in history: `interaction` (Instinct asking for a decision),
`interactionResponse`, and `draftField`.

Edits and deletions: `chatHistory` returns a `changeCursor`; `chatHistoryChanges(chatId, since)` returns
`{ cursor hasMore changes { eventId deleted event } }`. Drafts are edited with
`updateDraftField(chatId, eventId, value) { content userValue }`. A `connectorCard { kind connector title }`
event asks the user to connect a service.
