import '@fontsource-variable/hanken-grotesk/index.css';
import '@fontsource/instrument-serif/400.css';
import '@fontsource/instrument-serif/400-italic.css';
import './style.css';
import { marked } from 'marked';
import DOMPurify from 'dompurify';
import {
  Boot, Resume, ConnectBrowser, ConnectWithCookie, LoadOlder, SendReply, ReactTo, LinkPreview, SendLocation, ShareMyLocation, Topics, TopicMessages, Files, UpdateDraft, SignOut, Contact,
  SetNotifications, Notify, SetLayout, SetPanelOnTop, HideWindow,
} from '../wailsjs/go/main/App';
import { EventsOn, BrowserOpenURL } from '../wailsjs/runtime/runtime';

// ---- dom ------------------------------------------------------------------------

const $ = (id) => document.getElementById(id);
const ui = {
  mark: $('mark'), title: $('title'), subtitle: $('subtitle'),
  menuWrap: $('menuWrap'), menuBtn: $('menuBtn'), menu: $('menu'),
  notifyRow: $('notifyRow'), notifyToggle: $('notifyToggle'), menuFoot: $('menuFoot'), contactNote: $('contactNote'),
  banner: $('banner'), bannerText: $('bannerText'), bannerAction: $('bannerAction'),
  log: $('log'), older: $('older'), messages: $('messages'), empty: $('empty'), jump: $('jump'),
  activity: $('activity'), activityLabel: $('activityLabel'), activityMeta: $('activityMeta'),
  themeItem: $('themeItem'), themeVal: $('themeVal'),
  layoutItem: $('layoutItem'), layoutVal: $('layoutVal'), onTopRow: $('onTopRow'), onTopToggle: $('onTopToggle'), hotkeyNote: $('hotkeyNote'),
  tray: $('tray'), attach: $('attach'), filePick: $('filePick'), composerErr: $('composerErr'), drop: $('drop'),
  gate: $('gate'), connectBtn: $('connectBtn'), gateErr: $('gateErr'),
  gateWait: $('gateWait'), gateWaitText: $('gateWaitText'),
  pasteToggle: $('pasteToggle'), pastePanel: $('pastePanel'), pasteInput: $('pasteInput'), pasteBtn: $('pasteBtn'),
  composer: $('composer'), input: $('input'), send: $('send'),
  drawerBtn: $('drawerBtn'), drawerSearch: $('drawerSearch'),
  topicsBtn: $('topicsBtn'), topics: $('topics'), topicsBack: $('topicsBack'), topicsSearch: $('topicsSearch'),
  topicsTitle: $('topicsTitle'), topicsClose: $('topicsClose'), topicsBody: $('topicsBody'),
  recBar: $('recBar'), recTime: $('recTime'), recStop: $('recStop'), recDiscard: $('recDiscard'),
  peek: $('peek'), peekTitle: $('peekTitle'), peekHost: $('peekHost'), peekClose: $('peekClose'),
  actions: $('actions'), replyBar: $('replyBar'), replyText: $('replyText'), replyCancel: $('replyCancel'),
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

const PIN_ICON = '<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M10 18s5.5-4.9 5.5-9.3A5.5 5.5 0 0 0 4.5 8.7C4.5 13.1 10 18 10 18z" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"/><circle cx="10" cy="8.5" r="2" fill="none" stroke="currentColor" stroke-width="1.5"/></svg>';

const onlyUrl = (text) => /^https?:\/\/\S+$/.test((text || '').trim());

// Only real map links: Meet, Docs, Calendar and the rest also live on google.com.
function mapQuery(u) {
  const host = u.hostname.replace(/^www\./, '');
  const google = /^google\.[a-z.]+$/.test(host) && /^\/maps(\/|$)/.test(u.pathname);
  const isMap = google || /^maps\.google\.[a-z.]+$/.test(host) || host === 'maps.apple.com' || host === 'maps.app.goo.gl';
  if (!isMap) return null;
  return u.searchParams.get('query') || u.searchParams.get('q') || u.searchParams.get('destination') || u.searchParams.get('address') || '';
}

// A shared link as a card: a map pin for places, the page's picture when
// Instinct sent one, otherwise the site's initial.
function linkCard(link) {
  let u;
  try { u = new URL(link.url); } catch { return null; }
  if (!/^https?:$/.test(u.protocol)) return null;
  const host = u.hostname.replace(/^www\./, '');
  const place = mapQuery(u);
  const a = document.createElement('a');
  a.href = link.url;
  const text = document.createElement('span');
  text.className = 'linkcard-text';
  const t = document.createElement('span'); t.className = 'linkcard-title';
  const h = document.createElement('span'); h.className = 'linkcard-host';
  text.append(t, h);
  if (place !== null || link.place) {
    a.className = 'linkcard';
    const glyph = document.createElement('span');
    glyph.className = 'linkcard-glyph';
    glyph.innerHTML = PIN_ICON;
    t.textContent = link.place || place || 'Map';
    h.textContent = 'Open in Maps';
    a.append(glyph, text);
    return a;
  }
  const tail = decodeURIComponent(u.pathname.split('/').filter(Boolean).pop() || '').replace(/[-_+]+/g, ' ');
  // A Meet path is only a room code, so name the card after what it opens.
  const name = host === 'meet.google.com' ? 'Google Meet' : tail.length > 2 ? tail : host;
  t.textContent = link.title || name;
  h.textContent = host;
  if (link.image) {
    a.className = 'linkcard tall';
    const img = document.createElement('img');
    img.alt = '';
    img.loading = 'lazy';
    img.referrerPolicy = 'no-referrer';
    img.onerror = () => { img.remove(); a.classList.remove('tall'); };
    img.src = link.image;
    a.append(img, text);
    return a;
  }
  a.className = 'linkcard';
  const glyph = document.createElement('span');
  glyph.className = 'linkcard-glyph';
  glyph.textContent = host[0].toUpperCase();
  a.append(glyph, text);
  return a;
}

// Instinct's emoji reaction sits on the corner of the bubble it reacts to.
function setReactions(el, m) {
  const host = el.querySelector('.bubble, .md, .files, .linkcard');
  el.querySelectorAll('.react:not(.on-file)').forEach((x) => x.remove());
  el.dataset.reaction = m.reaction || '';
  el.dataset.myReaction = m.myReaction || '';
  const emoji = [m.reaction, m.myReaction].filter(Boolean).join(' ');
  el.classList.toggle('reacted', !!emoji);
  if (!emoji || !host) return;
  const chip = document.createElement('span');
  chip.className = 'react';
  chip.textContent = emoji;
  host.appendChild(chip);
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
    if (f.failed) {
      // Instinct could not take this one: say so instead of a broken picture.
      const chip = fileChip({ ...f, url: '' });
      chip.classList.add('failed');
      chip.querySelector('.filechip-size').textContent = 'Could not upload';
      box.appendChild(chip);
    } else if (f.kind === 'image' && src) {
      const a = document.createElement('a');
      a.className = 'shot';
      if (f.url && !f.url.startsWith('blob:')) a.href = f.url;
      const img = document.createElement('img');
      img.alt = f.name || 'Image';
      img.loading = 'lazy';
      if (f.width && f.height) { img.width = f.width; img.height = f.height; }
      // A blurred stand-in fills the frame until the picture arrives.
      const blur = f.thumbhash ? thumbHashURL(f.thumbhash) : '';
      if (blur) { a.style.backgroundImage = `url(${blur})`; a.style.backgroundSize = 'cover'; }
      // Signed links expire; fall back to a plain chip rather than a broken picture.
      img.onerror = () => a.replaceWith(fileChip(f));
      img.src = src;
      a.appendChild(img);
      box.appendChild(a);
    } else if (f.kind === 'audio' && f.url) {
      box.appendChild(voicePlayer(f));
    } else if (f.kind === 'video' && f.url) {
      const v = document.createElement('video');
      v.controls = true; v.preload = 'metadata'; v.playsInline = true; v.src = f.url;
      if (f.preview) v.poster = f.preview;
      v.onerror = () => v.replaceWith(fileChip(f));
      box.appendChild(v);
    } else {
      box.appendChild(fileChip(f));
    }
    // Each attachment knows its place, so a reaction or reply can aim at it.
    const item = box.lastElementChild;
    item.dataset.file = String(box.childElementCount - 1);
    fileReaction(item, f);
  }
  return box;
}

// ThumbHash (Evan Wallace, public domain): about 20 bytes become a small blurred picture.
function thumbHashURL(b64) {
  try {
    const h = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
    if (h.length < 5) return '';
    const h24 = h[0] | (h[1] << 8) | (h[2] << 16), h16 = h[3] | (h[4] << 8);
    const lDc = (h24 & 63) / 63, pDc = ((h24 >> 6) & 63) / 31.5 - 1, qDc = ((h24 >> 12) & 63) / 31.5 - 1;
    const lScale = ((h24 >> 18) & 31) / 31, hasAlpha = h24 >> 23;
    const pScale = ((h16 >> 3) & 63) / 63, qScale = ((h16 >> 9) & 63) / 63, isLandscape = h16 >> 15;
    const lx = Math.max(3, isLandscape ? (hasAlpha ? 5 : 7) : h16 & 7), ly = Math.max(3, isLandscape ? h16 & 7 : hasAlpha ? 5 : 7);
    const aDc = hasAlpha ? (h[5] & 15) / 15 : 1, aScale = (h[5] >> 4) / 15;
    const acStart = hasAlpha ? 6 : 5;
    let acIndex = 0;
    const channel = (nx, ny, scale) => {
      const ac = [];
      for (let cy = 0; cy < ny; cy++) for (let cx = cy ? 0 : 1; cx * ny < nx * (ny - cy); cx++) {
        ac.push((((h[acStart + (acIndex >> 1)] >> ((acIndex++ & 1) << 2)) & 15) / 7.5 - 1) * scale);
      }
      return ac;
    };
    const lAc = channel(lx, ly, lScale), pAc = channel(3, 3, pScale * 1.25), qAc = channel(3, 3, qScale * 1.25);
    const aAc = hasAlpha ? channel(5, 5, aScale) : null;
    const ratio = lx / ly, w = Math.round(ratio > 1 ? 32 : 32 * ratio), hh = Math.round(ratio > 1 ? 32 / ratio : 32);
    const c = document.createElement('canvas');
    c.width = w; c.height = hh;
    const ctx = c.getContext('2d'), img = ctx.createImageData(w, hh), cxStop = Math.max(lx, hasAlpha ? 5 : 3), cyStop = Math.max(ly, hasAlpha ? 5 : 3);
    const fx = [], fy = [];
    for (let y = 0, i = 0; y < hh; y++) for (let x = 0; x < w; x++, i += 4) {
      let l = lDc, p = pDc, q = qDc, a = aDc;
      for (let cx = 0; cx < cxStop; cx++) fx[cx] = Math.cos((Math.PI / w) * (x + 0.5) * cx);
      for (let cy = 0; cy < cyStop; cy++) fy[cy] = Math.cos((Math.PI / hh) * (y + 0.5) * cy);
      for (let cy = 0, j = 0; cy < ly; cy++) for (let cx = cy ? 0 : 1, fy2 = fy[cy] * 2; cx * ly < lx * (ly - cy); cx++, j++) l += lAc[j] * fx[cx] * fy2;
      for (let cy = 0, j = 0; cy < 3; cy++) for (let cx = cy ? 0 : 1, fy2 = fy[cy] * 2; cx < 3 - cy; cx++, j++) { const f = fx[cx] * fy2; p += pAc[j] * f; q += qAc[j] * f; }
      if (hasAlpha) for (let cy = 0, j = 0; cy < 5; cy++) for (let cx = cy ? 0 : 1, fy2 = fy[cy] * 2; cx < 5 - cy; cx++, j++) a += aAc[j] * fx[cx] * fy2;
      const b = l - (2 / 3) * p, r = (3 * l - b + q) / 2, g = r - q;
      img.data[i] = Math.max(0, 255 * Math.min(1, r)); img.data[i + 1] = Math.max(0, 255 * Math.min(1, g));
      img.data[i + 2] = Math.max(0, 255 * Math.min(1, b)); img.data[i + 3] = Math.max(0, 255 * Math.min(1, a));
    }
    ctx.putImageData(img, 0, 0);
    return c.toDataURL();
  } catch { return ''; }
}

function fileReaction(item, f) {
  const emoji = [f.reaction, f.myReaction].filter(Boolean).join(' ');
  if (!emoji) return;
  const wrap = document.createElement('span');
  wrap.className = 'filewrap';
  wrap.dataset.file = item.dataset.file;
  item.replaceWith(wrap);
  const chip = document.createElement('span');
  chip.className = 'react on-file';
  chip.textContent = emoji;
  wrap.append(item, chip);
}

// A voice note's loudness over time arrives as text: a list of numbers, or
// bytes in base64. Either becomes a row of bars; with neither, even bars.
function waveBars(raw, n = 36) {
  let vals = [];
  try {
    const j = JSON.parse(raw);
    if (Array.isArray(j)) vals = j.map(Number).filter((x) => Number.isFinite(x));
  } catch { /* not a list */ }
  if (!vals.length && raw) {
    try { vals = [...atob(raw)].map((ch) => ch.charCodeAt(0)); } catch { /* not base64 */ }
  }
  if (!vals.length) return Array.from({ length: n }, (_, i) => 0.35 + 0.25 * Math.sin(i * 1.7) ** 2);
  const max = Math.max(...vals.map(Math.abs)) || 1;
  return Array.from({ length: n }, (_, i) => {
    const a = Math.floor((i * vals.length) / n), b = Math.max(a + 1, Math.floor(((i + 1) * vals.length) / n));
    const seg = vals.slice(a, b);
    return Math.max(0.12, seg.reduce((t, x) => t + Math.abs(x), 0) / seg.length / max);
  });
}

const clock = (secs) => `${Math.floor(secs / 60)}:${String(Math.floor(secs % 60)).padStart(2, '0')}`;
const PLAY_ICON = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M5 3.2v9.6L13 8z" fill="currentColor"/></svg>';
const PAUSE_ICON = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M4.5 3h2.5v10H4.5zM9 3h2.5v10H9z" fill="currentColor"/></svg>';
let playing = null; // one voice note at a time

function voicePlayer(f) {
  const box = document.createElement('div');
  box.className = 'voice';
  const btn = document.createElement('button');
  btn.className = 'voice-btn';
  btn.setAttribute('aria-label', 'Play voice note');
  btn.innerHTML = PLAY_ICON;
  const bars = document.createElement('div');
  bars.className = 'voice-bars';
  for (const h of waveBars(f.waveform)) {
    const b = document.createElement('i');
    b.style.height = `${Math.round(h * 100)}%`;
    bars.appendChild(b);
  }
  const time = document.createElement('span');
  time.className = 'voice-time';
  const total = (f.durationMs || 0) / 1000;
  time.textContent = total ? clock(total) : '';
  let au = null;
  const paint = () => {
    const d = (au && Number.isFinite(au.duration) && au.duration) || total;
    const frac = d ? au.currentTime / d : 0;
    [...bars.children].forEach((b, i) => b.classList.toggle('played', i / bars.children.length < frac));
    time.textContent = au.paused && !au.currentTime ? (d ? clock(d) : '') : clock(au.currentTime);
  };
  btn.onclick = () => {
    if (!au) {
      au = new Audio(f.url);
      au.ontimeupdate = paint;
      au.onended = () => { au.currentTime = 0; btn.innerHTML = PLAY_ICON; paint(); };
      au.onpause = () => { btn.innerHTML = PLAY_ICON; };
      au.onplay = () => { btn.innerHTML = PAUSE_ICON; };
      au.onerror = () => box.replaceWith(fileChip(f));
    }
    if (au.paused) {
      if (playing && playing !== au) playing.pause();
      playing = au;
      au.play().catch(() => {});
    } else au.pause();
  };
  // Click the bars to jump.
  bars.onclick = (e) => {
    if (!au) return;
    const d = (Number.isFinite(au.duration) && au.duration) || total;
    const r = bars.getBoundingClientRect();
    if (d) au.currentTime = Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)) * d;
  };
  box.append(btn, bars, time);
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
    if (time && !el.classList.contains('pending') && !el.classList.contains('failed') && !el.classList.contains('queued')) {
      const at = on ? Number(el.dataset.readAt) : Number(el.dataset.at || 0);
      if (at) time.textContent = timeLabel(at);
    }
  }
}

// What a message hangs off: the earlier message it answers, and its topic.
function decorate(el, m) {
  if (m.threadId) el.dataset.threadId = m.threadId;
  if (m.thread) el.dataset.thread = m.thread;
  if (m.content) el.dataset.text = m.content.slice(0, 4000);
  if (m.note) {
    const n = document.createElement('div');
    n.className = 'turn-note';
    n.textContent = m.note;
    const meta = el.querySelector(':scope > .meta');
    if (meta) meta.before(n); else el.appendChild(n);
  }
  if (m.replyTo) {
    const q = document.createElement(m.replyToId ? 'button' : 'div');
    q.className = 'quote';
    q.textContent = m.replyTo;
    if (m.replyToId) {
      q.title = 'Show the original message';
      q.onclick = () => {
        const target = ui.messages.querySelector(`[data-id="${CSS.escape(m.replyToId)}"]`);
        if (!target) { composerError('That message is further back. Load earlier messages to see it.'); return; }
        target.scrollIntoView({ block: 'center', behavior: 'smooth' });
        target.classList.remove('flash');
        void target.offsetWidth;
        target.classList.add('flash');
      };
    }
    el.appendChild(q);
  }
}

// "2 messages ›" under the message that started a thread; opens that thread.
function threadLink(el, m) {
  if (!m.replies || !m.threadId) return;
  const b = document.createElement('button');
  b.className = 'threadlink';
  b.textContent = `${m.replies === 1 ? '1 message' : `${m.replies} messages`} ›`;
  b.onclick = () => openTopic({ id: m.threadId, title: m.thread || 'Thread' });
  el.appendChild(b);
}

// Threads read as a thin rail down the side: the thread's name sits at the top
// of the rail, and every message in that thread hangs off it. Click the name to
// open the thread on its own.
const folded = new Set(); // threads folded shut, keyed by their first message here

function refreshTopics() {
  const turns = [...ui.messages.children].filter((el) => el.classList.contains('turn'));
  const idOf = (el) => (el && el.classList.contains('turn') ? el.dataset.threadId || '' : '');
  // A thread's name may only be on some of its messages; use whichever has it.
  const names = {};
  for (const el of turns) if (el.dataset.thread && el.dataset.threadId) names[el.dataset.threadId] = el.dataset.thread;
  let i = 0;
  while (i < turns.length) {
    const id = idOf(turns[i]);
    let j = i;
    while (id && idOf(turns[j + 1]) === id) j++;
    const run = turns.slice(i, j + 1);
    const on = !!id && (run.length > 1 || !!names[id]);
    const key = run[0].dataset.id || '';
    const shut = on && !!key && folded.has(key);
    run.forEach((el, k) => {
      el.classList.toggle('threaded', on);
      el.classList.toggle('thread-first', on && k === 0);
      el.classList.toggle('thread-last', on && k === run.length - 1);
      el.classList.toggle('folded', shut);
      let cap = el.querySelector(':scope > .topic');
      if (!(on && k === 0)) { cap?.remove(); return; }
      if (!cap) {
        cap = document.createElement('button');
        cap.className = 'topic';
        cap.append(document.createElement('span'), document.createElement('span'));
        cap.lastChild.className = 'topic-count';
        // Click the name to fold the thread away or bring it back.
        cap.onclick = () => {
          const k2 = el.dataset.id || '';
          if (!k2) return;
          if (folded.has(k2)) folded.delete(k2); else folded.add(k2);
          refreshTopics();
        };
        el.prepend(cap);
      }
      cap.firstChild.textContent = names[id] || 'Thread';
      cap.lastChild.textContent = shut ? (run.length === 1 ? '1 message' : `${run.length} messages`) : '';
      cap.setAttribute('aria-expanded', String(!shut));
      cap.title = shut ? 'Show this thread' : 'Fold this thread away';
    });
    i = j + 1;
  }
}

function userTurn(text, m = {}) {
  const el = document.createElement('div');
  el.className = 'turn me';
  decorate(el, m);
  if (m.files?.length) el.appendChild(filesBlock(m.files));
  // A place or link you shared shows as its card, like Instinct's do.
  const card = m.link ? linkCard(m.link) : null;
  if (card) el.appendChild(card);
  if (text && !(card && onlyUrl(text))) {
    const bubble = document.createElement('div');
    bubble.className = 'bubble';
    bubble.textContent = text;
    el.appendChild(bubble);
  }
  threadLink(el, m);
  el.appendChild(metaLine(m));
  if (m.readAt) el.dataset.readAt = String(m.readAt);
  if (m.at) el.dataset.at = String(m.at);
  setReactions(el, m);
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
      decorate(el, m);
      if (m.who && m.who !== 'Instinct') {
        const who = document.createElement('div');
        who.className = 'who';
        who.textContent = m.who;
        el.appendChild(who);
      }
      const body = document.createElement('div');
      body.className = 'md';
      // A message that is only a link shows as its card; otherwise text, then the card.
      const link = m.link || (onlyUrl(m.content) ? { url: m.content.trim() } : null);
      const card = link ? linkCard(link) : null;
      const showText = m.content && !(card && onlyUrl(m.content));
      if (showText) {
        renderMarkdown(body, m.content);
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
        el.appendChild(body);
      }
      if (card) el.appendChild(card);
      if (m.files?.length) el.appendChild(filesBlock(m.files));
      const meta = metaLine(m);
      setReactions(el, m);
      threadLink(el, m);
      el.appendChild(meta);
      break;
    }
    case 'tool':
      el = document.createElement('div');
      el.className = 'step';
      el.textContent = stepLabel(m.content);
      if (m.at) el.title = new Date(m.at).toLocaleString();
      // Click a step to see what it was asked to do.
      if (m.detail) {
        el.classList.add('has-detail');
        el.setAttribute('role', 'button');
        el.tabIndex = 0;
        const d = document.createElement('div');
        d.className = 'step-detail';
        d.textContent = m.detail;
        d.hidden = true;
        el.appendChild(d);
        const toggle = () => { d.hidden = !d.hidden; };
        el.addEventListener('click', toggle);
        el.addEventListener('keydown', (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); toggle(); } });
      }
      break;
    case 'prompt': {
      // Instinct asking for a decision. Choosing an option writes it in the message box.
      el = document.createElement('div');
      el.className = 'turn bot';
      const card = document.createElement('div');
      card.className = 'ask';
      if (m.who) { const w = document.createElement('div'); w.className = 'ask-label'; w.textContent = m.who; card.appendChild(w); }
      const q = document.createElement('div'); q.className = 'ask-q'; q.textContent = m.content; card.appendChild(q);
      if (m.detail) { const d = document.createElement('div'); d.className = 'ask-detail'; d.textContent = m.detail; card.appendChild(d); }
      if (m.options?.length) {
        const row = document.createElement('div');
        row.className = 'ask-options';
        for (const o of m.options) {
          const b = document.createElement('button');
          b.className = 'ask-option';
          b.textContent = o;
          // One click answers, as on the phone. Offline, it waits in the message box.
          b.onclick = () => {
            if (state.connState !== 'live' || ui.input.value.trim() || state.files.length) {
              ui.input.value = o; autosize(); refreshSend(); ui.input.focus();
              return;
            }
            ui.input.value = o;
            if (m.id) setReply({ id: m.id, preview: (m.content || 'Prompt').replace(/\s+/g, ' ').slice(0, 120) });
            send();
            row.querySelectorAll('button').forEach((x) => { x.disabled = true; });
            b.classList.add('solid');
          };
          row.appendChild(b);
        }
        card.appendChild(row);
      }
      el.append(card, metaLine(m));
      break;
    }
    case 'answer':
      el = document.createElement('div');
      el.className = 'note';
      el.textContent = m.content;
      break;
    case 'draft': {
      // Something Instinct wrote for you. Edit it here; Instinct uses your version.
      el = document.createElement('div');
      el.className = 'turn bot';
      const card = document.createElement('div');
      card.className = 'ask draft';
      const w = document.createElement('div'); w.className = 'ask-label'; w.textContent = m.who || 'Draft'; card.appendChild(w);
      const d = document.createElement('div'); d.className = 'ask-detail'; d.textContent = m.content; card.appendChild(d);
      el.dataset.text = m.content.slice(0, 4000);
      const row = document.createElement('div'); row.className = 'ask-options';
      const edit = document.createElement('button'); edit.className = 'ask-option'; edit.textContent = 'Edit';
      row.appendChild(edit);
      card.appendChild(row);
      edit.onclick = () => {
        const ta = document.createElement('textarea');
        ta.className = 'draft-edit';
        ta.value = d.textContent;
        ta.rows = Math.min(14, Math.max(3, d.textContent.split('\n').length + 1));
        const save = document.createElement('button'); save.className = 'ask-option solid'; save.textContent = 'Save';
        const cancel = document.createElement('button'); cancel.className = 'ask-option'; cancel.textContent = 'Cancel';
        const note = document.createElement('span'); note.className = 'draft-note';
        const done = () => { ta.replaceWith(d); row.replaceChildren(edit); };
        cancel.onclick = done;
        save.onclick = async () => {
          save.disabled = true; note.textContent = 'Saving…';
          try {
            const saved = await UpdateDraft(m.id, ta.value);
            d.textContent = saved || ta.value;
            el.dataset.text = d.textContent.slice(0, 4000);
            done();
          } catch (e) { save.disabled = false; note.textContent = `Not saved: ${errText(e)}`; }
        };
        d.replaceWith(ta);
        row.replaceChildren(save, cancel, note);
        ta.focus();
      };
      el.append(card, metaLine(m));
      break;
    }
    case 'connector': {
      // Instinct asking you to connect a service. That happens in Instinct itself.
      el = document.createElement('div');
      el.className = 'turn bot';
      const card = document.createElement('div');
      card.className = 'ask';
      if (m.who && m.who !== m.content) { const w = document.createElement('div'); w.className = 'ask-label'; w.textContent = m.who; card.appendChild(w); }
      const q = document.createElement('div'); q.className = 'ask-q'; q.textContent = m.content; card.appendChild(q);
      const d = document.createElement('div'); d.className = 'ask-detail'; d.textContent = 'Connect it in the Instinct app or at app.instinct.com.'; card.appendChild(d);
      el.append(card, metaLine(m));
      break;
    }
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
      b.classList.remove('pending', 'failed', 'queued');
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
    if (m.queued) {
      el.classList.add('queued');
      el.querySelector('.time').textContent = 'Queued';
      if (m.clientId) state.pending.set(m.clientId, el);
    }
    ui.messages.appendChild(el);
    if (['assistant', 'error', 'prompt', 'draft', 'connector'].includes(m.kind)) {
      gotReply = true;
      if (live) maybeNotify(m);
    }
  }
  if (gotReply) { state.awaitingUntil = 0; state.activity.typing = 0; }
  ui.empty.hidden = ui.messages.childElementCount > 0;
  refreshRead();
  refreshTopics();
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
  refreshTopics();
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

// Instinct names the kind of work it is doing ("search"). Say it in words; an
// unfamiliar name is shown as given rather than hidden.
const DOING = {
  search: 'Searching', web: 'Browsing', browser: 'Browsing', globe: 'Browsing', calendar: 'Checking your calendar',
  mail: 'Checking your mail', email: 'Checking your mail', file: 'Reading a file', document: 'Reading a document',
  code: 'Running code', terminal: 'Running code', map: 'Looking at the map', location: 'Looking at the map',
  phone: 'Making a call', image: 'Looking at a picture', memory: 'Remembering', think: 'Thinking', brain: 'Thinking',
};
function doingLabel(name) {
  if (!name) return '';
  const key = String(name).toLowerCase();
  if (DOING[key]) return DOING[key];
  const words = key.replace(/[^a-z0-9]+/g, ' ').trim().slice(0, 30);
  return words ? `Working: ${words}` : '';
}

let typingTimer = null;
function refreshTyping() {
  const now = Date.now();
  const { typing, run, step } = state.activity;
  const until = Math.max(typing, run, step, state.awaitingUntil);
  const show = until > now && state.connState === 'live';
  const stick = nearBottom();
  if (!show) { state.steps = 0; state.workingSince = 0; state.doing = ''; }
  else if (!state.workingSince) state.workingSince = now;
  ui.activity.hidden = !show;
  if (show) {
    const working = Math.max(run, step) > now;
    ui.activityLabel.textContent = typing > now ? 'Writing a reply' : working ? (doingLabel(state.doing) || 'Working on it') : 'Sent to Instinct';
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
  clearTimeout(resumeTimer);
  ui.gate.hidden = false;
  ui.composer.hidden = true;
  ui.menuWrap.hidden = true;
  ui.topicsBtn.hidden = true;
  ui.drawerBtn.hidden = true;
  closeTopics();
  closeActions();
  setReply(null);
  ui.banner.hidden = true;
  ui.log.hidden = true;
  ui.jump.hidden = true;
  stopWaiting(message.startsWith(WAIT_PREFIX) ? message.slice(WAIT_PREFIX.length) : message);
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
  ui.topicsBtn.hidden = false;
  ui.drawerBtn.hidden = false;
  // Instinct's own number and address, as the phone app shows them.
  Contact().then((c) => {
    const parts = [];
    if (c?.text) parts.push(c.voice && c.voice !== c.text ? `Text ${c.text}` : `Text${c.voice ? ' or call' : ''} ${c.text}`);
    if (c?.voice && c.voice !== c.text) parts.push(`Call ${c.voice}`);
    if (c?.email) parts.push(c.email);
    ui.contactNote.textContent = parts.length ? `Reach Instinct elsewhere: ${parts.join(', ')}` : '';
    ui.contactNote.hidden = !parts.length;
  }).catch(() => {});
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
  if (res.working) { state.activity.run = Date.now() + 90000; refreshTyping(); }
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
    if (msg.startsWith(WAIT_PREFIX)) waitForSignIn();
    else if (msg !== 'context canceled') showGate(msg);
  } finally {
    setGateBusy(false);
  }
}

// ---- waiting for a browser sign-in ------------------------------------------------
// Browsers keep a fresh sign-in in memory and save it to disk only every 30
// seconds or so, so "Connect" right after signing in can find nothing. Instead
// of a dead end, keep checking quietly until the session shows up.

const WAIT_PREFIX = '[wait] '; // matches waitPrefix in app.go
const WAIT_EVERY_MS = 4000;
const WAIT_FOR_MS = 3 * 60 * 1000;
let waitRun = 0; // bumps to cancel the current wait

function stopWaiting(message = '') {
  waitRun++;
  ui.gateWait.hidden = true;
  ui.connectBtn.hidden = false;
  ui.gateErr.textContent = message;
}

async function waitForSignIn() {
  const run = ++waitRun;
  const until = Date.now() + WAIT_FOR_MS;
  ui.gateErr.textContent = '';
  ui.connectBtn.hidden = true;
  ui.gateWaitText.textContent = 'Waiting for you to sign in…';
  ui.gateWait.hidden = false;
  while (run === waitRun) {
    await new Promise((r) => setTimeout(r, WAIT_EVERY_MS));
    if (run !== waitRun || ui.gate.hidden) return;
    if (Date.now() > until) {
      stopWaiting('Still no sign-in found. Sign in at app.instinct.com in Chrome, Arc, Brave, Edge or Vivaldi, then click Connect — or paste a session cookie.');
      return;
    }
    if (state.busy) continue; // a pasted-cookie connect is running
    try {
      const res = await ConnectBrowser();
      if (run !== waitRun) return;
      ui.gateWait.hidden = true;
      ui.connectBtn.hidden = false;
      waitRun++;
      onConnected(res);
      return;
    } catch (e) {
      if (run !== waitRun) return;
      const msg = errText(e);
      if (!msg.startsWith(WAIT_PREFIX)) { stopWaiting(msg); return; }
      ui.gateWaitText.textContent = msg.includes('expired')
        ? 'Your browser session expired. Waiting for you to sign in again…'
        : 'Waiting for you to sign in…';
    }
  }
}

// ---- resuming the saved session ---------------------------------------------------
// Being offline doesn't mean being signed out. Stay in the chat and keep trying,
// less often each time; only a session that is gone leads back to Connect.

const RETRY_PREFIX = '[retry] '; // matches retryPrefix in app.go
let resumeTimer = null;
let resumeTries = 0;

async function resume() {
  clearTimeout(resumeTimer);
  state.busy = true;
  setConn('connecting');
  try {
    const res = await Resume();
    resumeTries = 0;
    onConnected(res);
  } catch (e) {
    const msg = errText(e);
    if (msg === 'context canceled' || !ui.gate.hidden) return; // replaced, or signed out meanwhile
    if (msg.startsWith(RETRY_PREFIX)) resumeLater(msg.slice(RETRY_PREFIX.length));
    else showGate(msg);
  } finally {
    state.busy = false;
  }
}

function resumeLater(reason) {
  const secs = Math.min(60, 2 ** ++resumeTries);
  showChat();
  setConn('offline', `Retrying in ${secs}s — ${reason}`);
  resumeTimer = setTimeout(resume, secs * 1000);
}

function reconnect() {
  closeMenu();
  if (state.busy) return;
  resumeTries = 0;
  resume();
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

async function deliver(text, clientId, bubble, files = [], replyTo = '') {
  const time = bubble.querySelector('.time');
  bubble.classList.add('pending');
  bubble.classList.remove('failed');
  bubble.querySelector('.retry')?.remove();
  time.textContent = 'Sending…';
  state.awaitingUntil = Date.now() + 45000;
  refreshTyping();
  try {
    if (files.length) time.textContent = files.length === 1 ? 'Uploading…' : `Uploading ${files.length} files…`;
    const queued = await SendReply(text, clientId, replyTo, files.map(({ name, mime, data, durationMs, poster, waveform }) => ({ name, mime, data, durationMs: durationMs || 0, poster: poster || '', waveform: waveform || '' })));
    bubble.classList.remove('pending');
    bubble.dataset.at = String(Date.now());
    time.textContent = timeLabel(Date.now());
    // Instinct holds every message in a queue for a moment. Only say so when it
    // is still waiting there after a couple of seconds (Instinct is busy).
    if (queued) {
      setTimeout(() => {
        if (state.pending.get(clientId) !== bubble || bubble.classList.contains('failed')) return;
        bubble.classList.add('queued');
        time.textContent = 'Queued';
      }, 2000);
    }
  } catch (e) {
    state.awaitingUntil = 0;
    refreshTyping();
    bubble.classList.remove('pending');
    bubble.classList.add('failed');
    const r = document.createElement('button');
    r.className = 'retry';
    time.textContent = `Not sent: ${errText(e)}`;
    r.textContent = 'Try again';
    r.onclick = () => deliver(text, clientId, bubble, files, replyTo);
    bubble.querySelector('.meta').appendChild(r);
  }
}

function send() {
  const text = ui.input.value.trim();
  const files = state.files;
  if ((!text && !files.length) || state.connState !== 'live') return;
  const clientId = newClientId();
  const reply = state.reply;
  setReply(null);
  const bubble = userTurn(text, { content: text, replyTo: reply?.preview, files: files.map((f) => ({ kind: f.mime.startsWith('image/') ? 'image' : 'file', name: f.name, size: f.size, url: f.url })) });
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
  deliver(text, clientId, bubble, files, reply?.id || '');
}

// ---- replying to one message, reacting, copying -----------------------------------

function setReply(r) {
  state.reply = r;
  ui.replyBar.hidden = !r;
  ui.replyText.textContent = r ? `Replying to: ${r.preview}` : '';
  if (r) ui.input.focus();
}
ui.replyCancel.addEventListener('click', () => setReply(null));

const QUICK_EMOJI = ['👍', '❤️', '😂', '👀', '🙏'];

function closeActions() { ui.actions.hidden = true; ui.actions.textContent = ''; }

// Right-click a message for its actions. Nothing appears on hover.
function openActions(el, x, y, fileIndex = -1) {
  closeActions();
  const id = el.dataset.id;
  const text = el.dataset.text || '';
  const sent = id && !el.classList.contains('pending') && !el.classList.contains('failed');
  if (sent) {
    const row = document.createElement('div');
    row.className = 'actions-emoji';
    for (const e of QUICK_EMOJI) {
      const b = document.createElement('button');
      b.textContent = e;
      b.setAttribute('aria-label', `React with ${e}`);
      b.onclick = async () => {
        closeActions();
        const before = el.dataset.myReaction || '';
        // A reaction to one picture shows on it after the next sync.
        if (fileIndex < 0) setReactions(el, { reaction: el.dataset.reaction, myReaction: e });
        try { await ReactTo(id, e, fileIndex); } catch (err) {
          if (fileIndex < 0) setReactions(el, { reaction: el.dataset.reaction, myReaction: before });
          composerError(`Could not react: ${errText(err)}`);
        }
      };
      row.appendChild(b);
    }
    ui.actions.appendChild(row);
  }
  const item = (label, fn) => {
    const b = document.createElement('button');
    b.className = 'menu-item';
    b.setAttribute('role', 'menuitem');
    b.textContent = label;
    b.onclick = () => { closeActions(); fn(); };
    ui.actions.appendChild(b);
  };
  if (sent) item('Reply', () => setReply({ id: fileIndex >= 0 ? `${id}#${fileIndex}` : id, preview: fileIndex >= 0 ? 'Attachment' : (text || 'Attachment').replace(/\s+/g, ' ').slice(0, 120) }));
  if (text) item('Copy', () => navigator.clipboard.writeText(text).catch(() => {}));
  if (!ui.actions.childElementCount) return;
  ui.actions.hidden = false;
  const r = ui.actions.getBoundingClientRect();
  ui.actions.style.left = `${Math.max(8, Math.min(x, innerWidth - r.width - 8))}px`;
  ui.actions.style.top = `${Math.max(8, Math.min(y, innerHeight - r.height - 8))}px`;
}

// macOS selects the word under the pointer on right-click, before 'contextmenu'
// fires, so remember whether text was already selected when the button went down.
let selectedBeforeRightClick = false;
ui.messages.addEventListener('mousedown', (e) => {
  if (e.button === 2 || (e.button === 0 && e.ctrlKey)) selectedBeforeRightClick = !!getSelection()?.toString();
});
ui.messages.addEventListener('contextmenu', (e) => {
  const el = e.target.closest('.turn');
  if (!el || selectedBeforeRightClick) return; // keep the normal menu for text the person selected
  getSelection()?.removeAllRanges(); // drop the word macOS just selected
  e.preventDefault();
  // With several attachments, aim at the one under the pointer.
  const file = e.target.closest('[data-file]');
  const many = el.querySelectorAll('.files > *').length > 1;
  openActions(el, e.clientX, e.clientY, file && many ? Number(file.dataset.file) : -1);
});
document.addEventListener('click', (e) => { if (!ui.actions.contains(e.target)) closeActions(); });
ui.log.addEventListener('scroll', closeActions, { passive: true });

// ---- topics: how Instinct files the conversation, with search ---------------------

function ago(ms) {
  const m = Math.round((Date.now() - ms) / 60000);
  if (m < 1) return 'now';
  if (m < 60) return `${m}m`;
  if (m < 1440) return `${Math.round(m / 60)}h`;
  return new Date(ms).toLocaleDateString([], { day: 'numeric', month: 'short' });
}

// Topic icons, by the name Instinct gives them. Anything unknown is a speech bubble.
const ICON = (d) => `<svg viewBox="0 0 20 20" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">${d}</svg>`;
const TOPIC_ICONS = {
  calendar: ICON('<rect x="3.5" y="4.5" width="13" height="12" rx="2.5"/><path d="M3.5 8.5h13M7 3v3M13 3v3"/>'),
  ticket: ICON('<path d="M3.5 7.5v-1a1.5 1.5 0 0 1 1.5-1.5h10a1.5 1.5 0 0 1 1.5 1.5v1a2.5 2.5 0 0 0 0 5v1a1.5 1.5 0 0 1-1.5 1.5H5a1.5 1.5 0 0 1-1.5-1.5v-1a2.5 2.5 0 0 0 0-5z"/><path d="M12 5.5v2M12 12.5v2M12 9.3v1.4"/>'),
  chat: ICON('<path d="M10 4c3.9 0 7 2.6 7 5.8s-3.1 5.8-7 5.8c-.9 0-1.8-.1-2.6-.4L4 16.5l.9-2.8C3.7 12.7 3 11.3 3 9.8 3 6.6 6.1 4 10 4z"/>'),
  file: ICON('<path d="M6 3.5h5.5L15 7v8a1.5 1.5 0 0 1-1.5 1.5h-7A1.5 1.5 0 0 1 5 15V5a1.5 1.5 0 0 1 1-1.5z"/><path d="M11.5 3.5V7H15"/>'),
};
const topicIcon = (name) => TOPIC_ICONS[name] || TOPIC_ICONS.chat;

function drawerRow(iconHtml, title, when, onClick) {
  const b = document.createElement('button');
  b.className = 'topic-row';
  const ic = document.createElement('span'); ic.className = 'topic-row-icon'; ic.innerHTML = iconHtml;
  const t = document.createElement('span'); t.className = 'topic-row-title'; t.textContent = title;
  const w = document.createElement('span'); w.className = 'topic-row-when'; w.textContent = when;
  b.append(ic, t, w);
  b.onclick = onClick;
  return b;
}

function drawerNote(text) {
  const n = document.createElement('div');
  n.className = 'topics-empty';
  n.textContent = text;
  return n;
}

// The drawer, like the phone's: your topics, then the files Instinct has made.
let topicSeq = 0;
async function loadTopics(query = '') {
  const seq = ++topicSeq;
  ui.topicsBack.hidden = true;
  ui.topicsTitle.hidden = true;
  ui.topicsSearch.hidden = false;
  ui.topics.classList.remove('in-topic');
  // Search shows nothing until you type; the drawer always lists everything.
  if (state.drawerMode !== 'drawer' && !query) {
    ui.topicsBody.textContent = '';
    ui.topicsBody.appendChild(drawerNote('Search your topics and the files Instinct has made.'));
    return;
  }
  const [topics, files] = await Promise.allSettled([Topics(query), Files(query)]);
  if (seq !== topicSeq) return;
  ui.topicsBody.textContent = '';
  if (topics.status === 'rejected') {
    ui.topicsBody.appendChild(drawerNote(`Could not load topics: ${errText(topics.reason)}`));
  } else if (!topics.value?.length) {
    ui.topicsBody.appendChild(drawerNote(query ? `No topic matches "${query}".` : 'No topics yet. Instinct names them as you talk.'));
  } else {
    for (const t of topics.value) {
      ui.topicsBody.appendChild(drawerRow(topicIcon(t.icon), t.title || 'Untitled', t.at ? ago(t.at) : '', () => openTopic(t)));
    }
  }
  const head = document.createElement('div');
  head.className = 'drawer-head';
  head.textContent = 'Files';
  ui.topicsBody.appendChild(head);
  if (files.status === 'rejected') {
    ui.topicsBody.appendChild(drawerNote(`Could not load files: ${errText(files.reason)}`));
  } else if (!files.value?.length) {
    ui.topicsBody.appendChild(drawerNote(query ? `No file matches "${query}".` : 'Files that Instinct makes for you will be shown here.'));
  } else {
    for (const f of files.value) {
      ui.topicsBody.appendChild(drawerRow(TOPIC_ICONS.file, f.title || 'Untitled file', f.at ? ago(f.at) : '', () => BrowserOpenURL(f.url)));
    }
  }
}

async function openTopic(t) {
  if (!t?.id) return;
  const seq = ++topicSeq;
  ui.topics.hidden = false;
  if (ui.topics.hidden) { state.drawerMode = 'search'; ui.topics.classList.remove('as-drawer'); }
  ui.topicsBack.hidden = false;
  ui.topicsSearch.hidden = true;
  ui.topicsTitle.hidden = false;
  ui.topics.classList.add('in-topic');
  ui.topicsTitle.textContent = t.title || 'Topic';
  ui.topicsBody.textContent = '';
  try {
    const msgs = await TopicMessages(t.id);
    if (seq !== topicSeq) return;
    const wrap = document.createElement('div');
    wrap.className = 'topic-thread';
    let last = '';
    for (const m of msgs || []) {
      const day = m.at ? dayLabel(m.at) : last;
      if (day && day !== last) { wrap.appendChild(dayDivider(day)); last = day; }
      const el = buildBubble({ ...m, thread: '', replies: 0 }); // no "N messages ›" inside the thread itself
      if (el) wrap.appendChild(el);
    }
    if (!wrap.childElementCount) { wrap.className = 'topics-empty'; wrap.textContent = 'Nothing in this topic.'; }
    ui.topicsBody.appendChild(wrap);
    // Answering any message of a topic keeps the answer in that topic.
    const lastMsg = (msgs || []).filter((m) => m.id).pop();
    if (lastMsg) {
      const b = document.createElement('button');
      b.className = 'ask-option topic-reply';
      b.textContent = 'Reply in this topic';
      b.onclick = () => { closeTopics(); setReply({ id: lastMsg.id, preview: t.title || 'Topic' }); };
      ui.topicsBody.appendChild(b);
    }
  } catch (e) {
    if (seq !== topicSeq) return;
    const n = document.createElement('div');
    n.className = 'topics-empty';
    n.textContent = `Could not open this topic: ${errText(e)}`;
    ui.topicsBody.appendChild(n);
  }
}

// Two ways in. The drawer (left) is for browsing: every topic, then files, with
// a search field at the bottom. Search (right) is only search.
function openTopics(mode = 'search') {
  state.drawerMode = mode;
  ui.topics.classList.toggle('as-drawer', mode === 'drawer');
  ui.topics.classList.remove('in-topic');
  ui.topics.hidden = false;
  ui.topicsSearch.value = '';
  ui.drawerSearch.value = '';
  loadTopics('');
  if (mode === 'search') ui.topicsSearch.focus();
}
function closeTopics() { topicSeq++; ui.topics.hidden = true; ui.topicsBody.textContent = ''; }

const toggleTopics = (mode) => (!ui.topics.hidden && state.drawerMode === mode ? closeTopics() : openTopics(mode));
ui.topicsBtn.addEventListener('click', () => toggleTopics('search'));
ui.drawerBtn.addEventListener('click', () => toggleTopics('drawer'));
ui.drawerSearch.addEventListener('input', () => {
  clearTimeout(topicTimer);
  topicTimer = setTimeout(() => loadTopics(ui.drawerSearch.value.trim()), 250);
});
ui.topicsClose.addEventListener('click', closeTopics);
ui.topicsBack.addEventListener('click', () => loadTopics((state.drawerMode === 'drawer' ? ui.drawerSearch : ui.topicsSearch).value.trim()));
let topicTimer = null;
ui.topicsSearch.addEventListener('input', () => {
  clearTimeout(topicTimer);
  topicTimer = setTimeout(() => loadTopics(ui.topicsSearch.value.trim()), 250);
});

// ---- attachments ----------------------------------------------------------------

const MAX_FILE = 25 * 1024 * 1024;
const MAX_FILES = 10;
let composerErrTimer = null;
function composerError(msg, sticky = false) { // sticky: stays until replaced
  ui.composerErr.textContent = msg;
  ui.composerErr.hidden = !msg;
  clearTimeout(composerErrTimer);
  if (msg && !sticky) composerErrTimer = setTimeout(() => composerError(''), 5000);
}

const readBase64 = (file) => new Promise((resolve, reject) => {
  const r = new FileReader();
  r.onload = () => resolve(String(r.result).split(',')[1] || '');
  r.onerror = () => reject(r.error);
  r.readAsDataURL(file);
});

// A still frame and the length of a video, so it has a picture before it plays.
function videoStill(url) {
  return new Promise((resolve) => {
    const v = document.createElement('video');
    const done = (out = {}) => { clearTimeout(t); v.removeAttribute('src'); resolve(out); };
    const t = setTimeout(() => done(), 4000);
    v.muted = true; v.playsInline = true; v.preload = 'auto';
    v.onloadeddata = () => { v.currentTime = Math.min(0.5, (v.duration || 1) / 2); };
    v.onseeked = () => {
      try {
        const scale = Math.min(1, 720 / Math.max(v.videoWidth, v.videoHeight, 1));
        const c = document.createElement('canvas');
        c.width = Math.round(v.videoWidth * scale); c.height = Math.round(v.videoHeight * scale);
        c.getContext('2d').drawImage(v, 0, 0, c.width, c.height);
        done({ poster: c.toDataURL('image/jpeg', 0.8).split(',')[1] || '', durationMs: Math.round((v.duration || 0) * 1000) || 0 });
      } catch { done(); }
    };
    v.onerror = () => done();
    v.src = url;
  });
}

// ---- the + menu: a file, a voice note, where you are ------------------------------

function openAttachMenu() {
  closeActions();
  const item = (label, fn) => {
    const b = document.createElement('button');
    b.className = 'menu-item';
    b.setAttribute('role', 'menuitem');
    b.textContent = label;
    b.onclick = () => { closeActions(); fn(); };
    ui.actions.appendChild(b);
  };
  item('Photo or file', () => ui.filePick.click());
  if (navigator.mediaDevices?.getUserMedia && window.MediaRecorder) item('Voice note', startRecording);
  if (navigator.geolocation) item('Share my location', shareLocation);
  ui.actions.hidden = false;
  const a = ui.attach.getBoundingClientRect(), r = ui.actions.getBoundingClientRect();
  ui.actions.style.left = `${Math.max(8, a.left)}px`;
  ui.actions.style.top = `${Math.max(8, a.top - r.height - 8)}px`;
}

let rec = null; // the recording in progress

async function startRecording() {
  if (rec) return;
  let stream;
  try {
    stream = await navigator.mediaDevices.getUserMedia({ audio: true });
  } catch {
    composerError('The microphone is not available. Allow it for this app in your system settings.');
    return;
  }
  const type = ['audio/mp4', 'audio/webm;codecs=opus', 'audio/webm', 'audio/ogg'].find((t) => MediaRecorder.isTypeSupported(t)) || '';
  const mr = new MediaRecorder(stream, type ? { mimeType: type } : undefined);
  const chunks = [];
  const started = Date.now();
  rec = { mr, keep: true };
  mr.ondataavailable = (e) => { if (e.data.size) chunks.push(e.data); };
  mr.onstop = () => {
    stream.getTracks().forEach((t) => t.stop());
    clearInterval(tick);
    ui.recBar.hidden = true;
    const keep = rec?.keep;
    rec = null;
    if (!keep || !chunks.length) return;
    const mime = (mr.mimeType || type || 'audio/webm').split(';')[0];
    const ext = mime.includes('mp4') ? 'm4a' : mime.includes('ogg') ? 'ogg' : 'webm';
    const file = new File(chunks, `Voice note.${ext}`, { type: mime });
    file.durationMs = Date.now() - started;
    voiceWave(file).then((w) => { file.waveform = w; addFiles([file]); });
  };
  const tick = setInterval(() => { ui.recTime.textContent = clock((Date.now() - started) / 1000); }, 250);
  ui.recTime.textContent = '0:00';
  ui.recBar.hidden = false;
  mr.start();
}
// A voice note's loudness as 48 bytes, base64: what Instinct stores with it.
async function voiceWave(file) {
  try {
    const ac = new (window.AudioContext || window.webkitAudioContext)();
    const audio = await ac.decodeAudioData(await file.arrayBuffer());
    ac.close();
    const d = audio.getChannelData(0), n = 48, peaks = [];
    for (let i = 0; i < n; i++) {
      let max = 0;
      for (let j = Math.floor((i * d.length) / n), end = Math.floor(((i + 1) * d.length) / n); j < end; j += 8) max = Math.max(max, Math.abs(d[j]));
      peaks.push(max);
    }
    const top = Math.max(...peaks) || 1;
    return btoa(String.fromCharCode(...peaks.map((p) => Math.max(1, Math.round((p / top) * 255)))));
  } catch { return ''; }
}
function stopRecording(keep) {
  if (!rec) return;
  rec.keep = keep;
  if (rec.mr.state !== 'inactive') rec.mr.stop();
}

async function shareLocation() {
  composerError('Finding where you are…', true);
  // macOS: asked natively (the web view cannot ask). Elsewhere: the web view's geolocation.
  try {
    if (await ShareMyLocation(newClientId())) { composerError(''); return; }
  } catch (e) { composerError(errText(e)); return; }
  navigator.geolocation.getCurrentPosition(async (pos) => {
    try {
      await SendLocation(pos.coords.latitude, pos.coords.longitude, newClientId());
      composerError('');
    } catch (e) { composerError(`Could not share your location: ${errText(e)}`); }
  }, () => composerError('Your location is not available. Allow it for this app in your system settings.'), { timeout: 15000, maximumAge: 60000 });
}

// ---- a peek at the link you are typing ----------------------------------------------

let peekTimer = null, peekUrl = '', peekDismissed = '';
function refreshPeek() {
  clearTimeout(peekTimer);
  const url = (ui.input.value.match(/https?:\/\/[^\s<>"]+/) || [''])[0].replace(/[),.;!?]+$/, '');
  if (!url || url === peekDismissed) { peekUrl = ''; ui.peek.hidden = true; return; }
  if (url === peekUrl) return;
  peekTimer = setTimeout(async () => {
    peekUrl = url;
    const p = await LinkPreview(url).catch(() => null);
    if (peekUrl !== url || !p || !(p.title || p.description)) { if (peekUrl === url) ui.peek.hidden = true; return; }
    ui.peekTitle.textContent = p.title || p.url;
    let host = '';
    try { host = new URL(p.url || url).hostname.replace(/^www\./, ''); } catch { /* keep blank */ }
    ui.peekHost.textContent = host;
    ui.peek.hidden = false;
  }, 600);
}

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
      const entry = { name, mime, size: file.size, data, url: URL.createObjectURL(file), durationMs: file.durationMs || 0, waveform: file.waveform || '' };
      if (mime.startsWith('video/')) Object.assign(entry, await videoStill(entry.url));
      state.files.push(entry);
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

ui.attach.addEventListener('click', (e) => { e.stopPropagation(); if (ui.actions.hidden) openAttachMenu(); else closeActions(); });
ui.recStop.addEventListener('click', () => stopRecording(true));
ui.recDiscard.addEventListener('click', () => stopRecording(false));
ui.peekClose.addEventListener('click', () => { peekDismissed = peekUrl; peekUrl = ''; ui.peek.hidden = true; });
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
  if (!ui.actions.hidden) { closeActions(); return; }
  if (!ui.menu.hidden) { closeMenu(); return; }
  if (!ui.topics.hidden) { closeTopics(); return; }
  if (state.reply) { setReply(null); return; }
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
// Layout: a normal window, a slim panel docked to a screen edge, or a popup by the menu-bar
// icon. All but the normal window stay on top unless you turn that off.
const layouts = ['window', 'right', 'left'];
const onWindows = /Windows/.test(navigator.userAgent);
const layoutNames = { window: 'Window', right: 'Docked right', left: 'Docked left', menubar: onWindows ? 'Popup by the tray icon' : 'Under menu bar icon' };
function showLayout(l) {
  state.layout = layouts.includes(l) ? l : 'window';
  ui.layoutVal.textContent = layoutNames[state.layout];
  document.body.classList.toggle('docked', state.layout !== 'window');
  ui.onTopRow.hidden = state.layout === 'window';
}
ui.layoutItem.addEventListener('click', async (e) => {
  e.stopPropagation();
  showLayout(await SetLayout(layouts[(layouts.indexOf(state.layout) + 1) % layouts.length]));
});
ui.onTopToggle.addEventListener('change', () => SetPanelOnTop(ui.onTopToggle.checked));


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
$('openSiteBtn').addEventListener('click', () => BrowserOpenURL('https://app.instinct.com'));
$('stopWaitBtn').addEventListener('click', () => stopWaiting(''));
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
  refreshPeek();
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
  if (kind === 'run') state.doing = a.active ? (a.doing || '') : '';
  if (!a.active && kind === 'run') { state.awaitingUntil = 0; state.activity.step = 0; }
  refreshTyping();
});
// Messages that were deleted or now read differently.
EventsOn('instinct:changes', (ch) => {
  const find = (id) => ui.messages.querySelector(`[data-id="${CSS.escape(id)}"]`);
  for (const id of ch?.removed || []) find(id)?.remove();
  for (const m of ch?.updated || []) {
    const old = find(m.id);
    if (!old || old.querySelector('.draft-edit')) continue; // don't pull an edit out from under you
    const el = buildBubble(m);
    if (el) old.replaceWith(el);
  }
  ui.empty.hidden = ui.messages.childElementCount > 0;
  refreshRead();
  refreshTopics();
});
EventsOn('instinct:patches', (list) => {
  for (const p of list || []) {
    const el = ui.messages.querySelector(`[data-id="${CSS.escape(p.id)}"]`);
    if (!el || !el.classList.contains('turn')) continue;
    if (p.readAt) el.dataset.readAt = String(p.readAt);
    setReactions(el, p);
  }
  refreshRead();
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
  ui.onTopToggle.checked = !!b.panelOnTop;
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
  resume();
})();
