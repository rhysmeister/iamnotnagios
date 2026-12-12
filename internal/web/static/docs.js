/* IANN documentation – rendered at #/docs.
 *
 * ┌──────────────────────────────────────────────────────────────────────┐
 * │ KEEP THIS UP TO DATE. These docs describe how IANN actually behaves. │
 * │ Whenever you change configuration fields, builtins, defaults, state  │
 * │ logic, SSH handling, notifications, roles, CLI commands or error     │
 * │ kinds, update the matching section and diagram here in the same      │
 * │ change, and bump DOCS_UPDATED below.                                 │
 * └──────────────────────────────────────────────────────────────────────┘
 *
 * Diagrams are hand-written SVG built with the helpers below; they use CSS
 * variables so they follow the light/dark theme.
 */
'use strict';

(function () {
  const DOCS_UPDATED = '2026-12-12';

  // ───────────────────────────────────────────── diagram helpers
  const C = { acc: '#38bdf8', vio: '#8b5cf6', ok: '#22c55e', warn: '#f59e0b', crit: '#ef4444', unk: '#a855f7', mute: '#64748b', pink: '#f472b6' };
  const x = (s) => String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  const marker = (id, col) => `<marker id="${id}" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 z" fill="${col}"/></marker>`;
  const DEFS = `<defs>${marker('ah', 'var(--text3)')}${Object.entries(C).map(([k, v]) => marker('ah-' + k, v)).join('')}
    <linearGradient id="dg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#38bdf8" stop-opacity=".18"/><stop offset="1" stop-color="#8b5cf6" stop-opacity=".12"/></linearGradient></defs>`;
  const svg = (w, h, inner, cap) => `<figure class="diagram"><svg viewBox="0 0 ${w} ${h}" role="img" aria-label="${x(cap || '')}">${DEFS}${inner}</svg>${cap ? `<figcaption>${cap}</figcaption>` : ''}</figure>`;

  /** box(x, y, w, h, title, lines[], color, opts) */
  function box(bx, by, w, h, t, lines = [], col = C.acc, o = {}) {
    const n = lines.length;
    const ty = by + h / 2 - (n * 15) / 2 + 4;
    return `<g class="d-box${o.dashed ? ' dashed' : ''}${o.glow ? ' glow' : ''}" style="--bc:${col}">
      <rect x="${bx}" y="${by}" width="${w}" height="${h}" rx="${o.r ?? 12}"/>
      <rect class="bar" x="${bx}" y="${by + 10}" width="3.5" height="${h - 20}" rx="2"/>
      <text class="t" x="${bx + w / 2}" y="${ty}" text-anchor="middle">${x(t)}</text>
      ${lines.map((l, i) => `<text class="s${o.mono ? ' mono' : ''}" x="${bx + w / 2}" y="${ty + 17 + i * 15}" text-anchor="middle">${x(l)}</text>`).join('')}</g>`;
  }
  /** pill node for state machines */
  function node(cx, cy, w, t, sub, col, dashed) {
    return `<g class="d-node${dashed ? ' dashed' : ''}" style="--bc:${col}"><rect x="${cx - w / 2}" y="${cy - 30}" width="${w}" height="60" rx="30"/>
      <text class="t" x="${cx}" y="${cy - (sub ? 2 : -5)}" text-anchor="middle">${x(t)}</text>${sub ? `<text class="s" x="${cx}" y="${cy + 15}" text-anchor="middle">${x(sub)}</text>` : ''}</g>`;
  }
  /** arrow along a path; o: {col, label, lx, ly, dashed, flow, anchor} */
  function arrow(d, o = {}) {
    const col = o.col ? C[o.col] : 'var(--text3)';
    const m = o.col ? 'ah-' + o.col : 'ah';
    return `<path class="d-arrow${o.dashed ? ' dashed' : ''}${o.flow ? ' flow' : ''}" d="${d}" style="stroke:${col}" marker-end="url(#${m})"/>` +
      (o.label ? `<text class="d-lbl" x="${o.lx}" y="${o.ly}" text-anchor="${o.anchor || 'middle'}">${x(o.label)}</text>` : '');
  }
  const line = (x1, y1, x2, y2, o) => arrow(`M${x1} ${y1} L${x2} ${y2}`, o);
  const label = (lx, ly, t, cls = 'd-lbl', anchor = 'middle') => `<text class="${cls}" x="${lx}" y="${ly}" text-anchor="${anchor}">${x(t)}</text>`;
  const group = (gx, gy, w, h, t) => `<g class="d-group"><rect x="${gx}" y="${gy}" width="${w}" height="${h}" rx="16"/><text x="${gx + 16}" y="${gy + 22}">${x(t)}</text></g>`;
  const dot = (cx, cy, col, r = 9, t = '') => `<circle cx="${cx}" cy="${cy}" r="${r}" fill="${col}" class="d-dot"/>${t ? `<text class="d-dot-t" x="${cx}" y="${cy + 4}" text-anchor="middle">${x(t)}</text>` : ''}`;
  const code = (s) => `<pre class="pre doc-code">${s.replace(/^\n/, '').replace(/[&<>]/g, (ch) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' })[ch])
    .replace(/(#.*)$/gm, '<span class="y-c">$1</span>').replace(/^(\s*-?\s*)([\w.-]+):/gm, '$1<span class="y-k">$2</span>:').replace(/(\$[A-Z0-9_]+\$)/g, '<span class="y-d">$1</span>')}</pre>`;
  const callout = (kind, html) => `<div class="callout ${kind}">${html}</div>`;
  const table = (head, rows) => `<div class="table-wrap"><table class="tbl doc-tbl"><thead><tr>${head.map((h) => `<th>${h}</th>`).join('')}</tr></thead><tbody>${rows.map((r) => `<tr>${r.map((c) => `<td>${c}</td>`).join('')}</tr>`).join('')}</tbody></table></div>`;
  const kbd = (s) => `<code>${x(s)}</code>`;

  // ───────────────────────────────────────────── diagrams
  const dArchitecture = svg(960, 440, `
    ${box(20, 40, 180, 74, 'YAML configuration', ['iann.yaml', 'conf.d/*.yaml'], C.vio)}
    ${box(20, 330, 180, 74, 'Data directory', ['users · sessions · state', 'SSH keys · known hosts'], C.mute)}
    ${box(260, 40, 200, 74, 'Config loader', ['parse → validate → resolve', 'file:line errors'], C.vio)}
    ${line(200, 77, 258, 77, { col: 'vio', flow: true })}
    ${label(229, 66, 'watch')}
    ${group(240, 150, 440, 210, 'ENGINE')}
    ${box(262, 186, 190, 62, 'Scheduler', ['finds due checks'], C.acc)}
    ${box(470, 186, 190, 62, 'Worker pool', ['runs checks in parallel'], C.acc)}
    ${box(262, 272, 190, 62, 'State machine', ['SOFT → HARD, history'], C.acc)}
    ${box(470, 272, 190, 62, 'Event log', ['changes, acks, alerts'], C.acc)}
    ${line(452, 217, 468, 217, { col: 'acc' })}
    ${arrow('M565 248 C565 262 380 258 360 270', { col: 'acc' })}
    ${line(452, 303, 468, 303, { col: 'acc' })}
    ${line(360, 114, 360, 148, { col: 'vio' })}
    ${label(372, 136, 'model', 'd-lbl', 'start')}
    ${arrow('M200 367 C225 367 225 330 238 320', { dashed: true })}
    ${label(212, 392, 'persist', 'd-lbl', 'start')}
    ${box(750, 30, 190, 58, 'Local exec', ['shell / Nagios plugins'], C.ok)}
    ${box(750, 100, 190, 58, 'SSH', ['pooled · TOFU host keys'], C.ok)}
    ${box(750, 170, 190, 58, 'Built-in checks', ['http tcp ping tls dns · k8s API'], C.ok)}
    ${arrow('M660 205 C705 205 705 60 748 59', { col: 'ok', flow: true })}
    ${arrow('M660 210 C710 210 710 129 748 129', { col: 'ok', flow: true })}
    ${arrow('M660 215 C705 215 705 199 748 199', { col: 'ok', flow: true })}
    ${box(750, 276, 190, 58, 'Web UI & API', ['REST + live updates (SSE)'], C.pink)}
    ${box(750, 350, 190, 58, 'Notifier', ['match · roll up · SMTP'], C.warn)}
    ${arrow('M680 300 L748 304', { col: 'pink', flow: true })}
    ${arrow('M680 340 C715 340 715 379 748 379', { col: 'warn', flow: true })}
    ${label(712, 268, 'states', 'd-lbl')}
    ${label(698, 402, 'HARD changes', 'd-lbl')}`,
  'One binary: configuration flows into the engine, workers run checks locally, over SSH or with built-ins, and results stream to the UI and the notifier.');

  const dQuickstart = svg(960, 150, [
    ['1', 'iann init mymon', 'commented starter config', C.vio],
    ['2', 'iann serve', 'prints admin password', C.acc],
    ['3', 'open :8080', 'sign in, set password', C.pink],
    ['4', 'edit conf.d/*.yaml', 'auto-reloads on save', C.ok],
  ].map(([n, t, s, col], i) => `${box(20 + i * 238, 40, 200, 74, t, [s], col, { mono: false })}${dot(20 + i * 238, 40, col, 14, n)}${i < 3 ? line(222 + i * 238, 77, 256 + i * 238, 77, { flow: true }) : ''}`).join(''),
  'From nothing to a running monitor in four steps.');

  const dModel = svg(960, 470, `
    ${box(30, 30, 210, 66, 'Environment', ['prod · staging · test · dev'], C.pink)}
    ${box(30, 200, 210, 66, 'Host', ['name · address · ssh · vars'], C.acc)}
    ${box(30, 370, 210, 66, 'Host group', ['members: ["web-*"]'], C.acc)}
    ${box(375, 200, 210, 66, 'Service', ['what to monitor'], C.ok, { glow: true })}
    ${box(375, 370, 210, 66, 'Service group', ['members: ["*/disk"]'], C.ok)}
    ${box(720, 120, 210, 66, 'Check', ['command + args + timing'], C.vio)}
    ${box(720, 290, 210, 66, 'Command', ['line: … or builtin: …'], C.vio)}
    ${line(135, 198, 135, 98, { col: 'pink' })}${label(145, 155, 'environment:', 'd-lbl', 'start')}
    ${line(135, 268, 135, 368, { col: 'acc' })}${label(145, 322, 'groups: / members:', 'd-lbl', 'start')}
    ${line(373, 226, 242, 226, { col: 'ok' })}${label(307, 216, 'hosts:')}
    ${arrow('M373 250 C320 300 290 380 242 395', { col: 'ok' })}${label(318, 318, 'host_groups:')}
    ${line(480, 268, 480, 368, { col: 'ok' })}${label(490, 322, 'groups:', 'd-lbl', 'start')}
    ${arrow('M587 220 C650 210 660 160 718 155', { col: 'vio' })}${label(650, 178, 'check:')}
    ${arrow('M587 245 C650 260 660 318 718 322', { col: 'vio', dashed: true })}${label(655, 300, 'command: (inline)')}
    ${line(825, 188, 825, 288, { col: 'vio' })}${label(835, 242, 'command:', 'd-lbl', 'start')}
    ${arrow('M440 198 C430 120 330 70 242 62', { col: 'pink', dashed: true })}${label(400, 105, 'environment: (standalone only)')}
    ${label(480, 460, 'A service with no hosts is standalone – e.g. a public website.', 'd-note')}`,
  'How configuration objects relate. Solid arrows are the usual path; dashed ones are alternatives.');

  const dExpansion = svg(960, 330, `
    ${box(20, 30, 250, 110, 'service: http', ['host_groups: [web]', 'check: https'], C.ok, { mono: true })}
    ${['web01/http', 'web02/http', 'web03/http'].map((k, i) => `${box(400, 14 + i * 50, 200, 40, k, [], C.ok, { r: 20 })}${arrow(`M270 85 C330 85 340 ${34 + i * 50} 398 ${34 + i * 50}`, { col: 'ok' })}`).join('')}
    ${box(20, 190, 250, 110, 'service: shop.example.com', ['(no hosts)', 'command: http'], C.ok, { mono: true })}
    ${box(400, 225, 200, 40, 'shop.example.com', [], C.ok, { r: 20 })}${line(270, 245, 398, 245, { col: 'ok' })}
    ${group(660, 20, 280, 290, 'CHECK KEYS')}
    ${label(680, 70, 'host/service', 'd-big', 'start')}${label(680, 90, 'service bound to a host', 'd-note', 'start')}
    ${label(680, 140, 'service', 'd-big', 'start')}${label(680, 160, 'standalone service', 'd-note', 'start')}
    ${label(680, 210, 'host', 'd-big', 'start')}${label(680, 230, 'the host check (host-alive)', 'd-note', 'start')}
    ${label(680, 278, 'Use keys with iann test KEY', 'd-note', 'start')}`,
  'One service definition becomes one check per matching host. Each check has a unique key.');

  const dProfile = svg(960, 345, `
    ${box(20, 110, 210, 80, 'host: web01', ['profiles: [linux]'], C.acc, { mono: true })}
    ${box(20, 225, 210, 80, 'host_group: web', ['profiles: [linux]'], C.acc, { mono: true, dashed: true })}
    ${box(300, 150, 190, 90, 'profile: linux', ['built-in', '11 services'], C.vio, { glow: true })}
    ${arrow('M232 150 C262 150 268 180 298 182', { col: 'acc' })}
    ${arrow('M232 265 C262 265 268 212 298 210', { col: 'acc', dashed: true })}
    ${label(300, 272, 'or every member', 'd-lbl', 'start')}
    ${line(492, 195, 528, 195, { col: 'vio', flow: true })}
    ${group(532, 12, 418, 300, 'CHECKS ON web01')}
    ${[['cpu', C.acc], ['load', C.acc], ['processes', C.acc], ['memory', C.vio], ['swap', C.vio], ['uptime', C.pink],
      ['disk', C.ok], ['inodes', C.ok], ['disk-io', C.ok], ['clock', C.pink], ['systemd', C.pink]]
      .map(([n, col], i) => box(546 + (i % 3) * 133, 48 + Math.floor(i / 3) * 64, 128, 46, 'web01/' + n, [], col, { r: 20 })).join('')}
    ${label(480, 336, 'A service you define yourself for the same host and name wins over the profile\'s.', 'd-note')}`,
  'One line on a host, or on a host group, adds a full set of health checks. They run on the host over SSH.');

  const dOverride = svg(960, 170, `
    ${box(20, 45, 250, 80, 'built-in check: linux-disk', ['warn 80 · crit 90', 'every host with the profile'], C.mute, { mono: true })}
    ${box(355, 45, 250, 80, 'checks: linux-disk', ['your thresholds', 'every host with the profile'], C.vio, { mono: true })}
    ${box(690, 45, 250, 80, 'services: disk, hosts: [db01]', ['your thresholds', 'one host'], C.ok, { mono: true })}
    ${line(272, 85, 353, 85, { col: 'vio' })}${label(312, 74, 'replaced by')}
    ${line(607, 85, 688, 85, { col: 'ok' })}${label(647, 74, 'replaced by')}
    ${label(480, 158, 'Further right wins. To drop a check, make your own profile with include: [linux] and exclude: [...].', 'd-note')}`,
  'Three ways to change a profile check, from broadest to narrowest.');

  const dStateMachine = svg(960, 360, `
    ${node(110, 170, 150, 'OK', 'healthy', C.ok)}
    ${node(470, 170, 190, 'SOFT problem', 'attempt n of max', C.warn, true)}
    ${node(840, 170, 170, 'HARD problem', '🔔 alert sent', C.crit)}
    ${line(186, 170, 373, 170, { col: 'warn', label: 'check fails', lx: 280, ly: 160 })}
    ${line(566, 170, 753, 170, { col: 'crit', label: 'fails max_attempts times', lx: 660, ly: 160 })}
    ${arrow('M440 140 C400 60 540 60 500 138', { col: 'warn' })}${label(538, 100, 'retry every retry_interval', 'd-lbl', 'start')}
    ${arrow('M470 202 C470 260 200 260 120 203', { col: 'ok' })}${label(300, 258, 'passes → back to OK (no alert)')}
    ${arrow('M840 202 C820 330 200 330 100 203', { col: 'ok' })}${label(470, 330, 'recovers → 🔔 RECOVERY alert')}
    ${arrow('M810 140 C780 70 900 70 870 138', { col: 'crit' })}${label(840, 62, 'WARNING ↔ CRITICAL: 🔔 again')}
    ${arrow('M130 140 C250 20 700 20 820 138', { col: 'crit', dashed: true })}${label(470, 22, 'max_attempts: 1 → straight to HARD')}`,
  'SOFT states filter out blips. Only HARD changes send alerts. Acknowledged problems stay quiet until they recover.');

  const tl = [['OK', C.ok, 0], ['OK', C.ok, 1], ['1/3', C.warn, 2], ['2/3', C.warn, 2.35], ['3/3', C.crit, 2.7], ['', C.crit, 3.7], ['OK', C.ok, 4.7]];
  const dTimeline = svg(960, 190, `
    ${line(40, 100, 930, 100, {})}
    ${tl.map(([t, col, pos], i) => { const cx = 70 + pos * 180; return dot(cx, 100, col, 16, t) + (i === 4 ? label(cx, 150, '🔔 PROBLEM', 'd-lbl-b') : '') + (i === 6 ? label(cx, 150, '🔔 RECOVERY', 'd-lbl-b') : '') + (i === 2 ? label(cx, 150, 'SOFT', 'd-lbl') : ''); }).join('')}
    ${label(160, 60, '← interval →')}${label(475, 60, 'retry_interval')}${label(700, 60, '← interval →')}
    ${label(70, 180, 'time →', 'd-note', 'start')}`,
  'A check with max_attempts: 3. Retries come faster while the problem is being confirmed.');

  const dRunOn = svg(960, 360, `
    ${box(20, 145, 170, 66, 'Run a check', ['which command?'], C.mute)}
    ${box(250, 40, 210, 66, 'Network built-in?', ['http tcp ping tls dns ssh'], C.vio)}
    ${box(250, 250, 210, 66, 'Shell / host built-in', ['line: …, disk, load, …'], C.vio)}
    ${arrow('M190 170 C220 170 220 73 248 73', {})}${arrow('M190 186 C220 186 220 283 248 283', {})}
    ${box(760, 40, 180, 66, 'IANN server', ['probes over the network'], C.ok)}
    ${line(460, 73, 758, 73, { col: 'ok', label: 'always', lx: 610, ly: 63 })}
    ${box(520, 250, 170, 66, 'run_on?', ['auto (default)'], C.acc)}
    ${line(460, 283, 518, 283, {})}
    ${box(760, 150, 180, 66, 'IANN server', ['local shell'], C.ok)}
    ${box(760, 270, 180, 66, 'Host over SSH', ['pooled connection'], C.ok)}
    ${arrow('M690 262 C725 262 725 183 758 183', { col: 'ok', label: 'local · or auto & no ssh', lx: 724, ly: 236 })}
    ${line(690, 300, 758, 300, { col: 'ok', label: 'remote · or auto & ssh', lx: 724, ly: 352 })}`,
  'Where a check runs. With run_on: auto, a host that has an ssh: block gets its checks run on it.');

  const lanes = [['Operator', 120], ['IANN', 480], ['Host', 840]];
  const msg = (y, from, to, t, col, dashed) => { const a = lanes[from][1]; const b = lanes[to][1]; return line(a + (b > a ? 6 : -6), y, b + (b > a ? -8 : 8), y, { col, dashed, label: t, lx: (a + b) / 2, ly: y - 8 }); };
  const note = (lx, y, t, col) => `<g class="d-box" style="--bc:${col}"><rect x="${lx - 150}" y="${y - 16}" width="300" height="30" rx="15"/><text class="s" x="${lx}" y="${y + 4}" text-anchor="middle">${x(t)}</text></g>`;
  const dSSH = svg(960, 560, `
    ${lanes.map(([t, lx]) => `${box(lx - 80, 14, 160, 40, t, [], C.acc, { r: 20 })}<line class="d-lane" x1="${lx}" y1="54" x2="${lx}" y2="545"/>`).join('')}
    ${label(30, 92, 'SETUP', 'd-sec', 'start')}
    ${msg(110, 0, 1, 'Install key… (password, once)', 'acc')}
    ${msg(150, 1, 2, 'log in with password, append public key', 'acc')}
    ${msg(190, 2, 1, 'host key', 'acc', true)}
    ${note(480, 230, 'first time: trust & remember (TOFU)', C.ok)}
    ${label(30, 282, 'EVERY CHECK', 'd-sec', 'start')}
    ${msg(300, 1, 2, 'connect with IANN key, run command', 'ok')}
    ${msg(340, 2, 1, 'output + exit code', 'ok', true)}
    ${label(30, 392, 'KEY CHANGED', 'd-sec', 'start')}
    ${msg(410, 2, 1, 'different host key!', 'crit')}
    ${note(480, 448, 'refuse · checks go UNKNOWN (ssh_host_key)', C.crit)}
    ${msg(490, 1, 0, 'banner: approve new key?', 'warn')}
    ${msg(530, 0, 1, 'verify fingerprint → Approve → recheck', 'ok')}`,
  'IANN manages its own SSH identity. You install the key once, and a changed host key always needs a human to approve it.');

  const dMacros = svg(960, 250, `
    ${box(20, 20, 280, 60, 'host: web01', ['address: 10.0.1.11', 'vars: { port: "8443" }'], C.acc, { mono: true })}
    ${box(20, 100, 280, 60, 'service: api', ['args: { path: health }'], C.ok, { mono: true })}
    ${box(20, 180, 280, 50, 'environment', ['prod'], C.pink, { mono: true })}
    <g class="d-box" style="--bc:${C.vio}"><rect x="380" y="70" width="560" height="56" rx="12"/><text class="s mono big" x="660" y="104" text-anchor="middle">curl -fsS https://$HOSTADDRESS$:$PORT$/$PATH$</text></g>
    <g class="d-box glow" style="--bc:${C.ok}"><rect x="380" y="170" width="560" height="56" rx="12"/><text class="s mono big" x="660" y="204" text-anchor="middle">curl -fsS https://10.0.1.11:8443/health</text></g>
    ${arrow('M300 50 C340 50 350 85 378 88', { col: 'acc' })}${arrow('M300 130 C340 130 350 108 378 106', { col: 'ok' })}
    ${line(660, 128, 660, 168, { col: 'ok', label: 'expanded at run time', lx: 735, ly: 152 })}`,
  'Macros are filled in from host fields, host and service vars, and args. Unknown macros are configuration errors.');

  const dNotify = svg(960, 300, `
    ${box(20, 110, 160, 70, 'HARD change', ['or recovery'], C.crit)}
    ${box(220, 110, 170, 70, 'Suppress?', ['ack’d · host down'], C.mute)}
    ${box(430, 110, 180, 70, 'Match subscriptions', ['all criteria AND', 'values OR + globs'], C.vio)}
    ${line(180, 145, 218, 145, { flow: true })}${line(390, 145, 428, 145, { flow: true })}
    ${box(680, 30, 260, 70, '✉ Immediate email', ['rollup: 0s'], C.ok)}
    ${box(680, 190, 260, 70, 'Roll-up buffer → digest', ['rollup: 5m · one email per window'], C.warn)}
    ${arrow('M610 135 C650 135 650 65 678 65', { col: 'ok', flow: true })}${arrow('M610 155 C650 155 650 225 678 225', { col: 'warn', flow: true })}
    ${label(305, 210, 'dropped (logged)', 'd-note')}${arrow('M305 182 L305 196', { dashed: true })}`,
  'Every HARD change goes through suppression, then subscription matching, then immediate delivery or a roll-up digest.');

  const dRollup = svg(960, 170, `
    ${line(40, 80, 930, 80, {})}
    <rect x="120" y="50" width="600" height="60" rx="14" class="d-window"/>${label(420, 40, 'roll-up window (5m) opens at the first alert')}
    ${dot(140, 80, C.crit, 12)}${label(140, 128, 'db01 CRIT', 'd-note')}${dot(300, 80, C.warn, 12)}${label(300, 128, 'web02 WARN', 'd-note')}
    ${dot(460, 80, C.crit, 12)}${label(460, 128, 'web03 CRIT', 'd-note')}${dot(610, 80, C.ok, 12)}${label(610, 128, 'web02 OK', 'd-note')}
    ${box(770, 50, 160, 60, '✉ 1 email', ['2 CRITICAL, 1 RECOVERY'], C.warn)}${line(720, 80, 768, 80, { col: 'warn' })}`,
  'Roll-ups collapse many changes into one digest that shows the latest state of each check.');

  const dReload = svg(960, 240, `
    ${box(20, 85, 170, 66, 'You save a file', ['conf.d/web.yaml'], C.vio)}
    ${box(240, 85, 170, 66, 'Validate', ['every file, every ref'], C.vio)}
    ${line(190, 118, 238, 118, { flow: true })}
    ${box(500, 20, 440, 70, '✓ Valid → swap in new model', ['existing check states & history are kept'], C.ok)}
    ${box(500, 150, 440, 70, '✕ Errors → keep running last good config', ['red banner · file:line · “did you mean…?”'], C.crit)}
    ${arrow('M410 108 C455 108 455 55 498 55', { col: 'ok' })}${arrow('M410 128 C455 128 455 185 498 185', { col: 'crit' })}`,
  'Changes are picked up within a few seconds. A typo never stops monitoring.');

  const dK8sPipeline = svg(960, 400, `
    ${box(20, 150, 170, 80, 'Kubernetes API', ['read-only: list & get', 'one cluster'], C.acc)}
    ${group(230, 40, 300, 340, 'EVERY INTERVAL (1m)')}
    ${box(250, 74, 260, 56, 'Connect', ['/version · /readyz · cert expiry'], C.acc)}
    ${box(250, 152, 260, 56, 'List in parallel', ['nodes · pods · workloads · events…'], C.acc)}
    ${box(250, 230, 260, 56, 'Evaluate', ['reasons · hints · kubectl commands'], C.vio)}
    ${box(250, 308, 260, 56, 'Discover', ['new objects become checks'], C.vio)}
    ${line(190, 190, 248, 180, { col: 'acc', flow: true })}
    ${line(380, 130, 380, 150, { col: 'acc' })}${line(380, 208, 380, 228, { col: 'vio' })}${line(380, 286, 380, 306, { col: 'vio' })}
    ${box(600, 40, 340, 64, 'cluster (host)', ['API reachable, healthy, RBAC, certificates'], C.ok, { mono: true })}
    ${box(600, 120, 340, 64, 'cluster/nodes · capacity · pods', ['cluster/storage · cluster/jobs'], C.ok, { mono: true })}
    ${box(600, 200, 340, 64, 'cluster/node:NAME', ['one per node'], C.ok, { mono: true })}
    ${box(600, 280, 340, 84, 'cluster/deploy:NS/NAME', ['sts: · ds: · cronjob: · svc:', 'one per workload and Service'], C.ok, { mono: true })}
    ${arrow('M510 258 C560 258 560 72 598 72', { col: 'ok' })}
    ${arrow('M510 258 C560 258 560 152 598 152', { col: 'ok' })}
    ${arrow('M510 336 C560 336 560 232 598 232', { col: 'ok' })}
    ${line(510, 330, 598, 322, { col: 'ok' })}
    ${label(780, 388, 'All of them are normal IANN checks: SOFT/HARD, acks, alerts.', 'd-note')}`,
  'One API collection per interval feeds every Kubernetes check. Nothing runs inside the cluster.');

  const dK8sAdd = svg(960, 210, [
    ['kubeconfig context', ['pick from ~/.kube/config', 'EKS · GKE · AKS logins work'], C.acc],
    ['Paste a kubeconfig', ['self-contained only', 'stored 0600 in data/kube'], C.vio],
    ['API URL + token', ['iann k8s rbac creates a', 'read-only service account'], C.pink],
    ['In-cluster / simulated', ['IANN runs as a pod, or', 'a demo cluster for a tour'], C.warn],
  ].map(([t, l, col], i) => `${box(20 + i * 236, 20, 212, 86, t, l, col)}${arrow(`M${126 + i * 236} 108 C${126 + i * 236} 140 480 130 480 150`, { col: Object.keys(C).find((k) => C[k] === col) })}`).join('') +
  `${box(330, 150, 300, 52, 'Test → Add', ['data/kubernetes.yaml · reloads at once'], C.ok, { glow: true })}`,
  'Four ways in, one result: a cluster entry IANN reloads immediately. Test shows what IANN can see before you add it.');

  // ───────────────────────────────────────────── sections
  const ref = (rows) => table(['Field', 'Type', 'Default', 'Meaning'], rows.map(([f, t, d, m]) => [kbd(f), `<span class="dim">${t}</span>`, d ? kbd(d) : '<span class="dim">—</span>', m]));

  const sections = [
    { id: 'overview', title: 'How IANN works', html: `
      <p class="lead">IANN (<b>I Am Not Nagios</b>) is a single Go binary. It reads YAML configuration, schedules checks, runs them on the IANN server, over SSH or with built-in probes, tracks their state the Nagios way, and shows everything live in this UI. When something breaks it emails the people who subscribed.</p>
      ${dArchitecture}
      <div class="doc-grid">
        <div class="doc-card"><b>Checks</b><p>Each check runs on its <code>interval</code>. Results are OK, WARNING, CRITICAL or UNKNOWN, with output and metrics.</p></div>
        <div class="doc-card"><b>State</b><p>Failures are retried before alerting (SOFT → HARD). State and history survive restarts.</p></div>
        <div class="doc-card"><b>Live UI</b><p>Changes are pushed to your browser within a second. You don't need to refresh.</p></div>
        <div class="doc-card"><b>Alerts</b><p>HARD changes are matched against subscriptions, then emailed immediately or as digests.</p></div>
      </div>` },
    { id: 'quickstart', title: 'Quick start', html: `
      ${dQuickstart}
      ${code(`
make build                 # or: go build -o iann ./cmd/iann
./iann init mymon          # starter config + simulated demo hosts
cd mymon && ../iann serve  # first start prints the admin password
`)}
      <p>Or with Docker (amd64 and arm64):</p>
      ${code(`
IMAGE=ghcr.io/rhysmeister/iamnotnagios:latest
mkdir -p conf
docker run --rm --user "$(id -u)" -v "$PWD/conf:/etc/iann" $IMAGE init /etc/iann
docker run -d --name iann -p 8080:8080 -v "$PWD/conf:/etc/iann" -v iann-data:/var/lib/iann $IMAGE
docker logs iann           # first start prints the admin password
`)}
      <p>The starter configuration monitors the IANN machine, a public website and a simulated infrastructure (<code>conf.d/demo.yaml</code>). When you add real hosts, delete <code>demo.yaml</code>. IANN reloads automatically.</p>
      ${callout('tip', '💡 Run <code>iann validate</code> before deploying a change, and <code>iann test host/service</code> to run one check and see exactly what happened.')}` },
    { id: 'states', title: 'States & alerting logic', html: `
      <p>IANN uses the four Nagios states. Plugins report them with their exit code.</p>
      <div class="doc-grid four">
        ${[['OK', 'ok', 0, 'Working as expected'], ['WARNING', 'warn', 1, 'Degraded; needs attention soon'], ['CRITICAL', 'crit', 2, 'Broken now; act immediately'], ['UNKNOWN', 'unk', 3, 'Could not check (bad config, unreachable, plugin error)']]
          .map(([s, c, e, d]) => `<div class="doc-card state" style="--bc:${C[c]}"><span class="pill s-${s}">${s}</span><div class="mono dim small">exit ${e}</div><p>${d}</p></div>`).join('')}
      </div>
      <h3>SOFT and HARD states</h3>
      ${dStateMachine}
      ${dTimeline}
      <p>Severity order for “worst of” roll-ups: <b>CRITICAL &gt; UNKNOWN &gt; WARNING &gt; PENDING &gt; OK</b>. Timeouts count as CRITICAL. Exit codes other than 0–3 count as UNKNOWN and come with a hint.</p>
      ${callout('info', '<b>Acknowledge</b> a problem to show who is handling it. It stops alerting until it recovers. If a <b>host is down</b>, its services are grouped under it and don\'t alert separately.')}` },
    { id: 'config', title: 'Configuration model', html: `
      <p>Configuration is YAML. Put it all in <code>iann.yaml</code>, or split it across files with <code>include: [conf.d/*.yaml]</code>. A directory works too. Lists and maps from all files are merged. The <code>server</code>, <code>defaults</code> and <code>ssh</code> sections may appear in only one file.</p>
      ${dModel}
      ${table(['Object', 'Answers', 'Example'], [
        ['<b>Environment</b>', 'Where does it live?', 'prod, staging, test, dev'],
        ['<b>Host</b>', 'Which machine?', '<code>web01</code> at 10.0.1.11, reachable over SSH'],
        ['<b>Host group</b>', 'Which role?', '<code>web</code>, <code>databases</code>'],
        ['<b>Service</b>', 'What should be watched, and where?', 'disk on every database host; a public website'],
        ['<b>Service group</b>', 'Which function?', '<code>capacity</code>, <code>frontend</code>'],
        ['<b>Check</b>', 'What to run and how often?', '<code>disk</code> with warn 80 / crit 90 every 1m'],
        ['<b>Command</b>', 'How to run it?', 'a Nagios plugin command line, or a builtin'],
        ['<b>Profile</b>', 'What does a typical host need?', '<code>profiles: [linux]</code> on a host or host group adds a set of services'],
      ])}
      <h3>Services expand into checks</h3>
      ${dExpansion}
      <h3>Hot reload</h3>
      ${dReload}` },
    { id: 'example', title: 'Configuration by example', html: `
      ${code(`
environments:
  - { name: prod, description: Production }   # colour picked from the name

hosts:
  - name: db01
    address: 10.0.2.21
    environment: prod
    groups: [databases]
    ssh: { user: iann }        # checks on this host run over SSH
    vars: { db: orders }       # usable as $DB$
    notes_url: https://wiki/runbooks/db

host_groups:
  - name: databases
    members: ["db*"]           # globs; hosts can also list their groups

commands:
  check_pg:
    line: /usr/lib/nagios/plugins/check_pgsql -H $HOSTADDRESS$ -d $DB$
    run_on: local              # run the plugin on the IANN server

checks:
  root-disk:
    command: disk              # builtin: no plugin needed on the host
    args: { path: /, warn: 80, crit: 90 }
    interval: 1m

services:
  - name: disk
    host_groups: [databases]
    check: root-disk
    groups: [capacity]
  - name: postgres
    hosts: [db01]
    command: check_pg
  - name: shop.example.com     # standalone: no hosts
    environment: prod
    command: http
    args: { url: "https://shop.example.com/health", contains: ok, warn_ms: 800 }

service_groups:
  - name: capacity
    members: ["*/disk"]        # "service" or "host/service" globs
`)}
      ${callout('tip', '💡 Settings are applied in this order, later ones winning: <b>defaults</b> → <b>command</b> (timeout, run_on) → <b>check</b> → <b>service</b>. Args from a check are merged with the service\'s args.')}` },
    { id: 'profiles', title: 'Host profiles', html: `
      <p class="lead">A <b>profile</b> is a named bundle of services. Add <code>profiles: [linux]</code> to a host, or to a host group, and the host gets a full set of health checks: CPU, load, memory, swap, disk space, inodes, disk I/O, processes, reboots, clock and failed systemd units.</p>
      ${dProfile}
      ${code(`
hosts:
  - name: web01
    address: 10.0.1.11
    ssh: { user: iann }        # profile checks run on the host over SSH
    profiles: [linux]          # that's all

host_groups:
  - name: databases
    members: ["db*"]
    profiles: [linux]          # every member gets the checks
`)}
      <p>The checks are IANN builtins. Each one runs a short POSIX shell command on the host that only reads <code>/proc</code> and <code>/sys</code> or uses basic tools (<code>df</code>, <code>cat</code>, <code>sleep</code>), and IANN evaluates the result. You don't need to install anything on the host. They work on any Linux distribution, including minimal ones that use busybox (Alpine).</p>
      <h3>What the linux profile checks</h3>
      ${table(['Service', 'Builtin', 'Goes WARNING / CRITICAL when (defaults)'], [
        ['<code>cpu</code>', 'cpu', 'busy ≥ 90% / 98%; iowait ≥ 30%; steal ≥ 20% (VMs). Sampled over 1 s.'],
        ['<code>load</code>', 'load', 'load average per CPU ≥ 1.5, 1.25, 1 / 3, 2.5, 2 (1, 5, 15 min)'],
        ['<code>memory</code>', 'memory', 'used (MemTotal − MemAvailable) ≥ 85% / 95%'],
        ['<code>swap</code>', 'swap', 'swap used ≥ 75% / 90%; WARNING when swapping ≥ 1000 pages/s (the host is short of RAM). OK if there is no swap.'],
        ['<code>disk</code>', 'disk <code>path: all</code>', 'any local filesystem ≥ 80% / 90% used'],
        ['<code>inodes</code>', 'inodes <code>path: all</code>', 'any local filesystem ≥ 80% / 90% of inodes used (a disk can be "full" with space left)'],
        ['<code>disk-io</code>', 'diskio', 'a disk ≥ 80% / 95% busy. Also shows read/write throughput, IO/s and await. Sampled over 1 s.'],
        ['<code>processes</code>', 'procs (no name)', '≥ 10 zombies; ≥ 10 processes blocked in D state (stuck on disk or NFS); threads ≥ 80% / 90% of <code>pid_max</code>'],
        ['<code>uptime</code>', 'uptime', 'WARNING for 10 min after a reboot, so reboots don\'t go unnoticed. Every 5 min.'],
        ['<code>clock</code>', 'clock', 'the host\'s clock is more than 5 s / 30 s off the IANN server\'s. Every 5 min.'],
        ['<code>systemd</code>', 'systemd', 'any failed unit (WARNING). OK on hosts that don\'t run systemd. Every 2 min.'],
      ])}
      <p><code>path: all</code> reads <code>/proc/mounts</code> and checks each local disk filesystem once. It skips kernel and memory filesystems (proc, sysfs, tmpfs…), snaps and images (squashfs), container layers (overlay), FUSE, bind mounts and network filesystems (NFS, CIFS), because a hung file server would make <code>df</code> hang. Add <code>exclude: "/mnt/*,/media/*"</code> to skip more.</p>
      <p>The services join the service group <code>system</code>, and <code>disk</code> and <code>inodes</code> also join <code>capacity</code>. In the UI, each check's <b>How it runs</b> panel shows the profile that created it.</p>
      <h3>Change thresholds</h3>
      ${dOverride}
      ${code(`
checks:
  linux-disk:                  # same name as the built-in: replaces it everywhere
    command: disk
    args: { path: all, warn: 85, crit: 95, exclude: "/mnt/*" }

services:
  - name: disk                 # same name as the profile service: wins on db01 only
    hosts: [db01]
    command: disk
    args: { path: /var/lib/postgresql, warn: 70, crit: 85 }
`)}
      <p>The built-in checks are <code>linux-cpu</code>, <code>linux-load</code>, <code>linux-memory</code>, <code>linux-swap</code>, <code>linux-disk</code>, <code>linux-inodes</code>, <code>linux-disk-io</code>, <code>linux-processes</code>, <code>linux-uptime</code>, <code>linux-clock</code> and <code>linux-systemd</code>. Your definition replaces the built-in one completely, so repeat <code>command:</code> and any args you still want.</p>
      <h3>Your own profiles</h3>
      ${code(`
profiles:
  postgres-server:
    description: Linux basics plus PostgreSQL
    include: [linux]           # start from another profile
    exclude: [systemd]         # drop services by name (globs allowed)
    services:                  # same fields as services[], without hosts
      - { name: postgres, command: procs, args: { name: postgres } }
      - { name: swap, command: swap, args: { warn: 20 } }   # replaces linux's swap

host_groups:
  - { name: databases, members: ["db*"], profiles: [postgres-server] }
`)}
      <p>A profile's own services replace included ones with the same name. Define a profile called <code>linux</code> yourself to replace the built-in one. When a host gets several profiles, the first one to define a service name wins: the host's own <code>profiles</code> first, then those of its host groups in the order the groups are declared. Profile services take the host's environment. They can't list <code>hosts</code>, <code>host_groups</code> or <code>environment</code>.</p>
      ${callout('warn', '⚠ Profile checks run <b>on the host</b>, so the host needs an <code>ssh:</code> block (or <code>ssh.enable_for_all_hosts</code>). Without one they would run on the IANN server and report <i>its</i> CPU and disks. IANN warns about this, except for hosts at 127.0.0.1 / localhost.')}
      ${callout('tip', '💡 <code>iann test web01/disk-io</code> runs one profile check now and shows the exact command it ran on the host.')}` },
    { id: 'macros', title: 'Macros & arguments', html: `
      ${dMacros}
      ${table(['Macro', 'Value'], [
        ['<code>$HOSTNAME$</code> / <code>$HOSTADDRESS$</code>', 'Host name / address (address defaults to the name)'],
        ['<code>$SERVICENAME$</code>, <code>$ENVIRONMENT$</code>, <code>$OBJECTKEY$</code>', 'Service name, environment, check key'],
        ['<code>$ARG1$ … $ARGn$</code>', 'Positional args: <code>args: [80, 90]</code>'],
        ['<code>$NAME$</code>', 'Named args (<code>args: { name: … }</code>), service <code>vars</code>, then host <code>vars</code>'],
        ['<code>$$</code>', 'A literal dollar sign (handy in shell one-liners)'],
      ])}
      <p>Macros are case-insensitive. Arg values can use host macros, e.g. <code>url: https://$HOSTADDRESS$/health</code>. A macro that can't be resolved is reported as an error with the list of macros that are available.</p>` },
    { id: 'execution', title: 'Where checks run', html: `
      ${dRunOn}
      <h3>Built-in checks</h3>
      ${table(['Builtin', 'Runs', 'Args'], [
        ['<code>ping</code>', 'server', 'host, count, warn_rta, crit_rta (ms), warn_loss, crit_loss (%). Falls back to a TCP probe if ping isn\'t permitted.'],
        ['<code>tcp</code>', 'server', 'host, port, warn_ms, crit_ms, send, expect'],
        ['<code>http</code>', 'server', 'url, method, expect_status (e.g. 200-399), contains, warn_ms, crit_ms, insecure, headers, cert_warn_days, cert_crit_days'],
        ['<code>tls</code>', 'server', 'host, port, warn_days, crit_days, server_name'],
        ['<code>dns</code>', 'server', 'name, server, expect (comma-separated IPs)'],
        ['<code>ssh</code>', 'server', 'tests SSH login with IANN\'s credentials'],
        ['<code>dummy</code>', 'server', 'state (OK/WARNING/CRITICAL/UNKNOWN/random), output'],
        ['<code>disk</code>', 'host', 'path (comma-separated, or <code>all</code> for every local filesystem), exclude (globs, with <code>all</code>), warn, crit (% used; 80 / 90)'],
        ['<code>inodes</code>', 'host', 'like disk, for inodes (df -i). Filesystems without an inode limit are skipped.'],
        ['<code>load</code>', 'host', 'warn, crit as "l1,l5,l15"; per_cpu (default true)'],
        ['<code>memory</code>', 'host', 'warn, crit (% used; 85 / 95). Linux and macOS.'],
        ['<code>procs</code>', 'host', 'name, min, max. Without <code>name</code>: totals, with warn, crit (process count, off), zombie_warn/crit (10 / off), blocked_warn/crit (D state, 10 / off), pid_warn/crit (% of pid_max, 80 / 90)'],
        ['<code>cpu</code>', 'host', 'warn, crit (% busy; 90 / 98), iowait_warn/crit (30 / off), steal_warn/crit (20 / off), sample (seconds, 1). Linux.'],
        ['<code>swap</code>', 'host', 'warn, crit (% used; 75 / 90), rate_warn/crit (pages swapped in+out per second; 1000 / off), sample. Linux.'],
        ['<code>diskio</code>', 'host', 'warn, crit (% busy; 80 / 95), await_warn/crit (ms; off), devices (globs; default: whole disks, no loop/dm/ram), sample. Linux.'],
        ['<code>uptime</code>', 'host', 'warn_below (10m), crit_below (off), warn_above (off; e.g. 180d)'],
        ['<code>clock</code>', 'host', 'warn, crit (seconds off the IANN server; 5 / 30). Allows for the SSH round trip. Needs SSH.'],
        ['<code>systemd</code>', 'host', 'warn, crit (failed units; 1 / off), ignore (unit globs). OK when systemd isn\'t running.'],
      ])}
      <p>Shell commands follow the <b>Nagios plugin API</b>: the exit code is the state, the first line of stdout is the status text, and anything after <code>|</code> is performance data (shown as metrics). Existing <code>monitoring-plugins</code> work unchanged.</p>` },
    { id: 'ssh', title: 'SSH & host keys', html: `
      ${dSSH}
      <ol class="doc-steps">
        <li>Give a host an <code>ssh:</code> block (or set <code>ssh.enable_for_all_hosts: true</code>).</li>
        <li>Install IANN's key: <b>SSH &amp; Keys → Install key</b>, or <code>iann ssh-install HOST</code>. You enter the password once; it is never stored.</li>
        <li>Click <b>Test</b>. It checks DNS → TCP → login → command, and tells you exactly which step failed and why.</li>
      </ol>
      ${table(['host_key_policy', 'New host', 'Changed key'], [
        ['<code>tofu</code> (default)', 'trusted automatically', 'blocked until approved in the UI'],
        ['<code>prompt</code>', 'needs approval', 'blocked until approved'],
        ['<code>strict</code>', 'refused', 'refused'],
        ['<code>insecure</code>', 'not verified', 'not verified (labs only)'],
      ])}
      ${callout('warn', '⚠ A changed host key may mean the host was rebuilt, or that someone is intercepting traffic. Compare the fingerprint with <code>ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub</code> on the host before you approve it.')}
      <p>Authentication tries, in order: the host's or global <code>key_file</code>, IANN's own key, ssh-agent keys, and a password from <code>password_env</code>. Connections are pooled and reused.</p>` },
    { id: 'kubernetes', title: 'Kubernetes', html: `
      <p class="lead">IANN monitors Kubernetes clusters through their API, with read-only access. Each cluster becomes a host, and its nodes, Deployments, StatefulSets, DaemonSets, CronJobs and Services become checks. They are discovered automatically and kept in step as the cluster changes. When something breaks, IANN says <b>why</b> (CrashLoopBackOff, OOMKilled, ImagePullBackOff, Unschedulable…) and gives the <code>kubectl</code> command to look closer.</p>
      ${dK8sAdd}
      <h3>Add a cluster</h3>
      <ol class="doc-steps">
        <li><b>Kubernetes → Add cluster</b> (admins), pick a context, click <b>Test connection</b>, then <b>Add cluster</b>. Or from a shell on the IANN server: <code>iann k8s add</code> (interactive) or <code>iann k8s add CONTEXT -env prod</code>.</li>
        <li>No kubeconfig on the IANN server? Run <code>iann k8s rbac | kubectl apply -f -</code> against the cluster. It creates a read-only <code>iann-monitor</code> ServiceAccount; paste the API URL and token it prints into <b>API URL + token</b>.</li>
        <li>Or write it in YAML yourself:</li>
      </ol>
      ${code(`
kubernetes:
  - context: prod-eks              # from ~/.kube/config (or KUBECONFIG)
    environment: prod
  - name: staging                  # several clusters from one kubeconfig
    all_contexts: true
    environment: staging
  - name: shared
    server: https://10.0.0.1:6443  # or: in_cluster: true
    token_env: SHARED_K8S_TOKEN
    ca_file: /etc/iann/shared-ca.crt
    exclude_namespaces: ["kube-*"]
    namespace_environments: { "*-staging": staging, "*": prod }
`)}
      ${callout('tip', '💡 Want to look around first? <b>Add cluster → Simulated demo</b> (or <code>iann k8s add -simulate</code>) adds a realistic EKS-like cluster with a few things going wrong, and no cluster needed.')}
      <h3>How it works</h3>
      ${dK8sPipeline}
      ${table(['Check', 'Goes WARNING / CRITICAL when'], [
        ['<code>cluster</code> (host)', 'API unreachable or failing <code>/readyz</code>; credentials rejected (<b>k8s_auth</b>); required RBAC missing (<b>k8s_forbidden</b>); API or client certificate expires within <code>cert_warn_days</code>'],
        ['<code>cluster/nodes</code>', 'a node is NotReady, or under memory, disk or PID pressure'],
        ['<code>cluster/capacity</code>', 'CPU, memory or pod <i>requests</i> pass <code>capacity_warn</code> / <code>capacity_crit</code>: new pods would not schedule'],
        ['<code>cluster/pods</code>', 'pods outside monitored workloads fail, or stay Pending longer than <code>pending_after</code>'],
        ['<code>cluster/storage</code> · <code>cluster/jobs</code>', 'a PersistentVolumeClaim is not bound; a Job failed'],
        ['<code>node:NAME</code>', 'not Ready, pressure, cordoned, or CPU/memory usage past <code>node_usage_warn/crit</code> (needs metrics-server)'],
        ['<code>deploy: sts: ds:</code>', 'fewer ready replicas than wanted (WARNING if some are up, CRITICAL if none); a rollout is stuck; restarts ≥ <code>restarts_warn</code> within <code>restart_window</code>'],
        ['<code>cronjob:</code>', 'the last run failed, or it missed its schedule'],
        ['<code>svc:</code>', 'no ready endpoints (no running pod matches the selector), or a LoadBalancer with no address'],
      ])}
      <p>Kubernetes checks are <b>passive</b>: the cluster is collected once per <code>interval</code> (default <code>1m</code>) and every check is updated from that one collection. They follow the usual SOFT → HARD logic with <code>max_attempts: 2</code> by default, and while any of them is SOFT the next collection comes at the retry interval. When a workload is deleted its check disappears; if it was in a problem state at the time, that is recorded in <b>Events</b>.</p>
      <p>Objects are placed in an environment with <code>namespace_environments</code> (globs, first match wins, falling back to the cluster's <code>environment</code>), so users limited to an environment see only their namespaces. Subscriptions can match <code>namespaces</code> too. Checks join the groups <code>kubernetes</code>, <code>k8s-nodes</code>, <code>k8s-workloads</code>, <code>k8s-cronjobs</code> and <code>k8s-services</code>.</p>
      ${callout('info', '<b>Security.</b> IANN only reads: <code>get</code>, <code>list</code> on nodes, namespaces, pods, services, endpointslices, workloads, jobs, PVCs, events and metrics. It never reads Secrets or ConfigMaps. A <i>pasted</i> kubeconfig must be self-contained: exec plugins, file paths and auth-providers are refused, so the web UI can never make the server run a command or read a file. Contexts from the server\'s own kubeconfig may use exec plugins such as <code>aws eks get-token</code>, <code>gke-gcloud-auth-plugin</code> or <code>kubelogin</code>.')}` },
    { id: 'notifications', title: 'Notifications & roll-ups', html: `
      ${dNotify}
      ${dRollup}
      ${code(`
notifications:
  default_rollup: 5m
  smtp:
    host: smtp.example.com
    port: 587
    tls: starttls              # starttls | tls | none
    username: iann@example.com
    password_env: IANN_SMTP_PASSWORD
    from: "IANN <iann@example.com>"
  subscriptions:
    - name: prod-oncall
      to: [oncall@example.com]
      environments: [prod]
      states: [CRITICAL, RECOVERY]
      rollup: 0s               # page immediately
    - name: db-team
      to: [dba@example.com]
      host_groups: [databases]
      services: ["postgres*", "*/disk"]
      rollup: 15m
`)}
      <p>Match criteria: <code>environments</code>, <code>hosts</code>, <code>host_groups</code>, <code>services</code>, <code>service_groups</code>, <code>namespaces</code> (Kubernetes), <code>states</code> (WARNING, CRITICAL, UNKNOWN, RECOVERY). Every user can also manage their own subscriptions under <b>Notifications</b>. These go to their profile email and are limited to the environments they can see.</p>
      ${callout('info', 'Every delivery attempt is written to the <b>Events</b> log, including failures with the SMTP error, so you can always see why an email didn\'t arrive.')}` },
    { id: 'users', title: 'Users & permissions', html: `
      ${table(['Permission', 'viewer', 'operator', 'admin'], [
        ['View dashboards, hosts, services, events', '✓', '✓', '✓'],
        ['Manage own profile & subscriptions', '✓', '✓', '✓'],
        ['Acknowledge, recheck, run checks now', '', '✓', '✓'],
        ['Test SSH connections, view configuration', '', '✓', '✓'],
        ['Approve host keys, install SSH keys', '', '', '✓'],
        ['Reload config, send test email, manage users', '', '', '✓'],
        ['Add, test and remove Kubernetes clusters', '', '', '✓'],
      ].map((r) => r.map((c, i) => (i && c ? `<span style="color:var(--ok);font-weight:800">${c}</span>` : c))))}
      <p>Users can be limited to <b>environments</b>. They then see only those hosts, services, events and groups. Admins always see everything.</p>
      <p><b>Security:</b> passwords are hashed with bcrypt (cost 12). Sessions use random tokens in HttpOnly, SameSite=Strict cookies, and only hashes are stored. Changes require a CSRF header. Failed logins are rate-limited, a strict Content-Security-Policy is applied, and generated passwords must be changed at first login.</p>
      ${code(`
iann user add alice -role operator -email alice@example.com -env prod,staging
iann user passwd alice
iann user list
`)}` },
    { id: 'troubleshooting', title: 'Troubleshooting', html: `
      <p>Every failed check is classified. The error kind appears as a red tag next to the check, with a hint about what to do.</p>
      ${table(['Error kind', 'Meaning', 'Usual fix'], [
        ['<span class="tag err">command_not_found</span>', 'Exit 127: the binary doesn\'t exist on the target', 'Install the plugin or fix the path'],
        ['<span class="tag err">permission_denied</span>', 'Exit 126: not executable', '<code>chmod +x</code> the plugin'],
        ['<span class="tag err">timeout</span>', 'Didn\'t finish within <code>timeout</code>', 'Raise the timeout or find out why it\'s slow'],
        ['<span class="tag err">ssh_auth</span>', 'Key not accepted', 'Install IANN\'s key, check the user'],
        ['<span class="tag err">ssh_host_key</span>', 'Host key unknown or changed', 'Verify, then approve under SSH &amp; Keys'],
        ['<span class="tag err">ssh_connect</span>', 'Refused, DNS failure or timeout reaching sshd', 'Check the address, port, firewall, sshd'],
        ['<span class="tag err">network</span>', 'Built-in probe couldn\'t connect', 'Check DNS, the port, the TLS certificate'],
        ['<span class="tag err">bad_output</span>', 'Plugin printed nothing', 'Plugins must print a status line'],
        ['<span class="tag err">config</span>', 'Invalid argument or key file', 'Fix the configuration'],
        ['<span class="tag err">k8s_auth</span>', 'The cluster rejected IANN\'s credentials, or an exec plugin failed', 'Renew the token or log in again (e.g. <code>aws sso login</code>)'],
        ['<span class="tag err">k8s_forbidden</span>', 'RBAC doesn\'t allow IANN to list something', '<code>iann k8s rbac | kubectl apply -f -</code>'],
        ['<span class="tag err">k8s_api</span>', 'The API server answered with an error or isn\'t ready', 'Check the control plane; the output has the API\'s message'],
        ['<span class="tag err">k8s_workload</span>', 'A pod or workload is failing (the reason is shown)', 'Run the <code>kubectl</code> command next to it'],
      ])}
      <div class="doc-grid">
        <div class="doc-card"><b>iann test KEY</b><p>Runs one check now and prints the output, the exact command, where it ran, the exit code, stderr and a hint.</p></div>
        <div class="doc-card"><b>Run now &amp; show output</b><p>The same thing from a check's page in the UI.</p></div>
        <div class="doc-card"><b>iann validate</b><p>Lists every configuration problem with file:line and suggestions.</p></div>
        <div class="doc-card"><b>Defined at</b><p>Every check links to the YAML line that created it.</p></div>
      </div>` },
    { id: 'reference', title: 'Configuration reference', html: `
      <h3>server</h3>${ref([['listen', 'string', ':8080', 'Address for the web UI'], ['data_dir', 'path', './data', 'State, users and keys (relative to the config file)'], ['title', 'string', 'IANN', 'UI and email title'], ['base_url', 'url', '', 'Used for links in emails'], ['tls_cert / tls_key', 'path', '', 'Serve HTTPS directly'], ['workers', 'int', '32', 'Checks run in parallel'], ['session_ttl', 'duration', '12h', 'Login session lifetime']])}
      <h3>defaults</h3>${ref([['interval', 'duration', '60s', 'Normal check interval'], ['retry_interval', 'duration', '15s', 'Interval while SOFT'], ['max_attempts', 'int', '3', 'Failures before HARD'], ['timeout', 'duration', '30s', 'Per-check timeout'], ['environment', 'string', 'prod (starter) / default', 'For objects that don\'t name one'], ['host_check', 'string', 'host-alive', 'Check for hosts; "none" disables it']])}
      <h3>ssh</h3>${ref([['user', 'string', 'iann', 'Default SSH user'], ['port', 'int', '22', ''], ['key_file', 'path', '', 'Extra private key'], ['password_env', 'string', '', 'Env var holding a password'], ['use_agent', 'bool', 'true', 'Use ssh-agent keys'], ['host_key_policy', 'enum', 'tofu', 'tofu | prompt | strict | insecure'], ['enable_for_all_hosts', 'bool', 'false', 'Treat every host as SSH-enabled'], ['connect_timeout', 'duration', '10s', '']])}
      <h3>hosts[]</h3>${ref([['name', 'string', '', 'Unique; letters, digits, . _ - (no /)'], ['address', 'string', 'name', 'IP or DNS name'], ['environment', 'string', 'defaults', ''], ['groups', 'list', '', 'Host groups (created if undeclared)'], ['check', 'string', 'host-alive', 'Check/command, or "none"'], ['ssh', 'map', '', 'enabled, user, port, key_file, password_env'], ['profiles', 'list', '', 'Service bundles to add, e.g. [linux]'], ['vars', 'map', '', 'Custom macros'], ['tags, description, notes, notes_url', '', '', 'Shown in the UI; notes_url becomes a Runbook button']])}
      <h3>services[]</h3>${ref([['name', 'string', '', 'Unique per host'], ['hosts / host_groups', 'list', '', 'Where it runs (globs allowed). Neither = standalone'], ['check | command', 'string', '', 'Reference a check, or a command directly'], ['args', 'list|map', '', 'Merged over the check\'s args'], ['environment', 'string', '', 'Standalone services only'], ['interval, retry_interval, max_attempts, timeout, run_on', '', '', 'Override the check/defaults'], ['groups', 'list', '', 'Service groups'], ['vars, description, notes, notes_url', '', '', '']])}
      <h3>commands.NAME / checks.NAME</h3>${ref([['line', 'string', '', 'Command: shell line with macros'], ['builtin', 'string', '', 'Command: one of the built-ins'], ['run_on', 'enum', 'auto', 'auto | local | remote'], ['command', 'string', '', 'Check: command to use'], ['args, interval, retry_interval, max_attempts, timeout, description', '', '', 'Check: reusable settings']])}
      <h3>kubernetes[]</h3>${ref([['name', 'string', 'context name', 'Host name for the cluster'], ['context / kubeconfig', 'string', 'current context', 'Which kubeconfig context (KUBECONFIG or ~/.kube/config)'], ['all_contexts', 'bool', 'false', 'One cluster per context in the kubeconfig'], ['in_cluster', 'bool', 'false', 'Use the pod\'s service account'], ['server, token_env | token_file, ca_file, insecure', '', '', 'Direct API access without a kubeconfig'], ['environment', 'string', 'defaults', ''], ['namespace_environments', 'map', '', 'Namespace glob → environment'], ['namespaces / exclude_namespaces', 'list', 'all', 'Namespace globs'], ['workloads, node_checks, service_checks', 'bool', 'true', 'Create per-object checks'], ['interval, max_attempts', '', '1m, 2', ''], ['groups, description, notes_url', '', '', ''], ['simulate', 'bool', 'false', 'A fake cluster for demos']])}
      <h3>kubernetes[].thresholds</h3>${ref([['restarts_warn / restart_window', 'int / duration', '3 / 1h', 'Restarts that make a workload WARNING'], ['pending_after', 'duration', '5m', 'How long a pod may stay Pending'], ['capacity_warn / capacity_crit', '%', '85 / 95', 'Cluster requests vs. allocatable'], ['node_usage_warn / node_usage_crit', '%', '90 / 97', 'Node CPU/memory usage (metrics-server)'], ['cert_warn_days', 'int', '14', 'API server / client certificate expiry']])}
      <h3>host_groups[] / service_groups[]</h3>${ref([['name', 'string', '', ''], ['description', 'string', '', ''], ['members', 'list', '', 'Host globs / "service" or "host/service" globs'], ['profiles', 'list', '', 'Host groups only: profiles applied to every member']])}
      <h3>profiles.NAME</h3>${ref([['description', 'string', '', ''], ['include', 'list', '', 'Profiles to start from'], ['exclude', 'list', '', 'Service names to drop (globs)'], ['services', 'list', '', 'Like services[], without hosts, host_groups or environment']])}
      <p>Built in: <code>linux</code>. A profile you define with the same name replaces it.</p>
      <p>Durations accept <code>30s</code>, <code>5m</code>, <code>1h30m</code> or a bare number of seconds. Unknown fields are errors, with a suggestion for what you probably meant.</p>` },
    { id: 'cli', title: 'CLI reference', html: `
      ${table(['Command', 'Does'], [
        ['<code>iann init [dir]</code>', 'Write a commented starter configuration (never overwrites)'],
        ['<code>iann serve [-listen addr]</code>', 'Run the monitor and web UI (the default command)'],
        ['<code>iann validate</code>', 'Check configuration; exit 1 on errors'],
        ['<code>iann test KEY</code>', 'Run one check now and explain the result'],
        ['<code>iann list</code>', 'List every check, its environment and where it runs'],
        ['<code>iann user add|passwd|list</code>', 'Manage users offline'],
        ['<code>iann ssh-key</code>', 'Print IANN\'s public key'],
        ['<code>iann ssh-install HOST [-user U]</code>', 'Install the key using a one-time password'],
        ['<code>iann k8s contexts</code>', 'List kubeconfig contexts and whether each is monitored'],
        ['<code>iann k8s add [CONTEXT] [-env E] [-name N] [-all] [-simulate]</code>', 'Add a cluster (interactive picker without arguments)'],
        ['<code>iann k8s test NAME|CONTEXT [-v]</code>', 'Connect, check permissions and show what IANN would report'],
        ['<code>iann k8s list</code> / <code>remove NAME</code>', 'Clusters added by the UI or CLI'],
        ['<code>iann k8s rbac [-namespace NS] [-kubeconfig]</code>', 'Print the read-only RBAC manifest (and a token script)'],
      ])}
      <p>Config path: <code>-c</code>, <code>$IANN_CONFIG</code>, <code>./iann.yaml</code>, then <code>/etc/iann/iann.yaml</code>. Environment overrides: <code>IANN_DATA_DIR</code>, <code>IANN_ADMIN_PASSWORD</code> (first start only).</p>` },
  ];

  window.IANN_DOCS = { sections, updated: DOCS_UPDATED };
})();
