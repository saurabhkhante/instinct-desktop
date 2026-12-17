import '@fontsource-variable/fraunces/index.css';
import '@fontsource-variable/fraunces/wght-italic.css';
import '@fontsource-variable/hanken-grotesk/index.css';
import './style.css';
import { marked } from 'marked';
import DOMPurify from 'dompurify';
import {
  Boot, Resume, ConnectBrowser, ConnectWithCookie, LoadOlder, Send, SendFiles, SignOut,
  SetNotifications, Notify, SetLayout, HideWindow,
} from '../wailsjs/go/main/App';
import { EventsOn, BrowserOpenURL } from '../wailsjs/runtime/runtime';

// ---- dom ------------------------------------------------------------------------

const $ = (id) => document.getElementById(id);
const ui = {
  mark: $('mark'), title: $('title'), subtitle: $('subtitle'),
  menuWrap: $('menuWrap'), menuBtn: $('menuBtn'), menu: $('menu'),
  notifyRow: $('notifyRow'), notifyToggle: $('notifyToggle'), menuFoot: $('menuFoot'),
  banner: $('banner'), bannerText: $('bannerText'), bannerAction: $('bannerAction'),
  log: $('log'), older: $('older'), messages: $('messages'), empty: $('empty'), jump: $('jump'),
  activity: $('activity'), activityLabel: $('activityLabel'), activityMeta: $('activityMeta'),
  themeItem: $('themeItem'), themeVal: $('themeVal'),
  layoutItem: $('layoutItem'), layoutVal: $('layoutVal'), hotkeyNote: $('hotkeyNote'),
  tray: $('tray'), attach: $('attach'), filePick: $('filePick'), composerErr: $('composerErr'), drop: $('drop'),
  gate: $('gate'), connectBtn: $('connectBtn'), gateErr: $('gateErr'),
  pasteToggle: $('pasteToggle'), pastePanel: $('pastePanel'), pasteInput: $('pasteInput'), pasteBtn: $('pasteBtn'),
  composer: $('composer'), input: $('input'), send: $('send'),
};

const isMac = navigator.platform.toUpperCase().includes('MAC');
if (!isMac) document.querySelectorAll('kbd').forEach((k) => { k.textContent = k.textContent.replace('⌘', 'Ctrl+'); });

marked.setOptions({ gfm: true, breaks: true });

// ---- state ----------------------------------------------------------------------

const state = {
  user: '',
  source: '',
  connState: 'idle', // idle | connecting | live | reconnecting | offline | expired
  rendered: new Set(), // event ids already on screen
  pending: new Map(), // clientId -> bubble element
  activity: { typing: 0, run: 0, step: 0 }, // expiry timestamps (ms)
  steps: 0, // behind-the-scenes steps seen during this turn
  workingSince: 0,
  awaitingUntil: 0, // after we send, show dots until a reply (or timeout)
  lastDay: '',
  firstDay: '',
  busy: false,
  files: [], // attachments waiting in the composer: { name, mime, size, data (base64), url (blob) }
  layout: 'window',
};

const errText = (e) => (e && e.message) ? e.message : String(e ?? 'Something went wrong');

// ---- rendering ------------------------------------------------------------------

function nearBottom() {
  return ui.log.scrollHeight - ui.log.scrollTop - ui.log.clientHeight < 80;
}

function scrollToBottom() {
  ui.log.scrollTop = ui.log.scrollHeight;
  ui.jump.hidden = true;
}

function dayLabel(ms) {
  const d = new Date(ms);
  const today = new Date();
  const yest = new Date(Date.now() - 86400000);
  if (d.toDateString() === today.toDateString()) return 'Today';
  if (d.toDateString() === yest.toDateString()) return 'Yesterday';
  return d.toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric', year: d.getFullYear() === today.getFullYear() ? undefined : 'numeric' });
}

function dayDivider(label) {
  const el = document.createElement('div');
  el.className = 'day';
  el.textContent = label;
  return el;
}

function renderMarkdown(el, text) {
  el.innerHTML = DOMPurify.sanitize(marked.parse(text), {
    FORBID_TAGS: ['style', 'img', 'iframe', 'form', 'input'],
    FORBID_ATTR: ['style'],
  });
}

const timeLabel = (ms) => new Date(ms).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });

// "search_web" / "calendar.listEvents" -> "Search web" / "Calendar list events"
function stepLabel(tool) {
  const words = String(tool).replace(/([a-z])([A-Z])/g, '$1 $2').replace(/[._\-:/]+/g, ' ').trim().toLowerCase();
  return words ? words[0].toUpperCase() + words.slice(1) : 'Used a tool';
}

// A reply that is nothing but one link reads better as a card than as a raw URL.
function linkCard(el) {
  if (el.children.length !== 1 || el.firstElementChild.tagName !== 'P') return;
  const p = el.firstElementChild;
  const a = p.children.length === 1 && p.firstElementChild.tagName === 'A' ? p.firstElementChild : null;
  if (!a || p.textContent.trim() !== a.textContent.trim()) return;
  let u;
  try { u = new URL(a.getAttribute('href')); } catch { return; }
  if (!/^https?:$/.test(u.protocol)) return;
  const host = u.hostname.replace(/^www\./, '');
  let title = a.textContent.trim() === a.getAttribute('href') ? '' : a.textContent.trim();
  if (!title && /(^|\.)google\.[a-z.]+$/.test(host) && u.pathname.startsWith('/maps')) {
    const q = u.searchParams.get('query') || u.searchParams.get('q') || u.searchParams.get('destination');
    title = q ? `Map: ${q}` : 'Open in Google Maps';
  }
  if (!title) {
    const tail = decodeURIComponent(u.pathname.split('/').filter(Boolean).pop() || '').replace(/[-_+]+/g, ' ');
    title = tail && tail.length > 2 ? tail : host;
  }
  a.className = 'linkcard';
  el.classList.add('bare');
  a.textContent = '';
  const glyph = document.createElement('span');
  glyph.className = 'linkcard-glyph';
  glyph.textContent = host[0].toUpperCase();
  const text = document.createElement('span');
  text.className = 'linkcard-text';
  const t = document.createElement('span'); t.className = 'linkcard-title'; t.textContent = title;
  const h = document.createElement('span'); h.className = 'linkcard-host'; h.textContent = host;
  text.append(t, h);
  a.append(glyph, text);
}

const sizeLabel = (n) => (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : n >= 1024 ? `${Math.round(n / 1024)} KB` : n ? `${n} B` : '');
const extLabel = (name) => ((name || '').includes('.') ? name.split('.').pop().slice(0, 4).toUpperCase() : 'FILE');

function fileChip(f) {
  const a = document.createElement('a');
  a.className = 'filechip';
  if (f.url && !f.url.startsWith('blob:')) a.href = f.url;
  const glyph = document.createElement('span');
  glyph.className = 'chip-glyph';
  glyph.textContent = extLabel(f.name);
  const text = document.createElement('span');
  text.style.minWidth = '0';
  const name = document.createElement('div'); name.className = 'filechip-name'; name.textContent = f.name || 'Attachment';
  const size = document.createElement('div'); size.className = 'filechip-size'; size.textContent = sizeLabel(f.size) || f.kind;
  text.append(name, size);
  a.append(glyph, text);
  return a;
}

// Attachments on a message: pictures inline, sound playable, anything else as a chip.
function filesBlock(files) {
  const box = document.createElement('div');
  box.className = 'files';
  for (const f of files) {
    const src = f.preview || f.url;
    if (f.kind === 'image' && src) {
      const a = document.createElement('a');
      a.className = 'shot';
      if (f.url && !f.url.startsWith('blob:')) a.href = f.url;
      const img = document.createElement('img');
      img.alt = f.name || 'Image';
      img.loading = 'lazy';
      if (f.width && f.height) { img.width = f.width; img.height = f.height; }
      // Signed links expire; fall back to a plain chip rather than a broken picture.
      img.onerror = () => a.replaceWith(fileChip(f));
      img.src = src;
      a.appendChild(img);
      box.appendChild(a);
    } else if (f.kind === 'audio' && f.url) {
      const au = document.createElement('audio');
      au.controls = true; au.preload = 'none'; au.src = f.url;
      box.appendChild(au);
    } else {
      box.appendChild(fileChip(f));
    }
  }
  return box;
}

const COPY_ICON = '<svg viewBox="0 0 16 16" aria-hidden="true"><rect x="5.5" y="5.5" width="8" height="8" rx="2" fill="none" stroke="currentColor" stroke-width="1.3"/><path d="M10.5 3.5v-.5a1.5 1.5 0 0 0-1.5-1.5H4A1.5 1.5 0 0 0 2.5 3v5A1.5 1.5 0 0 0 4 9.5h.5" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/></svg>';
const CHECK_ICON = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 8.5l3 3 6-7" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/></svg>';

function metaLine(m) {
  const meta = document.createElement('div');
  meta.className = 'meta';
  const time = document.createElement('span');
  time.className = 'time';
  time.textContent = m.at ? timeLabel(m.at) : '';
  meta.appendChild(time);
  return meta;
}

// Like the phone app: "Read 4:48 pm" under the most recent message of ours that
// Instinct has read, and nowhere else.
function refreshRead() {
  const mine = [...ui.messages.querySelectorAll('.turn.me')];
  let last = null;
  for (const el of mine) if (el.dataset.readAt) last = el;
  for (const el of mine) {
    const on = el === last;
    el.classList.toggle('read', on);
    let tag = el.querySelector('.readtag');
    if (on && !tag) {
      tag = document.createElement('span');
      tag.className = 'readtag';
      el.querySelector('.meta').prepend(tag);
    }
    if (on) tag.textContent = 'Read';
    else tag?.remove();
    const time = el.querySelector('.time');
    if (time && !el.classList.contains('pending') && !el.classList.contains('failed')) {
      const at = on ? Number(el.dataset.readAt) : Number(el.dataset.at || 0);
      if (at) time.textContent = timeLabel(at);
    }
  }
}

function userTurn(text, m = {}) {
  const el = document.createElement('div');
  el.className = 'turn me';
  if (m.files?.length) el.appendChild(filesBlock(m.files));
  if (text) {
    const bubble = document.createElement('div');
    bubble.className = 'bubble';
    bubble.textContent = text;
    el.appendChild(bubble);
  }
  el.appendChild(metaLine(m));
  if (m.readAt) el.dataset.readAt = String(m.readAt);
  if (m.at) el.dataset.at = String(m.at);
  return el;
}

function buildBubble(m) {
  let el;
  switch (m.kind) {
    case 'user':
      el = userTurn(m.content, m);
      break;
    case 'assistant': {
      el = document.createElement('div');
      el.className = 'turn bot';
      if (m.who && m.who !== 'Instinct') {
        const who = document.createElement('div');
        who.className = 'who';
        who.textContent = m.who;
        el.appendChild(who);
      }
      const body = document.createElement('div');
      body.className = 'md';
      renderMarkdown(body, m.content);
      linkCard(body);
      const meta = metaLine(m);
      if (m.content && !body.classList.contains('bare')) {
        const copy = document.createElement('button');
        copy.className = 'copy';
        copy.title = 'Copy';
        copy.setAttribute('aria-label', 'Copy message');
        copy.innerHTML = COPY_ICON;
        copy.onclick = async () => {
          try { await navigator.clipboard.writeText(m.content); copy.innerHTML = CHECK_ICON; copy.title = 'Copied'; } catch { copy.title = 'Could not copy'; }
          setTimeout(() => { copy.innerHTML = COPY_ICON; copy.title = 'Copy'; }, 1400);
        };
        body.appendChild(copy);
      }
      if (m.content) el.appendChild(body);
      if (m.files?.length) el.appendChild(filesBlock(m.files));
      el.appendChild(meta);
      break;
    }
    case 'tool':
      el = document.createElement('div');
      el.className = 'step';
      el.textContent = stepLabel(m.content);
      if (m.at) el.title = new Date(m.at).toLocaleString();
      break;
    case 'error':
      el = document.createElement('div');
      el.className = 'note err';
      el.textContent = m.content;
      break;
    default:
      return null;
  }
  el.dataset.id = m.id || '';
  return el;
}

// appendMessages renders new messages at the bottom. live=true means they
// arrived while the app was open (may notify).
function appendMessages(list, live) {
  const stick = nearBottom();
  let gotReply = false;
  for (const m of list) {
    if (state.rendered.has(m.id)) continue;
    state.rendered.add(m.id);
    // Our own message coming back: confirm the pending bubble instead of adding one.
    if (m.kind === 'user' && m.clientId && state.pending.has(m.clientId)) {
      const b = state.pending.get(m.clientId);
      state.pending.delete(m.clientId);
      b.classList.remove('pending', 'failed');
      b.dataset.id = m.id;
      b.querySelector('.retry')?.remove();
      if (m.at) { b.querySelector('.time').textContent = timeLabel(m.at); b.dataset.at = String(m.at); }
      if (m.readAt) b.dataset.readAt = String(m.readAt);
      continue;
    }
    const day = m.at ? dayLabel(m.at) : state.lastDay;
    if (day && day !== state.lastDay) {
      ui.messages.appendChild(dayDivider(day));
      state.lastDay = day;
      if (!state.firstDay) state.firstDay = day;
    }
    const el = buildBubble(m);
    if (!el) continue;
    if (live) el.classList.add('fresh');
    ui.messages.appendChild(el);
    if (m.kind === 'assistant' || m.kind === 'error') {
      gotReply = true;
      if (live) maybeNotify(m);
    }
  }
  if (gotReply) { state.awaitingUntil = 0; state.activity.typing = 0; }
  ui.empty.hidden = ui.messages.childElementCount > 0;
  refreshRead();
  refreshTyping();
  if (stick) scrollToBottom();
  else if (live && list.length) ui.jump.hidden = false;
}

function prependMessages(list) {
  const before = ui.log.scrollHeight;
  const frag = document.createDocumentFragment();
  let lastDay = '';
  for (const m of list) {
    if (state.rendered.has(m.id)) continue;
    state.rendered.add(m.id);
    const day = m.at ? dayLabel(m.at) : lastDay;
    if (day && day !== lastDay) {
      frag.appendChild(dayDivider(day));
      lastDay = day;
    }
    const el = buildBubble(m);
    if (el) frag.appendChild(el);
  }
  // Avoid a duplicate divider where the pages meet.
  const firstDivider = ui.messages.querySelector('.day');
  if (firstDivider && lastDay && firstDivider.textContent === lastDay && firstDivider === ui.messages.firstChild) {
    firstDivider.remove();
  }
  ui.messages.prepend(frag);
  refreshRead();
  ui.log.scrollTop += ui.log.scrollHeight - before;
}

function resetLog() {
  ui.messages.textContent = '';
  state.rendered.clear();
  state.pending.clear();
  state.lastDay = '';
  state.firstDay = '';
  state.awaitingUntil = 0;
  state.activity = { typing: 0, run: 0, step: 0 };
  state.steps = 0;
  ui.empty.hidden = true;
  refreshTyping();
}

// ---- live activity: what Instinct is doing right now -----------------------------

let typingTimer = null;
function refreshTyping() {
  const now = Date.now();
  const { typing, run, step } = state.activity;
  const until = Math.max(typing, run, step, state.awaitingUntil);
  const show = until > now && state.connState === 'live';
  const stick = nearBottom();
  if (!show) { state.steps = 0; state.workingSince = 0; }
  else if (!state.workingSince) state.workingSince = now;
  ui.activity.hidden = !show;
  if (show) {
    const working = Math.max(run, step) > now;
    ui.activityLabel.textContent = typing > now ? 'Writing a reply' : working ? 'Working on it' : 'Sent to Instinct';
    const secs = Math.floor((now - state.workingSince) / 1000);
    const parts = [];
    if (state.steps > 0) parts.push(state.steps === 1 ? '1 step' : `${state.steps} steps`);
    if (secs >= 3) parts.push(`${Math.floor(secs / 60)}:${String(secs % 60).padStart(2, '0')}`);
    ui.activityMeta.textContent = parts.join(', ');
    if (stick) scrollToBottom();
  }
  clearTimeout(typingTimer);
  if (show) typingTimer = setTimeout(refreshTyping, Math.min(1000, until - now + 50));
}

// ---- status ---------------------------------------------------------------------

function setConn(s, detail = '') {
  state.connState = s;
  ui.mark.className = 'mark ' + ({ live: 'on', connecting: 'wait', reconnecting: 'wait', offline: 'off', expired: 'off' }[s] || '');
  ui.title.textContent = 'Instinct';
  const sub = {
    live: state.user && state.user !== 'Instinct' ? `Signed in as ${state.user}` : 'Connected',
    connecting: 'Connecting…',
    reconnecting: 'Reconnecting…',
    offline: 'Offline',
    expired: 'Session expired',
  }[s] || '';
  ui.subtitle.textContent = sub;

  ui.banner.hidden = !['reconnecting', 'offline', 'expired'].includes(s) || !ui.gate.hidden;
  ui.bannerAction.hidden = true;
  if (s === 'reconnecting') ui.bannerText.textContent = 'Connection lost. Reconnecting…';
  if (s === 'offline') {
    ui.bannerText.textContent = detail || 'You are offline. Retrying…';
    showBannerAction('Retry now', reconnect);
  }
  if (s === 'expired') {
    ui.bannerText.textContent = 'Your Instinct session expired.';
    showBannerAction('Connect again', () => showGate(detail || 'Your session expired. Sign in at app.instinct.com, then connect again.'));
  }
  refreshSend();
  refreshTyping();
}

function showBannerAction(label, fn) {
  ui.bannerAction.textContent = label;
  ui.bannerAction.onclick = fn;
  ui.bannerAction.hidden = false;
}

// ---- gate -----------------------------------------------------------------------

function showGate(message = '') {
  ui.gate.hidden = false;
  ui.composer.hidden = true;
  ui.menuWrap.hidden = true;
  ui.banner.hidden = true;
  ui.log.hidden = true;
  ui.jump.hidden = true;
  ui.gateErr.textContent = message;
  setGateBusy(false);
  ui.title.textContent = 'Instinct';
  ui.subtitle.textContent = 'Not connected';
  ui.mark.className = 'mark';
}

function showChat() {
  ui.gate.hidden = true;
  ui.log.hidden = false;
  ui.composer.hidden = false;
  ui.menuWrap.hidden = false;
  ui.pasteInput.value = '';
}

function setGateBusy(busy, label = 'Connecting…') {
  state.busy = busy;
  ui.connectBtn.disabled = busy;
  ui.pasteBtn.disabled = busy;
  ui.connectBtn.textContent = busy ? label : 'Connect';
}

// ---- connect --------------------------------------------------------------------

function onConnected(res) {
  state.user = res.name || 'Instinct';
  state.source = res.source || '';
  resetLog();
  showChat();
  appendMessages(res.messages || [], false);
  ui.older.hidden = !res.hasOlder;
  setConn('live');
  scrollToBottom();
  ui.input.focus();
}

async function connectWith(fn, busyLabel) {
  if (state.busy) return;
  ui.gateErr.textContent = '';
  setGateBusy(true, busyLabel);
  try {
    onConnected(await fn());
  } catch (e) {
    const msg = errText(e);
    if (msg !== 'context canceled') showGate(msg);
  } finally {
    setGateBusy(false);
  }
}

async function reconnect() {
  closeMenu();
  if (state.busy) return;
  state.busy = true;
  setConn('connecting');
  try {
    onConnected(await Resume());
  } catch (e) {
    const msg = errText(e);
    if (msg !== 'context canceled') showGate(msg);
  } finally {
    state.busy = false;
  }
}

async function signOut() {
  closeMenu();
  await SignOut();
  state.user = '';
  resetLog();
  showGate('');
}

// ---- sending --------------------------------------------------------------------

function newClientId() {
  const b = new Uint8Array(16);
  crypto.getRandomValues(b);
  return [...b].map((x) => x.toString(16).padStart(2, '0')).join('');
}

async function deliver(text, clientId, bubble, files = []) {
  const time = bubble.querySelector('.time');
  bubble.classList.add('pending');
  bubble.classList.remove('failed');
  bubble.querySelector('.retry')?.remove();
  time.textContent = 'Sending…';
  state.awaitingUntil = Date.now() + 45000;
  refreshTyping();
  try {
    if (files.length) {
      time.textContent = files.length === 1 ? 'Uploading…' : `Uploading ${files.length} files…`;
      await SendFiles(text, clientId, files.map(({ name, mime, data }) => ({ name, mime, data })));
    } else {
      await Send(text, clientId);
    }
    bubble.classList.remove('pending');
    bubble.dataset.at = String(Date.now());
    time.textContent = timeLabel(Date.now());
  } catch (e) {
    state.awaitingUntil = 0;
    refreshTyping();
    bubble.classList.remove('pending');
    bubble.classList.add('failed');
    const r = document.createElement('button');
    r.className = 'retry';
    time.textContent = `Not sent: ${errText(e)}`;
    r.textContent = 'Try again';
    r.onclick = () => deliver(text, clientId, bubble, files);
    bubble.querySelector('.meta').appendChild(r);
  }
}

function send() {
  const text = ui.input.value.trim();
  const files = state.files;
  if ((!text && !files.length) || state.connState !== 'live') return;
  const clientId = newClientId();
  const bubble = userTurn(text, { files: files.map((f) => ({ kind: f.mime.startsWith('image/') ? 'image' : 'file', name: f.name, size: f.size, url: f.url })) });
  state.files = [];
  renderTray();
  localStorage.removeItem('draft');
  bubble.classList.add('fresh');
  state.pending.set(clientId, bubble);
  const day = dayLabel(Date.now());
  if (day !== state.lastDay) {
    ui.messages.appendChild(dayDivider(day));
    state.lastDay = day;
  }
  ui.messages.appendChild(bubble);
  ui.empty.hidden = true;
  ui.input.value = '';
  autosize();
  scrollToBottom();
  deliver(text, clientId, bubble, files);
}

// ---- attachments ----------------------------------------------------------------

const MAX_FILE = 25 * 1024 * 1024;
const MAX_FILES = 10;
let composerErrTimer = null;
function composerError(msg) {
  ui.composerErr.textContent = msg;
  ui.composerErr.hidden = !msg;
  clearTimeout(composerErrTimer);
  if (msg) composerErrTimer = setTimeout(() => composerError(''), 5000);
}

const readBase64 = (file) => new Promise((resolve, reject) => {
  const r = new FileReader();
  r.onload = () => resolve(String(r.result).split(',')[1] || '');
  r.onerror = () => reject(r.error);
  r.readAsDataURL(file);
});

async function addFiles(list) {
  for (const file of list) {
    if (state.files.length >= MAX_FILES) { composerError(`You can attach up to ${MAX_FILES} files at a time.`); break; }
    if (file.size > MAX_FILE) { composerError(`${file.name} is larger than 25 MB.`); continue; }
    if (!file.size) continue;
    try {
      const data = await readBase64(file);
      const mime = file.type || 'application/octet-stream';
      const pasted = !file.name || /^image\.(png|jpe?g|gif|webp)$/i.test(file.name);
      const name = pasted && mime.startsWith('image/') ? `Pasted image.${mime.split('/')[1].replace('jpeg', 'jpg')}` : file.name;
      state.files.push({ name, mime, size: file.size, data, url: URL.createObjectURL(file) });
    } catch {
      composerError(`Couldn't read ${file.name}.`);
    }
  }
  renderTray();
  ui.input.focus();
}

function renderTray() {
  ui.tray.textContent = '';
  ui.tray.hidden = state.files.length === 0;
  state.files.forEach((f, i) => {
    const chip = document.createElement('div');
    const isImage = f.mime.startsWith('image/');
    chip.className = 'chip' + (isImage ? ' image' : '');
    if (isImage) {
      const img = document.createElement('img');
      img.src = f.url; img.alt = f.name;
      chip.appendChild(img);
    } else {
      const g = document.createElement('span');
      g.className = 'chip-glyph'; g.textContent = extLabel(f.name);
      chip.appendChild(g);
    }
    const name = document.createElement('span');
    name.className = 'chip-name'; name.textContent = f.name;
    const x = document.createElement('button');
    x.className = 'chip-x'; x.textContent = '×'; x.setAttribute('aria-label', `Remove ${f.name}`);
    x.onclick = () => { state.files.splice(i, 1); renderTray(); };
    chip.append(name, x);
    ui.tray.appendChild(chip);
  });
  refreshSend();
}

function refreshSend() {
  ui.send.disabled = state.connState !== 'live' || (!ui.input.value.trim() && !state.files.length);
}

ui.attach.addEventListener('click', () => ui.filePick.click());
ui.filePick.addEventListener('change', () => { addFiles([...ui.filePick.files]); ui.filePick.value = ''; });
ui.input.addEventListener('paste', (e) => {
  const files = [...(e.clipboardData?.files || [])];
  if (!files.length) return;
  e.preventDefault();
  addFiles(files);
});

// Drag files anywhere onto the window.
let dragDepth = 0;
const hasFiles = (e) => [...(e.dataTransfer?.types || [])].includes('Files');
window.addEventListener('dragenter', (e) => { if (!hasFiles(e) || !ui.gate.hidden) return; e.preventDefault(); dragDepth += 1; ui.drop.hidden = false; });
window.addEventListener('dragover', (e) => { if (hasFiles(e)) e.preventDefault(); });
window.addEventListener('dragleave', () => { dragDepth = Math.max(0, dragDepth - 1); if (!dragDepth) ui.drop.hidden = true; });
window.addEventListener('drop', (e) => {
  if (!hasFiles(e)) return;
  e.preventDefault();
  dragDepth = 0; ui.drop.hidden = true;
  if (ui.gate.hidden) addFiles([...e.dataTransfer.files]);
});

function autosize() {
  ui.input.style.height = 'auto';
  ui.input.style.height = Math.min(ui.input.scrollHeight, 160) + 'px';
}

// ---- notifications --------------------------------------------------------------

function plain(md) {
  const d = document.createElement('div');
  d.innerHTML = DOMPurify.sanitize(marked.parse(md));
  return (d.textContent || '').replace(/\s+/g, ' ').trim();
}

function maybeNotify(m) {
  if (!ui.notifyToggle.checked) return;
  if (!document.hidden && document.hasFocus()) return;
  Notify(m.kind === 'error' ? 'Instinct error' : (m.who || 'Instinct'), plain(m.content) || (m.files?.length ? 'Sent an attachment' : ''));
}

// ---- menu -----------------------------------------------------------------------

function closeMenu() {
  ui.menu.hidden = true;
  ui.menuBtn.setAttribute('aria-expanded', 'false');
}

ui.menuBtn.addEventListener('click', (e) => {
  e.stopPropagation();
  const open = ui.menu.hidden;
  ui.menu.hidden = !open;
  ui.menuBtn.setAttribute('aria-expanded', String(open));
});
document.addEventListener('click', (e) => { if (!ui.menu.contains(e.target)) closeMenu(); });
document.addEventListener('keydown', (e) => {
  if (e.key !== 'Escape') return;
  if (!ui.menu.hidden) { closeMenu(); return; }
  // Docked, Escape puts the panel away; the hotkey or menu-bar icon brings it back.
  if (state.layout !== 'window' && ui.gate.hidden) HideWindow();
});
$('reconnectItem').addEventListener('click', reconnect);
$('signOutItem').addEventListener('click', signOut);
ui.notifyToggle.addEventListener('change', () => SetNotifications(ui.notifyToggle.checked));

// Appearance: follow the system, or pin light or dark. Remembered on this computer.
const themes = ['auto', 'light', 'dark'];
const systemDark = window.matchMedia('(prefers-color-scheme: dark)');
function applyTheme() {
  const pref = themes.includes(localStorage.getItem('theme')) ? localStorage.getItem('theme') : 'auto';
  const dark = pref === 'dark' || (pref === 'auto' && systemDark.matches);
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
  ui.themeVal.textContent = pref[0].toUpperCase() + pref.slice(1);
  return pref;
}
systemDark.addEventListener('change', applyTheme);
ui.themeItem.addEventListener('click', (e) => {
  e.stopPropagation();
  localStorage.setItem('theme', themes[(themes.indexOf(applyTheme()) + 1) % themes.length]);
  applyTheme();
});
applyTheme();
// Layout: a normal window, or a slim panel docked to a screen edge that stays on top.
const layouts = ['window', 'right', 'left'];
const layoutNames = { window: 'Window', right: 'Docked right', left: 'Docked left', menubar: 'Under menu bar icon' };
function showLayout(l) {
  state.layout = layouts.includes(l) ? l : 'window';
  ui.layoutVal.textContent = layoutNames[state.layout];
  document.body.classList.toggle('docked', state.layout !== 'window');
}
ui.layoutItem.addEventListener('click', async (e) => {
  e.stopPropagation();
  showLayout(await SetLayout(layouts[(layouts.indexOf(state.layout) + 1) % layouts.length]));
});


// A small hello from the person who started this. Click the version five times.
let eggClicks = 0;
let eggTimer = null;
ui.menuFoot.addEventListener('click', () => {
  eggClicks += 1;
  clearTimeout(eggTimer);
  eggTimer = setTimeout(() => { eggClicks = 0; }, 1500);
  if (eggClicks < 5) return;
  eggClicks = 0;
  const original = ui.menuFoot.textContent;
  ui.menuFoot.textContent = '✦ saukan was here — thanks for using this ✦';
  ui.menuFoot.classList.add('egg');
  setTimeout(() => { ui.menuFoot.textContent = original; ui.menuFoot.classList.remove('egg'); }, 4000);
});

// ---- wiring ---------------------------------------------------------------------

ui.connectBtn.addEventListener('click', () => connectWith(ConnectBrowser, 'Looking for your session…'));
ui.pasteToggle.addEventListener('click', () => {
  ui.pastePanel.hidden = !ui.pastePanel.hidden;
  if (!ui.pastePanel.hidden) ui.pasteInput.focus();
});
ui.pasteBtn.addEventListener('click', () => {
  const v = ui.pasteInput.value.trim();
  if (!v) { ui.gateErr.textContent = 'Paste the cookie value first.'; return; }
  connectWith(() => ConnectWithCookie(v), 'Connecting…');
});

ui.send.addEventListener('click', send);
ui.input.addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault();
    send();
  }
});
ui.input.addEventListener('input', () => {
  autosize();
  refreshSend();
  localStorage.setItem('draft', ui.input.value);
});

ui.log.addEventListener('scroll', () => { if (nearBottom()) ui.jump.hidden = true; });
ui.jump.addEventListener('click', scrollToBottom);

ui.older.addEventListener('click', async () => {
  ui.older.disabled = true;
  ui.older.textContent = 'Loading…';
  try {
    const res = await LoadOlder();
    prependMessages(res.messages || []);
    ui.older.hidden = !res.hasOlder;
  } catch (e) {
    ui.older.textContent = `Couldn't load: ${errText(e)}. Try again`;
    ui.older.disabled = false;
    return;
  }
  ui.older.disabled = false;
  ui.older.textContent = 'Load earlier messages';
});

// Links in replies open in the system browser, never inside the app.
ui.messages.addEventListener('click', (e) => {
  const a = e.target.closest('a');
  if (!a) return;
  e.preventDefault();
  const href = a.getAttribute('href') || '';
  if (/^(https?:|mailto:)/i.test(href)) BrowserOpenURL(href);
});

// ---- events from Go -------------------------------------------------------------

EventsOn('instinct:messages', (list) => appendMessages(list || [], true));
EventsOn('instinct:status', (s) => {
  if (ui.gate.hidden === false && s.state !== 'expired') return;
  if (s.state === 'connecting' && state.connState === 'idle') return;
  setConn(s.state, s.detail || '');
});
EventsOn('instinct:activity', (a) => {
  const until = a.active ? Date.now() + (a.ttlMs || 30000) : 0;
  if (a.kind === 'read') {
    // Everything we have sent so far has been read.
    const sent = [...ui.messages.querySelectorAll('.turn.me:not(.pending):not(.failed)')];
    const last = sent[sent.length - 1];
    if (last) { last.dataset.readAt = String(a.at || Date.now()); refreshRead(); }
    return;
  }
  const kind = ['run', 'step'].includes(a.kind) ? a.kind : 'typing';
  if (kind === 'step') {
    // Steps only count while a turn is under way; stragglers after it ends are ignored.
    if (Math.max(state.activity.run, state.awaitingUntil) <= Date.now()) return;
    state.steps += 1;
  }
  state.activity[kind] = until;
  if (!a.active && kind === 'run') { state.awaitingUntil = 0; state.activity.step = 0; }
  refreshTyping();
});
EventsOn('menu:reconnect', () => { if (ui.gate.hidden) reconnect(); });
EventsOn('menu:signout', () => { if (ui.gate.hidden) signOut(); });
EventsOn('menu:focus', () => { if (ui.gate.hidden) ui.input.focus(); else ui.connectBtn.focus(); });

// ---- boot -----------------------------------------------------------------------

(async function boot() {
  let b;
  try {
    b = await Boot();
  } catch (e) {
    showGate(errText(e));
    return;
  }
  ui.notifyToggle.checked = !!b.notifications;
  ui.notifyRow.hidden = !b.canNotify;
  ui.menuFoot.textContent = `Instinct Desktop ${b.version}, unofficial`;
  if (b.canMenubar) layouts.splice(1, 0, 'menubar');
  showLayout(b.layout);
  if (b.hotkey) { ui.hotkeyNote.textContent = `Show or hide from anywhere: ${b.hotkey}`; ui.hotkeyNote.hidden = false; }
  ui.input.value = localStorage.getItem('draft') || '';
  autosize();
  if (!b.hasSession) {
    showGate('');
    return;
  }
  // Auto-connect with the saved session.
  ui.gate.hidden = true;
  ui.log.hidden = false;
  state.source = b.source;
  state.busy = true;
  setConn('connecting');
  try {
    onConnected(await Resume());
  } catch (e) {
    showGate(errText(e));
  } finally {
    state.busy = false;
  }
})();
