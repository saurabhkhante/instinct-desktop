import './style.css';
import { marked } from 'marked';
import DOMPurify from 'dompurify';
import {
  Boot, Resume, ConnectBrowser, ConnectWithCookie, LoadOlder, Send, SignOut,
  SetNotifications, Notify,
} from '../wailsjs/go/main/App';
import { EventsOn, BrowserOpenURL } from '../wailsjs/runtime/runtime';

// ---- dom ------------------------------------------------------------------------

const $ = (id) => document.getElementById(id);
const ui = {
  dot: $('dot'), title: $('title'), subtitle: $('subtitle'),
  menuWrap: $('menuWrap'), menuBtn: $('menuBtn'), menu: $('menu'),
  notifyRow: $('notifyRow'), notifyToggle: $('notifyToggle'), menuFoot: $('menuFoot'),
  banner: $('banner'), bannerText: $('bannerText'), bannerAction: $('bannerAction'),
  log: $('log'), older: $('older'), messages: $('messages'), typing: $('typing'), jump: $('jump'),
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
  activity: { typing: 0, run: 0 }, // expiry timestamps (ms)
  awaitingUntil: 0, // after we send, show dots until a reply (or timeout)
  lastDay: '',
  firstDay: '',
  busy: false,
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

function buildBubble(m) {
  const el = document.createElement('div');
  el.dataset.id = m.id || '';
  if (m.at) el.title = new Date(m.at).toLocaleString();
  switch (m.kind) {
    case 'user':
      el.className = 'msg me';
      el.textContent = m.content;
      break;
    case 'assistant':
      el.className = 'msg bot md';
      renderMarkdown(el, m.content);
      if (m.who && m.who !== 'Instinct') {
        const who = document.createElement('div');
        who.className = 'who';
        who.textContent = m.who;
        el.prepend(who);
      }
      break;
    case 'tool':
      el.className = 'note';
      el.textContent = `Used ${m.content}`;
      break;
    case 'error':
      el.className = 'note err';
      el.textContent = m.content;
      break;
    default:
      return null;
  }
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
    ui.messages.appendChild(el);
    if (m.kind === 'assistant' || m.kind === 'error') {
      gotReply = true;
      if (live) maybeNotify(m);
    }
  }
  if (gotReply) state.awaitingUntil = 0;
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
  ui.log.scrollTop += ui.log.scrollHeight - before;
}

function resetLog() {
  ui.messages.textContent = '';
  state.rendered.clear();
  state.pending.clear();
  state.lastDay = '';
  state.firstDay = '';
  state.awaitingUntil = 0;
  state.activity = { typing: 0, run: 0 };
  refreshTyping();
}

// ---- typing indicator -----------------------------------------------------------

let typingTimer = null;
function refreshTyping() {
  const now = Date.now();
  const until = Math.max(state.activity.typing, state.activity.run, state.awaitingUntil);
  const show = until > now && state.connState === 'live';
  const stick = nearBottom();
  ui.typing.hidden = !show;
  if (show && stick) scrollToBottom();
  clearTimeout(typingTimer);
  if (show) typingTimer = setTimeout(refreshTyping, until - now + 50);
}

// ---- status ---------------------------------------------------------------------

function setConn(s, detail = '') {
  state.connState = s;
  ui.dot.className = 'dot ' + ({ live: 'on', connecting: 'wait', reconnecting: 'wait', offline: 'off', expired: 'off' }[s] || '');
  ui.title.textContent = state.user || 'Instinct';
  const sub = {
    live: state.source ? `Connected · ${state.source}` : 'Connected',
    connecting: 'Connecting…',
    reconnecting: 'Reconnecting…',
    offline: 'Offline',
    expired: 'Session expired',
  }[s] || '';
  ui.subtitle.textContent = sub;

  ui.banner.hidden = !['reconnecting', 'offline', 'expired'].includes(s) || !ui.gate.hidden;
  ui.bannerAction.hidden = true;
  if (s === 'reconnecting') ui.bannerText.textContent = 'Connection lost — reconnecting…';
  if (s === 'offline') {
    ui.bannerText.textContent = detail || 'Offline — retrying…';
    showBannerAction('Retry now', reconnect);
  }
  if (s === 'expired') {
    ui.bannerText.textContent = 'Your Instinct session expired.';
    showBannerAction('Connect again', () => showGate(detail || 'Your session expired. Sign in at app.instinct.com, then connect again.'));
  }
  ui.send.disabled = s !== 'live';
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
  ui.dot.className = 'dot';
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

async function deliver(text, clientId, bubble) {
  bubble.classList.add('pending');
  bubble.classList.remove('failed');
  bubble.querySelector('.retry')?.remove();
  state.awaitingUntil = Date.now() + 45000;
  refreshTyping();
  try {
    await Send(text, clientId);
    bubble.classList.remove('pending');
  } catch (e) {
    state.awaitingUntil = 0;
    refreshTyping();
    bubble.classList.remove('pending');
    bubble.classList.add('failed');
    const r = document.createElement('button');
    r.className = 'retry';
    r.textContent = `Not sent — ${errText(e)} · Retry`;
    r.onclick = () => deliver(text, clientId, bubble);
    bubble.appendChild(r);
  }
}

function send() {
  const text = ui.input.value.trim();
  if (!text || state.connState !== 'live') return;
  const clientId = newClientId();
  const bubble = document.createElement('div');
  bubble.className = 'msg me';
  const span = document.createElement('span');
  span.textContent = text;
  bubble.appendChild(span);
  state.pending.set(clientId, bubble);
  const day = dayLabel(Date.now());
  if (day !== state.lastDay) {
    ui.messages.appendChild(dayDivider(day));
    state.lastDay = day;
  }
  ui.messages.appendChild(bubble);
  ui.input.value = '';
  autosize();
  scrollToBottom();
  deliver(text, clientId, bubble);
}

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
  Notify(m.kind === 'error' ? 'Instinct — error' : (m.who || 'Instinct'), plain(m.content));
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
document.addEventListener('keydown', (e) => { if (e.key === 'Escape') closeMenu(); });
$('reconnectItem').addEventListener('click', reconnect);
$('signOutItem').addEventListener('click', signOut);
ui.notifyToggle.addEventListener('change', () => SetNotifications(ui.notifyToggle.checked));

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
ui.input.addEventListener('input', autosize);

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
    ui.older.textContent = `Couldn't load — ${errText(e)}. Try again`;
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
  state.activity[a.kind === 'run' ? 'run' : 'typing'] = until;
  if (!a.active && a.kind === 'run') state.awaitingUntil = 0;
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
  ui.menuFoot.textContent = `Instinct Desktop ${b.version} · unofficial`;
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
