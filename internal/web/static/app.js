/* IANN – I Am Not Nagios – web UI (no build step, no dependencies) */
'use strict';

// ───────────────────────────────────────────────────────────── utilities
const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const ESC = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ESC[c]);
const RANK = { CRITICAL: 4, UNKNOWN: 3, WARNING: 2, PENDING: 1, OK: 0 };
const ORDER = ['CRITICAL', 'UNKNOWN', 'WARNING', 'OK', 'PENDING'];
const COLORS = { OK: 'var(--ok)', WARNING: 'var(--warn)', CRITICAL: 'var(--crit)', UNKNOWN: 'var(--unk)', PENDING: 'var(--pend)' };
const worst = (a, b) => (RANK[b] > RANK[a] ? b : a);
const isProblem = (s) => s.status !== 'OK' && s.status !== 'PENDING';
const zeroTime = (t) => !t || t.startsWith('0001-');
const enc = encodeURIComponent;

function ago(t) {
  if (zeroTime(t)) return 'never';
  const s = Math.round((Date.now() - new Date(t).getTime()) / 1000);
  if (s < -1) return 'in ' + dur(-s);
  if (s < 5) return 'just now';
  return dur(s) + ' ago';
}
function dur(s) {
  s = Math.max(0, Math.round(s));
  if (s < 60) return s + 's';
  const m = Math.floor(s / 60);
  if (m < 60) return m + 'm' + (s % 60 && m < 10 ? ' ' + (s % 60) + 's' : '');
  const h = Math.floor(m / 60);
  if (h < 24) return h + 'h' + (m % 60 ? ' ' + (m % 60) + 'm' : '');
  const d = Math.floor(h / 24);
  return d + 'd' + (h % 24 ? ' ' + (h % 24) + 'h' : '');
}
const since = (t) => (zeroTime(t) ? '—' : dur((Date.now() - new Date(t).getTime()) / 1000));
const clock = (t) => new Date(t).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
const dateTime = (t) => (zeroTime(t) ? '—' : new Date(t).toLocaleString());

const I = {
  logo: '<svg viewBox="0 0 64 64"><defs><linearGradient id="lg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" style="stop-color:var(--accent)"/><stop offset="1" style="stop-color:var(--accent2)"/></linearGradient></defs><rect width="64" height="64" rx="16" style="fill:color-mix(in srgb, var(--accent) 8%, transparent);stroke:var(--border2)"/><path d="M8 36h12l6-16 10 28 6-16h14" fill="none" stroke="url(#lg)" stroke-width="5" stroke-linecap="round" stroke-linejoin="round"/></svg>',
  overview: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="7" height="9" rx="1.5"/><rect x="14" y="3" width="7" height="5" rx="1.5"/><rect x="14" y="12" width="7" height="9" rx="1.5"/><rect x="3" y="16" width="7" height="5" rx="1.5"/></svg>',
  alert: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z"/><path d="M12 9v4M12 17h.01"/></svg>',
  host: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="3" width="20" height="7" rx="2"/><rect x="2" y="14" width="20" height="7" rx="2"/><path d="M6 6.5h.01M6 17.5h.01"/></svg>',
  hostgroup: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/></svg>',
  service: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M22 12h-4l-3 9L9 3l-3 9H2"/></svg>',
  servicegroup: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m12 2 9 5-9 5-9-5 9-5z"/><path d="m3 12 9 5 9-5"/><path d="m3 17 9 5 9-5"/></svg>',
  events: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/></svg>',
  key: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="7.5" cy="15.5" r="5.5"/><path d="m21 2-9.6 9.6M15.5 7.5l3 3L22 7l-3-3"/></svg>',
  config: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6M10 13l-2 2 2 2M14 13l2 2-2 2"/></svg>',
  mail: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="4" width="20" height="16" rx="2"/><path d="m22 7-10 6L2 7"/></svg>',
  users: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M17 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M23 21v-2a4 4 0 0 0-3-3.9M16 3.1a4 4 0 0 1 0 7.8"/></svg>',
  search: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="11" cy="11" r="7"/><path d="m21 21-4.3-4.3"/></svg>',
  palette: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3a9 9 0 1 0 0 18c1.1 0 1.8-.8 1.8-1.8 0-.5-.2-.9-.5-1.2-.3-.3-.5-.7-.5-1.2 0-1 .8-1.8 1.8-1.8H17a4 4 0 0 0 4-4c0-4.4-4-8-9-8z"/><circle cx="7.5" cy="11" r="1.2" fill="currentColor"/><circle cx="10.5" cy="7.2" r="1.2" fill="currentColor"/><circle cx="15" cy="7.5" r="1.2" fill="currentColor"/></svg>',
  logout: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9"/></svg>',
  refresh: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a9 9 0 1 1-2.6-6.4L21 8"/><path d="M21 3v5h-5"/></svg>',
  check: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg>',
  x: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round"><path d="M18 6 6 18M6 6l12 12"/></svg>',
  q: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"><path d="M9.1 9a3 3 0 0 1 5.8 1c0 2-3 3-3 3M12 17h.01"/></svg>',
  play: '<svg viewBox="0 0 24 24" fill="currentColor"><path d="M7 4v16l13-8z"/></svg>',
  report: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 3v18h18"/><path d="M7 15v2M11 10v7M15 6v11M19 12v5"/></svg>',
  shield: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/><path d="M9 12l2 2 4-4"/></svg>',
  clock: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round"><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></svg>',
  book: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2 4h6a4 4 0 0 1 4 4v13a3 3 0 0 0-3-3H2z"/><path d="M22 4h-6a4 4 0 0 0-4 4v13a3 3 0 0 1 3-3h7z"/></svg>',
  wrench: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.8-3.8a6 6 0 0 1-7.9 7.9l-6.9 6.9a2.1 2.1 0 0 1-3-3l6.9-6.9a6 6 0 0 1 7.9-7.9z"/></svg>',
  copy: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>',
};
const STATE_ICON = { OK: I.check, WARNING: I.alert, CRITICAL: I.x, UNKNOWN: I.q, PENDING: I.clock };

// ───────────────────────────────────────────────────────────── state
const S = {
  me: null, perms: new Set(), title: 'IANN',
  data: null, states: new Map(), events: [], hist: new Map(), // hist: recent results of the objects opened
  env: localStorage.getItem('iann.env') || '',
  f: {}, sel: new Set(), test: {}, cache: {},
  connected: false, sse: null, view: null, route: '',
};
const can = (p) => S.perms.has(p);

async function api(method, path, body) {
  const opt = { method, headers: { 'X-IANN': '1' }, credentials: 'same-origin' };
  if (body !== undefined) { opt.headers['Content-Type'] = 'application/json'; opt.body = JSON.stringify(body); }
  const r = await fetch(path, opt);
  let data = null;
  try { data = await r.json(); } catch (_) { /* empty */ }
  if (r.status === 401 && !path.includes('/login')) { showLogin(); throw new Error('not logged in'); }
  if (!r.ok) { const e = new Error((data && data.error) || r.statusText); e.data = data; e.status = r.status; throw e; }
  return data;
}

function toast(msg, kind = 'info', ms = 4000) {
  const el = document.createElement('div');
  el.className = 'toast ' + kind;
  el.innerHTML = `<div>${msg}</div>`;
  $('#toasts').appendChild(el);
  setTimeout(() => { el.style.transition = 'opacity .3s'; el.style.opacity = '0'; setTimeout(() => el.remove(), 300); }, ms);
}

// ───────────────────────────────────────────────────────────── derived model
const D = { hosts: [], hostMap: new Map(), svcByHost: new Map(), envMap: new Map() };

function derive() {
  const d = S.data || {};
  D.hosts = d.hosts || [];
  D.hostMap = new Map(D.hosts.map((h) => [h.name, h]));
  D.envMap = new Map((d.envs || []).map((e) => [e.name, e]));
  D.svcByHost = new Map();
  for (const st of S.states.values()) {
    if (st.kind === 'service' && st.host) {
      if (!D.svcByHost.has(st.host)) D.svcByHost.set(st.host, []);
      D.svcByHost.get(st.host).push(st);
    }
  }
}
const inEnv = (env) => !S.env || env === S.env;
function setEnv(env) { S.env = env; localStorage.setItem('iann.env', env); }
const visStates = () => [...S.states.values()].filter((s) => inEnv(s.environment));
const visHosts = () => D.hosts.filter((h) => inEnv(h.environment));
function hostRollup(name) {
  let w = 'OK'; let any = false;
  const hs = S.states.get(name);
  if (hs) { w = hs.status; any = true; }
  for (const s of D.svcByHost.get(name) || []) { w = any ? worst(w, s.status) : s.status; any = true; }
  return any ? w : 'PENDING';
}
function counts(list) {
  const c = { OK: 0, WARNING: 0, CRITICAL: 0, UNKNOWN: 0, PENDING: 0 };
  for (const s of list) c[s.status || s]++;
  return c;
}
const envColor = (name) => (D.envMap.get(name) || {}).color || '#64748b';
const objLink = (key) => '#/object/' + enc(key);

// ───────────────────────────────────────────────────────────── components
const pill = (st, extra = '') => `<span class="pill s-${st} ${extra}">${st}</span>`;
const dot = (st) => `<span class="dot s-${st}"></span>`;
const envTag = (e) => `<span class="tag env" style="--env:${esc(envColor(e))}">${esc(e)}</span>`;
// blocked: the problem is explained by something else (host down,
// unreachable, a dependency) whose own alert covers it.
const blocked = (s) => !!(s.host_down || s.unreachable || s.dependency_down);
function stateTags(s) {
  let t = '';
  if (s.passive && !s.cluster) t += ` <span class="tag" title="${esc(`Passive: IANN runs nothing, results are submitted${s.freshness ? `; stale after ${dur(s.freshness)} without one` : ''}.`)}">⇣ passive</span>`;
  if (s.state_type === 'SOFT' && isProblem(s)) t += ` <span class="tag soft" title="Not yet confirmed: attempt ${s.attempt} of ${s.max_attempts}">soft ${s.attempt}/${s.max_attempts}</span>`;
  if (s.acked) t += ` <span class="tag" title="${esc((s.ack_comment || '') + (s.ack_expires ? ` (until ${dateTime(s.ack_expires)})` : '') + (s.ack_not_sticky ? ' · ends if the severity changes' : ''))}">✓ ack'd by ${esc(s.ack_by)}${s.ack_expires ? ' ⏱' : ''}</span>`;
  if (s.downtime) t += ` <span class="tag" title="${esc(`In downtime ${s.downtime}${s.downtime_end ? ' until ' + dateTime(s.downtime_end) : ''}${s.downtime_comment ? ': ' + s.downtime_comment : ''}. Problems are not notified.`)}">🔧 downtime</span>`;
  if (s.flapping) t += ` <span class="tag warn" title="${esc(`Flapping: ${Math.round(s.flap_percent)}% of its recent results changed state. Alerts pause until it settles.`)}">⇅ flapping</span>`;
  if (s.unreachable) t += ` <span class="tag" title="${esc(`Unreachable: ${s.blocked_by} is down, so this can't be reached. Its alert covers this one.`)}">unreachable · ${esc(s.blocked_by)} down</span>`;
  else if (s.dependency_down) t += ` <span class="tag" title="${esc(`Depends on ${s.blocked_by}, which is failing. Its alert covers this one.`)}">depends on ${esc(s.blocked_by)}</span>`;
  else if (s.host_down) t += ' <span class="tag" title="The host itself is down; alerts for this service are suppressed">host down</span>';
  if (s.error_kind) t += ` <span class="tag err">${esc(s.error_kind)}</span>`;
  if (s.running) t += ' <span class="tag">running…</span>';
  return t;
}
function sbar(c, lg) {
  const total = ORDER.reduce((a, k) => a + c[k], 0);
  if (!total) return `<div class="sbar ${lg ? 'lg' : ''}"></div>`;
  return `<div class="sbar ${lg ? 'lg' : ''}">${ORDER.filter((k) => c[k]).map((k) => `<span style="flex-grow:${c[k]};background:${COLORS[k]}" title="${c[k]} ${k}"></span>`).join('')}</div>`;
}
function donut(c, size = 132, label, sub) {
  const total = ORDER.reduce((a, k) => a + c[k], 0) || 1;
  const r = 52; const C = 2 * Math.PI * r; let off = 0;
  const segs = ORDER.filter((k) => c[k]).map((k) => {
    const len = (c[k] / total) * C;
    const gap = len > 4 ? 2 : 0;
    const s = `<circle r="${r}" cx="60" cy="60" fill="none" stroke="${COLORS[k]}" stroke-width="12" stroke-dasharray="${Math.max(0, len - gap)} ${C}" stroke-dashoffset="${-off}" stroke-linecap="butt"/>`;
    off += len; return s;
  }).join('');
  return `<svg width="${size}" height="${size}" viewBox="0 0 120 120"><g transform="rotate(-90 60 60)"><circle r="${r}" cx="60" cy="60" fill="none" stroke="var(--bg2)" stroke-width="12"/>${segs}</g>
    <text x="60" y="${sub ? 60 : 66}" text-anchor="middle" class="donut-lbl" font-size="22">${esc(label)}</text>${sub ? `<text x="60" y="78" text-anchor="middle" class="donut-sub">${esc(sub)}</text>` : ''}</svg>`;
}
function sparkline(points, w = 600, h = 60) {
  if (points.length < 2) return '<div class="dim small">Not enough data yet</div>';
  const max = Math.max(...points.map((p) => p.d), 1);
  const step = w / (points.length - 1);
  const xy = points.map((p, i) => [i * step, h - 4 - (p.d / max) * (h - 10)]);
  const line = xy.map((p, i) => (i ? 'L' : 'M') + p[0].toFixed(1) + ' ' + p[1].toFixed(1)).join(' ');
  return `<svg class="spark" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none"><defs><linearGradient id="sg" x1="0" y1="0" x2="0" y2="1"><stop offset="0" style="stop-color:var(--accent)" stop-opacity=".35"/><stop offset="1" style="stop-color:var(--accent)" stop-opacity="0"/></linearGradient></defs>
    <path d="${line} L ${w} ${h} L 0 ${h} Z" fill="url(#sg)"/><path d="${line}" fill="none" style="stroke:var(--accent)" stroke-width="2" vector-effect="non-scaling-stroke"/></svg>`;
}
const emptyBox = (big, text, good) => `<div class="empty ${good ? 'good' : ''}"><div class="big">${big}</div>${text}</div>`;
const spinner = '<span class="spinner spin-sm"></span>';

// ───────────────────────────────────────────────────────────── modal
function modal({ title, body, foot = '', wide = false, onMount }) {
  const root = $('#modal-root');
  root.innerHTML = `<div class="modal-bg"><div class="modal ${wide ? 'wide' : ''}"><div class="modal-h"><h3>${title}</h3><button class="btn ghost sm x" data-close>${I.x.replace('<svg', '<svg width="16" height="16"')}</button></div><div class="modal-b">${body}</div>${foot ? `<div class="modal-f">${foot}</div>` : ''}</div></div>`;
  const bg = $('.modal-bg', root);
  bg.addEventListener('mousedown', (e) => { if (e.target === bg) closeModal(); });
  $$('[data-close]', root).forEach((b) => b.addEventListener('click', closeModal));
  if (onMount) onMount($('.modal', root));
  const first = $('input,select,textarea', root); if (first) first.focus();
}
function closeModal() { $('#modal-root').innerHTML = ''; }
function confirmBox(title, text, okLabel = 'Confirm', danger = false) {
  return new Promise((resolve) => {
    modal({ title, body: `<p class="muted" style="margin:0">${text}</p>`, foot: `<button class="btn" data-close>Cancel</button><button class="btn ${danger ? 'danger' : 'primary'}" id="cf-ok">${okLabel}</button>`,
      onMount: (m) => { $('#cf-ok', m).onclick = () => { closeModal(); resolve(true); }; } });
  });
}

// ───────────────────────────────────────────────────────────── login
function showLogin(msg) {
  if (S.sse) { S.sse.close(); S.sse = null; }
  S.me = null;
  $('#app').innerHTML = `<div class="login-wrap"><form class="login-card fade-in" id="login">
    <h1>IANN</h1><div class="tag">I Am Not Nagios · infrastructure monitoring</div>
    <svg class="pulse-line" viewBox="0 0 316 40" width="100%"><path d="M0 22h90l12-16 16 30 14-24 10 10h174" fill="none" stroke="url(#pl)" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"/><defs><linearGradient id="pl"><stop offset="0" style="stop-color:var(--accent)"/><stop offset="1" style="stop-color:var(--accent2)"/></linearGradient></defs></svg>
    ${msg ? `<div class="err-box">${esc(msg)}</div>` : '<div id="lerr"></div>'}
    <label class="field"><span>Username</span><input name="username" autocomplete="username" required autofocus></label>
    <label class="field"><span>Password</span><input name="password" type="password" autocomplete="current-password" required></label>
    <button class="btn primary block" type="submit">Sign in</button>
    <div id="sso"></div>
  </form></div>`;
  // Single sign-on, if configured. Its errors come back as ?sso_error=.
  const ssoErr = new URLSearchParams(location.search).get('sso_error');
  if (ssoErr) {
    history.replaceState(null, '', location.pathname + location.hash);
    const box = $('#lerr') || $('.err-box'); box.className = 'err-box'; box.textContent = ssoErr;
  }
  fetch('/api/auth/methods').then((r) => r.json()).then((m) => {
    if (m.oidc && $('#sso')) $('#sso').innerHTML = `<div class="login-or"><span>or</span></div><a class="btn block" href="/api/oidc/login">${esc(m.oidc.label)}</a>`;
  }).catch(() => {});
  $('#login').addEventListener('submit', async (e) => {
    e.preventDefault();
    const f = new FormData(e.target);
    const btn = $('button', e.target); btn.disabled = true; btn.innerHTML = spinner + ' Signing in…';
    try {
      const me = await api('POST', '/api/login', { username: f.get('username'), password: f.get('password') });
      setMe(me); start();
    } catch (err) {
      btn.disabled = false; btn.textContent = 'Sign in';
      const box = $('#lerr') || $('.err-box'); box.className = 'err-box'; box.textContent = err.message;
    }
  });
}
function setMe(me) {
  S.me = me.user; S.perms = new Set(me.permissions || []); S.title = me.title || 'IANN'; S.version = me.version || '';
}
function showChangePassword() {
  $('#app').innerHTML = `<div class="login-wrap"><form class="login-card fade-in" id="cpw">
    <h1>IANN</h1><div class="tag">Welcome, ${esc(S.me.username)}. Please choose a new password.</div><div id="cerr"></div>
    <label class="field"><span>Current (temporary) password</span><input name="current" type="password" autocomplete="current-password" required></label>
    <label class="field"><span>New password</span><input name="new" type="password" autocomplete="new-password" minlength="10" required><div class="hint">At least 10 characters.</div></label>
    <label class="field"><span>Repeat new password</span><input name="new2" type="password" autocomplete="new-password" required></label>
    <button class="btn primary block">Set password</button></form></div>`;
  $('#cpw').addEventListener('submit', async (e) => {
    e.preventDefault();
    const f = new FormData(e.target);
    const err = (m) => { $('#cerr').className = 'err-box'; $('#cerr').textContent = m; };
    if (f.get('new') !== f.get('new2')) return err('Passwords do not match');
    try { await api('POST', '/api/me/password', { current: f.get('current'), new: f.get('new') }); toast('Password updated', 'ok'); boot(); } catch (x) { err(x.message); }
  });
}

// ───────────────────────────────────────────────────────────── themes
/* Theme picker, shown in the top bar ('list') and on the profile page ('grid').
 * Swatches are read from the theme's CSS, so custom themes need no JS. */
function themeSwatch(id) {
  if (id === 'system') {
    const d = IANN_THEME.swatch('dark'); const l = IANN_THEME.swatch('light');
    return `<span class="tsw split" style="--a:${d.bg};--b:${l.bg}"><i style="background:${d.accent}"></i><i style="background:${l.accent}"></i></span>`;
  }
  const c = IANN_THEME.swatch(id);
  return `<span class="tsw" style="background:${c.bg};border-color:${c.border}"><b style="background:${c.panel}"><u style="background:linear-gradient(90deg, ${c.accent}, ${c.accent2})"></u></b>`
    + `<i style="background:${c.ok}"></i><i style="background:${c.warn}"></i><i style="background:${c.crit}"></i></span>`;
}
function themePicker(mode) {
  const T = window.IANN_THEME;
  if (!T) return '';
  const choice = T.choice(); const def = T.serverDefault();
  const opts = [{ id: 'system', label: 'System', scheme: 'follows your OS' }, ...T.list()];
  const items = opts.map((t) => {
    const sub = t.id === 'system' ? 'light or dark, as your OS' : (t.custom ? 'custom · ' : '') + t.scheme;
    return `<button type="button" class="theme-opt${t.id === choice ? ' on' : ''}" data-theme-pick="${esc(t.id)}" role="menuitemradio" aria-checked="${t.id === choice}">
      ${themeSwatch(t.id)}<span class="tl"><b>${esc(t.label)}</b><small>${esc(sub)}${t.id === def ? ' · default' : ''}</small></span>${t.id === choice ? `<span class="tck">${I.check}</span>` : ''}</button>`;
  }).join('');
  return `<div class="theme-${mode}">${items}</div>`;
}
function refreshThemePickers() {
  document.querySelectorAll('.theme-list, .theme-grid').forEach((el) => { el.outerHTML = themePicker(el.classList.contains('theme-grid') ? 'grid' : 'list'); });
  const r = $('#theme-reset'); if (r) r.hidden = IANN_THEME.isDefault();
}
if (window.IANN_THEME) IANN_THEME.onChange(refreshThemePickers);

// ───────────────────────────────────────────────────────────── shell
function navItem(href, icon, label, badge = '') {
  return `<a href="${href}" data-nav="${href}">${icon}<span>${label}</span>${badge}</a>`;
}
function renderShell() {
  $('#app').innerHTML = `<div class="shell">
  <aside class="side">
    <div class="brand">${I.logo}<div><b>IANN</b><small>I Am Not Nagios</small></div></div>
    <nav class="nav" id="nav"></nav>
    <div class="side-foot">
      <div class="live" id="live"><i></i><span>Connecting…</span></div>
      <div class="me" data-go="#/profile"><div class="avatar">${esc((S.me.name || S.me.username).slice(0, 1).toUpperCase())}</div>
        <div class="who"><b>${esc(S.me.name || S.me.username)}</b><small>${esc(S.me.role)}</small></div></div>
    </div>
  </aside>
  <div class="main">
    <div id="banner"></div>
    <header class="topbar">
      <div class="search">${I.search}<input id="q" placeholder="Search hosts, services, groups…" autocomplete="off"><kbd>/</kbd><div class="search-results" id="qr"></div></div>
      <div class="envbar" id="envbar"></div>
      <div class="theme-menu"><button class="icon-btn" id="theme" title="Theme" aria-haspopup="true" aria-expanded="false">${I.palette}</button><div class="theme-pop" id="theme-pop" role="menu"></div></div>
      <button class="icon-btn" id="logout" title="Sign out">${I.logout}</button>
    </header>
    <main class="page" id="page"></main>
  </div></div><div id="tip"></div>`;
  $('#theme').onclick = (e) => {
    e.stopPropagation();
    const pop = $('#theme-pop'); const open = !pop.classList.contains('open');
    if (open) pop.innerHTML = `<div class="theme-pop-h">Theme</div>${themePicker('list')}<a class="small" href="#/profile">More in your profile →</a>`;
    pop.classList.toggle('open', open); $('#theme').setAttribute('aria-expanded', open);
  };
  $('#logout').onclick = async () => { await api('POST', '/api/logout').catch(() => {}); showLogin(); };
  setupSearch();
  renderChrome();
}
function renderChrome() {
  if (!$('#nav')) return;
  const all = [...S.states.values()];
  const probs = all.filter((s) => isProblem(s) && inEnv(s.environment) && !s.acked && !s.downtime && s.state_type === 'HARD' && !blocked(s));
  const crit = probs.filter((s) => s.status === 'CRITICAL').length;
  const pb = probs.length ? `<span class="badge ${crit ? '' : 'warn'}">${probs.length}</span>` : '';
  const cfg = (S.data && S.data.config) || {};
  const cfgB = cfg.errors ? `<span class="badge">${cfg.errors}</span>` : '';
  const k8sProbs = probs.filter((s) => s.cluster).length;
  const k8sB = k8sProbs ? `<span class="badge ${probs.some((s) => s.cluster && s.status === 'CRITICAL') ? '' : 'warn'}">${k8sProbs}</span>` : '';
  const inDT = new Set(all.filter((s) => s.downtime && inEnv(s.environment)).map((s) => s.downtime + '|' + (s.downtime_end || ''))).size;
  const dtB = inDT ? `<span class="badge info" title="Downtimes in effect">${inDT}</span>` : '';
  const sshB = S.data && S.data.ssh_pending ? `<span class="badge warn">${S.data.ssh_pending}</span>` : '';
  $('#nav').innerHTML = [
    '<div class="lbl">Monitor</div>',
    navItem('#/', I.overview, 'Overview'),
    navItem('#/problems', I.alert, 'Problems', pb),
    navItem('#/hosts', I.host, 'Hosts'),
    navItem('#/hostgroups', I.hostgroup, 'Host groups'),
    navItem('#/services', I.service, 'Services'),
    navItem('#/servicegroups', I.servicegroup, 'Service groups'),
    navItem('#/k8s', K8S_ICON, 'Kubernetes', k8sB),
    navItem('#/events', I.events, 'Events'),
    navItem('#/downtimes', I.wrench, 'Downtimes', dtB),
    navItem('#/reports', I.report, 'Reports'),
    '<div class="sep"></div><div class="lbl">Manage</div>',
    can('test_ssh') ? navItem('#/ssh', I.key, 'SSH & Keys', sshB) : '',
    can('view_config') ? navItem('#/config', I.config, 'Configuration', cfgB) : '',
    navItem('#/notifications', I.mail, 'Notifications'),
    can('manage_users') ? navItem('#/users', I.users, 'Users') : '',
    can('manage_users') ? navItem('#/audit', I.shield, 'Audit log') : '',
    '<div class="sep"></div>',
    navItem('#/docs', I.book, 'Documentation'),
  ].join('');
  const base = '#/' + (S.route.split('/')[1] || '');
  const alias = { '#/host': '#/hosts', '#/object': '#/services', '#/hostgroup': '#/hostgroups', '#/servicegroup': '#/servicegroups' };
  $$('#nav a').forEach((a) => a.classList.toggle('active', a.dataset.nav === (alias[base] || base)));

  const envs = (S.data && S.data.envs) || [];
  $('#envbar').innerHTML = envs.length > 1 ? `<span class="chip ${S.env ? '' : 'on'}" data-env="">All environments</span>` +
    envs.map((e) => {
      const w = all.filter((s) => s.environment === e.name).reduce((a, s) => worst(a, s.status), 'OK');
      return `<span class="chip ${S.env === e.name ? 'on' : ''}" data-env="${esc(e.name)}"><i class="s-${w}" style="background:${COLORS[w]}"></i>${esc(e.name)}</span>`;
    }).join('') : '';

  let banner = '';
  if (cfg.errors && can('view_config')) banner = `<div class="banner err" data-go="#/config">${I.alert.replace('<svg', '<svg width="18" height="18"')} Configuration has ${cfg.errors} error(s) – IANN is still running the last good configuration. Click to see what's wrong.</div>`;
  else if (S.data && S.data.ssh_pending && can('manage_ssh')) banner = `<div class="banner warn" data-go="#/ssh">${I.key.replace('<svg', '<svg width="18" height="18"')} ${S.data.ssh_pending} SSH host key(s) need your approval before checks can run on those hosts.</div>`;
  $('#banner').innerHTML = banner;

  const live = $('#live');
  live.classList.toggle('off', !S.connected);
  live.querySelector('span').textContent = S.connected ? 'Live' : 'Reconnecting…';
  document.title = (probs.length ? `(${probs.length}) ` : '') + S.title;
}

// ───────────────────────────────────────────────────────────── search
function setupSearch() {
  const q = $('#q'); const box = $('#qr'); let sel = 0; let items = [];
  const run = () => {
    const t = q.value.trim().toLowerCase();
    if (!t) { box.classList.remove('open'); return; }
    items = [];
    for (const h of D.hosts) if ((h.name + ' ' + h.address + ' ' + (h.description || '')).toLowerCase().includes(t)) items.push({ href: '#/host/' + enc(h.name), label: h.name, sub: h.address, st: hostRollup(h.name), kind: 'host' });
    for (const s of S.states.values()) if (s.kind === 'service' && s.key.toLowerCase().includes(t)) items.push({ href: objLink(s.key), label: s.key, sub: s.output, st: s.status, kind: 'service' });
    for (const g of (S.data.host_groups || [])) if (g.name.toLowerCase().includes(t)) items.push({ href: '#/hostgroup/' + enc(g.name), label: g.name, st: groupWorst(g.members.map(hostRollup)), kind: 'host group' });
    for (const g of (S.data.service_groups || [])) if (g.name.toLowerCase().includes(t)) items.push({ href: '#/servicegroup/' + enc(g.name), label: g.name, st: groupWorst(g.members.map((k) => (S.states.get(k) || {}).status || 'PENDING')), kind: 'service group' });
    items = items.slice(0, 40); sel = 0;
    box.innerHTML = items.length ? items.map((it, i) => `<a href="${it.href}" class="${i === sel ? 'sel' : ''}">${dot(it.st)}<span class="ellipsis"><b>${esc(it.label)}</b> <span class="dim small">${esc(it.sub || '')}</span></span><span class="kind">${it.kind}</span></a>`).join('') : '<div class="empty" style="padding:16px">No matches</div>';
    box.classList.add('open');
  };
  q.addEventListener('input', run);
  q.addEventListener('focus', run);
  q.addEventListener('blur', () => setTimeout(() => box.classList.remove('open'), 150));
  q.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); sel = Math.max(0, Math.min(items.length - 1, sel + (e.key === 'ArrowDown' ? 1 : -1))); $$('a', box).forEach((a, i) => a.classList.toggle('sel', i === sel)); }
    if (e.key === 'Enter' && items[sel]) { location.hash = items[sel].href; q.value = ''; q.blur(); }
    if (e.key === 'Escape') { q.value = ''; q.blur(); }
  });
  box.addEventListener('mousedown', (e) => { const a = e.target.closest('a'); if (a) { location.hash = a.getAttribute('href'); q.value = ''; } });
}
const groupWorst = (list) => (list.length ? list.reduce((a, b) => worst(a, b), 'OK') : 'PENDING');

// ───────────────────────────────────────────────────────────── router
const routes = [
  [/^#\/?$/, () => viewOverview()],
  [/^#\/problems$/, () => viewProblems()],
  [/^#\/hosts$/, () => viewHosts()],
  [/^#\/hosts\/add$/, () => viewAddHosts()],
  [/^#\/host\/(.+)$/, (m) => viewHost(decodeURIComponent(m[1]))],
  [/^#\/services$/, () => viewServices()],
  [/^#\/object\/(.+)$/, (m) => viewObject(decodeURIComponent(m[1]))],
  [/^#\/new\/(hostgroup|service|servicegroup)$/, (m) => viewObjectForm(m[1])],
  [/^#\/edit\/(hostgroup|service|servicegroup)\/(.+)$/, (m) => viewObjectForm(m[1], decodeURIComponent(m[2]))],
  [/^#\/hostgroups$/, () => viewGroups('host')],
  [/^#\/hostgroup\/(.+)$/, (m) => viewGroup('host', decodeURIComponent(m[1]))],
  [/^#\/servicegroups$/, () => viewGroups('service')],
  [/^#\/servicegroup\/(.+)$/, (m) => viewGroup('service', decodeURIComponent(m[1]))],
  [/^#\/events$/, () => viewEvents()],
  [/^#\/downtimes$/, () => viewDowntimes()],
  [/^#\/reports$/, () => viewReports()],
  [/^#\/ssh$/, () => viewSSH()],
  [/^#\/config$/, () => viewConfig()],
  [/^#\/notifications$/, () => viewNotifications()],
  [/^#\/users$/, () => viewUsers()],
  [/^#\/audit$/, () => viewAudit()],
  [/^#\/profile$/, () => viewProfile()],
  [/^#\/docs(?:\/([\w-]+))?$/, (m) => viewDocs(m[1])],
  [/^#\/k8s\/?$/, () => viewK8s()],
  [/^#\/k8s\/(.+)$/, (m) => viewK8sCluster(decodeURIComponent(m[1]))],
];
function route() {
  if (!S.me || !$('#page')) return;
  const h = location.hash || '#/';
  if (h !== S.route) { S.sel.clear(); }
  S.route = h;
  for (const [re, fn] of routes) {
    const m = h.match(re);
    if (m) {
      S.view = fn(m);
      const page = $('#page');
      page.innerHTML = `<div class="fade-in">${S.view.head || ''}<div id="content">${S.view.body ? S.view.body() : ''}</div></div>`;
      window.scrollTo(0, 0);
      if (S.view.mount) S.view.mount(page);
      renderChrome();
      return;
    }
  }
  location.hash = '#/';
}
let renderPending = false;
function refresh() {
  if (renderPending) return;
  renderPending = true;
  requestAnimationFrame(() => {
    renderPending = false;
    derive();
    renderChrome();
    if (S.view && S.view.onLive) S.view.onLive();
    if (!S.view || S.view.live === false || !S.view.body) return;
    const c = $('#content'); if (!c) return;
    const a = document.activeElement;
    if (a && c.contains(a) && a.tagName === 'SELECT') return; // don't close an open dropdown
    let restore = null;
    if (a && c.contains(a) && a.dataset && a.dataset.f) restore = { sel: `[data-f="${a.dataset.f}"]`, pos: a.selectionStart };
    c.innerHTML = S.view.body();
    if (restore) { const el = $(restore.sel, c); if (el) { el.focus(); try { el.setSelectionRange(restore.pos, restore.pos); } catch (_) { /* n/a */ } } }
  });
}
function pageHead(title, sub, tools = '', crumbs = '') {
  return `<div class="page-head"><div>${crumbs ? `<div class="crumbs">${crumbs}</div>` : ''}<h1>${title}</h1>${sub ? `<div class="sub">${sub}</div>` : ''}</div><div class="tools">${tools}</div></div>`;
}

// ───────────────────────────────────────────────────────────── overview
function viewOverview() {
  return {
    head: '',
    body() {
      const states = visStates();
      const c = counts(states);
      const checked = states.length - c.PENDING;
      const pct = checked ? Math.round((c.OK / checked) * 100) : 100;
      const probs = states.filter(isProblem);
      const unhandled = probs.filter((s) => !s.acked && !s.downtime && s.state_type === 'HARD' && !blocked(s));
      const hostsDown = states.filter((s) => s.kind === 'host' && s.status === 'CRITICAL' && s.state_type === 'HARD');
      const worstNow = unhandled.reduce((a, s) => worst(a, s.status), 'OK');
      const glow = { OK: 'color-mix(in srgb, var(--ok) 16%, transparent)', WARNING: 'color-mix(in srgb, var(--warn) 16%, transparent)', CRITICAL: 'color-mix(in srgb, var(--crit) 18%, transparent)', UNKNOWN: 'color-mix(in srgb, var(--unk) 16%, transparent)' }[worstNow];
      let headline = 'All systems operational';
      let verdict = `${states.length} checks across ${visHosts().length} hosts${S.env ? ' in ' + S.env : ''} are healthy.`;
      if (!states.length) { headline = 'Nothing to monitor yet'; verdict = 'Add hosts and services to your configuration.'; }
      else if (unhandled.length) {
        headline = `${unhandled.length} problem${unhandled.length > 1 ? 's' : ''} need${unhandled.length > 1 ? '' : 's'} attention`;
        const byEnv = {};
        for (const p of unhandled) byEnv[p.environment] = (byEnv[p.environment] || 0) + 1;
        verdict = Object.entries(byEnv).sort((a, b) => b[1] - a[1]).map(([e, n]) => `<b>${n}</b> in ${esc(e)}`).join(' · ');
        if (hostsDown.length) verdict += ` · <b style="color:var(--crit)">${hostsDown.length} host${hostsDown.length > 1 ? 's' : ''} down</b>`;
      } else if (probs.length) { headline = 'No unhandled problems'; verdict = `${probs.length} known issue(s) are acknowledged or still being confirmed.`; }
      const tile = (st, label, sub) => `<div class="tile s-${st} ${c[st] ? '' : 'zero'}" ${st === 'OK' || st === 'PENDING' ? `data-go="#/services" data-setf="sstate=${st}"` : `data-go="#/problems" data-setf="pstate=${st}"`}><div class="n">${c[st]}</div><div class="l">${label}</div><div class="s">${sub}</div></div>`;
      const hero = `<div class="card hero" style="--hero-glow:${glow}">
        <div>${donut(c, 136, pct + '%', 'HEALTHY')}</div>
        <div><h2>${headline}</h2><div class="verdict">${verdict}</div>
        <div class="tiles">${tile('CRITICAL', 'Critical', 'broken now')}${tile('WARNING', 'Warning', 'degraded')}${tile('UNKNOWN', 'Unknown', 'cannot check')}${tile('OK', 'OK', 'healthy')}${tile('PENDING', 'Pending', 'not checked yet')}</div></div></div>`;

      // environments
      const envs = (S.data.envs || []).filter((e) => inEnv(e.name));
      const envCards = envs.map((e) => {
        const es = states.filter((s) => s.environment === e.name);
        const ec = counts(es);
        const ew = es.reduce((a, s) => worst(a, s.status), es.length ? 'OK' : 'PENDING');
        const ep = es.filter((s) => isProblem(s) && !blocked(s)).sort(probSort);
        const hostsN = D.hosts.filter((h) => h.environment === e.name).length;
        return `<div class="card env-card" style="--env:${esc(e.color)}" data-env="${esc(e.name)}">
          <div class="top"><div><div class="name">${esc(e.name)}</div><div class="desc">${esc(e.description || '')}</div></div><span class="st">${pill(ew)}</span></div>
          ${sbar(ec, true)}
          <div class="nums"><div><b>${hostsN}</b>hosts</div><div><b>${es.length}</b>checks</div><div><b style="color:${ep.length ? COLORS[ew] : 'inherit'}">${ep.length}</b>problems</div><div><b>${es.length ? Math.round((ec.OK / Math.max(1, es.length - ec.PENDING)) * 100) : 100}%</b>healthy</div></div>
          ${ep.length ? `<div class="probs">${ep.slice(0, 3).map((p) => `<div>${dot(p.status)}<span class="ellipsis">${esc(p.key)}</span></div>`).join('')}${ep.length > 3 ? `<div class="dim">+${ep.length - 3} more</div>` : ''}</div>` : (es.length ? '<div class="healthy">✓ All healthy</div>' : '<div class="dim small">No checks</div>')}
        </div>`;
      }).join('');

      return `${hero}
        ${envs.length > 1 || !S.env ? `<div class="grid g-auto mt">${envCards}</div>` : ''}
        <div class="grid g-main mt">
          <div class="grid" style="align-content:start">
            <div class="card"><div class="card-h"><h3>Current problems</h3><span class="badge info">${probs.length}</span><div class="tools"><a class="btn sm ghost" href="#/problems">View all →</a></div></div>
              <div class="card-b flush">${problemList(probs, 12)}</div></div>
            <div class="card"><div class="card-h"><h3>Host groups</h3><div class="tools"><span class="dim small">each square is a host</span></div></div>
              <div class="card-b flush">${heatmap()}</div></div>
          </div>
          <div class="grid" style="align-content:start">
            <div class="card"><div class="card-h"><h3>Service groups</h3></div><div class="card-b flush">${serviceGroupBars()}</div></div>
            ${k8sOverviewCard()}
            <div class="card"><div class="card-h"><h3>Recent events</h3><div class="tools"><a class="btn sm ghost" href="#/events">All →</a></div></div>
              <div class="card-b flush" style="max-height:440px;overflow:auto">${timeline(S.events.filter((e) => e.type === 'state' && (!e.environment || inEnv(e.environment))).slice(-30).reverse())}</div></div>
          </div>
        </div>`;
    },
  };
}
function probSort(a, b) {
  return ((!!a.acked || !!a.downtime) - (!!b.acked || !!b.downtime)) || (blocked(a) - blocked(b)) || ((a.state_type === 'SOFT') - (b.state_type === 'SOFT')) || (RANK[b.status] - RANK[a.status]) ||
    (a.kind === 'host' ? -1 : 0) - (b.kind === 'host' ? -1 : 0) || (new Date(a.last_state_change) - new Date(b.last_state_change));
}
function problemList(probs, limit, selectable) {
  if (!probs.length) return emptyBox('✓', 'No problems. Everything is running smoothly.', true);
  const sorted = probs.slice().sort(probSort);
  // Group problems under their root cause: services under their down host,
  // unreachable hosts and services under the parent that is down, and
  // services under the dependency that is failing.
  const listed = new Set(sorted.map((p) => p.key));
  const causeOf = (p) => ((p.unreachable || p.dependency_down) && listed.has(p.blocked_by) ? p.blocked_by
    : p.kind === 'service' && p.host_down && listed.has(p.host) ? p.host : '');
  const children = {};
  const top = [];
  for (const p of sorted) {
    const c = causeOf(p);
    if (c) (children[c] = children[c] || []).push(p);
    else top.push(p);
  }
  const shown = limit ? top.slice(0, limit) : top;
  const row = (p, child) => `<div class="prob s-${p.status} ${p.acked ? 'acked' : ''} ${child ? 'child' : ''}" data-go="${objLink(p.key)}">
      <div class="row" style="gap:10px">${selectable ? `<input type="checkbox" data-selkey="${esc(p.key)}" ${S.sel.has(p.key) ? 'checked' : ''}>` : ''}${pill(p.status)}</div>
      <div style="min-width:0"><div class="ttl">${p.kind === 'host' ? `${I.host.replace('<svg', '<svg width="14" height="14"')} ${esc(p.key)} <span class="h">host</span>` : (p.host ? `${esc(p.name)} <span class="h">on ${esc(p.host)}</span>` : `${esc(p.name)}`)} ${envTag(p.environment)}${stateTags(p)}</div>
        <div class="o">${esc(p.output)}</div>${p.hint && !child ? `<div class="hint-line">💡 ${esc(p.hint)}</div>` : ''}</div>
      <div class="meta"><b>${since(p.last_state_change)}</b>checked ${ago(p.last_check)}</div></div>`;
  let html = shown.map((p) => row(p) + (children[p.key] ? `<div class="prob child" style="cursor:default;--c:transparent"><div></div><div class="dim small">↳ ${children[p.key].length} more failing because ${esc(p.key)} is ${p.kind === 'host' ? 'down' : 'failing'} (alerts suppressed): ${children[p.key].map((c) => `<a href="${objLink(c.key)}">${esc(c.key)}</a>`).join(', ')}</div><div></div></div>` : '')).join('');
  if (limit && top.length > limit) html += `<div class="prob" data-go="#/problems" style="--c:transparent"><div></div><div class="muted">+ ${top.length - limit} more problems…</div><div></div></div>`;
  return `<div class="plist">${html}</div>`;
}
function heatmap() {
  const groups = (S.data.host_groups || []).map((g) => ({ ...g, members: g.members.filter((h) => D.hostMap.has(h) && inEnv(D.hostMap.get(h).environment)) })).filter((g) => g.members.length);
  const grouped = new Set(groups.flatMap((g) => g.members));
  const ungrouped = visHosts().filter((h) => !grouped.has(h.name)).map((h) => h.name);
  if (ungrouped.length) groups.push({ name: '(no group)', members: ungrouped, none: true });
  if (!groups.length) return emptyBox('∅', 'No hosts');
  return groups.map((g) => {
    const sts = g.members.map(hostRollup);
    return `<div class="hm-group"><div class="hm-head"><b ${g.none ? '' : `data-go="#/hostgroup/${enc(g.name)}"`}>${esc(g.name)}</b><span class="dim small">${g.members.length} hosts</span>${sbar(counts(sts))}</div>
      <div class="cells">${g.members.map((h, i) => { const hs = S.states.get(h); return `<div class="cell s-${sts[i]} ${hs && hs.acked ? 'ack' : ''}" data-tiphost="${esc(h)}" data-go="#/host/${enc(h)}"></div>`; }).join('')}</div></div>`;
  }).join('');
}
function serviceGroupBars() {
  const gs = (S.data.service_groups || []).map((g) => ({ ...g, sts: g.members.map((k) => S.states.get(k)).filter((s) => s && inEnv(s.environment)) })).filter((g) => g.sts.length);
  if (!gs.length) return emptyBox('∅', 'No service groups');
  return gs.map((g) => {
    const c = counts(g.sts); const w = g.sts.reduce((a, s) => worst(a, s.status), 'OK');
    const bad = g.sts.filter(isProblem).length;
    return `<div class="hm-group" data-go="#/servicegroup/${enc(g.name)}" style="cursor:pointer"><div class="hm-head">${dot(w)}<b>${esc(g.name)}</b><span class="dim small">${bad ? `${bad} of ${g.sts.length} failing` : `${g.sts.length} OK`}</span></div>${sbar(c)}</div>`;
  }).join('');
}
// Why a HARD state change was not notified (engine.Suppress* reasons).
const SUPPRESSED = {
  acked: ['acknowledged', 'Not notified: the problem was acknowledged'],
  downtime: ['downtime', 'Not notified: the object is in a downtime'],
  flapping: ['flapping', 'Not notified: its results keep changing state; alerts pause until it settles'],
  unreachable: ['unreachable', 'Not notified: every parent is down, and their alert covers it'],
  dependency: ['dependency down', 'Not notified: something it depends on is down, and that alert covers it'],
  not_notified: ['never notified', 'Not notified: a recovery of a problem nobody was told about'],
  host_down: ['host down', 'Not notified: the host is down and its own alert covers this service'],
};
function suppressedTag(r) {
  if (!r) return '';
  const [l, t] = SUPPRESSED[r] || [r.replace(/_/g, ' '), 'Not notified: ' + r];
  return ` <span class="tag" title="${esc(t)}">not notified · ${esc(l)}</span>`;
}
function timeline(evs) {
  if (!evs.length) return emptyBox('·', 'No events yet');
  return `<div class="tl">${evs.map((e) => {
    const st = e.type === 'state' || e.type === 'ack' ? e.to : '';
    let txt;
    if (e.type === 'state') txt = `<b>${esc(e.key)}</b> ${e.from !== e.to ? `<span class="dim">${e.from} →</span> ` : ''}${pill(e.to)} ${e.state_type === 'SOFT' ? '<span class="tag soft">soft</span>' : ''}${suppressedTag(e.suppressed)}${e.message ? ` <span class="dim">${esc(e.message)}</span>` : ''}`;
    else if (e.type === 'ack') txt = `<b>${esc(e.key)}</b> ${esc(e.message)} <span class="dim">by ${esc(e.user)}</span>`;
    else txt = `<span class="tag">${esc(e.type)}</span> ${e.key ? `<b>${esc(e.key)}</b> ` : ''}${esc(e.message)}${e.user ? ` <span class="dim">· ${esc(e.user)}</span>` : ''}`;
    return `<div class="tl-item ${st ? 's-' + st : ''}" ${e.key ? `data-go="${objLink(e.key)}" style="cursor:pointer"` : ''}><div class="t" title="${esc(dateTime(e.time))}">${clock(e.time)}</div><div class="d"></div><div class="x">${txt}${e.output ? `<div class="o">${esc(e.output)}</div>` : ''}</div></div>`;
  }).join('')}</div>`;
}

// ───────────────────────────────────────────────────────────── problems
function seg(name, options, cur) {
  return `<div class="seg">${options.map(([v, l, n]) => `<button data-f="${name}" data-v="${esc(v)}" class="${cur === v ? 'on' : ''}">${l}${n !== undefined ? ` <span class="n">${n}</span>` : ''}</button>`).join('')}</div>`;
}
// bulkActions are the buttons that act on the ticked rows (S.sel), for
// the roles that may use them.
function bulkActions() {
  return (can('ack') ? '<button class="btn sm" data-bulk="ack">Acknowledge selected</button><button class="btn sm" data-bulk="unack">Remove ack</button><button class="btn sm" data-bulk="comment">Comment</button>' : '')
    + (can('downtime') ? '<button class="btn sm" data-bulk="downtime">Schedule downtime</button>' : '')
    + (can('recheck') ? `<button class="btn sm" data-bulk="recheck">${I.refresh.replace('<svg', '<svg width="13" height="13"')} Recheck</button>` : '');
}
const canBulk = () => can('ack') || can('recheck') || can('downtime');
// selectAll is the "select all" box for the rows a page shows (S.cache.selKeys).
function selectAll(keys) {
  S.cache.selKeys = keys;
  return keys.length && canBulk() ? `<label class="small muted row" style="gap:6px"><input type="checkbox" data-selall ${keys.every((k) => S.sel.has(k)) ? 'checked' : ''}> select all ${keys.length}</label>` : '';
}
const selBox = (key) => (canBulk() ? `<td style="width:26px" class="sel-cell"><input type="checkbox" data-selkey="${esc(key)}" ${S.sel.has(key) ? 'checked' : ''}></td>` : '');
function viewProblems() {
  S.f.pstate = S.f.pstate || ''; S.f.phandled = S.f.phandled || 'unhandled';
  const actions = bulkActions();
  return {
    head: pageHead('Problems', 'Everything that is not OK, worst first. Click a row for details, output and hints.', actions),
    body() {
      let probs = visStates().filter(isProblem);
      const all = probs.length;
      const c = counts(probs);
      const unh = probs.filter((s) => !s.acked && !s.downtime && s.state_type === 'HARD' && !blocked(s)).length;
      if (S.f.pstate) probs = probs.filter((s) => s.status === S.f.pstate);
      if (S.f.phandled === 'unhandled') probs = probs.filter((s) => !s.acked && !s.downtime && !blocked(s));
      if (S.f.pq) { const t = S.f.pq.toLowerCase(); probs = probs.filter((s) => (s.key + ' ' + s.output).toLowerCase().includes(t)); }
      return `<div class="filters">
        ${seg('pstate', [['', 'All', all], ['CRITICAL', 'Critical', c.CRITICAL], ['WARNING', 'Warning', c.WARNING], ['UNKNOWN', 'Unknown', c.UNKNOWN]], S.f.pstate)}
        ${seg('phandled', [['unhandled', 'Unhandled', unh], ['all', 'Include acknowledged']], S.f.phandled)}
        <input type="search" placeholder="Filter…" data-f="pq" value="${esc(S.f.pq || '')}">
        ${selectAll(probs.map((p) => p.key))}
      </div><div class="card">${problemList(probs, 0, canBulk())}</div>`;
    },
  };
}

// ───────────────────────────────────────────────────────────── hosts
function sortTh(view, key, label) {
  const cur = S.f[view + 'sort'] || '';
  const arrow = cur === key ? ' ↑' : cur === '-' + key ? ' ↓' : '';
  return `<th class="sortable" data-sort="${view}" data-key="${key}">${label}${arrow}</th>`;
}
function applySort(list, view, getters, def) {
  const s = S.f[view + 'sort'] || def;
  if (!s) return list;
  const desc = s.startsWith('-'); const k = desc ? s.slice(1) : s; const g = getters[k];
  if (!g) return list;
  return list.slice().sort((a, b) => { const x = g(a); const y = g(b); const r = typeof x === 'number' ? x - y : String(x).localeCompare(String(y)); return desc ? -r : r; });
}
function viewHosts() {
  S.f.hstate = S.f.hstate || '';
  return {
    head: pageHead('Hosts', 'Every machine IANN knows about, with the health of everything running on it. Tick hosts to act on them and their services.', bulkActions() + (can('manage_hosts') ? `<a class="btn primary" href="#/hosts/add">${I.host.replace('<svg', '<svg width="15" height="15"')} Add hosts</a>` : '')),
    body() {
      let hosts = visHosts();
      const rows = hosts.map((h) => ({ h, st: hostRollup(h.name), hs: S.states.get(h.name), svcs: D.svcByHost.get(h.name) || [] }));
      const nProb = rows.filter((r) => isProblem({ status: r.st })).length;
      let list = rows;
      if (S.f.hstate === 'problems') list = list.filter((r) => isProblem({ status: r.st }));
      if (S.f.hgroup) list = list.filter((r) => r.h.groups.includes(S.f.hgroup));
      if (S.f.hq) { const t = S.f.hq.toLowerCase(); list = list.filter((r) => (r.h.name + ' ' + r.h.address + ' ' + (r.h.description || '') + ' ' + r.h.groups.join(' ')).toLowerCase().includes(t)); }
      list = applySort(list, 'h', { state: (r) => -RANK[r.st], name: (r) => r.h.name, env: (r) => r.h.environment, address: (r) => r.h.address }, 'state');
      const groups = [...new Set(hosts.flatMap((h) => h.groups))].sort();
      const nHidden = D.hosts.length - hosts.length;
      const hiddenNote = nHidden ? `<div class="hint" style="margin:0 0 10px">${nHidden} more host${nHidden === 1 ? ' is' : 's are'} in other environments, hidden by the environment filter <b>${esc(S.env)}</b>. <span class="chip" data-env="">Show all environments</span></div>` : '';
      return `<div class="filters">${seg('hstate', [['', 'All', rows.length], ['problems', 'With problems', nProb]], S.f.hstate)}
        <select data-f="hgroup"><option value="">All groups</option>${groups.map((g) => `<option ${S.f.hgroup === g ? 'selected' : ''}>${esc(g)}</option>`).join('')}</select>
        <input type="search" placeholder="Filter hosts…" data-f="hq" value="${esc(S.f.hq || '')}">${selectAll(list.map((r) => r.h.name))}</div>${hiddenNote}
        <div class="card table-wrap"><table class="tbl"><thead><tr>${canBulk() ? '<th></th>' : ''}${sortTh('h', 'state', '')}${sortTh('h', 'name', 'Host')}${sortTh('h', 'address', 'Address')}${sortTh('h', 'env', 'Env')}<th>Groups</th><th>Services</th><th>Host check</th><th>Checked</th></tr></thead><tbody>
        ${list.map(({ h, st, hs, svcs }) => { const sc = counts(svcs); return `<tr class="click st-row s-${st}" data-go="#/host/${enc(h.name)}">
          ${selBox(h.name)}<td style="width:30px">${dot(st)}</td>
          <td><div class="name">${esc(h.name)}</div><div class="dim small ellipsis" style="max-width:260px">${esc(h.description || '')}</div></td>
          <td class="mono dim">${esc(h.address)}</td><td>${envTag(h.environment)}</td>
          <td><div class="inline-list">${h.groups.map((g) => `<span class="tag">${esc(g)}</span>`).join('')}</div></td>
          <td style="min-width:150px">${svcs.length ? `${sbar(sc)}<div class="dim small" style="margin-top:3px">${svcs.length} services${sc.CRITICAL ? ` · <span style="color:var(--crit)">${sc.CRITICAL} crit</span>` : ''}${sc.WARNING ? ` · <span style="color:var(--warn)">${sc.WARNING} warn</span>` : ''}${sc.UNKNOWN ? ` · <span style="color:var(--unk)">${sc.UNKNOWN} unk</span>` : ''}</div>` : '<span class="dim small">none</span>'}</td>
          <td class="out">${hs ? `${pill(hs.status)} ${esc(hs.output)}` : '<span class="dim">no host check</span>'}</td>
          <td class="dim small nowrap">${hs ? ago(hs.last_check) : ''}</td></tr>`; }).join('') || `<tr><td colspan="9">${emptyBox('∅', 'No hosts match')}</td></tr>`}
        </tbody></table></div>`;
    },
  };
}

function viewHost(name) {
  return {
    head: '',
    body() {
      const h = D.hostMap.get(name);
      if (!h) return emptyBox('?', `Unknown host ${esc(name)} (or you do not have access to its environment)`);
      const hs = S.states.get(name);
      const svcs = (D.svcByHost.get(name) || []).slice().sort((a, b) => RANK[b.status] - RANK[a.status] || a.name.localeCompare(b.name));
      const st = hostRollup(name);
      const sc = counts(svcs);
      const evs = S.events.filter((e) => e.host === name || e.key === name).slice(-25).reverse();
      const sshErr = svcs.concat(hs ? [hs] : []).find((s) => (s.error_kind || '').startsWith('ssh'));
      return `<div class="crumbs"><a href="#/hosts">Hosts</a> / ${esc(name)}</div>
      <div class="card detail-hero s-${st}"><div class="big-state">${STATE_ICON[st]}</div>
        <div><h2>${esc(name)} ${envTag(h.environment)} ${h.groups.map((g) => `<a class="tag" href="#/hostgroup/${enc(g)}">${esc(g)}</a>`).join(' ')}</h2>
        <div class="muted">${esc(h.address)}${h.description ? ' · ' + esc(h.description) : ''}</div>
        <div class="row small" style="margin-top:8px;gap:16px">${hs ? `<span>Host check: ${pill(hs.status)} <span class="mono dim">${esc(hs.output)}</span></span>` : '<span class="dim">No host check configured</span>'}</div></div>
        <div class="row">${h.kube ? `<a class="btn primary" href="#/k8s/${enc(name)}">${K8S_ICON.replace('<svg', '<svg width="15" height="15"')} Cluster view</a>` : ''}${can('recheck') ? `<button class="btn" data-act="recheck-host" data-host="${esc(name)}">${I.refresh.replace('<svg', '<svg width="15" height="15"')} Recheck all</button>` : ''}${can('downtime') ? `<button class="btn" data-act="downtime-host" data-host="${esc(name)}">${I.wrench.replace('<svg', '<svg width="14" height="14"')} Schedule downtime</button>` : ''}${h.notes_url ? `<a class="btn" href="${esc(h.notes_url)}" target="_blank" rel="noopener">Runbook ↗</a>` : ''}</div></div>
      ${sshErr ? errorPanel(sshErr, true) : ''}
      <div class="grid g-main mt"><div class="grid" style="align-content:start">
        <div class="card"><div class="card-h"><h3>Services</h3>${sbar(sc)}<div class="tools dim small">${svcs.length} checks</div></div>
        <div class="table-wrap"><table class="tbl"><thead><tr><th></th><th>Service</th><th>Output</th><th>Duration</th><th>Checked</th></tr></thead><tbody>
        ${(hs ? [hs] : []).concat(svcs).map((s) => `<tr class="click st-row s-${s.status}" data-go="${objLink(s.key)}"><td style="width:100px">${pill(s.status)}</td>
          <td><div class="name">${s.kind === 'host' ? '<i>host check</i>' : esc(s.name)}</div><div>${stateTags(s)}</div></td><td class="out" title="${esc(s.output)}">${esc(s.output)}</td>
          <td class="dim small nowrap">${since(s.last_state_change)}</td><td class="dim small nowrap">${ago(s.last_check)}</td></tr>`).join('') || `<tr><td colspan="5">${emptyBox('∅', 'No services on this host')}</td></tr>`}
        </tbody></table></div></div>
      </div><div class="grid" style="align-content:start">
        <div class="card"><div class="card-h"><h3>Details</h3></div><div class="card-b"><dl class="kv">
          <dt>Address</dt><dd class="mono">${esc(h.address)}</dd><dt>Environment</dt><dd>${envTag(h.environment)}</dd>
          <dt>Connection</dt><dd>${connLabel(h)}</dd>
          ${h.parents && h.parents.length ? `<dt>Parents</dt><dd>${h.parents.map((p) => { const ps = S.states.get(p); return `<a href="#/host/${enc(p)}">${esc(p)}</a> ${ps ? pill(ps.status, 'sm') : ''}`; }).join('<br>')}</dd>` : ''}
          ${h.children && h.children.length ? `<dt>Reaches</dt><dd>${h.children.map((c) => `<a href="#/host/${enc(c)}">${esc(c)}</a>`).join(', ')}</dd>` : ''}
          ${h.tags && h.tags.length ? `<dt>Tags</dt><dd>${h.tags.map((t) => `<span class="tag">${esc(t)}</span>`).join(' ')}</dd>` : ''}
          ${h.notes ? `<dt>Notes</dt><dd>${esc(h.notes)}</dd>` : ''}
          <dt>Defined at</dt><dd>${srcLink(h.src)}${h.registered ? ' <span class="tag">host wizard</span>' : ''}</dd></dl>
          ${h.conn && can('test_ssh') ? `<div class="row mt"><button class="btn" data-act="diagnose" data-host="${esc(name)}">Test connection</button>${h.ssh && can('manage_ssh') ? `<button class="btn" data-act="install-key" data-host="${esc(name)}">Install IANN key…</button>` : ''}</div>` : ''}
          ${h.registered && can('manage_hosts') ? `<div class="row mt"><button class="btn danger" data-act="remove-registered" data-host="${esc(name)}">Remove host…</button></div>` : ''}
        </div></div>
        <div class="card"><div class="card-h"><h3>Recent events</h3></div><div class="card-b flush" style="max-height:400px;overflow:auto">${timeline(evs)}</div></div>
      </div></div>`;
    },
  };
}
function srcLink(src) {
  if (!src || !src.file) return '<span class="dim">built-in</span>';
  const short = src.file.split('/').slice(-2).join('/');
  return can('view_config') ? `<a href="#" class="mono small" data-act="open-file" data-path="${esc(src.file)}" data-line="${src.line}">${esc(short)}:${src.line}</a>` : `<span class="mono small">${esc(short)}:${src.line}</span>`;
}

// ───────────────────────────────────────────────────────────── services
function viewServices() {
  S.f.sstate = S.f.sstate || '';
  return {
    head: pageHead('Services', 'Every service check – attached to hosts or standalone (like public websites).', bulkActions() + (can('edit_config') ? '<a class="btn primary" href="#/new/service">+ New service</a>' : '')),
    mount() {
      // Services added in the UI, including any that match no host yet.
      if (can('edit_config')) api('GET', '/api/objects').then((r) => { S.cache.uiServices = (r.objects.services || []).map((x) => x.name); refresh(); }).catch(() => {});
    },
    body() {
      const all = visStates().filter((s) => s.kind === 'service');
      const ui = can('edit_config') ? (S.cache.uiServices || []) : [];
      const uiCard = ui.length ? `<div class="card" style="margin-bottom:14px"><div class="card-h"><h3>Added in the web UI</h3><span class="dim small">Click one to change or delete it.</span></div><div class="card-b"><div class="wz-chips">${ui.map((n) => {
        const k = all.filter((s) => s.name === n && uiDefined(s.src)).length;
        return `<a class="wz-chip o-chip-link" href="#/edit/service/${enc(n)}">${esc(n)} <span class="dim small">${k ? `${k} check${k === 1 ? '' : 's'}` : 'no hosts match'}</span></a>`;
      }).join('')}</div></div></div>` : '';
      const c = counts(all);
      let list = all;
      if (S.f.sstate) list = list.filter((s) => s.status === S.f.sstate);
      if (S.f.sgroup) list = list.filter((s) => (s.groups || []).includes(S.f.sgroup));
      if (S.f.sq) { const t = S.f.sq.toLowerCase(); list = list.filter((s) => (s.key + ' ' + s.output + ' ' + s.check).toLowerCase().includes(t)); }
      list = applySort(list, 's', { state: (s) => -RANK[s.status], name: (s) => s.name, host: (s) => s.host || '', env: (s) => s.environment, changed: (s) => -new Date(s.last_state_change), ms: (s) => s.duration_ms }, 'state');
      const groups = [...new Set(all.flatMap((s) => s.groups || []))].sort();
      return `${uiCard}<div class="filters">${seg('sstate', [['', 'All', all.length], ['CRITICAL', 'Critical', c.CRITICAL], ['WARNING', 'Warning', c.WARNING], ['UNKNOWN', 'Unknown', c.UNKNOWN], ['OK', 'OK', c.OK], ['PENDING', 'Pending', c.PENDING]], S.f.sstate)}
        <select data-f="sgroup"><option value="">All service groups</option>${groups.map((g) => `<option ${S.f.sgroup === g ? 'selected' : ''}>${esc(g)}</option>`).join('')}</select>
        <input type="search" placeholder="Filter services…" data-f="sq" value="${esc(S.f.sq || '')}">${selectAll(list.slice(0, 1000).map((s) => s.key))}</div>
        <div class="card table-wrap"><table class="tbl"><thead><tr>${canBulk() ? '<th></th>' : ''}${sortTh('s', 'state', 'State')}${sortTh('s', 'name', 'Service')}${sortTh('s', 'host', 'Host')}${sortTh('s', 'env', 'Env')}<th>Output</th>${sortTh('s', 'changed', 'For')}${sortTh('s', 'ms', 'Took')}<th>Checked</th></tr></thead><tbody>
        ${list.slice(0, 1000).map((s) => `<tr class="click st-row s-${s.status}" data-go="${objLink(s.key)}">${selBox(s.key)}<td style="width:100px">${pill(s.status)}</td>
          <td><div class="name">${esc(s.name)}</div><div>${stateTags(s)}</div></td>
          <td>${s.host ? `<a href="#/host/${enc(s.host)}">${esc(s.host)}</a>` : '<span class="dim small">standalone</span>'}</td><td>${envTag(s.environment)}</td>
          <td class="out" title="${esc(s.output)}">${esc(s.output)}</td><td class="dim small nowrap">${since(s.last_state_change)}</td>
          <td class="dim small nowrap">${s.duration_ms ? s.duration_ms.toFixed(0) + 'ms' : ''}</td><td class="dim small nowrap">${ago(s.last_check)}</td></tr>`).join('') || `<tr><td colspan="9">${emptyBox('∅', 'No services match')}</td></tr>`}
        </tbody></table>${list.length > 1000 ? `<div class="empty">Showing 1000 of ${list.length}; refine the filter.</div>` : ''}</div>`;
    },
  };
}

// ───────────────────────────────────────────────────────────── object detail
function errorPanel(s, compact) {
  if (!s.error_kind && !s.hint) return '';
  const title = { command_not_found: 'Command not found', permission_denied: 'Permission denied', timeout: 'Check timed out', ssh_auth: 'SSH authentication failed',
    ssh_host_key: 'SSH host key needs attention', ssh_connect: 'Cannot connect over SSH', network: 'Network error', config: 'Configuration problem', exec_error: 'Execution error', bad_output: 'Unexpected plugin output',
    k8s_auth: 'Kubernetes credentials rejected', k8s_forbidden: 'Missing Kubernetes permissions', k8s_api: 'Kubernetes API error', k8s_workload: 'Kubernetes problem' }[s.error_kind] || 'What to check';
  const action = s.error_kind === 'ssh_host_key' && can('manage_ssh') ? '<a class="btn sm" href="#/ssh">Review host key →</a>'
    : s.error_kind === 'k8s_forbidden' ? '<button class="btn sm" data-act="k8s-rbac">Show read-only RBAC…</button>'
    : s.cluster ? `<a class="btn sm" href="#/k8s/${enc(s.cluster)}">Open cluster view →</a>`
    : s.error_kind === 'ssh_auth' && can('manage_ssh') && s.host ? `<button class="btn sm" data-act="install-key" data-host="${esc(s.host)}">Install IANN key…</button>` : '';
  return `<div class="error-panel ${s.status === 'WARNING' ? 'warnish' : ''} ${compact ? 'mt' : ''}"><h4>${I.alert.replace('<svg', '<svg width="17" height="17" style="color:var(--crit)"')} ${esc(title)} ${s.error_kind ? `<span class="tag err">${esc(s.error_kind)}</span>` : ''} ${compact ? `<span class="dim small">on ${esc(s.key)}</span>` : ''}</h4>
    ${compact ? `<div class="mono small muted">${esc(s.output)}</div>` : ''}${s.hint ? `<p class="hint-big">💡 ${esc(s.hint)}</p>` : ''}${action ? `<div class="row" style="margin-top:10px">${action}</div>` : ''}</div>`;
}
function perfBlock(perf) {
  if (!perf || !perf.length) return '';
  return `<div class="perf">${perf.map((p) => {
    const max = p.max != null ? p.max : (p.uom === '%' ? 100 : null);
    const crit = parseFloat(p.crit); const warn = parseFloat(p.warn);
    const st = !isNaN(crit) && p.value >= crit ? 'CRITICAL' : !isNaN(warn) && p.value >= warn ? 'WARNING' : 'OK';
    const bar = max ? `<div class="sbar"><span style="flex-grow:${Math.min(p.value, max)};background:${COLORS[st]}"></span><span style="flex-grow:${Math.max(0, max - p.value)};background:transparent"></span></div>` : '';
    return `<div class="m"><div class="l" title="${esc(p.label)}">${esc(p.label)}</div><div class="v">${+p.value.toFixed(2)}<span class="dim small"> ${esc(p.uom || '')}</span></div>${bar}${p.warn || p.crit ? `<div class="dim small">warn ${esc(p.warn || '–')} · crit ${esc(p.crit || '–')}</div>` : ''}</div>`;
  }).join('')}</div>`;
}
// Ping URLs of a passive service, for its page.
function loadPings(key) {
  api('GET', '/api/v1/ping-urls?key=' + enc(key)).then((list) => { S.cache.pings = { key, list }; refresh(); }).catch(() => {});
}
function pingRow(key) {
  const list = S.cache.pings && S.cache.pings.key === key ? S.cache.pings.list : null;
  if (!list) return '<span class="dim">…</span>';
  const mk = can('recheck') ? `<button class="btn sm" data-act="ping-create" data-key="${esc(key)}">${list.length ? 'New URL' : 'Create ping URL'}</button>` : '';
  if (!list.length) return `<span class="dim">none</span> ${mk}`;
  const p = list[0];
  return `<span class="small">made ${dateTime(p.created)} by ${esc(p.created_by)} · last used ${p.last_used ? dateTime(p.last_used) : 'never'}</span> ${mk}${can('recheck') ? ` <button class="btn sm danger" data-act="ping-remove" data-key="${esc(key)}" data-id="${esc(p.id)}">Remove</button>` : ''}`;
}
// STATIC_STATE_FIELDS come from the configuration: live updates leave them
// out and carry every other field (a missing one is empty). Same list as
// staticStateFields in internal/web/live.go.
const STATIC_STATE_FIELDS = ['kind', 'name', 'host', 'environment', 'groups', 'description', 'notes', 'notes_url', 'check', 'command', 'run_on', 'interval', 'src', 'profile', 'max_attempts', 'history', 'cluster', 'namespace', 'k8s_kind', 'passive', 'freshness', 'depends_on'];
// timelineCard shows an object's HARD states over 24h, 7 or 30 days, from
// the history (GET /api/timeline).
const TL_RANGES = [['24h', '24h'], ['7d', '7 days'], ['30d', '30 days']];
function timelineCard(s) {
  const range = S.f.trange || '24h';
  const sig = `${s.key}|${range}|${s.last_hard_change}|${s.downtime || ''}`;
  const c = S.cache.tl;
  if (!c || c.sig !== sig) {
    if (S.cache.tlLoading !== sig) {
      S.cache.tlLoading = sig;
      api('GET', `/api/timeline?key=${enc(s.key)}&since=${range}`).then((d) => { S.cache.tl = { sig, d }; refresh(); }).catch(() => {});
    }
  }
  const d = c && c.sig.startsWith(s.key + '|' + range + '|') ? c.d : null;
  let bar = spinner, sum = '';
  if (d) {
    const t0 = new Date(d.from).getTime(), span = Math.max(1, new Date(d.to).getTime() - t0);
    const tot = {}; let down = 0, known = 0;
    bar = `<div class="tl-bar">${d.segments.map((g) => {
      const a = new Date(g.from).getTime(), b = new Date(g.to).getTime(), ms = b - a;
      if (g.downtime) down += ms; else if (g.status !== 'PENDING') { tot[g.status] = (tot[g.status] || 0) + ms; known += ms; }
      return `<span class="s-${g.status}${g.downtime ? ' tl-dt' : ''}" style="left:${((a - t0) / span * 100).toFixed(3)}%;width:${(ms / span * 100).toFixed(3)}%" title="${g.status}${g.downtime ? ' · in downtime' : ''} · ${dateTime(g.from)} – ${dateTime(g.to)} (${dur(Math.round(ms / 1000))})"></span>`;
    }).join('')}</div><div class="tl-axis dim small"><span>${dateTime(d.from)}</span><span>now</span></div>`;
    sum = ['OK', 'WARNING', 'CRITICAL', 'UNKNOWN'].filter((k) => tot[k]).map((k) => `<span class="s-${k}"><span class="dot"></span> ${k} ${(tot[k] / known * 100).toFixed(tot[k] === known ? 0 : 2)}%</span>`).join(' ')
      + (down ? ` <span class="dim">· ${dur(Math.round(down / 1000))} in downtime (not counted)</span>` : '')
      + (!known && !down ? '<span class="dim">No results in this period</span>' : '');
  }
  return `<div class="card"><div class="card-h"><h3>Timeline</h3>${seg('trange', TL_RANGES, range)}</div><div class="card-b">${bar}<div class="tl-sum small">${sum}</div></div></div>`;
}
function viewObject(key) {
  return {
    head: '',
    mount() {
      api('GET', '/api/events?limit=500&key=' + enc(key)).then((evs) => { S.cache.objEvents = { key, evs }; refresh(); }).catch(() => {});
      api('GET', '/api/state?key=' + enc(key)).then((st) => { S.hist.set(key, st.history || []); refresh(); }).catch(() => {});
      const s = S.states.get(key);
      if (s && s.passive && !s.cluster) loadPings(key);
    },
    body() {
      const s = S.states.get(key);
      if (!s) return emptyBox('?', `Unknown check ${esc(key)}`);
      const t = S.test[key];
      const hist = S.hist.get(key) || [];
      const mine = (S.cache.objEvents && S.cache.objEvents.key === key ? S.cache.objEvents.evs : []);
      const known = new Set(mine.map((x) => x.id));
      const all = mine.concat(S.events.filter((e) => evAbout(e, key) && !known.has(e.id)));
      const evs = all.filter((e) => e.key === key).slice(-40).reverse();
      const crumbs = s.cluster ? `<a href="#/k8s">Kubernetes</a> / <a href="#/k8s/${enc(s.cluster)}">${esc(s.cluster)}</a> / ${s.kind === 'host' ? 'cluster check' : esc(s.name)}` : s.kind === 'host' ? `<a href="#/hosts">Hosts</a> / <a href="#/host/${enc(s.host)}">${esc(s.host)}</a> / host check` : s.host ? `<a href="#/hosts">Hosts</a> / <a href="#/host/${enc(s.host)}">${esc(s.host)}</a> / ${esc(s.name)}` : `<a href="#/services">Services</a> / ${esc(s.name)}`;
      const passive = s.passive && !s.cluster;
      const acts = [
        can('recheck') && !passive ? `<button class="btn" data-act="recheck" data-key="${esc(key)}">${I.refresh.replace('<svg', '<svg width="15" height="15"')} Recheck</button>` : '',
        can('recheck') && !passive ? `<button class="btn" data-act="test" data-key="${esc(key)}">${I.play.replace('<svg', '<svg width="13" height="13"')} Run now & show output</button>` : '',
        can('ack') && isProblem(s) && !s.acked ? `<button class="btn" data-act="ack" data-key="${esc(key)}">Acknowledge</button>` : '',
        can('ack') && s.acked ? `<button class="btn" data-act="unack" data-key="${esc(key)}">Remove ack</button>` : '',
        can('downtime') ? `<button class="btn" data-act="downtime" data-key="${esc(key)}">${I.wrench.replace('<svg', '<svg width="14" height="14"')} Schedule downtime</button>` : '',
        s.notes_url ? `<a class="btn" href="${esc(s.notes_url)}" target="_blank" rel="noopener">Runbook ↗</a>` : '',
        s.kind === 'service' && !s.cluster ? objectEditButtons('service', s.name, s.src) : '',
      ].join('');
      return `<div class="crumbs">${crumbs}</div>
      <div class="card detail-hero s-${s.status}"><div class="big-state">${STATE_ICON[s.status]}</div>
        <div style="min-width:0"><h2>${esc(s.kind === 'host' ? s.host + ' (host check)' : s.name)} ${pill(s.status, 'solid')} ${envTag(s.environment)}${stateTags(s)}</h2>
        <div class="o">${esc(s.output)}</div>
        <div class="dim small" style="margin-top:6px">${s.status === 'PENDING' ? 'Waiting for first result' : `${s.status} for ${since(s.last_state_change)} · ${passive ? `last result ${ago(s.last_check)}${s.freshness && s.last_check ? ` · stale ${ago(new Date(new Date(s.last_check).getTime() + s.freshness * 1000).toISOString())}` : ''}` : `last checked ${ago(s.last_check)} · next ${ago(s.next_check)}`}`}${s.acked ? ` · acknowledged by ${esc(s.ack_by)}${s.ack_comment ? ': “' + esc(s.ack_comment) + '”' : ''}${s.ack_expires ? ` until ${dateTime(s.ack_expires)}` : ''}${s.ack_not_sticky ? ' (until the severity changes)' : ''}` : ''}</div></div>
        <div class="row" style="justify-content:flex-end;max-width:360px">${acts}</div></div>
      ${isProblem(s) || s.error_kind ? `<div class="mt">${errorPanel(s)}</div>` : ''}
      ${t ? testPanel(t) : ''}
      ${problemTimelineCard(s, all)}
      <div class="grid g-main mt"><div class="grid" style="align-content:start">
        ${s.long_output ? `<div class="card"><div class="card-h"><h3>Full output</h3></div><div class="card-b"><pre class="pre">${esc(s.long_output)}</pre></div></div>` : ''}
        ${s.stderr ? `<div class="card"><div class="card-h"><h3>stderr</h3><span class="dim small">diagnostic output from the command</span></div><div class="card-b"><pre class="pre" style="color:var(--err-text)">${esc(s.stderr)}</pre></div></div>` : ''}
        ${s.perf && s.perf.length ? `<div class="card"><div class="card-h"><h3>Metrics</h3></div><div class="card-b">${perfBlock(s.perf)}</div></div>` : ''}
        ${timelineCard(s)}
        <div class="card"><div class="card-h"><h3>Recent checks</h3><span class="dim small">last ${hist.length} results</span></div><div class="card-b">
          <div class="history">${hist.map((p) => `<span class="s-${p.s}" title="${esc(p.s)} · ${new Date(p.t * 1000).toLocaleString()} · ${p.d.toFixed(0)}ms"></span>`).join('') || '<span class="dim small">No history yet</span>'}</div>
          <div class="sec-title" style="margin-top:16px">Check duration (ms)</div>${sparkline(hist)}</div></div>
        <div class="card"><div class="card-h"><h3>Events</h3></div><div class="card-b flush" style="max-height:380px;overflow:auto">${timeline(evs)}</div></div>
      </div><div class="grid" style="align-content:start">
        ${commentsCard(s)}
        <div class="card"><div class="card-h"><h3>How it runs</h3></div><div class="card-b"><dl class="kv">
          <dt>Check</dt><dd><b>${esc(s.check)}</b>${s.command !== s.check ? ` <span class="dim">→ command ${esc(s.command)}</span>` : ''}</dd>
          <dt>Runs on</dt><dd>${esc(s.ran_on || s.run_on)}</dd>
          <dt>Command line</dt><dd class="mono small">${esc(s.command_line || '—')}</dd>
          <dt>Exit code</dt><dd class="mono">${s.status === 'PENDING' ? '—' : s.exit_code}</dd>
          <dt>Duration</dt><dd>${s.duration_ms ? s.duration_ms.toFixed(1) + ' ms' : '—'}</dd>
          ${passive ? `<dt>Results</dt><dd>submitted: <span class="mono small">POST /api/v1/results</span> or <span class="mono small">iann submit ${esc(key)} OK "…"</span> · ${s.freshness ? `stale after <b>${dur(s.freshness)}</b> without one` : 'no freshness: never stale'} · ${s.max_attempts} result${s.max_attempts > 1 ? 's' : ''} before alerting <a class="small" href="#/docs/passive">passive checks</a></dd>`
    : `<dt>Interval</dt><dd>every ${dur(s.interval)} · ${s.max_attempts} attempt${s.max_attempts > 1 ? 's' : ''} before alerting</dd>`}
          ${passive ? `<dt>Ping URL</dt><dd>${pingRow(key)}</dd>` : ''}
          <dt>State type</dt><dd>${s.state_type} ${s.state_type === 'SOFT' ? `(attempt ${s.attempt}/${s.max_attempts})` : ''}</dd>
          <dt>State changes</dt><dd>${Math.round(s.flap_percent || 0)}% of recent results${s.flapping ? ' · <b>flapping</b>, alerts paused' : ''} <a class="small" href="#/docs/flapping">flap detection</a></dd>
          <dt>Last change</dt><dd>${dateTime(s.last_state_change)}</dd>
          ${s.host ? `<dt>Host</dt><dd><a href="#/host/${enc(s.host)}">${esc(s.host)}</a></dd>` : ''}
          ${s.depends_on && s.depends_on.length ? `<dt>Depends on</dt><dd>${s.depends_on.map((k) => { const d = S.states.get(k); return `<a href="${objLink(k)}" class="mono small">${esc(k)}</a> ${d ? pill(d.status, 'sm') : ''}`; }).join('<br>')}</dd>` : ''}
          ${s.groups && s.groups.length ? `<dt>Groups</dt><dd>${s.groups.map((g) => `<a class="tag" href="#/${s.kind === 'host' ? 'hostgroup' : 'servicegroup'}/${enc(g)}">${esc(g)}</a>`).join(' ')}</dd>` : ''}
          ${s.description ? `<dt>Description</dt><dd>${esc(s.description)}</dd>` : ''}
          ${s.notes ? `<dt>Notes</dt><dd>${esc(s.notes)}</dd>` : ''}
          ${s.profile ? `<dt>Profile</dt><dd><span class="tag">${esc(s.profile)}</span> <a class="small" href="#/docs/profiles">what's in a profile?</a></dd>` : ''}
          <dt>Defined at</dt><dd>${srcLink(s.src)}</dd></dl></div></div>
      </div></div>`;
    },
  };
}
// ───────────────────────────────────────────────────────────── problem timeline
// evAbout: the event is about key itself, or is a notification that included it.
const evAbout = (e, key) => e.key === key || (e.notified || []).some((n) => n.key === key);
const notifiedAs = (e, key) => ((e.notified || []).find((n) => n.key === key) || {}).what || '';

// problemEpisodes splits an object's events (oldest first) into problems,
// each from the first result that was not OK to the recovery. The
// notifications sent just after a recovery (the recovery itself, the end
// of a roll-up window) belong to the problem before it.
function problemEpisodes(evs, key) {
  const eps = []; let cur = null; let loose = null;
  for (const e of evs) {
    if (e.type === 'state' && e.key === key) {
      if (!cur && e.to !== 'OK' && e.to !== 'PENDING') {
        cur = { items: [e], start: e.time }; eps.push(cur);
        // "started flapping" is logged just before the state change it explains.
        if (loose && loose.time === e.time) cur.items.push(loose);
        loose = null;
        continue;
      }
      if (cur) { cur.items.push(e); if (e.to === 'OK' || e.to === 'PENDING') { cur.end = e.time; cur.endState = e.to; cur = null; } }
      continue;
    }
    if (cur) { cur.items.push(e); continue; }
    if (e.type !== 'notification') loose = e;
    const last = eps[eps.length - 1];
    if (last && e.type === 'notification' && !/^DOWNTIME/.test(notifiedAs(e, key)) && new Date(e.time) - new Date(last.end) < 864e5) last.items.push(e);
  }
  return eps;
}

// ptRow is one line of the problem timeline.
function ptRow(e, key, ep, first, prev) {
  const rel = first ? 'start' : '+' + dur((new Date(e.time) - new Date(ep.start)) / 1000);
  let txt; let c = ''; let icon = '';
  const out = e.output ? `<div class="o">${esc(e.output)}</div>` : '';
  if (e.type === 'state') {
    c = 's-' + e.to;
    const soft = e.state_type === 'SOFT';
    if (first) txt = `<b>Problem detected</b> ${pill(e.to)} ${soft ? '<span class="dim">soft: re-checking before anyone is told</span>' : '<span class="dim">hard: confirmed</span>'}${suppressedTag(e.suppressed)}`;
    else if (e.to === 'OK') txt = `<b>Resolved</b> ${pill('OK')} <span class="dim">after ${dur((new Date(e.time) - new Date(ep.start)) / 1000)}${soft ? ', before it was confirmed' : ''}</span>`;
    else if (e.to === 'PENDING') txt = '<b>Check reset</b> <span class="dim">the configuration changed; waiting for a new result</span>';
    else if (!soft && prev && prev.state_type === 'SOFT' && prev.to === e.to) txt = `<b>Confirmed</b> ${pill(e.to)} <span class="dim">${e.suppressed ? 'hard' : 'hard: notifications go out'}</span>${suppressedTag(e.suppressed)}`;
    else txt = `${e.from !== e.to ? `<span class="dim">${e.from} →</span> ` : ''}${pill(e.to)} ${soft ? '<span class="tag soft">soft</span>' : '<span class="dim">hard</span>'}${suppressedTag(e.suppressed)}`;
    return ptItem(e, c, '', rel, txt + out);
  }
  if (e.type === 'notification') {
    const what = notifiedAs(e, key);
    const roll = (e.notified || []).length > 1 ? ` <span class="dim">· roll-up of ${e.notified.length}</span>` : '';
    const who = (e.recipients || []).map((r) => `<b>${esc(r)}</b>`).join(', ');
    const sub = e.subscription ? ` <span class="dim">· subscription ${esc(e.subscription)}</span>` : '';
    const tag = what ? ` <span class="tag">${esc(what)}</span>` : '';
    icon = I.mail;
    if (!e.outcome) txt = esc(e.message); // recorded before IANN 1.0
    else if (e.outcome === 'sent') txt = `${e.channel === 'webhook' ? 'Sent to webhook ' : 'Emailed '}${who}${tag}${roll}${sub}`;
    else if (e.outcome === 'failed') { c = 'pt-bad'; txt = `<b class="pt-word">Failed</b> to ${e.channel === 'webhook' ? 'send to webhook' : 'email'} ${who}${tag}${sub}<div class="o">${esc(e.message)}</div>`; }
    else if (e.outcome === 'not_sent') { c = 'pt-bad'; txt = `<b class="pt-word">Not sent</b> to ${who}: no SMTP server configured${tag}${sub}`; }
    else txt = `<b>Held</b>: outside the subscription's time period${tag}${sub}`;
    return ptItem(e, c || 'pt-note', icon, rel, txt);
  }
  if (e.type === 'ack') {
    const ack = /^acknowledged/.test(e.message || '');
    const comment = ack ? (e.message.split(': ').slice(1).join(': ')) : '';
    txt = ack ? `<b>Acknowledged</b> by ${esc(e.user || '?')}${comment ? `: “${esc(comment)}”` : ''}` : `${esc(e.message)}${e.user ? ` <span class="dim">· ${esc(e.user)}</span>` : ''}`;
    return ptItem(e, ack ? 'pt-ack' : '', ack ? I.check : '', rel, txt);
  }
  if (e.type === 'comment') return ptItem(e, '', '', rel, `<b>Comment</b> by ${esc(e.user || '?')}: ${esc(e.message)}`);
  return ptItem(e, '', e.type.startsWith('downtime') ? I.wrench : '', rel, `${esc(e.message)}${e.user ? ` <span class="dim">· ${esc(e.user)}</span>` : ''}`);
}
const ptItem = (e, c, icon, rel, txt) => `<div class="tl-item pt-item ${c}"><div class="t" title="${esc(dateTime(e.time))}">${clock(e.time)}<div class="pt-rel">${rel}</div></div><div class="d">${icon ? icon.replace('<svg', '<svg width="10" height="10"') : ''}</div><div class="x">${txt}</div></div>`;

// problemTimelineCard tells the story of the current problem (or the last
// one): when it started, who was told and when, who acknowledged it, and
// when it was resolved. Earlier problems are one click away.
function problemTimelineCard(s, evs) {
  const key = s.key;
  const eps = problemEpisodes(evs.slice().sort((a, b) => a.id - b.id), key);
  const open = eps.length && !eps[eps.length - 1].end;
  if (isProblem(s) && !open && !zeroTime(s.last_state_change)) {
    // It started before the events we have (or history is off).
    const t0 = new Date(s.last_state_change);
    eps.push({ start: s.last_state_change, partial: true, items: evs.filter((e) => e.type !== 'state' && new Date(e.time) >= t0) });
  }
  if (!eps.length) return '';
  const sel = S.f.ptep && S.f.ptep.startsWith(key + '|') ? eps.findIndex((ep) => key + '|' + ep.start === S.f.ptep) : -1;
  const i = sel >= 0 ? sel : eps.length - 1;
  const ep = eps[i];
  const t0 = new Date(ep.start);
  const after = (e) => dur((new Date(e.time) - t0) / 1000);
  const sent = ep.items.filter((e) => e.type === 'notification' && e.outcome === 'sent' && !/^RECOVERY/.test(notifiedAs(e, key)));
  const ack = ep.items.find((e) => e.type === 'ack' && /^acknowledged/.test(e.message || ''));
  const people = [...new Set(sent.flatMap((e) => e.recipients || []))];
  const failed = ep.items.filter((e) => e.type === 'notification' && e.outcome && e.outcome !== 'sent').length;
  const chip = (label, val, sub) => `<div class="pt-chip"><div class="dim small">${label}</div><b>${val}</b>${sub ? `<div class="dim small">${sub}</div>` : ''}</div>`;
  const sum = `<div class="pt-sum">
    ${chip('Started', dateTime(ep.start), ep.partial ? 'before the events IANN still has' : '')}
    ${chip('First notified', sent.length ? '+' + after(sent[0]) : '—', sent.length ? `${sent.length} message${sent.length > 1 ? 's' : ''} to ${people.length} recipient${people.length > 1 ? 's' : ''}${failed ? ` · ${failed} not delivered` : ''}` : failed ? `${failed} not delivered` : 'nobody yet')}
    ${chip('Acknowledged', ack ? '+' + after(ack) : '—', ack ? 'by ' + esc(ack.user || '?') : '')}
    ${chip(ep.end ? 'Resolved' : 'Open for', ep.end ? '+' + dur((new Date(ep.end) - t0) / 1000) : since(ep.start), ep.end ? dateTime(ep.end) : '')}</div>`;
  const pick = eps.length > 1 ? `<select data-f="ptep" class="sm">${eps.map((x, j) => `<option value="${esc(key + '|' + x.start)}" ${j === i ? 'selected' : ''}>${j === eps.length - 1 && !x.end ? 'Current problem' : dateTime(x.start)}${x.end ? ' · ' + dur((new Date(x.end) - new Date(x.start)) / 1000) : ''}</option>`).reverse().join('')}</select>` : '';
  const title = ep.end ? (i === eps.length - 1 ? 'Last problem' : 'Earlier problem') : 'Problem timeline';
  let prev = null;
  const rows = ep.items.map((e, j) => {
    const r = ptRow(e, key, ep, j === 0 && !ep.partial, prev);
    if (e.type === 'state') prev = e;
    return r;
  }).join('');
  return `<div class="card mt pt-card"><div class="card-h"><h3>${title}</h3><span class="dim small">${eps.length > 1 ? `${eps.length} problems in the recorded history` : 'from detection to resolution'}</span><div class="tools">${pick}</div></div>
    <div class="card-b">${sum}</div><div class="card-b flush" style="max-height:420px;overflow:auto"><div class="tl">${rows || emptyBox('·', 'No events recorded for this problem')}</div></div></div>`;
}

function testPanel(t) {
  if (t.running) return `<div class="card mt"><div class="card-b row">${spinner} Running check now…</div></div>`;
  if (t.error) return `<div class="error-panel mt"><h4>Test failed</h4>${esc(t.error)}</div>`;
  const r = t.result;
  return `<div class="card mt s-${r.status}" style="border-color:color-mix(in srgb, var(--c) 40%, transparent)"><div class="card-h"><h3>Manual run result</h3>${pill(r.status)}<span class="dim small">${t.duration_ms.toFixed(0)} ms · ${esc(r.ran_on || '')} · ${new Date(t.at).toLocaleTimeString()}</span><div class="tools"><button class="btn sm ghost" data-act="close-test" data-key="${esc(t.key)}">Dismiss</button></div></div>
    <div class="card-b"><pre class="pre">${esc(r.output)}${r.long_output ? '\n' + esc(r.long_output) : ''}${r.perfdata ? '\n\nperfdata: ' + esc(r.perfdata) : ''}${r.stderr ? '\n\nstderr:\n' + esc(r.stderr) : ''}</pre>
    <div class="dim small mono" style="margin-top:8px">$ ${esc(r.command || '')}  → exit ${r.exit_code}</div>${r.hint ? `<div class="hint-line" style="color:var(--warn);margin-top:6px">💡 ${esc(r.hint)}</div>` : ''}</div></div>`;
}

// ───────────────────────────────────────────────────────────── groups
function viewGroups(kind) {
  const isHost = kind === 'host';
  return {
    head: pageHead(isHost ? 'Host groups' : 'Service groups', isHost ? 'Hosts grouped by role. Each square is a host; colour is the worst state on it.' : 'Services grouped by function. Each square is a service check.',
      can('edit_config') ? `<a class="btn primary" href="#/new/${kind}group">+ New ${kind} group</a>` : ''),
    body() {
      const groups = (isHost ? S.data.host_groups : S.data.service_groups) || [];
      const cards = groups.map((g) => {
        const members = isHost ? g.members.filter((h) => D.hostMap.has(h) && inEnv(D.hostMap.get(h).environment)) : g.members.filter((k) => S.states.has(k) && inEnv(S.states.get(k).environment));
        if (!members.length && uiDefined(g.src)) {
          // Just added in the UI: show it, so it can be filled or deleted.
          return `<div class="card env-card" data-go="#/${kind}group/${enc(g.name)}"><div class="top"><div><div class="name" style="text-transform:none">${esc(g.name)}</div><div class="desc">${esc(g.description || '')}</div></div><span class="tag">empty</span></div>
            <div class="dim small">No ${isHost ? 'hosts' : 'checks'} yet. <a href="#/edit/${kind}group/${enc(g.name)}">Add members</a></div></div>`;
        }
        if (!members.length) return '';
        const sts = members.map((m) => (isHost ? hostRollup(m) : S.states.get(m).status));
        const c = counts(sts); const w = groupWorst(sts);
        const bad = sts.filter((x) => isProblem({ status: x })).length;
        return `<div class="card env-card" style="--env:${COLORS[w]}" data-go="#/${kind}group/${enc(g.name)}">
          <div class="top"><div><div class="name" style="text-transform:none">${esc(g.name)}</div><div class="desc">${esc(g.description || '')}</div></div><span class="st">${pill(w)}</span></div>
          ${sbar(c, true)}<div class="nums"><div><b>${members.length}</b>${isHost ? 'hosts' : 'checks'}</div><div><b style="color:${bad ? COLORS[w] : 'inherit'}">${bad}</b>problems</div></div>
          <div class="cells">${members.slice(0, 120).map((m, i) => `<div class="cell s-${sts[i]}" ${isHost ? `data-tiphost="${esc(m)}" data-go="#/host/${enc(m)}"` : `data-tipkey="${esc(m)}" data-go="${objLink(m)}"`}></div>`).join('')}</div></div>`;
      }).join('');
      return cards ? `<div class="grid g-auto">${cards}</div>` : emptyBox('∅', `No ${kind} groups${S.env ? ' in ' + esc(S.env) : ''}`);
    },
  };
}
function viewGroup(kind, name) {
  const isHost = kind === 'host';
  return {
    head: '',
    body() {
      const g = ((isHost ? S.data.host_groups : S.data.service_groups) || []).find((x) => x.name === name);
      if (!g) return emptyBox('?', 'Unknown group');
      const crumbs = `<div class="crumbs"><a href="#/${kind}groups">${isHost ? 'Host' : 'Service'} groups</a> / ${esc(name)}</div>`;
      let rows; let sts;
      if (isHost) {
        const hosts = g.members.filter((h) => D.hostMap.has(h) && inEnv(D.hostMap.get(h).environment));
        sts = hosts.map(hostRollup);
        const svcs = hosts.flatMap((h) => D.svcByHost.get(h) || []).concat(hosts.map((h) => S.states.get(h)).filter(Boolean));
        rows = `<div class="card"><div class="card-h"><h3>Hosts</h3></div><div class="card-b"><div class="cells">${hosts.map((h, i) => `<div class="cell lg s-${sts[i]}" data-tiphost="${esc(h)}" data-go="#/host/${enc(h)}"></div>`).join('')}</div></div></div>
          <div class="card mt"><div class="card-h"><h3>Problems in this group</h3></div>${problemList(svcs.filter(isProblem))}</div>`;
      } else {
        const list = g.members.map((k) => S.states.get(k)).filter((s) => s && inEnv(s.environment)).sort((a, b) => RANK[b.status] - RANK[a.status]);
        sts = list.map((s) => s.status);
        rows = `<div class="card table-wrap"><table class="tbl"><thead><tr><th>State</th><th>Check</th><th>Env</th><th>Output</th><th>For</th></tr></thead><tbody>${list.map((s) => `<tr class="click st-row s-${s.status}" data-go="${objLink(s.key)}"><td style="width:100px">${pill(s.status)}</td><td class="name">${esc(s.key)} ${stateTags(s)}</td><td>${envTag(s.environment)}</td><td class="out">${esc(s.output)}</td><td class="dim small">${since(s.last_state_change)}</td></tr>`).join('')}</tbody></table></div>`;
      }
      const c = counts(sts);
      return crumbs + `<div class="card detail-hero s-${groupWorst(sts)}" style="grid-template-columns:auto 1fr"><div>${donut(c, 96, String(sts.length), isHost ? 'HOSTS' : 'CHECKS')}</div><div><h2>${esc(name)}</h2><div class="muted">${esc(g.description || '')}</div><div style="margin-top:10px;max-width:420px">${sbar(c, true)}</div><div class="small dim" style="margin-top:6px">Defined at ${srcLink(g.src)}${uiDefined(g.src) ? ' <span class="tag">web UI</span>' : ''}</div>
        ${(() => {
          // Downtime for the group's members you can see (hosts with their services, or the services).
          const dt = can('downtime') && sts.length ? `<button class="btn sm" data-act="downtime-group" data-kind="${kind}" data-name="${esc(name)}">${I.wrench.replace('<svg', '<svg width="13" height="13"')} Schedule downtime</button>` : '';
          const ed = objectEditButtons(kind + 'group', name, g.src);
          return dt || ed ? `<div class="row" style="margin-top:10px">${dt}${ed || ''}</div>` : '';
        })()}</div></div><div class="mt">${rows}</div>`;
    },
  };
}

// ───────────────────────────────────────────────────────────── downtimes
function viewDowntimes() {
  const load = () => api('GET', '/api/downtimes').then((d) => { S.cache.downtimes = d; refresh(); }).catch(() => {});
  return {
    head: pageHead('Downtimes', 'Planned maintenance: problems are checked and shown, but not notified.'),
    mount() {
      load(); clearInterval(S.cache.dtTimer);
      S.cache.dtTimer = setInterval(() => { if (S.route !== '#/downtimes') clearInterval(S.cache.dtTimer); else load(); }, 15000);
    },
    body() {
      const list = S.cache.downtimes;
      if (!list) return `<div class="card"><div class="card-b">${spinner}</div></div>`;
      const intro = `<p class="muted small">Schedule one from a host, a service, a group or the Problems page (<b>Schedule downtime</b>), with <code>iann downtime add</code> or <code>POST /api/downtimes</code>. Recurring windows go in the configuration under <code>downtimes:</code>. See <a href="#/docs/downtime">Documentation → Downtime</a>.</p>`;
      if (!list.length) return intro + `<div class="card">${emptyBox('🔧', 'No downtimes in effect or scheduled')}</div>`;
      const row = (d) => {
        const what = d.source === 'config' ? `${d.objects} object${d.objects === 1 ? '' : 's'}` : d.keys.map((k) => `<a href="${objLink(k)}" class="mono small">${esc(k)}</a>`).join(', ') + (d.objects > d.keys.length ? ` <span class="dim small">(${d.objects} with services)</span>` : '');
        const when = `${dateTime(d.start)} → ${dateTime(d.end)}${d.schedule ? `<div class="dim small mono">${d.schedule.map(esc).join(' · ')}</div>` : ''}`;
        const src = d.source === 'config' ? srcLink(d.src) : `<span class="small">ad hoc${d.author ? ' · ' + esc(d.author) : ''}</span>`;
        const act = d.source === 'adhoc' && can('downtime') ? `<button class="btn sm danger" data-act="remove-downtime" data-id="${esc(d.id)}">End now</button>` : '';
        return `<tr><td>${d.active ? '<span class="tag warn">in effect</span>' : '<span class="tag">upcoming</span>'}</td><td><b>${esc(d.name)}</b>${d.comment ? `<div class="dim small">${esc(d.comment)}</div>` : ''}</td><td>${what}</td><td class="small">${when}</td><td>${src}</td><td style="text-align:right">${act}</td></tr>`;
      };
      return intro + `<div class="card"><div class="table-wrap"><table class="tbl"><thead><tr><th></th><th>Downtime</th><th>Covers</th><th>Window</th><th>Source</th><th></th></tr></thead><tbody>${list.map(row).join('')}</tbody></table></div></div>`;
    },
  };
}

// ───────────────────────────────────────────────────────────── audit
const AUDIT_GROUPS = [['', 'All'], ['login', 'Sign-ins'], ['config.', 'Configuration'], ['ack', 'Acks'], ['downtime.', 'Downtimes'], ['recheck', 'Rechecks'], ['user.', 'Users'], ['token.', 'Tokens'], ['ssh.', 'SSH keys']];
// viewReports is the availability report: the share of time in each HARD
// state, per object or group, over a period (GET /api/v1/reports/availability).
const REPORT_RANGES = [['7d', 'Last 7 days'], ['30d', 'Last 30 days'], ['month', 'This month'], ['lastmonth', 'Last month'], ['90d', 'Last 90 days']];
const REPORT_BY = [['object', 'Hosts & services'], ['host_group', 'Host groups'], ['service_group', 'Service groups'], ['environment', 'Environments']];
function reportQuery() {
  const p = new URLSearchParams({ by: S.f.rby || 'object' });
  const r = S.f.rrange || '30d', now = new Date();
  if (r === 'month') p.set('since', new Date(now.getFullYear(), now.getMonth(), 1).toISOString());
  else if (r === 'lastmonth') { p.set('since', new Date(now.getFullYear(), now.getMonth() - 1, 1).toISOString()); p.set('until', new Date(now.getFullYear(), now.getMonth(), 1).toISOString()); }
  else p.set('since', r);
  if (S.f.rkind) p.set('kind', S.f.rkind);
  return p;
}
function viewReports() {
  const pctCell = (v, cls) => `<td class="num">${v ? `<span class="s-${cls}" style="color:var(--c)">${v.toFixed(Number.isInteger(v) ? 0 : 2)}%</span>` : '<span class="dim">–</span>'}</td>`;
  return {
    head: pageHead('Reports', 'Availability: the share of time each check spent in each HARD state. Time in downtime and time without results are shown apart and not counted.'),
    body() {
      const q = reportQuery(), sig = q.toString();
      // Months move with the clock; a cached report is fine for a minute.
      if (!S.cache.rep || S.cache.rep.sig !== sig || Date.now() - S.cache.rep.at > 60000) {
        if (S.cache.repLoading !== sig) {
          S.cache.repLoading = sig;
          api('GET', '/api/v1/reports/availability?' + sig).then((d) => { S.cache.rep = { sig, d, at: Date.now() }; S.cache.repLoading = null; refresh(); })
            .catch((e) => { S.cache.repLoading = null; toast(esc(e.message), 'err'); });
        }
      }
      const rep = S.cache.rep && S.cache.rep.sig === sig ? S.cache.rep.d : null;
      const by = S.f.rby || 'object';
      const filters = `<div class="filters">${seg('rrange', REPORT_RANGES, S.f.rrange || '30d')}${seg('rby', REPORT_BY, by)}
        ${seg('rkind', [['', 'All'], ['host', 'Host checks'], ['service', 'Services']], S.f.rkind || '')}
        <input type="search" placeholder="Filter…" data-f="rq" value="${esc(S.f.rq || '')}">
        <a class="btn sm" href="/api/v1/reports/availability?${esc(sig)}&format=csv" download>Download CSV</a></div>`;
      if (!rep) return filters + `<div class="card"><div class="card-b">${spinner}</div></div>`;
      const link = (r) => by === 'object' ? `<a href="#/object/${enc(r.name)}">${esc(r.name)}</a>` : by === 'host_group' ? `<a href="#/hostgroup/${enc(r.name)}">${esc(r.name)}</a>` : by === 'service_group' ? `<a href="#/servicegroup/${enc(r.name)}">${esc(r.name)}</a>` : esc(r.name || '(none)');
      const rows = rep.rows.filter((r) => !S.f.rq || r.name.toLowerCase().includes(S.f.rq.toLowerCase()));
      const counted = (r) => r.ok + r.warning + r.critical + r.unknown;
      const head = `<tr><th>${REPORT_BY.find((b) => b[0] === by)[1].replace(/s$/, '').replace('Hosts & service', 'Check')}</th>${by === 'object' ? '<th>Environment</th>' : '<th class="num">Checks</th>'}<th style="width:22%">Availability</th><th class="num">OK</th><th class="num">Warning</th><th class="num">Critical</th><th class="num">Unknown</th><th class="num">Downtime</th><th class="num">No data</th></tr>`;
      const body = rows.map((r) => `<tr><td>${link(r)}</td>${by === 'object' ? `<td>${esc(r.environment || '')}</td>` : `<td class="num">${r.objects}</td>`}
        <td>${counted(r) ? `<div class="avail"><div class="avail-bar"><span class="s-OK" style="width:${r.ok_pct}%"></span><span class="s-WARNING" style="width:${r.warning_pct}%"></span><span class="s-UNKNOWN" style="width:${r.unknown_pct}%"></span><span class="s-CRITICAL" style="width:${r.critical_pct}%"></span></div><b>${r.availability.toFixed(Number.isInteger(r.availability) ? 0 : 2)}%</b></div>` : '<span class="dim">no data</span>'}</td>
        ${pctCell(r.ok_pct, 'OK')}${pctCell(r.warning_pct, 'WARNING')}${pctCell(r.critical_pct, 'CRITICAL')}${pctCell(r.unknown_pct, 'UNKNOWN')}
        <td class="num">${r.downtime ? dur(r.downtime) : '<span class="dim">–</span>'}</td><td class="num">${r.no_data ? dur(r.no_data) : '<span class="dim">–</span>'}</td></tr>`).join('');
      return filters + `<div class="card"><div class="card-h"><h3>${dateTime(rep.from)} – ${dateTime(rep.to)}</h3><span class="dim small">${rows.length} row${rows.length === 1 ? '' : 's'} · worst first · availability is the share of counted time in OK</span></div>
        <div class="card-b flush">${rows.length ? `<div class="table-wrap"><table class="tbl"><thead>${head}</thead><tbody>${body}</tbody></table></div>` : emptyBox('📊', 'Nothing to report')}</div></div>`;
    },
  };
}
function viewAudit() {
  S.f.asince = S.f.asince || '7d';
  S.f.aact = S.f.aact || '';
  const load = () => {
    const since = S.f.asince;
    S.cache.auditSince = since;
    api('GET', '/api/v1/audit?limit=5000' + (since !== 'all' ? '&since=' + enc(since) : ''))
      .then((d) => { if (S.f.asince === since) { S.cache.audit = d; refresh(); } }).catch((e) => toast(esc(e.message), 'err'));
  };
  return {
    head: pageHead('Audit log', 'Who did what, from where: sign-ins, configuration changes, acks, downtimes, rechecks, users, tokens and SSH host keys.'),
    mount() { S.cache.audit = null; load(); },
    body() {
      if (S.cache.auditSince !== S.f.asince) { S.cache.audit = null; load(); }
      let list = S.cache.audit;
      const filters = `<div class="filters">${seg('aact', AUDIT_GROUPS, S.f.aact)}
        ${seg('asince', [['24h', '24h'], ['7d', '7 days'], ['30d', '30 days'], ['all', 'All']], S.f.asince)}
        ${seg('afail', [['', 'Any result'], ['1', 'Failed only']], S.f.afail || '')}
        <input type="search" placeholder="User, IP, target…" data-f="aq" value="${esc(S.f.aq || '')}"></div>`;
      const intro = `<p class="muted small">Kept in <code>data/audit.log</code> (JSON lines, rotated at 10 MiB, 5 files kept) and served by <code>GET /api/v1/audit</code>. See <a href="#/docs/audit">Documentation → Audit log</a>.</p>`;
      if (!list) return intro + filters + `<div class="card"><div class="card-b">${spinner}</div></div>`;
      const a = S.f.aact;
      if (a) list = list.filter((e) => e.action === a || (a.endsWith('.') && e.action.startsWith(a)));
      if (S.f.afail) list = list.filter((e) => !e.ok);
      if (S.f.aq) { const t = S.f.aq.toLowerCase(); list = list.filter((e) => JSON.stringify(e).toLowerCase().includes(t)); }
      if (!list.length) return intro + filters + `<div class="card">${emptyBox('🛡', 'Nothing recorded that matches')}</div>`;
      const row = (e) => `<tr><td class="small nowrap">${dateTime(e.time)}</td><td>${e.user ? `<b>${esc(e.user)}</b>` : '<span class="dim">–</span>'}<div class="dim small mono">${esc(e.auth || '')}</div></td>
        <td class="mono small">${esc(e.ip || '')}</td><td><span class="tag">${esc(e.action)}</span></td><td class="mono small">${esc(e.target || '')}</td>
        <td class="small">${esc(e.detail || '')}</td><td>${e.ok ? '<span class="tag ok">ok</span>' : `<span class="tag crit">${e.status || 'failed'}</span>`}</td></tr>`;
      const shown = list.slice(0, 1000);
      return intro + filters + `<div class="card"><div class="table-wrap"><table class="tbl"><thead><tr><th>Time</th><th>User</th><th>From</th><th>Action</th><th>Target</th><th>Detail</th><th>Result</th></tr></thead><tbody>${shown.map(row).join('')}</tbody></table></div>
        ${list.length > shown.length ? `<div class="card-b dim small">Showing the newest ${shown.length} of ${list.length}. Narrow the filters, or use <code>GET /api/v1/audit</code>.</div>` : ''}</div>`;
    },
  };
}

// ───────────────────────────────────────────────────────────── events
function viewEvents() {
  S.f.etype = S.f.etype || '';
  // The filters run on the server, over the whole history; live events are
  // added on top with the same rules.
  const params = () => {
    const p = new URLSearchParams({ limit: '500' });
    if (S.f.etype === 'problems') p.set('problems', '1');
    else if (S.f.etype === 'suppressed') p.set('suppressed', '1');
    else if (S.f.etype) p.set('type', S.f.etype);
    if (S.f.eq) p.set('q', S.f.eq);
    if (S.f.esince && S.f.esince !== 'all') p.set('since', S.f.esince);
    return p;
  };
  const load = (older) => {
    const p = params();
    const sig = p.toString();
    const cur = S.cache.evq && S.cache.evq.sig === sig ? S.cache.evq : null;
    if (older && cur && cur.list.length) p.set('before', String(cur.list[0].id));
    S.cache.evqLoading = sig;
    api('GET', '/api/events?' + p.toString()).then((evs) => {
      if (S.cache.evqLoading !== sig) return; // the filters changed meanwhile
      const list = older && cur ? evs.concat(cur.list) : evs;
      S.cache.evq = { sig, list, more: evs.length >= 500 };
      refresh();
    }).catch((e) => toast(esc(e.message), 'err'));
  };
  const match = (e) => {
    if (S.f.etype === 'problems') return e.type === 'state' && e.to !== 'OK';
    if (S.f.etype === 'suppressed') return !!e.suppressed;
    if (S.f.etype && e.type !== S.f.etype) return false;
    return !S.f.eq || JSON.stringify(e).toLowerCase().includes(S.f.eq.toLowerCase());
  };
  return {
    head: pageHead('Events', 'State changes, acknowledgements, notifications, configuration and SSH activity, from the whole history.'),
    mount() { S.cache.evq = null; load(false); },
    body() {
      const sig = params().toString();
      if (!S.cache.evq || S.cache.evq.sig !== sig) {
        clearTimeout(S.cache.evqTimer);
        S.cache.evqTimer = setTimeout(() => load(false), S.f.eq ? 300 : 0); // wait for typing to stop
      }
      const q = S.cache.evq && S.cache.evq.sig === sig ? S.cache.evq : null;
      const filters = `<div class="filters">${seg('etype', [['', 'All'], ['state', 'State changes'], ['problems', 'Problems only'], ['notification', 'Notifications'], ['suppressed', 'Not notified'], ['ack', 'Acks'], ['comment', 'Comments'], ['downtime', 'Downtimes'], ['flapping', 'Flapping'], ['config', 'Config'], ['ssh', 'SSH'], ['system', 'System']], S.f.etype)}
        ${seg('esince', [['all', 'All time'], ['24h', '24h'], ['7d', '7 days'], ['30d', '30 days']], S.f.esince || 'all')}
        <input type="search" placeholder="Filter events…" data-f="eq" value="${esc(S.f.eq || '')}"></div>`;
      if (!q) return filters + `<div class="card"><div class="card-b">${spinner}</div></div>`;
      const seen = new Set(q.list.map((e) => e.id));
      const newest = q.list.length ? q.list[q.list.length - 1].id : 0;
      const live = S.events.filter((e) => e.id > newest && !seen.has(e.id) && match(e));
      const evs = q.list.concat(live).filter((e) => !e.environment || inEnv(e.environment));
      const more = q.more ? `<div class="card-b" style="text-align:center"><button class="btn sm" data-act="events-older">Load older</button></div>` : `<div class="card-b dim small" style="text-align:center">Start of the history${S.f.esince && S.f.esince !== 'all' ? ' for this period' : ''}</div>`;
      return filters + `<div class="card">${evs.length ? timeline(evs.slice().reverse()) : emptyBox('📜', 'No events match')}${more}</div>`;
    },
    older() { load(true); },
  };
}

// ───────────────────────────────────────────────────────────── SSH
function viewSSH() {
  return {
    live: false,
    head: pageHead('SSH & Keys', 'IANN runs checks on remote hosts over SSH using its own key. Install the key once per host; host keys are trusted on first use and changes need your approval.',
      `<button class="btn" data-act="reload-view">${I.refresh.replace('<svg', '<svg width="15" height="15"')} Refresh</button>`),
    mount: loadSSH,
  };
}
async function loadSSH() {
  const c = $('#content'); c.innerHTML = `<div class="empty">${spinner}</div>`;
  let d;
  try { d = await api('GET', '/api/ssh'); } catch (e) { c.innerHTML = `<div class="err-box">${esc(e.message)}</div>`; return; }
  const mg = can('manage_ssh');
  const targetState = (t) => {
    const sts = [...S.states.values()].filter((s) => s.host === t.host && s.run_on === 'remote');
    const bad = sts.find((s) => (s.error_kind || '').startsWith('ssh'));
    if (bad) return `${pill('CRITICAL')} <span class="tag err">${esc(bad.error_kind)}</span>`;
    if (!sts.length) return '<span class="dim small">no remote checks</span>';
    if (sts.every((s) => s.status === 'PENDING')) return pill('PENDING');
    return `${pill('OK')} <span class="dim small">${sts.length} remote checks</span>`;
  };
  c.innerHTML = `
  ${d.pending.length ? `<div class="card" style="border-color:color-mix(in srgb, var(--warn) 40%, transparent)"><div class="card-h"><h3>⚠ Host keys awaiting approval</h3><span class="badge warn">${d.pending.length}</span></div><div class="card-b flush">
    ${d.pending.map((p) => `<div class="prob-item s-${p.reason === 'changed' ? 'CRITICAL' : 'WARNING'}" style="cursor:default"><div>${pill(p.reason === 'changed' ? 'CRITICAL' : 'WARNING')}</div><div>
      <div class="msg">${p.reason === 'changed' ? 'Host key CHANGED' : 'New host key'} for <span class="mono">${esc(p.host_port)}</span> <span class="dim small">(${esc((p.hosts || []).join(', '))})</span></div>
      <div class="mono small" style="margin-top:4px">${esc(p.type)} <b>${esc(p.fingerprint)}</b></div>
      ${p.old_fingerprint ? `<div class="mono small dim">previously ${esc(p.old_fingerprint)}</div><div class="hnt">If you did not rebuild or re-key this host, do not approve: this could be a man-in-the-middle attack. Verify with: <span class="mono">ssh-keygen -lf /etc/ssh/ssh_host_${esc((p.type || '').replace('ssh-', ''))}_key.pub</span> on the host.</div>` : '<div class="hnt">Verify the fingerprint with <span class="mono">ssh-keygen -lf /etc/ssh/ssh_host_*_key.pub</span> on the host, then approve.</div>'}
      ${mg ? `<div class="row" style="margin-top:10px"><button class="btn sm primary" data-act="approve-key" data-hp="${esc(p.host_port)}" data-fp="${esc(p.fingerprint)}">Approve & trust</button><button class="btn sm danger" data-act="reject-key" data-hp="${esc(p.host_port)}">Reject</button></div>` : ''}
    </div></div>`).join('')}</div></div>` : ''}
  <div class="grid g2 ${d.pending.length ? 'mt' : ''}">
    <div class="card"><div class="card-h"><h3>IANN public key</h3></div><div class="card-b">
      <div class="keybox"><code id="pubkey">${esc(d.public_key)}</code><button class="btn" data-act="copy" data-target="pubkey">${I.copy.replace('<svg', '<svg width="15" height="15"')} Copy</button></div>
      <div class="dim small" style="margin-top:8px">Fingerprint <span class="mono">${esc(d.fingerprint)}</span></div>
      <p class="sec-title" style="margin-top:18px">Three ways to install it on a host</p>
      <ol class="small muted" style="padding-left:18px;margin:0;line-height:1.9">
        <li>Click <b>Install key</b> next to a host below and enter its password once.</li>
        <li>From the IANN server: <code>iann ssh-install HOSTNAME</code></li>
        <li>Manually, on the host: <code>echo '&lt;key above&gt;' &gt;&gt; ~USER/.ssh/authorized_keys</code></li>
      </ol></div></div>
    <div class="card"><div class="card-h"><h3>Host key policy</h3></div><div class="card-b">
      <div style="font-size:16px;font-weight:700;margin-bottom:6px">${esc(d.policy)}</div>
      <div class="muted small">${{ tofu: 'Trust on first use: new hosts are trusted automatically; if a known host presents a different key, checks stop with a clear error and you are asked to approve the change here.', prompt: 'Every new host key must be approved here before IANN will connect.', strict: 'Only keys already in the known list are accepted.', insecure: 'Host keys are NOT verified. Not recommended outside labs.' }[d.policy] || ''}</div>
      <div class="dim small" style="margin-top:10px">Change with <span class="mono">ssh.host_key_policy</span> in the configuration.</div></div></div>
  </div>
  <div class="card mt"><div class="card-h"><h3>SSH-enabled hosts</h3><span class="badge info">${d.targets.length}</span></div>
    ${d.targets.length ? `<div class="table-wrap"><table class="tbl"><thead><tr><th>Host</th><th>Connects as</th><th>Status</th><th>Trusted key</th><th></th></tr></thead><tbody>
    ${d.targets.map((t) => { const hp = `${t.address}:${t.port}`; const k = d.known.find((x) => x.host_port === hp); return `<tr><td><a href="#/host/${enc(t.host)}" class="name">${esc(t.host)}</a></td>
      <td class="mono small">${esc(t.user)}@${esc(hp)}</td><td>${targetState(t)}</td><td class="mono small dim">${k ? esc(k.fingerprint.slice(0, 26)) + '…' : '—'}</td>
      <td class="nowrap" style="text-align:right"><button class="btn sm" data-act="diagnose" data-host="${esc(t.host)}">Test</button>${mg ? ` <button class="btn sm" data-act="install-key" data-host="${esc(t.host)}">Install key</button>` : ''}</td></tr>`; }).join('')}
    </tbody></table></div>` : emptyBox('∅', 'No hosts have SSH configured. Add <span class="mono">ssh: { user: iann }</span> to a host, or set <span class="mono">ssh.enable_for_all_hosts: true</span>.')}</div>
  <div class="card mt"><div class="card-h"><h3>Trusted host keys</h3><span class="badge info">${d.known.length}</span></div>
    ${d.known.length ? `<div class="table-wrap"><table class="tbl"><thead><tr><th>Host:port</th><th>Type</th><th>Fingerprint</th><th>Added</th><th></th></tr></thead><tbody>
    ${d.known.map((k) => `<tr><td class="mono">${esc(k.host_port)}</td><td class="mono small">${esc(k.type)}</td><td class="mono small">${esc(k.fingerprint)}</td><td class="small dim">${esc(dateTime(k.added))} · ${esc(k.added_by)}</td>
      <td style="text-align:right">${mg ? `<button class="btn sm danger" data-act="forget-key" data-hp="${esc(k.host_port)}">Forget</button>` : ''}</td></tr>`).join('')}</tbody></table></div>` : emptyBox('∅', 'No host keys trusted yet')}</div>`;
}

// ───────────────────────────────────────────────────────────── config
function viewConfig() {
  return {
    live: false,
    head: pageHead('Configuration', 'IANN reloads automatically when YAML files change. If a change is invalid, the last good configuration keeps running.',
      can('reload') ? `<button class="btn primary" data-act="reload-config">${I.refresh.replace('<svg', '<svg width="15" height="15"')} Validate & reload</button>` : ''),
    mount: loadConfig,
  };
}
async function loadConfig() {
  const c = $('#content'); c.innerHTML = `<div class="empty">${spinner}</div>`;
  let d;
  try { d = await api('GET', '/api/config'); } catch (e) { c.innerHTML = `<div class="err-box">${esc(e.message)}</div>`; return; }
  const st = d.status;
  const probs = st.problems || [];
  c.innerHTML = `<div class="grid g3">
    <div class="card"><div class="card-b"><div class="sec-title">Status</div><div style="font-size:20px;font-weight:750;color:${st.errors ? 'var(--crit)' : 'var(--ok)'}">${st.errors ? `${st.errors} error(s)` : 'Valid'}</div><div class="dim small">${st.stale ? 'Running previous good configuration' : `Loaded ${ago(st.loaded_at)}`} · ${st.warnings} warning(s)</div></div></div>
    <div class="card"><div class="card-b"><div class="sec-title">Monitoring</div><div style="font-size:20px;font-weight:750">${st.objects} checks</div><div class="dim small">${(d.commands || []).length} commands · ${(d.checks || []).length} check definitions</div></div></div>
    <div class="card"><div class="card-b"><div class="sec-title">Running since</div><div style="font-size:20px;font-weight:750">${since(st.started)}</div><div class="dim small mono ellipsis" title="${esc(st.path)}">${esc(st.path)}</div></div></div>
  </div>
  <div class="card mt"><div class="card-h"><h3>Problems</h3>${probs.length ? `<span class="badge ${st.errors ? '' : 'warn'}">${probs.length}</span>` : ''}</div>
    ${probs.length ? probs.map((p) => `<div class="prob-item" ${p.file ? `data-act="open-file" data-path="${esc(p.file)}" data-line="${p.line || 0}" data-sev="${p.severity}"` : ''}><div><span class="pill s-${p.severity === 'error' ? 'CRITICAL' : 'WARNING'}">${esc(p.severity.toUpperCase())}</span></div>
      <div><div class="loc">${esc(p.file ? p.file.split('/').slice(-2).join('/') : '(global)')}${p.line ? ':' + p.line : ''} ${p.object ? `<span class="dim">· ${esc(p.object)}</span>` : ''}</div><div class="msg">${esc(p.message)}</div>${p.hint ? `<div class="hnt">💡 ${esc(p.hint)}</div>` : ''}</div></div>`).join('') : emptyBox('✓', 'No problems – configuration is valid.', true)}</div>
  <div class="grid g2 mt">
    <div class="card"><div class="card-h"><h3>Files</h3></div><div class="card-b flush">${(st.files || []).map((f) => `<div class="prob-item" data-act="open-file" data-path="${esc(f)}" data-line="0"><div>${I.config.replace('<svg', '<svg width="16" height="16"')}</div><div class="mono small">${esc(f)}</div></div>`).join('')}</div></div>
    <div class="card"><div class="card-h"><h3>Built-in checks</h3><span class="dim small">use as <span class="mono">command: name</span></span></div><div class="card-b flush"><table class="tbl"><tbody>${Object.entries(d.builtins || {}).sort().map(([k, v]) => `<tr><td class="mono name">${esc(k)}</td><td class="small muted">${esc(v)}</td></tr>`).join('')}</tbody></table></div></div>
  </div>
  <div class="grid g2 mt">
    <div class="card"><div class="card-h"><h3>Commands</h3></div><div class="table-wrap" style="max-height:480px"><table class="tbl"><thead><tr><th>Name</th><th>Runs</th><th>Defined</th></tr></thead><tbody>${(d.commands || []).map((x) => `<tr><td class="name mono">${esc(x.name)}</td><td class="mono small muted" style="max-width:380px;word-break:break-all">${x.builtin ? `<span class="tag">builtin</span> ${esc(x.builtin)}` : esc(x.line)}</td><td>${srcLink(x.src)}</td></tr>`).join('')}</tbody></table></div></div>
    <div class="card"><div class="card-h"><h3>Check definitions</h3></div><div class="table-wrap" style="max-height:480px"><table class="tbl"><thead><tr><th>Name</th><th>Command</th><th>Defined</th></tr></thead><tbody>${(d.checks || []).map((x) => `<tr><td class="name mono">${esc(x.name)}</td><td class="mono small">${esc(x.command)}</td><td>${srcLink(x.src)}</td></tr>`).join('') || `<tr><td colspan="3">${emptyBox('∅', 'none')}</td></tr>`}</tbody></table></div></div>
  </div>`;
}
function highlightYAML(line) {
  let l = esc(line);
  const ci = l.search(/(^|\s)#/);
  let comment = '';
  if (ci >= 0) { comment = `<span class="y-c">${l.slice(ci)}</span>`; l = l.slice(0, ci); }
  l = l.replace(/^(\s*-?\s*)([\w.-]+)(:)(?=\s|$)/, '$1<span class="y-k">$2</span>$3')
    .replace(/(&quot;.*?&quot;|&#39;.*?&#39;)/g, '<span class="y-s">$1</span>')
    .replace(/(:\s+)(\d+[smh]?|true|false)(\s*$)/, '$1<span class="y-n">$2</span>$3')
    .replace(/(\$[A-Za-z0-9_]+\$)/g, '<span class="y-d">$1</span>');
  return l + comment;
}
async function openFile(path, line, sev) {
  try {
    const d = await api('GET', '/api/config/file?path=' + enc(path));
    const lines = d.content.split('\n');
    modal({ title: esc(path.split('/').slice(-2).join('/')) + (line ? `<span class="dim">:${line}</span>` : ''), wide: true,
      body: `<div class="dim small mono" style="margin-bottom:8px">${esc(d.path)}</div><div class="code">${lines.map((l, i) => `<div class="ln ${i + 1 === +line ? (sev === 'warning' ? 'hlw' : 'hl') : ''}" ${i + 1 === +line ? 'id="hl-line"' : ''}><span class="n">${i + 1}</span><span class="c">${highlightYAML(l) || ' '}</span></div>`).join('')}</div><div class="dim small" style="margin-top:8px">Read-only view. Edit the file on the server – IANN reloads it automatically.</div>`,
      onMount: () => { const h = $('#hl-line'); if (h) h.scrollIntoView({ block: 'center' }); } });
  } catch (e) { toast(esc(e.message), 'err'); }
}

// ───────────────────────────────────────────────────────────── notifications
const SUB_STATES = ['CRITICAL', 'WARNING', 'UNKNOWN', 'RECOVERY', 'ACK', 'DOWNTIME'];
// Sent only when listed: no states means the others.
const OPT_IN_STATES = ['ACK', 'DOWNTIME'];
function viewNotifications() {
  return { live: false, head: pageHead('Notifications', 'Alerts are sent for HARD state changes, by email and to webhooks such as Slack or Teams. Subscribe to environments, hosts, groups or services and optionally roll alerts up into digests.'), mount: loadNotifications };
}
async function loadNotifications() {
  const c = $('#content'); c.innerHTML = `<div class="empty">${spinner}</div>`;
  let mine; let cfg = null;
  try {
    mine = await api('GET', '/api/me/subscriptions');
    if (can('view_config')) cfg = await api('GET', '/api/notifications');
  } catch (e) { c.innerHTML = `<div class="err-box">${esc(e.message)}</div>`; return; }
  S.cache.mySubs = mine;
  const smtp = cfg && cfg.smtp;
  c.innerHTML = `<div class="grid g-main"><div>
    <div class="card"><div class="card-h"><h3>My subscriptions</h3><div class="tools"><button class="btn sm" data-act="add-sub">+ Add subscription</button></div></div><div class="card-b">
      ${S.me.email ? `<div class="muted small" style="margin-bottom:12px">Alerts go to <b>${esc(S.me.email)}</b>. <a href="#/profile">Change</a></div>` : '<div class="err-box">Set your email address in your <a href="#/profile">profile</a> to receive alerts.</div>'}
      <div id="subs">${mine.length ? mine.map((x, i) => subCard(x, i)).join('') : emptyBox('✉', 'No subscriptions yet. Add one to get emailed when things break.')}</div>
      <div class="row end"><button class="btn primary" data-act="save-subs">Save subscriptions</button></div></div></div>
    ${cfg ? `<div class="card mt"><div class="card-h"><h3>Configured subscriptions</h3><span class="dim small">from YAML</span></div><div class="table-wrap"><table class="tbl"><thead><tr><th>Name</th><th>Sends to</th><th>Matches</th><th>States</th><th>Rollup</th><th>Repeat</th></tr></thead><tbody>
      ${(cfg.subscriptions || []).map((s) => `<tr><td class="name">${esc(s.name)}</td><td class="small">${sendsTo(s)}${(s.escalate || []).map((t) => `<div class="dim" title="Escalation: told if still unacknowledged">⤴ after ${esc(t.after)}: ${sendsTo(t)}</div>`).join('')}</td><td class="small muted">${subMatch(s)}${s.period ? `<div>🕘 ${esc(s.period)}${s.catch_up ? ' · catch up' : ''}</div>` : ''}</td><td class="small">${esc((s.states || []).join(', ') || 'all')}</td><td class="small">${normDur(s.rollup) === '0s' ? 'immediate' : esc(s.rollup)}</td><td class="small">${!s.renotify || normDur(s.renotify) === '0s' ? '<span class="dim">never</span>' : 'every ' + esc(s.renotify)}</td></tr>`).join('') || `<tr><td colspan="6">${emptyBox('∅', 'none')}</td></tr>`}
      ${(cfg.user_subscriptions || []).map((s) => `<tr><td class="name">${esc(s.name)} <span class="tag">user</span></td><td class="small">${esc((s.to || []).join(', '))}</td><td class="small muted">${subMatch(s)}${s.period ? `<div>🕘 ${esc(s.period)}${s.catch_up ? ' · catch up' : ''}</div>` : ''}</td><td class="small">${esc((s.states || []).join(', ') || 'all')}</td><td class="small">${normDur(s.rollup) === '0s' ? 'immediate' : esc(s.rollup)}</td><td class="small">${!s.renotify || normDur(s.renotify) === '0s' ? '<span class="dim">never</span>' : 'every ' + esc(s.renotify)}</td></tr>`).join('')}
      </tbody></table></div></div>` : ''}
  </div><div>
    ${cfg ? `<div class="card"><div class="card-h"><h3>Email delivery</h3></div><div class="card-b">
      ${smtp.configured ? `<dl class="kv"><dt>SMTP server</dt><dd class="mono">${esc(smtp.host)}:${esc(smtp.port || 'default')}</dd><dt>Security</dt><dd>${esc(smtp.tls || 'starttls (auto)')}</dd><dt>From</dt><dd>${esc(smtp.from || '(default)')}</dd></dl>`
        : '<div class="error-panel warnish"><h4>No SMTP server configured</h4><div class="small">Alerts are recorded in the event log but not emailed. Add <span class="mono">notifications.smtp</span> to the configuration.</div></div>'}
      ${Object.keys(cfg.pending || {}).length ? `<div class="sec-title" style="margin-top:14px">Waiting in rollup</div>${Object.entries(cfg.pending).map(([k, v]) => `<div class="small">${esc(k)}: <b>${v}</b> alert(s)</div>`).join('')}` : ''}
      ${can('test_email') ? `<div class="row" style="margin-top:14px"><input id="test-to" placeholder="recipient" value="${esc(S.me.email || '')}" class="grow"><button class="btn" data-act="test-email">Send test</button></div>` : ''}
    </div></div>
    <div class="card mt"><div class="card-h"><h3>Webhooks</h3><span class="dim small">from YAML</span></div><div class="card-b">
      ${(cfg.webhooks || []).length ? (cfg.webhooks || []).map((w) => `<div class="hook-row"><div class="grow"><div><b>${esc(w.name)}</b> <span class="tag">${esc(HOOK_TYPES[w.type] || w.type)}</span></div>
        <div class="small ${w.error ? '' : 'dim mono'}">${w.error ? `<span class="tag err">not ready</span> ${esc(w.error)}` : esc(w.host || '')}</div>
        <div class="small dim">${(w.subscriptions || []).length ? 'used by ' + esc(w.subscriptions.join(', ')) : 'not used by any subscription'}</div></div>
        ${can('test_email') && !w.error ? `<button class="btn sm" data-act="test-webhook" data-name="${esc(w.name)}">Send test</button>` : ''}</div>`).join('')
        : `<div class="small muted">None configured. Send alerts to Slack, Teams, Discord, Google Chat, Mattermost or any HTTP API with <span class="mono">notifications.webhooks</span>. <a href="#/docs/notifications">How</a></div>`}
    </div></div>` : ''}
    <div class="card ${cfg ? 'mt' : ''}"><div class="card-h"><h3>How alerting works</h3></div><div class="card-b small muted" style="line-height:1.7">
      A check must fail <b>max_attempts</b> times in a row (SOFT state) before it becomes a HARD problem and alerts are sent – this filters out blips.<br><br>
      Each subscription matches when <b>all</b> filled-in criteria match. Globs like <span class="mono">web-*</span> are allowed.<br><br>
      <b>Roll up</b> collects alerts into one digest per window, by email and to webhooks. Acknowledged problems don't alert, and services on a host that is down are folded into the host alert.</div></div>
  </div></div>`;
}
const HOOK_TYPES = { slack: 'Slack', teams: 'Teams', discord: 'Discord', google_chat: 'Google Chat', mattermost: 'Mattermost', generic: 'HTTP' };
const sendsTo = (s) => [esc((s.to || []).join(', ')), ...(s.webhooks || []).map((w) => `<span class="tag">⚡ ${esc(w)}</span>`)].filter(Boolean).join(' ');
const normDur = (d) => { if (!d || d === '0' || d === '0s') return '0s'; return d; };
const subMatch = (s) => [['env', s.environments], ['hosts', s.hosts], ['host groups', s.host_groups], ['services', s.services], ['service groups', s.service_groups]].filter(([, v]) => v && v.length).map(([k, v]) => `${k}: ${esc(v.join(', '))}`).join(' · ') || 'everything';
function readSubs() {
  return $$('#subs [data-sub]').map((card) => {
    const s = { environments: [], states: [] };
    for (const el of $$('[data-k]', card)) {
      const k = el.dataset.k;
      if (el.type === 'checkbox') { if (el.checked) s[k].push(el.value); } else if (['hosts', 'host_groups', 'services', 'service_groups'].includes(k)) s[k] = el.value.split(',').map((x) => x.trim()).filter(Boolean);
      else s[k] = el.value;
    }
    // All but ACK and DOWNTIME is the default (no states); those must be listed.
    if (s.states.length === SUB_STATES.length - OPT_IN_STATES.length && !s.states.some((x) => OPT_IN_STATES.includes(x))) s.states = [];
    return s;
  });
}

// ───────────────────────────────────────────────────────────── users
function viewUsers() {
  return { live: false, head: pageHead('Users', 'Admins manage everything; operators can acknowledge and recheck; viewers are read-only. Users can be restricted to environments.', '<button class="btn primary" data-act="new-user">+ New user</button>'), mount: loadUsers };
}
async function loadUsers() {
  const c = $('#content'); c.innerHTML = `<div class="empty">${spinner}</div>`;
  let users;
  try { users = await api('GET', '/api/users'); } catch (e) { c.innerHTML = `<div class="err-box">${esc(e.message)}</div>`; return; }
  S.cache.users = users;
  c.innerHTML = `<div class="card table-wrap"><table class="tbl"><thead><tr><th>User</th><th>Role</th><th>Environments</th><th>Email</th><th>Last login</th><th></th></tr></thead><tbody>
  ${users.map((u) => `<tr><td><div class="row" style="gap:10px"><div class="avatar" style="width:28px;height:28px;font-size:12px">${esc((u.name || u.username)[0].toUpperCase())}</div><div><div class="name">${esc(u.username)} ${u.disabled ? '<span class="tag err">disabled</span>' : ''}${u.must_change_password ? ' <span class="tag">must change password</span>' : ''}${u.source === 'oidc' ? ' <span class="tag" title="Signs in with single sign-on; no IANN password">SSO</span>' : ''}</div><div class="dim small">${esc(u.name || '')}</div></div></div></td>
    <td><span class="tag">${esc(u.role)}</span></td><td>${u.environments && u.environments.length ? u.environments.map(envTag).join(' ') : '<span class="dim small">all</span>'}</td>
    <td class="small">${esc(u.email || '')}</td><td class="small dim">${ago(u.last_login)}</td>
    <td class="nowrap" style="text-align:right"><button class="btn sm" data-act="edit-user" data-u="${esc(u.username)}">Edit</button> ${u.source === 'oidc' ? '' : `<button class="btn sm" data-act="reset-pw" data-u="${esc(u.username)}">Reset password</button>`} ${u.username !== S.me.username ? `<button class="btn sm danger" data-act="del-user" data-u="${esc(u.username)}">Delete</button>` : ''}</td></tr>`).join('')}
  </tbody></table></div>`;
}
function userForm(u) {
  const envs = (S.data.envs || []).map((e) => e.name);
  const isNew = !u;
  u = u || { role: 'viewer', environments: [] };
  modal({ title: isNew ? 'New user' : 'Edit ' + esc(u.username),
    body: `<form id="uf"><div id="uerr"></div>
      ${u.source === 'oidc' ? '<div class="callout tip" style="margin-top:0">Signs in with single sign-on. Name and email come from the identity provider at each sign-in, and so does the role when <span class="mono">auth.oidc.roles</span> is set. Disable the account to keep them out: deleting it lets them back in with a new account at the next sign-in.</div>' : ''}
      ${isNew ? '<label class="field"><span>Username</span><input name="username" required pattern="[a-zA-Z0-9][a-zA-Z0-9._@-]*"></label>' : ''}
      <div class="grid g2" style="gap:12px"><label class="field"><span>Full name</span><input name="name" value="${esc(u.name || '')}"></label><label class="field"><span>Email</span><input name="email" type="email" value="${esc(u.email || '')}"></label></div>
      <label class="field"><span>Role</span><select name="role">${['viewer', 'operator', 'admin'].map((r) => `<option ${u.role === r ? 'selected' : ''}>${r}</option>`).join('')}</select><div class="hint">viewer: read only · operator: + acknowledge, recheck, test SSH · admin: everything</div></label>
      <div class="field"><span class="sec-title" style="display:block;margin-bottom:6px">Environments</span><div class="chk-list">${envs.map((e) => `<label><input type="checkbox" name="env" value="${esc(e)}" ${(u.environments || []).includes(e) ? 'checked' : ''}> ${esc(e)}</label>`).join('')}</div><div class="hint">None selected = all environments. Admins always see everything.</div></div>
      ${isNew ? '<label class="field"><span>Password</span><input name="password" type="password" autocomplete="new-password" placeholder="leave empty to generate one"><div class="hint">Generated passwords must be changed at first login.</div></label>' : `<label class="row small" style="gap:8px"><input type="checkbox" name="disabled" ${u.disabled ? 'checked' : ''}> Account disabled</label>`}
    </form>`,
    foot: `<button class="btn" data-close>Cancel</button><button class="btn primary" id="usave">${isNew ? 'Create user' : 'Save'}</button>`,
    onMount: (m) => {
      $('#usave', m).onclick = async () => {
        const f = new FormData($('#uf', m));
        const body = { name: f.get('name'), email: f.get('email'), role: f.get('role'), environments: f.getAll('env'), disabled: !!f.get('disabled') };
        try {
          if (isNew) {
            body.username = f.get('username'); body.password = f.get('password');
            const r = await api('POST', '/api/users', body);
            if (r.password) { modal({ title: 'User created', body: `<p>Temporary password for <b>${esc(body.username)}</b>:</p><div class="keybox"><code id="tmppw">${esc(r.password)}</code><button class="btn" data-act="copy" data-target="tmppw">Copy</button></div><p class="dim small">Share it securely; they will be asked to change it on first login.</p>`, foot: '<button class="btn primary" data-close>Done</button>' }); } else { closeModal(); }
          } else { await api('PUT', '/api/users/' + enc(u.username), body); closeModal(); }
          toast('User saved', 'ok'); loadUsers();
        } catch (e) { $('#uerr', m).className = 'err-box'; $('#uerr', m).textContent = e.message; }
      };
    } });
}

// TOKEN_SCOPES are the scopes a token can be limited to (auth.Scopes).
const TOKEN_SCOPES = [['read', 'Read states, events and configuration, and /metrics'], ['results:write', 'Submit passive check results, nothing else'], ['actions:write', 'Acknowledge, comment, recheck, downtimes (and read)'], ['config:write', 'Change and reload the configuration (and read)'], ['admin', 'Everything you may do']];
// API tokens on the profile page.
async function loadTokens() {
  const box = $('#tokens'); if (!box) return;
  let list;
  try { list = await api('GET', '/api/me/tokens'); } catch (e) { box.innerHTML = `<div class="err-box">${esc(e.message)}</div>`; return; }
  const day = (t) => (t ? new Date(t).toLocaleDateString() : '');
  const scopes = (t) => (t.scopes && t.scopes.length ? t.scopes.map((s) => `<span class="tag kind">${esc(s)}</span>`).join(' ') : '<span class="dim small">all</span>');
  box.innerHTML = `${list.length ? `<table class="tbl"><thead><tr><th>Name</th><th>Scopes</th><th>Created</th><th>Expires</th><th>Last used</th><th></th></tr></thead><tbody>${list.map((t) => `<tr>
      <td><b>${esc(t.name)}</b> <span class="dim mono small">${esc(t.id)}</span></td><td>${scopes(t)}</td><td>${day(t.created)}</td>
      <td>${t.expires ? (new Date(t.expires) < new Date() ? '<span class="tag err">expired</span>' : day(t.expires)) : 'never'}</td><td>${t.last_used ? day(t.last_used) : '<span class="dim">never</span>'}</td>
      <td style="text-align:right"><button class="btn sm danger" data-revoke-token="${esc(t.id)}" data-n="${esc(t.name)}">Revoke</button></td></tr>`).join('')}</tbody></table>` : '<div class="dim small">No tokens yet.</div>'}
    <form id="tokform" class="row mt" style="gap:8px;flex-wrap:wrap;align-items:flex-end">
      <label class="field" style="margin:0;flex:1;min-width:160px"><span>Name</span><input name="name" placeholder="ansible" required maxlength="64"></label>
      <label class="field" style="margin:0"><span>Expires</span><select name="expires"><option value="30d">in 30 days</option><option value="90d" selected>in 90 days</option><option value="1y">in a year</option><option value="never">never</option></select></label>
      <button class="btn primary">Create token</button>
      <div class="chk-list" style="flex-basis:100%;align-items:center"><span class="dim small">Limit it to</span>${TOKEN_SCOPES.map(([v, l]) => `<label title="${esc(l)}"><input type="checkbox" name="scopes" value="${v}"><span class="mono">${v}</span></label>`).join('')}
        <span class="dim small">None ticked: everything you may do. See <a href="#/docs/api">scopes</a>.</span></div></form>`;
  $('#tokform').onsubmit = async (e) => {
    e.preventDefault();
    const f = new FormData(e.target);
    try {
      const r = await api('POST', '/api/me/tokens', { name: f.get('name'), expires: f.get('expires'), scopes: f.getAll('scopes') });
      modal({ title: 'API token created', body: `<p>Copy it now: it is shown only once.</p><div class="keybox"><code id="newtok">${esc(r.token)}</code><button class="btn" data-act="copy" data-target="newtok">Copy</button></div><p class="dim small">Use it as <span class="mono">Authorization: Bearer …</span>, or as <span class="mono">IANN_TOKEN</span> for the iann.iann Ansible collection.</p>`, foot: '<button class="btn primary" data-close>Done</button>' });
      loadTokens();
    } catch (x) { toast(esc(x.message), 'err'); }
  };
  $$('[data-revoke-token]').forEach((b) => { b.onclick = async () => {
    if (!(await confirmBox('Revoke token?', `Revoke <b>${esc(b.dataset.n)}</b>? Anything using it stops working at once.`, 'Revoke', true))) return;
    try { await api('DELETE', '/api/me/tokens/' + enc(b.dataset.revokeToken)); toast('Token revoked', 'ok'); loadTokens(); } catch (x) { toast(esc(x.message), 'err'); }
  }; });
}

// ───────────────────────────────────────────────────────────── profile
function viewProfile() {
  return { live: false, head: pageHead('Your profile', `Signed in as <b>${esc(S.me.username)}</b> · ${esc(S.me.role)}`), mount(page) {
    $('#content').innerHTML = `<div class="grid g2">
      <div class="card"><div class="card-h"><h3>Details</h3></div><div class="card-b"><form id="pf">
        <label class="field"><span>Full name</span><input name="name" value="${esc(S.me.name || '')}"></label>
        <label class="field"><span>Email (for alerts)</span><input name="email" type="email" value="${esc(S.me.email || '')}"></label>
        <div class="row end"><button class="btn primary">Save</button></div></form></div></div>
      ${S.me.source === 'oidc' ? `<div class="card"><div class="card-h"><h3>Password</h3></div><div class="card-b muted">You sign in with single sign-on, so there is no IANN password to change. Your name, email and (if your administrator maps groups to roles) your role come from your identity provider at each sign-in.</div></div></div>` : `<div class="card"><div class="card-h"><h3>Change password</h3></div><div class="card-b"><form id="pw"><div id="pwerr"></div>
        <label class="field"><span>Current password</span><input name="current" type="password" autocomplete="current-password" required></label>
        <label class="field"><span>New password</span><input name="new" type="password" autocomplete="new-password" minlength="10" required></label>
        <div class="row end"><button class="btn primary">Change password</button></div></form></div></div></div>`}
      <div class="card mt"><div class="card-h"><h3>Appearance</h3><span class="dim small">Saved in this browser.</span><span class="grow"></span><button class="btn sm ghost" id="theme-reset" data-theme-pick=""${IANN_THEME.isDefault() ? ' hidden' : ''}>Use the server default</button></div>
        <div class="card-b">${themePicker('grid')}<div class="hint">Administrators can set the default and add their own themes. <a href="#/docs/themes">How themes work</a></div></div></div>
      <div class="card mt"><div class="card-b row"><div class="grow muted small">Environments you can see: ${S.me.environments && S.me.environments.length && S.me.role !== 'admin' ? S.me.environments.map(envTag).join(' ') : 'all'}</div><a class="btn" href="#/notifications">Manage email subscriptions →</a></div></div>
      <div class="card mt"><div class="card-h"><h3>API tokens</h3><span class="dim small">For scripts and Ansible (<a href="#/docs/api">how</a>). A token acts as you, with your role.</span></div><div class="card-b" id="tokens"><div class="empty">${spinner}</div></div></div>`;
    loadTokens();
    $('#pf').onsubmit = async (e) => { e.preventDefault(); const f = new FormData(e.target); try { await api('PUT', '/api/me/profile', { name: f.get('name'), email: f.get('email') }); S.me.name = f.get('name'); S.me.email = f.get('email'); toast('Profile saved', 'ok'); } catch (x) { toast(esc(x.message), 'err'); } };
    if ($('#pw')) $('#pw').onsubmit = async (e) => { e.preventDefault(); const f = new FormData(e.target); try { await api('POST', '/api/me/password', { current: f.get('current'), new: f.get('new') }); e.target.reset(); toast('Password changed', 'ok'); } catch (x) { $('#pwerr').className = 'err-box'; $('#pwerr').textContent = x.message; } };
  } };
}

// ───────────────────────────────────────────────────────────── documentation
function viewDocs(section) {
  const docs = window.IANN_DOCS || { sections: [] };
  return {
    live: false,
    head: '',
    mount() {
      $('#content').innerHTML = `<div class="docs">
        <nav class="docs-toc" id="docs-toc"><div class="sec-title">Documentation</div>
          ${docs.sections.map((s, i) => `<a href="#/docs/${s.id}" data-doc="${s.id}"><span class="n">${String(i + 1).padStart(2, '0')}</span>${esc(s.title)}</a>`).join('')}
          <div class="docs-meta">IANN ${esc(S.version || '')}<br>Docs updated ${esc(docs.updated)}</div></nav>
        <article class="docs-body">
          <div class="docs-hero"><div><div class="crumbs">Documentation</div><h1>IANN – I Am Not Nagios</h1><div class="sub">How IANN works and how to configure it.</div></div>${I.book}</div>
          ${docs.sections.map((s, i) => `<section class="doc-sec" id="doc-${s.id}"><h2><span class="n">${String(i + 1).padStart(2, '0')}</span>${esc(s.title)}</h2>${s.html}</section>`).join('')}
          <div class="docs-foot">These docs describe IANN ${esc(S.version || '')} (last updated ${esc(docs.updated)}). They are kept up to date as the product evolves. If something here doesn't match what you see, that is a bug: please report it.</div>
        </article></div>`;
      const target = section && $('#doc-' + section);
      if (target) target.scrollIntoView();
      const spy = () => {
        const toc = $('#docs-toc'); if (!toc) { window.removeEventListener('scroll', spy); return; }
        let cur = docs.sections[0] && docs.sections[0].id;
        for (const s of docs.sections) { const el = $('#doc-' + s.id); if (el && el.getBoundingClientRect().top < 140) cur = s.id; }
        $$('a', toc).forEach((a) => a.classList.toggle('on', a.dataset.doc === cur));
      };
      window.addEventListener('scroll', spy, { passive: true }); spy();
    },
  };
}

// ───────────────────────────────────────────────────────────── actions
async function doAction(el) {
  const a = el.dataset.act; const key = el.dataset.key;
  try {
    switch (a) {
      case 'recheck': await api('POST', '/api/action', { action: 'recheck', keys: [key] }); toast('Recheck scheduled for ' + esc(key), 'ok', 2000); break;
      case 'recheck-host': {
        const keys = [el.dataset.host, ...(D.svcByHost.get(el.dataset.host) || []).map((s) => s.key)].filter((k) => S.states.has(k));
        await api('POST', '/api/action', { action: 'recheck', keys }); toast(`Rechecking ${keys.length} checks`, 'ok', 2000); break;
      }
      case 'test': {
        S.test[key] = { key, running: true }; refresh();
        try { const r = await api('POST', '/api/test', { key }); S.test[key] = { key, ...r, at: Date.now() }; } catch (e) { S.test[key] = { key, error: e.message }; }
        refresh(); break;
      }
      case 'close-test': delete S.test[key]; refresh(); break;
      case 'ack': ackDialog([key]); break;
      case 'add-comment': {
        const text = ($('#cmt') || {}).value || '';
        if (!text.trim()) break;
        api('POST', '/api/action', { action: 'comment', keys: [key], comment: text }).then((r) => { if (r.errors && r.errors.length) toast(esc(r.errors.join('; ')), 'err'); else toast('Comment added', 'ok'); }).catch((e) => toast(esc(e.message), 'err'));
        break;
      }
      case 'delete-comment':
        api('POST', '/api/action', { action: 'delete_comment', keys: [key], id: el.dataset.id }).catch((e) => toast(esc(e.message), 'err'));
        break;
      case 'downtime': downtimeDialog([key]); break;
      case 'downtime-host': downtimeDialog([el.dataset.host], true); break;
      case 'downtime-group': {
        const host = el.dataset.kind === 'host';
        const g = ((host ? S.data.host_groups : S.data.service_groups) || []).find((x) => x.name === el.dataset.name);
        if (!g) break;
        const keys = host ? g.members.filter((h) => D.hostMap.has(h) && inEnv(D.hostMap.get(h).environment))
          : g.members.filter((k) => { const st = S.states.get(k); return st && inEnv(st.environment); });
        if (keys.length) downtimeDialog(keys, host);
        break;
      }
      case 'ping-create': {
        const had = (S.cache.pings && S.cache.pings.key === el.dataset.key ? S.cache.pings.list : []).length;
        if (had && !(await confirmBox('Make a new ping URL?', 'The current URL stops working at once: update whatever uses it.', 'Make a new one', true))) break;
        const r = await api('POST', '/api/v1/ping-urls', { key: el.dataset.key });
        modal({ title: 'Ping URL', body: `<p>Copy it now: it is shown only once. Anyone with it can report results for <b>${esc(el.dataset.key)}</b>, and nothing else.</p>
          <div class="keybox"><code id="pingurl">${esc(r.url)}</code><button class="btn" data-act="copy" data-target="pingurl">Copy</button></div>
          <p class="dim small">OK: <span class="mono">curl -fsS URL</span> · failed: <span class="mono">URL/fail</span> · a state: <span class="mono">URL/0</span>…<span class="mono">/3</span> · POST a body to send output. See <a href="#/docs/passive">Passive checks</a>.</p>`, foot: '<button class="btn primary" data-close>Done</button>' });
        loadPings(el.dataset.key);
        break;
      }
      case 'ping-remove':
        if (await confirmBox('Remove the ping URL?', 'Whatever uses it can no longer report.', 'Remove', true)) {
          await api('DELETE', '/api/v1/ping-urls/' + enc(el.dataset.id)); toast('Ping URL removed', 'ok'); loadPings(el.dataset.key);
        }
        break;
      case 'events-older':
        if (S.view && S.view.older) S.view.older();
        break;
      case 'remove-downtime':
        if (await confirmBox('End this downtime now?', 'Problems on its hosts and services alert again. Any problem nobody was told about is notified now.', 'End downtime', true)) {
          await api('DELETE', '/api/downtimes/' + enc(el.dataset.id)); toast('Downtime ended', 'ok'); S.cache.downtimes = null; refresh();
        }
        break;
      case 'unack': await api('POST', '/api/action', { action: 'unack', keys: [key] }); toast('Acknowledgement removed', 'ok'); break;
      case 'diagnose': diagnose(el.dataset.host); break;
      case 'install-key': installKey(el.dataset.host); break;
      case 'approve-key': await api('POST', '/api/ssh/approve', { host_port: el.dataset.hp, fingerprint: el.dataset.fp }); toast('Host key trusted; rechecking', 'ok'); await reloadSnapshot(); loadSSH(); break;
      case 'reject-key': await api('POST', '/api/ssh/reject', { host_port: el.dataset.hp }); toast('Key rejected', 'info'); await reloadSnapshot(); loadSSH(); break;
      case 'forget-key': if (await confirmBox('Forget host key?', `IANN will re-learn the key for <span class="mono">${esc(el.dataset.hp)}</span> on the next connection.`, 'Forget', true)) { await api('POST', '/api/ssh/forget', { host_port: el.dataset.hp }); loadSSH(); } break;
      case 'copy': { const t = $('#' + el.dataset.target).textContent; await navigator.clipboard.writeText(t); toast('Copied to clipboard', 'ok', 1500); break; }
      case 'reload-view': if (S.view && S.view.mount) S.view.mount($('#page')); break;
      case 'reload-config': {
        el.disabled = true;
        const r = await api('POST', '/api/config/reload');
        el.disabled = false;
        toast(r.ok ? 'Configuration reloaded' : `Configuration has ${r.problems.filter((p) => p.severity === 'error').length} error(s) – still running previous config`, r.ok ? 'ok' : 'err');
        await reloadSnapshot(); loadConfig(); break;
      }
      case 'open-file': openFile(el.dataset.path, el.dataset.line, el.dataset.sev); break;
      case 'add-sub': { const subs = readSubs(); subs.push({ name: '', environments: S.env ? [S.env] : [], states: ['CRITICAL', 'RECOVERY'], rollup: '0s' }); S.cache.mySubs = subs; rerenderSubs(subs); break; }
      case 'del-sub': { const subs = readSubs(); subs.splice(+el.dataset.i, 1); rerenderSubs(subs); break; }
      case 'save-subs': { const r = await api('PUT', '/api/me/subscriptions', readSubs()); toast(r.email_set ? 'Subscriptions saved' : 'Saved – but set your email in your profile to receive alerts', r.email_set ? 'ok' : 'info'); break; }
      case 'test-email': await api('POST', '/api/notifications/test', { to: $('#test-to').value }); toast('Test email sent', 'ok'); break;
      case 'test-webhook': el.disabled = true; try { await api('POST', `/api/notifications/webhooks/${enc(el.dataset.name)}/test`); toast(`Test sent to ${esc(el.dataset.name)}`, 'ok'); } finally { el.disabled = false; } break;
      case 'new-user': userForm(null); break;
      case 'edit-user': userForm(S.cache.users.find((u) => u.username === el.dataset.u)); break;
      case 'reset-pw': if (await confirmBox('Reset password?', `Generate a new temporary password for <b>${esc(el.dataset.u)}</b>? Their sessions will be signed out.`, 'Reset')) { const r = await api('POST', `/api/users/${enc(el.dataset.u)}/reset`); modal({ title: 'New temporary password', body: `<div class="keybox"><code id="tmppw">${esc(r.password)}</code><button class="btn" data-act="copy" data-target="tmppw">Copy</button></div>`, foot: '<button class="btn primary" data-close>Done</button>' }); loadUsers(); } break;
      case 'del-user': if (await confirmBox('Delete user?', `Delete <b>${esc(el.dataset.u)}</b>? This cannot be undone.`, 'Delete', true)) { await api('DELETE', '/api/users/' + enc(el.dataset.u)); toast('User deleted', 'ok'); loadUsers(); } break;
      default:
        if (typeof k8sAction === 'function' && await k8sAction(el)) break;
        if (typeof wizardAction === 'function' && await wizardAction(el)) break;
        if (typeof objectsAction === 'function') await objectsAction(el);
        break;
    }
  } catch (e) { toast(esc(e.message) + (e.data && e.data.hint ? `<div class="dim small">💡 ${esc(e.data.hint)}</div>` : ''), 'err', 7000); }
}
function subCard(s, i) {
  const envs = (S.data.envs || []).map((e) => e.name);
  return `<div class="sub-card" data-sub="${i}">
    <div class="row"><label class="field grow" style="margin:0"><span>Name</span><input data-k="name" value="${esc(s.name || '')}" placeholder="e.g. prod database alerts"></label>
      <label class="field" style="margin:0;width:160px"><span>Roll up</span><select data-k="rollup">${[['0s', 'Immediately'], ['5m0s', 'Every 5 minutes'], ['15m0s', 'Every 15 minutes'], ['30m0s', 'Every 30 minutes'], ['1h0m0s', 'Hourly'], ['24h0m0s', 'Daily digest']].map(([v, l]) => `<option value="${v}" ${normDur(s.rollup) === v ? 'selected' : ''}>${l}</option>`).join('')}</select></label>
      ${(S.data.time_periods || []).length ? `<label class="field" style="margin:0;width:170px" title="Quiet hours: send only inside this time period"><span>When</span><select data-k="period"><option value="">Any time</option>${S.data.time_periods.map((p) => `<option value="${esc(p)}" ${s.period === p ? 'selected' : ''}>${esc(p)}</option>`).join('')}</select></label>` : ''}
      <label class="field" style="margin:0;width:170px" title="Send a problem again until someone acknowledges it or it recovers"><span>Repeat</span><select data-k="renotify">${[['0s', 'Never'], ['15m0s', 'Every 15 minutes'], ['30m0s', 'Every 30 minutes'], ['1h0m0s', 'Hourly'], ['4h0m0s', 'Every 4 hours']].map(([v, l]) => `<option value="${v}" ${normDur(s.renotify || '0s') === v ? 'selected' : ''}>${l}</option>`).join('')}</select></label>
      <button class="btn sm danger" data-act="del-sub" data-i="${i}" style="align-self:flex-end">Remove</button></div>
    <div class="sec-title" style="margin-top:12px">Environments</div><div class="chk-list">${envs.map((e) => `<label><input type="checkbox" data-k="environments" value="${esc(e)}" ${(s.environments || []).includes(e) ? 'checked' : ''}> ${esc(e)}</label>`).join('')}<span class="dim small">(none = all)</span></div>
    <div class="grid g2" style="margin-top:12px;gap:12px">
      <label class="field" style="margin:0"><span>Hosts (globs, comma separated)</span><input data-k="hosts" value="${esc((s.hosts || []).join(', '))}" placeholder="web-*, db-prod-01"></label>
      <label class="field" style="margin:0"><span>Host groups</span><input data-k="host_groups" value="${esc((s.host_groups || []).join(', '))}" placeholder="databases"></label>
      <label class="field" style="margin:0"><span>Services</span><input data-k="services" value="${esc((s.services || []).join(', '))}" placeholder="disk, http*"></label>
      <label class="field" style="margin:0"><span>Service groups</span><input data-k="service_groups" value="${esc((s.service_groups || []).join(', '))}" placeholder="frontend"></label></div>
    <div class="sec-title" style="margin-top:12px">States</div><div class="chk-list">${SUB_STATES.map((x) => `<label><input type="checkbox" data-k="states" value="${x}" ${(!s.states || !s.states.length) && !OPT_IN_STATES.includes(x) || (s.states || []).includes(x) ? 'checked' : ''}> ${x}</label>`).join('')}</div></div>`;
}
function rerenderSubs(subs) {
  S.cache.mySubs = subs;
  const holder = $('#subs');
  if (holder) holder.innerHTML = subs.length ? subs.map((x, i) => subCard(x, i)).join('') : emptyBox('✉', 'No subscriptions yet.');
}
// commentsCard lists an object's comments, with a form to add one.
function commentsCard(s) {
  const cs = (s.comments || []).slice().reverse();
  const mine = can('ack');
  if (!cs.length && !mine) return '';
  return `<div class="card"><div class="card-h"><h3>Comments</h3><div class="tools dim small">${cs.length || ''}</div></div><div class="card-b">
    ${cs.map((c) => `<div class="comment"><div class="small"><b>${esc(c.user)}</b> <span class="dim" title="${esc(dateTime(c.time))}">${ago(c.time)}</span>${mine ? ` <button class="btn sm ghost" data-act="delete-comment" data-key="${esc(s.key)}" data-id="${esc(c.id)}" title="Delete">✕</button>` : ''}</div><div>${esc(c.text)}</div></div>`).join('') || '<div class="dim small">No comments yet.</div>'}
    ${mine ? `<div class="row mt" style="gap:6px"><input id="cmt" placeholder="Add a comment for the team…" style="flex:1"><button class="btn sm" data-act="add-comment" data-key="${esc(s.key)}">Add</button></div>` : ''}</div></div>`;
}
function commentDialog(keys) {
  if (!keys.length) { toast('None of the ticked rows has a check to comment on', 'info'); return; }
  modal({ title: `Comment on ${keys.length > 1 ? keys.length + ' checks' : esc(keys[0])}`,
    body: '<label class="field"><span>Comment</span><input id="cmtc" placeholder="e.g. Moved to the new rack"></label><div class="hint">Comments stay with each check and appear in the event log.</div>',
    foot: '<button class="btn" data-close>Cancel</button><button class="btn primary" id="cmto">Add comment</button>',
    onMount: (m) => {
      const go = async () => {
        const text = $('#cmtc', m).value;
        if (!text.trim()) return;
        const r = await api('POST', '/api/action', { action: 'comment', keys, comment: text }).catch((e) => ({ errors: [e.message] }));
        closeModal(); S.sel.clear();
        if (r.errors && r.errors.length) toast(esc(r.errors.join('; ')), 'err'); else toast(`Comment added to ${keys.length}`, 'ok');
      };
      $('#cmto', m).onclick = go; $('#cmtc', m).onkeydown = (e) => { if (e.key === 'Enter') go(); };
    } });
}
function ackDialog(keys) {
  if (!keys.length) { toast('None of the ticked rows is a problem to acknowledge', 'info'); return; }
  modal({ title: `Acknowledge ${keys.length > 1 ? keys.length + ' problems' : esc(keys[0])}`,
    body: `<label class="field"><span>Comment</span><input id="ackc" placeholder="e.g. Investigating – disk cleanup in progress"></label>
      <label class="field"><span>For</span><select id="acke">${[['', 'Until it recovers'], ['1h', '1 hour'], ['4h', '4 hours'], ['8h', '8 hours'], ['1d', '1 day']].map(([v, l]) => `<option value="${v}">${l}</option>`).join('')}</select></label>
      <label class="small muted row" style="gap:6px"><input type="checkbox" id="acks" checked> Keep it if the severity changes (WARNING ↔ CRITICAL)</label>
      <div class="hint">Acknowledged problems stop alerting until they recover or the time is up. Others will see who is handling it. Subscriptions with the ACK state are told.</div>`,
    foot: '<button class="btn" data-close>Cancel</button><button class="btn primary" id="acko">Acknowledge</button>',
    onMount: (m) => {
      const go = async () => {
        const r = await api('POST', '/api/action', { action: 'ack', keys, comment: $('#ackc', m).value, expires: $('#acke', m).value, sticky: $('#acks', m).checked }).catch((e) => ({ errors: [e.message] }));
        closeModal(); S.sel.clear();
        if (r.errors && r.errors.length) toast(esc(r.errors.join('; ')), 'err'); else toast('Acknowledged', 'ok');
      };
      $('#acko', m).onclick = go; $('#ackc', m).onkeydown = (e) => { if (e.key === 'Enter') go(); };
    } });
}
function downtimeDialog(keys, isHost) {
  const one = keys.length === 1;
  const hostKeys = keys.filter((k) => !k.includes('/'));
  modal({ title: `Schedule downtime for ${one ? esc(keys[0]) : keys.length + ' objects'}`,
    body: `<label class="field"><span>For</span><select id="dtf">${[['30m', '30 minutes'], ['1h', '1 hour'], ['2h', '2 hours'], ['4h', '4 hours'], ['8h', '8 hours'], ['1d', '1 day'], ['until', 'Until…']].map(([v, l]) => `<option value="${v}" ${v === '2h' ? 'selected' : ''}>${l}</option>`).join('')}</select></label>
      <label class="field" id="dtu-f" hidden><span>Until (local time)</span><input id="dtu" type="datetime-local"></label>
      <label class="field"><span>Comment</span><input id="dtc" placeholder="e.g. Kernel update and reboot"></label>
      ${hostKeys.length ? `<label class="small muted row" style="gap:6px"><input type="checkbox" id="dts" checked> Include the host${hostKeys.length > 1 ? 's\'' : '\'s'} services</label>` : ''}
      <div class="hint">Problems during a downtime are still checked and shown, but not notified. A problem still there when the downtime ends is notified then. Recurring downtimes are set in the configuration (<a href="#/docs/downtime">Downtime</a>).</div>`,
    foot: '<button class="btn" data-close>Cancel</button><button class="btn primary" id="dto">Schedule</button>',
    onMount: (m) => {
      $('#dtf', m).onchange = () => { $('#dtu-f', m).hidden = $('#dtf', m).value !== 'until'; };
      const go = async () => {
        const f = $('#dtf', m).value; const body = { keys, comment: $('#dtc', m).value, include_services: $('#dts', m) ? $('#dts', m).checked : true };
        if (f === 'until') { if (!$('#dtu', m).value) { toast('Choose when the downtime ends', 'err'); return; } body.end = new Date($('#dtu', m).value).toISOString(); } else body.duration = f;
        try { await api('POST', '/api/downtimes', body); closeModal(); S.sel.clear(); S.cache.downtimes = null; toast('Downtime scheduled', 'ok'); refresh(); } catch (e) { toast(esc(e.message), 'err'); }
      };
      $('#dto', m).onclick = go; $('#dtc', m).onkeydown = (e) => { if (e.key === 'Enter') go(); };
    } });
  void isHost;
}
// CONN_NAMES are the connection types as shown in the UI.
const CONN_NAMES = { ssh: 'SSH', docker: 'Docker', kubectl: 'kubectl', winrm: 'WinRM', local: 'local' };
// connLabel describes how IANN reaches a host.
function connLabel(h) {
  const c = h.conn;
  if (!c) return '<span class="dim">local – host checks run on the IANN server</span>';
  const t = { ssh: () => `${c.ssh.user}@${c.ssh.address}:${c.ssh.port}`, docker: () => `container ${c.docker.container}${c.docker.user ? ' as ' + c.docker.user : ''}`,
    kubectl: () => `pod ${c.kubectl.namespace}/${c.kubectl.pod}${c.kubectl.container ? ' (' + c.kubectl.container + ')' : ''}${c.kubectl.context ? ' · context ' + c.kubectl.context : ''}`,
    winrm: () => `${c.winrm.user}@${c.winrm.address}:${c.winrm.port} (${c.winrm.https ? 'HTTPS' : 'HTTP'}, ${c.winrm.auth})` }[c.type];
  return `${esc(CONN_NAMES[c.type] || c.type)} <span class="mono">${esc(t ? t() : '')}</span>`;
}
async function diagnose(host) {
  const h = D.hostMap.get(host); const type = (h && h.conn && h.conn.type) || 'ssh';
  modal({ title: esc(CONN_NAMES[type] || type) + ' connection test · ' + esc(host), body: `<div id="diag">${spinner} Testing the connection step by step…</div>`, foot: '<button class="btn" data-close>Close</button>' });
  try {
    const r = await api('POST', '/api/conn/diagnose', { host });
    const ok = r.steps.every((s) => s.ok);
    $('#diag').innerHTML = `<div class="steps">${r.steps.map((s) => `<div class="step s-${s.ok ? 'OK' : 'CRITICAL'}"><div class="ic">${s.ok ? '✓' : '✕'}</div><div><b>${esc(s.step)}</b><div class="dt">${esc(s.detail)}</div>${s.hint ? `<div class="hint-line" style="color:var(--warn);font-size:12.5px;margin-top:4px">💡 ${esc(s.hint)}</div>` : ''}</div></div>`).join('')}</div>
      <div style="margin-top:14px;font-weight:650;color:${ok ? 'var(--ok)' : 'var(--crit)'}">${ok ? '✓ Everything works – remote checks can run on this host.' : '✕ Fix the failing step above.'}</div>
      ${!ok && type === 'ssh' && can('manage_ssh') && r.steps.some((s) => /authentication/i.test(s.detail)) ? `<div class="row" style="margin-top:12px"><button class="btn primary" data-act="install-key" data-host="${esc(host)}">Install IANN key now…</button></div>` : ''}
      ${!ok && r.steps.some((s) => /host key/i.test(s.detail)) && can('manage_ssh') ? '<div class="row" style="margin-top:12px"><a class="btn primary" href="#/ssh" data-close>Review host key →</a></div>' : ''}`;
  } catch (e) { $('#diag').innerHTML = `<div class="err-box">${esc(e.message)}</div>`; }
}
function installKey(host) {
  const h = D.hostMap.get(host); const user = h && h.ssh ? h.ssh.user : '';
  modal({ title: 'Install IANN key on ' + esc(host),
    body: `<div id="ierr"></div><p class="muted small" style="margin-top:0">IANN logs in <b>once</b> with a password, appends its public key to <span class="mono">~/.ssh/authorized_keys</span>, and uses the key from then on. The password is not stored.</p>
      <label class="field"><span>User</span><input id="iu" value="${esc(user)}"></label>
      <label class="field"><span>Password</span><input id="ip" type="password" autocomplete="off"></label>`,
    foot: '<button class="btn" data-close>Cancel</button><button class="btn primary" id="igo">Install key</button>',
    onMount: (m) => {
      const go = async () => {
        const b = $('#igo', m); b.disabled = true; b.innerHTML = spinner + ' Installing…';
        try { await api('POST', '/api/ssh/install', { host, user: $('#iu', m).value, password: $('#ip', m).value }); closeModal(); toast(`Key installed on ${esc(host)} – rechecking`, 'ok'); }
        catch (e) { b.disabled = false; b.textContent = 'Install key'; const box = $('#ierr', m); box.className = 'err-box'; box.innerHTML = esc(e.message) + (e.data && e.data.hint ? `<div style="margin-top:4px">💡 ${esc(e.data.hint)}</div>` : ''); }
      };
      $('#igo', m).onclick = go; $('#ip', m).onkeydown = (e) => { if (e.key === 'Enter') go(); };
    } });
}

// ───────────────────────────────────────────────────────────── global events
document.addEventListener('click', (e) => {
  const t = e.target;
  const pick = t.closest('[data-theme-pick]');
  if (pick) { IANN_THEME.set(pick.dataset.themePick || null); return; }
  const pop = $('#theme-pop');
  if (pop && pop.classList.contains('open') && !t.closest('.theme-menu')) { pop.classList.remove('open'); $('#theme').setAttribute('aria-expanded', 'false'); }
  if (t.closest('input[type=checkbox]')) {
    const cb = t.closest('input[type=checkbox]');
    if (cb.dataset.selkey) { e.stopPropagation(); cb.checked ? S.sel.add(cb.dataset.selkey) : S.sel.delete(cb.dataset.selkey); return; }
    if (cb.hasAttribute('data-selall')) { (S.cache.selKeys || []).forEach((k) => (cb.checked ? S.sel.add(k) : S.sel.delete(k))); refresh(); return; }
    return;
  }
  const act = t.closest('[data-act]');
  if (act) { e.preventDefault(); e.stopPropagation(); if (act.hasAttribute('data-close')) closeModal(); doAction(act); return; }
  const bulk = t.closest('[data-bulk]');
  if (bulk) {
    const keys = [...S.sel];
    if (!keys.length) { toast('Tick the rows to act on first', 'info'); return; }
    const withServices = () => [...new Set(keys.flatMap((k) => [k, ...(D.svcByHost.get(k) || []).map((s) => s.key)]))].filter((k) => S.states.has(k));
    if (bulk.dataset.bulk === 'ack') ackDialog(keys.filter((k) => S.states.has(k) && isProblem(S.states.get(k))));
    else if (bulk.dataset.bulk === 'comment') commentDialog(keys.filter((k) => S.states.has(k)));
    else if (bulk.dataset.bulk === 'recheck') api('POST', '/api/action', { action: 'recheck', keys: withServices() }).then((r) => { toast(`Recheck scheduled for ${r.scheduled}`, 'ok'); S.sel.clear(); refresh(); }).catch((x) => toast(esc(x.message), 'err'));
    else if (bulk.dataset.bulk === 'downtime') downtimeDialog(keys);
    else api('POST', '/api/action', { action: bulk.dataset.bulk, keys }).then(() => { toast(`${bulk.dataset.bulk === 'recheck' ? 'Recheck scheduled' : 'Done'} for ${keys.length}`, 'ok'); S.sel.clear(); refresh(); }).catch((x) => toast(esc(x.message), 'err'));
    return;
  }
  const segb = t.closest('.seg button[data-f]');
  if (segb) { S.f[segb.dataset.f] = segb.dataset.v; refresh(); return; }
  const sort = t.closest('[data-sort]');
  if (sort) { const k = sort.dataset.sort + 'sort'; const cur = S.f[k]; S.f[k] = cur === sort.dataset.key ? '-' + sort.dataset.key : sort.dataset.key; refresh(); return; }
  const env = t.closest('[data-env]');
  if (env && !t.closest('a')) { setEnv(S.env === env.dataset.env && env.classList.contains('env-card') ? '' : env.dataset.env); refresh(); return; }
  const go = t.closest('[data-go]');
  if (go && !t.closest('a[href]:not([data-go])')) {
    if (go.dataset.setf) { const [k, v] = go.dataset.setf.split('='); S.f[k] = v; if (k === 'pstate') S.f.phandled = 'all'; }
    location.hash = go.dataset.go;
  }
});
document.addEventListener('input', (e) => {
  const el = e.target;
  if (el.dataset && el.dataset.f && (el.tagName === 'INPUT' || el.tagName === 'SELECT')) {
    S.f[el.dataset.f] = el.value;
    const pos = el.selectionStart; const sel = `[data-f="${el.dataset.f}"]`;
    derive();
    const c = $('#content'); if (c && S.view && S.view.body) c.innerHTML = S.view.body();
    const again = $(sel); if (again && again.tagName === 'INPUT') { again.focus(); try { again.setSelectionRange(pos, pos); } catch (_) { /* search inputs */ } }
  }
});
document.addEventListener('keydown', (e) => {
  if (e.key === 'Escape' && $('#modal-root').innerHTML) closeModal();
  if (e.key === 'Escape' && $('#theme-pop.open')) { $('#theme-pop').classList.remove('open'); $('#theme').setAttribute('aria-expanded', 'false'); $('#theme').focus(); }
  if ((e.key === '/' || (e.key === 'k' && (e.metaKey || e.ctrlKey))) && !/INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName)) { e.preventDefault(); const q = $('#q'); if (q) q.focus(); }
});
document.addEventListener('mouseover', (e) => {
  const tip = $('#tip'); if (!tip) return;
  const el = e.target.closest('[data-tiphost],[data-tipkey]');
  if (!el) { tip.classList.remove('on'); return; }
  let html;
  if (el.dataset.tiphost) {
    const h = el.dataset.tiphost; const svcs = D.svcByHost.get(h) || []; const hs = S.states.get(h);
    const bad = svcs.filter(isProblem);
    html = `<b>${dot(hostRollup(h))} ${esc(h)}</b><div class="dim">${esc((D.hostMap.get(h) || {}).address || '')} · ${svcs.length} services</div>${hs && isProblem(hs) ? `<div class="o">host: ${esc(hs.output)}</div>` : ''}${bad.slice(0, 5).map((s) => `<div class="o">${s.status} · ${esc(s.name)}: ${esc(s.output)}</div>`).join('')}`;
  } else {
    const s = S.states.get(el.dataset.tipkey); if (!s) return;
    html = `<b>${dot(s.status)} ${esc(s.key)}</b><div class="o">${esc(s.output)}</div>`;
  }
  tip.innerHTML = html; tip.classList.add('on');
  const r = el.getBoundingClientRect();
  tip.style.left = Math.min(window.innerWidth - 370, r.left) + 'px';
  tip.style.top = (r.bottom + 8) + 'px';
});
window.addEventListener('hashchange', route);
setInterval(() => { if (S.view && S.view.live !== false && !$('#modal-root').innerHTML) refresh(); }, 15000); // keep "ago" fresh

// ───────────────────────────────────────────────────────────── data & live stream
async function reloadSnapshot() {
  const d = await api('GET', '/api/snapshot');
  S.data = d;
  S.states = new Map(d.states.map((s) => [s.key, s]));
  S.events = d.events || [];
  derive();
}
function connect() {
  if (S.sse) S.sse.close();
  const es = new EventSource('/api/stream');
  S.sse = es;
  es.onopen = async () => { const was = S.connected; S.connected = true; if (!was) { try { await reloadSnapshot(); } catch (_) { /* ignore */ } } refresh(); };
  es.onerror = () => { S.connected = false; renderChrome(); };
  es.addEventListener('states', (ev) => {
    const list = JSON.parse(ev.data);
    for (let s of list) {
      if (s.live) {
        // Only the fields that change: merge. A key we don't know means new
        // objects (a reload or a cluster's discovery): load a new snapshot.
        const old = S.states.get(s.key);
        if (!old) { clearTimeout(S.snapTimer); S.snapTimer = setTimeout(() => reloadSnapshot().then(refresh).catch(() => {}), 1000); continue; }
        const base = {};
        for (const f of STATIC_STATE_FIELDS) if (f in old) base[f] = old[f];
        s = Object.assign(base, s);
      }
      S.states.set(s.key, s);
      // Recent results are loaded per object (GET /api/state); add new ones here.
      const h = S.hist.get(s.key), t = Math.floor(new Date(s.last_check).getTime() / 1000);
      if (h && t > 0 && (!h.length || h[h.length - 1].t < t)) {
        h.push({ t, s: s.status, d: s.duration_ms || 0 });
        if (h.length > 120) h.splice(0, h.length - 120);
      }
    }
    refresh();
  });
  es.addEventListener('events', (ev) => {
    const list = JSON.parse(ev.data);
    S.events.push(...list);
    if (S.events.length > 1500) S.events = S.events.slice(-1000);
    for (const e of list) {
      if (e.type === 'state' && e.state_type === 'HARD' && inEnv(e.environment)) {
        const kind = e.to === 'OK' ? 'ok' : 'err';
        toast(`${pill(e.to === 'OK' ? 'OK' : e.to)} <b>${esc(e.key)}</b><div class="dim small mono">${esc(e.output || '')}</div>`, kind, 6000);
      }
    }
    refresh();
  });
  es.addEventListener('reload', async () => { await reloadSnapshot().catch(() => {}); refresh(); });
  es.addEventListener('logout', () => showLogin('Your session ended.'));
}
function start() {
  if (S.me.must_change_password) { showChangePassword(); return; }
  renderShell();
  reloadSnapshot().then(() => { route(); connect(); }).catch((e) => { if (e.message !== 'not logged in') toast(esc(e.message), 'err'); });
}
async function boot() {
  try { const me = await api('GET', '/api/me'); setMe(me); start(); } catch (e) {
    if (e.status === 403 && /password change/.test(e.message)) { showLogin(); return; }
    if (e.message !== 'not logged in') showLogin();
  }
}
boot();
