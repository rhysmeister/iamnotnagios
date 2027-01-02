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
 * variables so they follow the current theme.
 */
'use strict';

(function () {
  const DOCS_UPDATED = '2027-01-02';

  // ───────────────────────────────────────────── diagram helpers
  const C = { acc: 'var(--accent)', vio: 'var(--accent2)', ok: 'var(--ok)', warn: 'var(--warn)', crit: 'var(--crit)', unk: 'var(--unk)', mute: 'var(--pend)', pink: 'var(--pink)' };
  const x = (s) => String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  const marker = (id, col) => `<marker id="${id}" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 z" fill="${col}"/></marker>`;
  const DEFS = `<defs>${marker('ah', 'var(--text3)')}${Object.entries(C).map(([k, v]) => marker('ah-' + k, v)).join('')}
    <linearGradient id="dg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" style="stop-color:var(--accent)" stop-opacity=".18"/><stop offset="1" style="stop-color:var(--accent2)" stop-opacity=".12"/></linearGradient></defs>`;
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
  const css = (s) => `<pre class="pre doc-code">${x(s.replace(/^\n/, '')).replace(/(\/\*.*?\*\/)/g, '<span class="y-c">$1</span>').replace(/(--[\w-]+|color-scheme)(?=:)/g, '<span class="y-k">$1</span>')}</pre>`;
  const callout = (kind, html) => `<div class="callout ${kind}">${html}</div>`;
  const table = (head, rows) => `<div class="table-wrap"><table class="tbl doc-tbl"><thead><tr>${head.map((h) => `<th>${h}</th>`).join('')}</tr></thead><tbody>${rows.map((r) => `<tr>${r.map((c) => `<td>${c}</td>`).join('')}</tr>`).join('')}</tbody></table></div>`;
  const kbd = (s) => `<code>${x(s)}</code>`;

  // ───────────────────────────────────────────── diagrams
  const dArchitecture = svg(960, 440, `
    ${box(20, 40, 180, 74, 'YAML configuration', ['iann.yaml', 'conf.d/*.yaml'], C.vio)}
    ${box(20, 320, 180, 90, 'Data directory', ['users · tokens · state', 'history · downtimes · audit', 'SSH keys · known hosts'], C.mute)}
    ${box(260, 40, 200, 74, 'Config loader', ['parse → validate → resolve', 'file:line errors'], C.vio)}
    ${line(200, 77, 258, 77, { col: 'vio', flow: true })}
    ${label(229, 66, 'watch')}
    ${group(240, 150, 440, 210, 'ENGINE')}
    ${box(262, 186, 190, 62, 'Scheduler', ['finds due checks'], C.acc)}
    ${box(470, 186, 190, 62, 'Worker pool', ['runs checks in parallel'], C.acc)}
    ${box(262, 272, 190, 62, 'State machine', ['SOFT → HARD, history'], C.acc)}
    ${box(470, 272, 190, 62, 'Event log', ['changes, acks, alerts', 'kept in data/history'], C.acc)}
    ${line(452, 217, 468, 217, { col: 'acc' })}
    ${arrow('M565 248 C565 262 380 258 360 270', { col: 'acc' })}
    ${line(452, 303, 468, 303, { col: 'acc' })}
    ${line(360, 114, 360, 148, { col: 'vio' })}
    ${label(372, 136, 'model', 'd-lbl', 'start')}
    ${arrow('M200 367 C225 367 225 330 238 320', { dashed: true })}
    ${label(212, 392, 'persist', 'd-lbl', 'start')}
    ${box(750, 30, 190, 58, 'Local exec', ['shell / Nagios plugins'], C.ok)}
    ${box(750, 100, 190, 58, 'Connections', ['ssh · docker · kubectl · winrm'], C.ok)}
    ${box(750, 170, 190, 58, 'Built-in checks', ['http tcp ping tls dns · k8s API'], C.ok)}
    ${arrow('M660 205 C705 205 705 60 748 59', { col: 'ok', flow: true })}
    ${arrow('M660 210 C710 210 710 129 748 129', { col: 'ok', flow: true })}
    ${arrow('M660 215 C705 215 705 199 748 199', { col: 'ok', flow: true })}
    ${box(750, 262, 190, 74, 'Web UI & API', ['REST + live updates (SSE)', 'passive results in', '/metrics out'], C.pink)}
    ${box(750, 350, 190, 74, 'Notifier', ['email · webhooks · roll-up', 'repeats · escalation', 'time periods'], C.warn)}
    ${arrow('M680 300 L748 304', { col: 'pink', flow: true })}
    ${arrow('M680 340 C715 340 715 379 748 379', { col: 'warn', flow: true })}
    ${label(712, 290, 'states', 'd-lbl')}
    ${label(698, 402, 'HARD changes', 'd-lbl')}`,
  'One binary: configuration flows into the engine, workers run checks locally, through a host\'s connection (SSH, Docker, kubectl, WinRM) or with built-ins, and results stream to the UI and the notifier.');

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
  'SOFT states filter out blips. Only HARD changes send alerts. Acknowledged problems stay quiet until they recover or the acknowledgement ends.');

  const tl = [['OK', C.ok, 0], ['OK', C.ok, 1], ['1/3', C.warn, 2], ['2/3', C.warn, 2.35], ['3/3', C.crit, 2.7], ['', C.crit, 3.7], ['OK', C.ok, 4.7]];
  const dTimeline = svg(960, 190, `
    ${line(40, 100, 930, 100, {})}
    ${tl.map(([t, col, pos], i) => { const cx = 70 + pos * 180; return dot(cx, 100, col, 16, t) + (i === 4 ? label(cx, 150, '🔔 PROBLEM', 'd-lbl-b') : '') + (i === 6 ? label(cx, 150, '🔔 RECOVERY', 'd-lbl-b') : '') + (i === 2 ? label(cx, 150, 'SOFT', 'd-lbl') : ''); }).join('')}
    ${label(160, 60, '← interval →')}${label(475, 60, 'retry_interval')}${label(700, 60, '← interval →')}
    ${label(70, 180, 'time →', 'd-note', 'start')}`,
  'A check with max_attempts: 3. Retries come faster while the problem is being confirmed.');

  const dRunOn = svg(960, 360, `
    ${box(20, 145, 170, 66, 'Run a check', ['which command?'], C.mute)}
    ${box(250, 40, 210, 66, 'Network built-in?', ['http tcp ping tls dns connection'], C.vio)}
    ${box(250, 250, 210, 66, 'Shell / host built-in', ['line: …, disk, load, …'], C.vio)}
    ${arrow('M190 170 C220 170 220 73 248 73', {})}${arrow('M190 186 C220 186 220 283 248 283', {})}
    ${box(760, 40, 180, 66, 'IANN server', ['probes over the network'], C.ok)}
    ${line(460, 73, 758, 73, { col: 'ok', label: 'always', lx: 610, ly: 63 })}
    ${box(520, 250, 170, 66, 'run_on?', ['auto (default)'], C.acc)}
    ${line(460, 283, 518, 283, {})}
    ${box(760, 150, 180, 66, 'IANN server', ['local shell'], C.ok)}
    ${box(760, 270, 180, 66, 'The host', ['through its connection'], C.ok)}
    ${arrow('M690 262 C725 262 725 183 758 183', { col: 'ok', label: 'local · or auto & no connection', lx: 724, ly: 236 })}
    ${line(690, 300, 758, 300, { col: 'ok', label: 'remote · or auto & a connection', lx: 724, ly: 352 })}`,
  'Where a check runs. With run_on: auto, a host that has a connection (ssh, docker, kubectl or winrm) gets its checks run on it.');

  const dConn = svg(960, 470, `
    ${box(20, 175, 200, 96, 'IANN', ['checks · Test · Diagnose', 'one connection per host'], C.acc, { glow: true })}
    ${box(330, 20, 250, 70, 'connection: ssh', ['user@host:22 · pooled sessions'], C.ok)}
    ${box(330, 108, 250, 70, 'connection: docker', ['Docker Engine API on its socket'], C.ok)}
    ${box(330, 196, 250, 70, 'connection: kubectl', ['kubectl exec on the IANN server'], C.ok)}
    ${box(330, 284, 250, 70, 'connection: winrm', ['WS-Man · NTLM or Basic · 5985/5986'], C.vio)}
    ${box(330, 372, 250, 70, 'connection: local', ['nothing set (the default)'], C.mute, { dashed: true })}
    ${arrow('M220 205 C275 205 275 55 328 55', { col: 'ok', flow: true })}
    ${arrow('M220 214 C280 214 280 143 328 143', { col: 'ok', flow: true })}
    ${line(220, 228, 328, 230, { col: 'ok', flow: true })}
    ${arrow('M220 242 C280 242 280 319 328 319', { col: 'vio', flow: true })}
    ${arrow('M220 252 C270 252 270 407 328 407', { dashed: true })}
    ${box(690, 20, 250, 70, 'Linux / Unix host', ['/bin/sh · linux builtins'], C.ok)}
    ${box(690, 108, 250, 70, 'Container', ['/bin/sh in the container'], C.ok)}
    ${box(690, 196, 250, 70, 'Pod (container)', ['/bin/sh in the pod'], C.ok)}
    ${box(690, 284, 250, 70, 'Windows host', ['PowerShell · win_* builtins'], C.vio)}
    ${box(690, 372, 250, 70, 'The IANN server', ['its own shell'], C.mute, { dashed: true })}
    ${line(580, 55, 688, 55, { col: 'ok' })}${line(580, 143, 688, 143, { col: 'ok' })}${line(580, 231, 688, 231, { col: 'ok' })}
    ${line(580, 319, 688, 319, { col: 'vio' })}${line(580, 407, 688, 407, { dashed: true })}`,
  'A host\'s connection decides how IANN reaches it. A block (ssh:, docker:, kubectl:, winrm:) implies its type; defaults.connection covers hosts with none.');

  const dVia = svg(960, 320, `
    ${box(20, 115, 180, 90, 'IANN', ['SSH connection pool', 'SOCKS5 proxy (kubectl)'], C.acc, { glow: true })}
    ${box(350, 115, 210, 90, 'Jump host (via)', ['sshd · TCP forwarding', 'IANN\'s key · its host key'], C.vio)}
    ${line(200, 160, 348, 160, { col: 'vio', flow: true, label: 'one SSH connection', lx: 274, ly: 150 })}
    ${box(680, 20, 260, 76, 'Host (ssh.via)', ['IANN logs in to it through the', 'tunnel · its own host key'], C.ok)}
    ${box(680, 122, 260, 76, 'Docker API (docker.via)', ['/var/run/docker.sock', 'on the jump host'], C.ok)}
    ${box(680, 224, 260, 76, 'API server (kubectl.via)', ['TLS from kubectl to the server', 'kubeconfig stays on IANN'], C.ok)}
    ${arrow('M560 140 C620 140 620 58 678 58', { col: 'ok', flow: true })}
    ${line(560, 160, 678, 160, { col: 'ok', flow: true })}
    ${arrow('M560 180 C620 180 620 262 678 262', { col: 'ok', flow: true })}`,
  'With via, IANN keeps one SSH connection to the jump host and opens each host, Docker socket or API server from there. Names and addresses are looked up on the jump host.');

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
    ${box(10, 115, 140, 70, 'HARD change', ['or recovery'], C.crit)}
    ${box(180, 98, 150, 104, 'Suppress?', ['ack’d · downtime', 'flapping · host down', 'unreachable · dependency', 'unnotified recovery'], C.mute)}
    ${box(360, 108, 170, 84, 'Match subscriptions', ['all criteria AND', 'values OR + globs', 'period: only inside it'], C.vio)}
    ${line(150, 150, 178, 150, { flow: true })}${line(330, 150, 358, 150, { flow: true })}
    ${box(570, 35, 170, 70, 'Immediately', ['rollup: 0s'], C.ok)}
    ${box(570, 195, 170, 70, 'Roll-up digest', ['rollup: 5m · one per window'], C.warn)}
    ${arrow('M530 140 C552 140 552 70 568 70', { col: 'ok', flow: true })}${arrow('M530 160 C552 160 552 230 568 230', { col: 'warn', flow: true })}
    ${box(790, 35, 160, 70, '✉ Email', ['to: [addresses]'], C.acc)}
    ${box(790, 160, 160, 105, '⚡ Webhooks', ['webhooks: [names]', 'Slack · Teams · Discord', 'Google Chat · Mattermost', 'any JSON API'], C.pink)}
    ${line(740, 70, 788, 70, { col: 'acc' })}${arrow('M740 80 C765 80 765 200 788 200', { col: 'pink' })}
    ${arrow('M740 220 C765 220 765 85 788 85', { col: 'acc' })}${line(740, 230, 788, 230, { col: 'pink' })}
    ${label(255, 222, 'not notified: the event', 'd-note')}${label(255, 238, 'shows the reason', 'd-note')}${arrow('M255 203 L255 209', { dashed: true })}`,
  'Every HARD change goes through suppression and subscription matching (and the subscription\'s time period), then is sent at once or rolled up, by email and to webhooks. Repeats and escalation follow problems nobody has acknowledged.');

  const dRollup = svg(960, 170, `
    ${line(40, 80, 930, 80, {})}
    <rect x="120" y="50" width="600" height="60" rx="14" class="d-window"/>${label(420, 40, 'roll-up window (5m) opens at the first alert')}
    ${dot(140, 80, C.crit, 12)}${label(140, 128, 'db01 CRIT', 'd-note')}${dot(300, 80, C.warn, 12)}${label(300, 128, 'web02 WARN', 'd-note')}
    ${dot(460, 80, C.crit, 12)}${label(460, 128, 'web03 CRIT', 'd-note')}${dot(610, 80, C.ok, 12)}${label(610, 128, 'web02 OK', 'd-note')}
    ${box(770, 50, 160, 60, '1 digest', ['2 CRITICAL, 1 RECOVERY'], C.warn)}${line(720, 80, 768, 80, { col: 'warn' })}`,
  'Roll-ups collapse many changes into one digest that shows the latest state of each check.');

  const dDowntime = svg(960, 210, `
    <path class="d-arrow" d="M30 92 L650 92" style="stroke:var(--text3)"/>
    <rect x="180" y="58" width="470" height="68" rx="14" class="d-window"/>${label(415, 46, 'downtime patch-tuesday · tue 22:00 → 02:00')}
    ${dot(90, 92, C.crit, 11)}${label(90, 146, 'db01 CRITICAL', 'd-note')}${label(90, 162, 'notified', 'd-note')}
    ${dot(260, 92, C.crit, 11)}${label(260, 146, 'web01 CRITICAL', 'd-note')}${label(260, 162, 'not notified', 'd-note')}
    ${dot(400, 92, C.warn, 11)}${label(400, 146, 'web02 WARNING', 'd-note')}${label(400, 162, 'not notified', 'd-note')}
    ${dot(540, 92, C.ok, 11)}${label(540, 146, 'web02 OK', 'd-note')}${label(540, 162, 'not notified', 'd-note')}
    ${box(700, 58, 220, 68, 'Downtime ends', ['web01 still CRITICAL → notified'], C.crit)}${line(650, 92, 698, 92, { col: 'crit' })}
    ${line(180, 130, 180, 176, { dashed: true })}${label(180, 194, 'DOWNTIME STARTED', 'd-note')}${line(650, 130, 650, 176, { dashed: true })}${label(650, 194, 'DOWNTIME ENDED', 'd-note')}`,
  'Problems in a downtime are checked and shown, but not notified. A problem still there when it ends is notified then. db01 is not covered, so it alerts as usual. Subscriptions that list DOWNTIME also hear when it starts and ends.');

  const dEscalate = svg(960, 200, `
    <path class="d-arrow" d="M40 80 L900 80" style="stroke:var(--text3)"/>
    ${label(60, 112, '0', 'd-note')}${label(300, 112, '30m', 'd-note')}${label(540, 112, '1h', 'd-note')}${label(860, 112, '2h', 'd-note')}
    ${dot(60, 80, C.crit, 11)}${label(40, 50, 'CRITICAL → oncall (pagerduty)', 'd-lbl', 'start')}
    ${dot(300, 80, C.warn, 11)}${label(300, 50, 'tier 1 → team lead')}
    ${dot(540, 80, C.crit, 8)}${label(540, 50, 'repeat #2 → oncall + team lead', 'd-note')}
    ${dot(860, 80, C.vio, 11)}${label(860, 50, 'tier 2 → ops managers')}
    ${box(250, 136, 460, 50, 'Acknowledged or recovered?', ['no more repeats or tiers; a recovery goes to everyone who was told'], C.ok)}`,
  'renotify: 1h with two tiers. Tiers count from the first notification, and only while nobody has acknowledged the problem.');

  const dPeriod = svg(960, 230, `
    ${label(120, 30, 'Mon')}<path class="d-arrow" d="M66 160 L174 160" style="stroke:var(--text3)"/><rect x="70" y="80" width="100" height="50" rx="8" class="d-window"/>${label(240, 30, 'Tue')}<path class="d-arrow" d="M186 160 L294 160" style="stroke:var(--text3)"/><rect x="190" y="80" width="100" height="50" rx="8" class="d-window"/>${label(360, 30, 'Wed')}<path class="d-arrow" d="M306 160 L414 160" style="stroke:var(--text3)"/><rect x="310" y="80" width="100" height="50" rx="8" class="d-window"/>${label(480, 30, 'Thu')}<path class="d-arrow" d="M426 160 L534 160" style="stroke:var(--text3)"/>${label(600, 30, 'Fri')}<path class="d-arrow" d="M546 160 L654 160" style="stroke:var(--text3)"/><rect x="550" y="80" width="100" height="50" rx="8" class="d-window"/>${label(720, 30, 'Sat')}<path class="d-arrow" d="M666 160 L774 160" style="stroke:var(--text3)"/>${label(840, 30, 'Sun')}<path class="d-arrow" d="M786 160 L894 160" style="stroke:var(--text3)"/>
    ${label(480, 58, 'business-hours: mon-fri 08:00-18:00', 'd-note')}${label(480, 180, 'Thursday is in uk-bank-holidays, which business-hours excludes', 'd-note')}
    ${dot(240, 150, C.crit, 9)}${label(250, 205, 'Tue 22:00 CRITICAL: not sent', 'd-note', 'end')}
    ${arrow('M249 146 C300 130 320 96 352 86', { col: 'crit', dashed: true })}${dot(360, 82, C.crit, 9)}${label(350, 205, 'Wed 08:00: sent (catch_up)', 'd-note', 'start')}`,
  'A subscription with period: business-hours sends only inside it. With catch_up: true, problems still open when the period begins are sent then.');

  const dAck = svg(960, 220, `
    ${box(20, 80, 160, 66, 'HARD problem', ['notified'], C.crit)}
    ${box(250, 80, 190, 66, 'Acknowledged', ['by alice · “on it”', 'no repeats or escalation'], C.acc)}
    ${line(180, 113, 248, 113, { flow: true })}
    ${box(560, 10, 380, 50, 'Recovers', ['the ack ends; the recovery is sent'], C.ok)}
    ${box(560, 70, 380, 50, 'The time is up (for: 4h)', ['ack expired; repeats resume, or it is notified now'], C.warn)}
    ${box(560, 130, 380, 50, 'Severity changes, not sticky', ['the ack ends; the new severity is notified'], C.warn)}
    ${box(560, 190, 380, 26, 'Removed by an operator', [], C.mute)}
    ${arrow('M440 100 C500 100 500 35 558 35', { col: 'ok' })}${line(440, 108, 558, 95, { col: 'warn' })}
    ${arrow('M440 120 C500 120 500 155 558 155', { col: 'warn' })}${arrow('M440 130 C480 140 500 203 558 203', {})}`,
  'An acknowledgement lasts until the problem recovers, unless it expires, the severity changes on a non-sticky ack, or someone removes it.');

  const dSelf = svg(960, 250, `
    ${box(360, 95, 220, 70, 'IANN', ['scheduler · workers', 'notifier · state'], C.acc)}
    ${box(20, 20, 250, 66, 'iann-health service', ['a check like any other: alerts', 'through your subscriptions'], C.ok)}
    ${box(20, 170, 250, 66, 'GET /api/health', ['200 or 503 with reasons', 'for load balancers and probes'], C.vio)}
    ${box(680, 20, 260, 66, 'Heartbeat', ['every: 1m, only while healthy'], C.warn)}
    ${box(680, 170, 260, 66, "Dead man's switch", ['healthchecks.io · Cronitor', 'PagerDuty / Opsgenie heartbeat'], C.crit)}
    ${arrow('M360 115 C320 115 310 55 272 55', { col: 'ok', flow: true })}${arrow('M360 145 C320 145 310 203 272 203', { col: 'vio', flow: true })}
    ${arrow('M580 115 C620 115 630 55 678 55', { col: 'warn', flow: true })}${line(810, 86, 810, 168, { col: 'crit', dashed: true })}
    ${label(880, 132, 'no ping? it alerts', 'd-note')}`,
  'IANN watches itself three ways: a service that alerts like any check, a health endpoint for whatever sits in front of it, and a heartbeat that stops when IANN stops.');

  const dMetrics = svg(960, 200, `
    ${box(20, 60, 230, 80, 'IANN', ['GET /metrics', 'states · perfdata · internals'], C.acc)}
    ${box(365, 60, 230, 80, 'Prometheus', ['scrapes every 30s', 'with an API token'], C.warn)}
    ${box(710, 60, 230, 80, 'Grafana', ['contrib/grafana/', 'iann-dashboard.json'], C.ok)}
    ${arrow('M363 100 L252 100', { col: 'warn', flow: true })}${label(308, 88, 'pull', 'd-note')}
    ${arrow('M708 100 L597 100', { col: 'ok', flow: true })}${label(652, 88, 'PromQL', 'd-note')}
    ${label(135, 170, 'no history kept in IANN', 'd-note')}${label(480, 170, 'history and alert rules', 'd-note')}${label(825, 170, 'graphs, from perfdata', 'd-note')}`,
  'Prometheus pulls from IANN; Grafana reads from Prometheus. IANN keeps no time series of its own.');

  const dAudit = svg(960, 260, `
    ${box(20, 20, 220, 56, 'Web UI', ['session'], C.acc)}
    ${box(20, 100, 220, 56, 'API · Ansible · scripts', ['token:NAME'], C.vio)}
    ${box(20, 180, 220, 56, 'Sign-in', ['password · oidc'], C.warn)}
    ${box(360, 90, 230, 76, 'Every change', ['who · how · from where', 'what · result'], C.ok)}
    ${box(710, 20, 230, 56, 'data/audit.log', ['JSON lines · 10 MiB × 5'], C.acc)}
    ${box(710, 100, 230, 56, 'Audit log page', ['admins · filters'], C.ok)}
    ${box(710, 180, 230, 56, 'GET /api/v1/audit', ['or tail the file to a SIEM'], C.vio)}
    ${arrow('M242 48 C300 48 300 112 358 112', { col: 'acc', flow: true })}${arrow('M242 128 L358 128', { col: 'vio', flow: true })}${arrow('M242 208 C300 208 300 144 358 144', { col: 'warn', flow: true })}
    ${arrow('M592 112 C650 112 650 48 708 48', { col: 'ok', flow: true })}${line(825, 76, 825, 98, { col: 'acc' })}${line(825, 156, 825, 178, { col: 'acc' })}`,
  'Everything that changes something is recorded, whichever way it came in, with the outcome. Reading is not.');

  const dPassive = svg(960, 250, `
    ${box(20, 20, 230, 60, 'Cron job · backup', ['iann submit … or curl its ping URL'], C.acc)}
    ${box(20, 100, 230, 60, 'Any script', ['POST /api/v1/results'], C.vio)}
    ${box(20, 180, 230, 50, 'Token or ping URL', ['results:write · one service'], C.warn)}
    ${box(360, 60, 240, 90, 'db01/nightly-backup', ['passive: true', 'freshness: 26h'], C.ok)}
    ${box(710, 20, 230, 60, 'Result → state', ['SOFT/HARD, notifications,', 'acks, downtime: as any check'], C.ok)}
    ${box(710, 120, 230, 70, 'No result in 26h', ['CRITICAL (stale):', '"no result received for 26h"'], C.crit)}
    ${arrow('M252 50 C305 50 305 90 358 90', { col: 'acc', flow: true })}${arrow('M252 130 C305 130 305 120 358 120', { col: 'vio', flow: true })}${line(135, 160, 135, 178, { col: 'warn', dashed: true })}
    ${arrow('M602 90 C655 90 655 50 708 50', { col: 'ok', flow: true })}${arrow('M602 125 C655 125 655 155 708 155', { col: 'crit', dashed: true })}
    ${label(480, 185, 'IANN runs nothing', 'd-note')}`,
  'A passive service is fed from outside. Freshness turns silence into an alert: a job that stopped running is a problem too.');

  const dHistory = svg(960, 220, `
    ${box(20, 70, 200, 70, 'Engine', ['state changes · acks', 'notifications · config'], C.acc)}
    ${box(320, 20, 300, 60, 'data/history/events-2026-12-31.jsonl', ['one file a day, appended'], C.ok)}
    ${box(320, 120, 300, 60, 'data/history/downtime-….jsonl', ['objects entering and leaving downtime'], C.ok)}
    ${box(720, 20, 220, 60, 'Events page · /api/events', ['filters over the whole history'], C.vio)}
    ${box(720, 120, 220, 60, 'Older than 400d', ['deleted (history_retention)'], C.crit)}
    ${arrow('M222 95 C270 95 270 50 318 50', { col: 'acc', flow: true })}${arrow('M222 115 C270 115 270 150 318 150', { col: 'acc', flow: true })}
    ${arrow('M622 50 L718 50', { col: 'vio', flow: true })}${arrow('M622 150 L718 150', { col: 'crit', dashed: true })}`,
  'Every event is appended to a file for its day. Nothing is rewritten; old days are deleted after the retention period.');

  const seg = (sx, w, col, t, o = '') => `<rect x="${sx}" y="40" width="${w}" height="34" rx="3" fill="${col}" ${o}/>${t ? label(sx + w / 2, 96, t, 'd-lbl') : ''}`;
  const dReport = svg(960, 270, `
    ${label(20, 62, 'web01/http', 'd-lbl', 'start')}
    ${seg(140, 120, C.ok, 'OK 2h')}${seg(260, 30, C.crit, '30m')}${seg(290, 120, C.mute, 'downtime 2h', 'opacity=".55" stroke-dasharray="5 4" stroke="var(--text3)"')}${seg(410, 330, C.ok, 'OK 5h30m')}
    ${label(140, 30, '10 hours ago', 'd-lbl', 'start')}${label(740, 30, 'now', 'd-lbl', 'end')}
    ${arrow('M440 112 C440 150 300 140 300 172', { col: 'acc', flow: true })}${arrow('M560 112 C560 150 700 140 700 172', { col: 'mute', dashed: true })}
    ${box(140, 174, 320, 76, 'Counted: 8h (out of downtime, with results)', ['OK 7h30m = availability 93.75%', 'CRITICAL 30m = 6.25%'], C.acc)}
    ${box(560, 174, 300, 76, 'Shown apart, not counted', ['downtime 2h', 'no data (before the history, never checked)'], C.mute)}`,
  'Availability is the share of counted time in OK. Downtime and time without results are reported separately.');

  const dBackup = svg(960, 230, `
    ${box(20, 20, 250, 80, 'Configuration directory', ['iann.yaml, conf.d/*.yaml', 'theme CSS, keys inside it'], C.acc)}
    ${box(20, 120, 250, 90, 'Data directory', ['users, tokens, state, downtimes', 'history/, audit.log, ssh/ (key, trust)', 'not sessions.json'], C.vio)}
    ${box(360, 65, 230, 100, 'iann backup', ['iann-backup-HOST-DATE.tar.gz', 'manifest.json first', 'mode 0600'], C.ok)}
    ${box(680, 65, 260, 100, 'iann restore -to DIR', ['checks versions and targets', 'before writing anything', 'then: iann validate, iann serve'], C.warn)}
    ${arrow('M272 60 C315 60 315 100 358 100', { col: 'acc', flow: true })}${arrow('M272 165 C315 165 315 130 358 130', { col: 'vio', flow: true })}
    ${arrow('M592 115 L678 115', { col: 'ok', flow: true })}`,
  'One file holds everything IANN needs to start again elsewhere. Files the configuration names outside its directory are listed, not copied.');

  const dUpgrade = svg(960, 250, `
    ${box(20, 30, 150, 80, '1 · Stop', ['the 0.x IANN'], C.acc)}
    ${box(200, 30, 160, 80, '2 · iann backup', ['with the new binary', 'pre-1.0.tar.gz'], C.ok)}
    ${box(390, 30, 160, 80, '3 · iann validate', ['new binary, your config', 'fix deprecations'], C.warn)}
    ${box(580, 30, 160, 80, '4 · Start 1.0', ['files upgraded', 'NAME.v0.bak kept'], C.ok)}
    ${box(770, 30, 170, 80, '5 · Check', ['probes, /metrics token', 'iann-health, alerts'], C.acc)}
    ${line(170, 70, 198, 70, { flow: true })}${line(360, 70, 388, 70, { flow: true })}${line(550, 70, 578, 70, { flow: true })}${line(740, 70, 768, 70, { flow: true })}
    ${box(390, 160, 350, 70, 'Going back to 0.x', ['stop · put the .v0.bak files back (or iann restore the backup)', 'start the old binary'], C.crit)}
    ${arrow('M660 112 C660 135 600 140 600 158', { col: 'crit', dashed: true })}`,
  'Upgrading is replacing the binary. Back up first with the new binary (0.x has no iann backup), validate before starting, then check the few things that behave differently.');

  const dScale = svg(960, 210, `
    ${box(20, 60, 190, 90, 'Scheduler', ['every 250 ms: due checks', 'into the queue'], C.acc)}
    ${box(280, 60, 190, 90, 'Queue', ['workers × 4 slots', 'full: checks wait'], C.warn)}
    ${box(540, 60, 190, 90, 'server.workers', ['each runs one check', 'at a time'], C.ok)}
    ${box(800, 30, 140, 60, 'state.json', ['every 30 s'], C.vio)}
    ${box(800, 120, 140, 60, 'Browsers', ['changes, 2×/s'], C.vio)}
    ${arrow('M212 105 L278 105', { col: 'acc', flow: true })}${arrow('M472 105 L538 105', { col: 'warn', flow: true })}
    ${arrow('M732 90 C765 90 765 60 798 60', { col: 'vio' })}${arrow('M732 120 C765 120 765 150 798 150', { col: 'vio', flow: true })}`,
  'Throughput is workers ÷ check time. When the queue stays full, checks start late: raise server.workers.');

  const dFlap = svg(960, 250, `
    <rect x="330" y="22" width="320" height="168" rx="12" class="d-window"/>${label(490, 44, 'flapping: state changes are not notified')}
    <path class="d-arrow" d="M60 190 L900 190" style="stroke:var(--text3)"/>
    <path class="d-arrow dashed" d="M60 126 L900 126" style="stroke:${C.warn}"/>${label(66, 120, 'high 20% → starts', 'd-note', 'start')}
    <path class="d-arrow dashed" d="M60 174 L900 174" style="stroke:${C.ok}"/>${label(66, 168, 'low 5% → stops', 'd-note', 'start')}
    <path class="d-arrow" d="M60 188 C150 186 220 170 330 126 S430 50 480 62 S600 150 650 174 S800 188 900 188" style="stroke:${C.acc}"/>
    ${dot(330, 126, C.warn, 9)}${label(330, 214, '"started flapping"', 'd-note')}${label(330, 230, 'notified once', 'd-note')}
    ${dot(650, 174, C.ok, 9)}${label(650, 214, '"stopped flapping"', 'd-note')}${label(650, 230, 'notified with the current state', 'd-note')}
    ${label(900, 210, 'time →', 'd-note', 'end')}${label(66, 40, '% of recent results that changed state', 'd-note', 'start')}`,
  'Flapping starts when the share of state changes reaches the high threshold and stops only below the low one, so a check near the line doesn\'t switch on and off.');

  const dDeps = svg(960, 300, `
    ${box(20, 115, 150, 66, 'core-sw1', ['CRITICAL · alerts'], C.crit)}
    ${box(250, 40, 170, 66, 'rack-sw', ['parents: [core-sw1]'], C.mute, { dashed: true })}
    ${box(250, 190, 170, 66, 'db01', ['parents: [core-sw1]'], C.mute, { dashed: true })}
    ${box(500, 40, 170, 66, 'web01', ['parents: [rack-sw]'], C.mute, { dashed: true })}
    ${box(500, 190, 170, 66, 'db01/postgres', ['service on db01'], C.mute, { dashed: true })}
    ${box(750, 190, 190, 66, 'web01/app', ['depends_on: [db01/postgres]'], C.mute, { dashed: true })}
    ${arrow('M170 140 C210 140 210 73 248 73', { col: 'crit' })}${arrow('M170 156 C210 156 210 223 248 223', { col: 'crit' })}
    ${line(420, 73, 498, 73, { col: 'crit' })}${line(420, 223, 498, 223, { dashed: true })}${line(670, 223, 748, 223, { dashed: true })}
    ${label(460, 62, 'unreachable', 'd-note')}${label(710, 212, 'dependency', 'd-note')}
    ${label(480, 290, 'Dashed: failing too, but not notified. Their events say why, and the Problems page lists them under core-sw1.', 'd-note')}`,
  'When core-sw1 goes down only it alerts. Everything reached through it is unreachable, and a service that depends on one of those waits for it.');

  const dReload = svg(960, 240, `
    ${box(20, 85, 170, 66, 'You save a file', ['conf.d/web.yaml'], C.vio)}
    ${box(240, 85, 170, 66, 'Validate', ['every file, every ref'], C.vio)}
    ${line(190, 118, 238, 118, { flow: true })}
    ${box(500, 20, 440, 70, '✓ Valid → swap in new model', ['existing check states & history are kept'], C.ok)}
    ${box(500, 150, 440, 70, '✕ Errors → keep running last good config', ['red banner · file:line · “did you mean…?”'], C.crit)}
    ${arrow('M410 108 C455 108 455 55 498 55', { col: 'ok' })}${arrow('M410 128 C455 128 455 185 498 185', { col: 'crit' })}`,
  'Changes are picked up within a few seconds. A typo never stops monitoring.');

  const dThemes = svg(960, 284, `
    ${box(20, 30, 200, 66, 'themes.css', ['built in: dark, light, fjord…'], C.acc, { mono: true })}
    ${box(20, 160, 200, 66, 'server.theme_css', ['your [data-theme] blocks'], C.vio, { mono: true, dashed: true })}
    ${box(290, 95, 190, 66, 'Theme list', ['/api/themes · the picker'], C.acc)}
    ${line(220, 63, 288, 115, { col: 'acc' })}${line(220, 193, 288, 142, { col: 'vio' })}
    ${group(530, 14, 410, 262, 'IN YOUR BROWSER')}
    ${box(550, 50, 370, 56, '1. Your choice', ['saved in this browser'], C.ok)}
    ${box(550, 116, 370, 56, '2. else server.theme', ['system unless the config says otherwise'], C.warn)}
    ${box(550, 182, 370, 56, 'system → dark or light', ['follows your OS, live'], C.mute)}
    ${line(480, 128, 548, 78, { col: 'acc', flow: true })}
    ${label(735, 260, '→ <html data-theme> → colours for every page')}`,
  'Themes are plain CSS. The UI reads every colour from the active theme’s variables.');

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

  const dRegister = svg(960, 330, [
    ['1 · Connect', ['SSH · Docker · kubectl · WinRM', 'optional jump host (via)'], C.acc, 'acc'],
    ['2 · Discover', ['OS · CPUs · memory · ports', 'sh script · or PowerShell'], C.vio, 'vio'],
    ['3 · Probe ports', ['from the IANN server:', 'connect → banner → TLS → HTTP'], C.pink, 'pink'],
    ['4 · Choose', ['name · environment · groups', 'profile and port checks'], C.warn, 'warn'],
    ['5 · Register', ['SSH: key → key-only login', 'others: test · hosts.yaml'], C.ok, 'ok'],
  ].map(([t, l, col, k], i) => `${box(16 + i * 188, 28, 168, 92, t, l, col, i === 4 ? { glow: true } : {})}${i < 4 ? line(184 + i * 188, 74, 202 + i * 188, 74, { col: k, flow: true }) : ''}`).join('') +
  `${label(16, 168, 'WHAT A DISCOVERED PORT BECOMES', 'd-sec', 'start')}` +
  [
    ['answers HTTP', 'http  expect 100-499'],
    ['HTTPS, self-signed', 'http  insecure: true'],
    ['SSH on the login port', 'ssh  (login works)'],
    ['anything else', 'tcp  port: N'],
    ['localhost · jump host', 'procs  name: PROCESS'],
  ].map(([t, c], i) => `${box(16 + i * 188, 186, 168, 66, t, [c], i === 4 ? C.mute : C.acc, { mono: true, dashed: i === 4 })}`).join('') +
  `${label(480, 292, 'Unreachable ports (a firewall) are listed but not ticked. Localhost-only ports, and every port behind a jump host, become process checks.', 'd-note')}
   ${label(480, 314, 'SSH installs only IANN’s public key (in ~/.ssh/authorized_keys). Docker, kubectl and WinRM install nothing.', 'd-note')}`,
  'Hosts → Add hosts: from a list of hosts, containers or pods to monitored hosts. Only hosts IANN can reach through their connection are registered.');

  const dObjects = svg(960, 300, `
    ${box(16, 40, 170, 80, 'Form in the UI', ['New / Edit host group,', 'service or service group'], C.acc)}
    ${line(186, 80, 226, 80, { col: 'acc', flow: true })}
    ${box(228, 40, 196, 80, 'Candidate file', ['data/objects.yaml', 'as it would be'], C.vio, { mono: true })}
    ${line(424, 80, 464, 80, { col: 'vio', flow: true })}
    ${group(466, 14, 250, 132, 'CHECK: LOAD EVERYTHING')}
    ${box(482, 52, 218, 80, 'Your files + managed files', ['iann.yaml, includes, hosts.yaml…', 'same as iann validate'], C.warn)}
    ${line(716, 70, 756, 70, { col: 'ok', label: 'no errors', lx: 736, ly: 60 })}
    ${box(758, 34, 186, 70, 'Save & reload', ['data/objects.yaml', 'logged in Events'], C.ok, { glow: true })}
    ${arrow('M600 146 C600 200 300 200 300 232', { col: 'crit', dashed: true, label: 'errors: nothing saved', lx: 450, ly: 192 })}
    ${box(150, 232, 300, 52, 'Shown in the form', ['each problem with file:line and a hint'], C.crit)}
    ${label(700, 250, 'Your own YAML files are only read, never written.', 'd-note')}
    ${label(700, 272, 'Objects there show their file:line and are edited in YAML.', 'd-note')}`,
  'Every change from the UI is checked against the whole configuration before it is saved.');

  const dOIDC = svg(960, 300, `
    ${box(16, 40, 150, 70, 'Browser', ['Sign in with SSO'], C.acc)}
    ${box(400, 40, 170, 70, 'IANN', ['/api/oidc/login'], C.vio)}
    ${box(790, 40, 154, 70, 'Identity provider', ['your login, MFA…'], C.warn)}
    ${line(166, 64, 398, 64, { col: 'acc', label: '1 · click', lx: 282, ly: 56 })}
    ${line(570, 64, 788, 64, { col: 'vio', label: '2 · state, nonce, PKCE', lx: 680, ly: 56 })}
    ${arrow('M866 110 C866 170 570 170 500 190', { col: 'warn', label: '3 · back with a code', lx: 730, ly: 168 })}
    ${box(400, 190, 200, 92, 'IANN /api/oidc/callback', ['code → ID token (back channel)', 'verify signature, iss, aud, nonce', 'groups → role'], C.ok, { glow: true })}
    ${line(400, 236, 168, 236, { col: 'ok', label: '4 · session cookie', lx: 284, ly: 228 })}
    ${box(16, 206, 150, 60, 'Signed in', ['admin · operator · viewer'], C.ok)}
    ${label(780, 236, 'No matching group and no default_role:', 'd-note')}
    ${label(780, 256, 'refused, shown on the sign-in page.', 'd-note')}`,
  'Single sign-on: the authorization code flow with PKCE. The password sign-in stays beside it.');

  const dAPI = svg(960, 300, `
    ${box(16, 30, 180, 64, 'Ansible', ['iann.iann.host, .service…'], C.acc)}
    ${box(16, 118, 180, 64, 'Scripts, curl', ['Authorization: Bearer iann_…'], C.acc, { mono: false })}
    ${box(16, 206, 180, 64, 'Web UI forms', ['session cookie'], C.vio)}
    ${line(196, 62, 300, 140, { col: 'acc' })}${line(196, 150, 300, 150, { col: 'acc' })}${line(196, 238, 300, 160, { col: 'vio' })}
    ${box(302, 104, 200, 92, '/api/v1/config', ['PUT = whole object, upsert', 'DELETE = gone (idempotent)', '?dry_run=1 · diff · changed'], C.vio, { mono: false })}
    ${line(502, 150, 560, 150, { col: 'vio', flow: true })}
    ${box(562, 104, 170, 92, 'Check everything', ['your files + managed files', 'like iann validate'], C.warn)}
    ${line(732, 130, 790, 100, { col: 'ok', label: 'ok', lx: 752, ly: 104 })}
    ${box(792, 60, 152, 72, 'data/objects.yaml', ['saved, reloaded', 'logged in Events'], C.ok, { glow: true, mono: true })}
    ${line(732, 172, 790, 208, { col: 'crit', label: '422', lx: 752, ly: 210 })}
    ${box(792, 180, 152, 64, 'Refused', ['problems + hints'], C.crit)}
    ${label(480, 284, 'Your own YAML files are only read: objects there are listed with their file:line and change there.', 'd-note')}`,
  'Ansible, scripts and the UI all go through the same checked path to IANN’s own file.');

  // ───────────────────────────────────────────── sections
  const ref = (rows) => table(['Field', 'Type', 'Default', 'Meaning'], rows.map(([f, t, d, m]) => [kbd(f), `<span class="dim">${t}</span>`, d ? kbd(d) : '<span class="dim">—</span>', m]));

  const sections = [
    { id: 'overview', title: 'How IANN works', html: `
      <p class="lead">IANN (<b>I Am Not Nagios</b>) is a single Go binary. It reads YAML configuration, schedules checks, runs them on the IANN server, on hosts through their connection (SSH, Docker, kubectl or WinRM) or with built-in probes, tracks their state the Nagios way, and shows everything live in this UI. When something breaks it alerts the people who subscribed, by email or in Slack, Teams and other chat tools.</p>
      ${dArchitecture}
      <div class="doc-grid">
        <div class="doc-card"><b>Checks</b><p>Each check runs on its <code>interval</code>. Results are OK, WARNING, CRITICAL or UNKNOWN, with output and metrics.</p></div>
        <div class="doc-card"><b>State</b><p>Failures are retried before alerting (SOFT → HARD). State and history survive restarts.</p></div>
        <div class="doc-card"><b>Live UI</b><p>Changes are pushed to your browser within a second. You don't need to refresh.</p></div>
        <div class="doc-card"><b>Alerts</b><p>HARD changes are matched against subscriptions, then sent by email or webhook, immediately or as digests. Acknowledged problems, downtimes, flapping and problems behind a failed host or dependency are held back.</p></div>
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
      ${callout('info', '<b>Acknowledge</b> a problem to show who is handling it. It stops alerting until it recovers, or for a time you choose (see <a href="#/docs/acknowledging">Acknowledgements</a>). If a <b>host is down</b>, its services are grouped under it and don\'t alert separately; the same goes for hosts behind a failed switch and services whose <a href="#/docs/dependencies">dependencies</a> fail. They are marked <b>not notified</b> in the event log (see <a href="#/docs/notifications">Notifications</a>).')}` },
    { id: 'acknowledging', title: 'Acknowledgements & comments', html: `
      <p><b>Acknowledge</b> a problem to tell everyone you are on it: its alerts, repeats and escalation stop, and the problem shows <span class="tag">✓ ack'd by alice</span>. Operators and admins can acknowledge from a check's page, or tick several on the Problems, Hosts or Services page and use the buttons at the top (acknowledge, comment, schedule downtime, recheck).</p>
      ${dAck}
      ${table(['Option', 'Means'], [
        ['Comment', 'Shown with the ack, in the event log and in ACK notifications'],
        ['For', '<i>Until it recovers</i> (the default), or 1h, 4h, 8h, 1d. When the time is up the ack ends (<i>acknowledgement expired</i>): repeats and escalation resume, and a problem nobody was told about is notified then (<i>still CRITICAL after its acknowledgement expired</i>)'],
        ['Keep it if the severity changes', 'On (sticky, the default): the ack covers WARNING and CRITICAL alike. Off: a change from WARNING to CRITICAL (or back) ends the ack, and the new severity is notified'],
      ])}
      <p><b>Tell the team who took it.</b> Subscriptions that list <code>ACK</code> in <code>states</code> are sent <i>ACKNOWLEDGED: db01 by alice</i> with the comment. Webhook alerts have <code>state: ACKNOWLEDGED</code>, <code>by</code> and <code>comment</code>, and the PagerDuty example in <a href="#/docs/notifications">Notifications</a> acknowledges the incident. Escalation tiers already told about the problem hear it too. Subscriptions without <code>states</code> don't get acks: list <code>ACK</code> to opt in.</p>
      ${code(`
notifications:
  subscriptions:
    - name: oncall-channel
      webhooks: [ops-slack]
      states: [CRITICAL, RECOVERY, ACK]   # who took it, as well as the problem
`)}
      <p><b>Comments</b> are notes on a host or service that don't depend on a problem, such as <i>replaced the PSU</i> or <i>owned by the payments team</i>. Operators and admins add them in the <b>Comments</b> card of a check's page. They are kept with the check across recoveries (the 50 newest), shown to everyone who can see it, and logged (<b>Comments</b> on the Events page). Through the API: <code>POST /api/action</code> with <code>{"action": "comment", "keys": ["web01"], "comment": "…"}</code>, or <code>"ack"</code> with <code>"expires": "4h"</code> and <code>"sticky": false</code>.</p>` },
    { id: 'config', title: 'Configuration model', html: `
      <p>Configuration is YAML. Put it all in <code>iann.yaml</code>, or split it across files with <code>include: [conf.d/*.yaml]</code>. A directory works too. Lists and maps from all files are merged. The <code>server</code>, <code>defaults</code> and <code>ssh</code> sections may appear in only one file.</p>
      <p><code>version: 1</code> at the top of the main file says which format the configuration is written for. It is optional (no <code>version</code> means 1). It goes only in the file you start IANN with (or, for a directory, one of its files): in an included file it is ignored, with a warning. A configuration written for a newer version than this IANN reads is an error, so an old IANN never misreads a new configuration. The version changes only with an incompatible change to the YAML, in a major release (see Compatibility). It is not part of the configuration API.</p>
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
      <p><code>path: all</code> reads <code>/proc/mounts</code> and checks each local disk filesystem once. It skips kernel and memory filesystems (proc, sysfs, tmpfs…), snaps and images (squashfs), container layers (overlay, except a container's own root <code>/</code>, which is its disk), FUSE, bind mounts and network filesystems (NFS, CIFS), because a hung file server would make <code>df</code> hang. Add <code>exclude: "/mnt/*,/media/*"</code> to skip more.</p>
      <p>The services join the service group <code>system</code>, and <code>disk</code> and <code>inodes</code> also join <code>capacity</code>. They are also in the built-in service group <b><code>linux-default</code></b>: the Linux basics of every host whose profile is, or includes, <code>linux</code> (so hosts from the host wizard too), and only those. A check your own profile replaces stays in it, and a check it excludes is not there. Open <b>Service groups → linux-default</b> to see the basics of every Linux host at a glance, or subscribe to it in notifications. Declare a service group named <code>linux-default</code> yourself to replace it, or with <code>extend: true</code> to add members. The group isn't shown when no host has the profile. In the UI, each check's <b>How it runs</b> panel shows the profile that created it.</p>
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
      ${callout('warn', '⚠ Profile checks run <b>on the host</b>, so the host needs a <a href="#/docs/connections">connection</a>: an <code>ssh:</code> block, <code>connection: docker</code>…, or <code>defaults.connection</code>. Without one they would run on the IANN server and report <i>its</i> CPU and disks. IANN warns about this, except for hosts at 127.0.0.1 / localhost and hosts with <code>connection: local</code>. The <code>windows</code> profile is for Windows hosts (<code>connection: winrm</code>).')}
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
        ['<code>http</code>', 'server', 'url, method, body (request body), expect_status (e.g. 200-399), contains, warn_ms, crit_ms, insecure, follow_redirects (default true), headers, cert_warn_days, cert_crit_days'],
        ['<code>tls</code>', 'server', 'host, port, warn_days, crit_days, server_name'],
        ['<code>dns</code>', 'server', 'name, server, expect (comma-separated IPs)'],
        ['<code>connection</code>', 'server', 'logs in through the host\'s <a href="#/docs/connections">connection</a> and runs a trivial command; <code>ssh</code> is another name for it'],
        ['<code>dummy</code>', 'server', 'state (OK/WARNING/CRITICAL/UNKNOWN/random), output; delay (e.g. <code>200ms</code>, up to 1m: simulates a slow check); with <code>random</code>: problem_pct (how often it is not OK; 14), warn_output, crit_output'],
        ['<code>disk</code>', 'host', 'path (comma-separated, or <code>all</code> for every local filesystem), exclude (globs, with <code>all</code>), warn, crit (% used; 80 / 90)'],
        ['<code>inodes</code>', 'host', 'like disk, for inodes (df -i). Filesystems without an inode limit are skipped.'],
        ['<code>load</code>', 'host', 'warn, crit as "l1,l5,l15"; per_cpu (default true)'],
        ['<code>memory</code>', 'host', 'warn, crit (% used; 85 / 95). Linux and macOS.'],
        ['<code>procs</code>', 'host', 'name, min, max. Without <code>name</code>: totals, with warn, crit (process count, off), zombie_warn/crit (10 / off), blocked_warn/crit (D state, 10 / off), pid_warn/crit (% of pid_max, 80 / 90)'],
        ['<code>cpu</code>', 'host', 'warn, crit (% busy; 90 / 98), iowait_warn/crit (30 / off), steal_warn/crit (20 / off), sample (seconds, 1). Linux.'],
        ['<code>swap</code>', 'host', 'warn, crit (% used; 75 / 90), rate_warn/crit (pages swapped in+out per second; 1000 / off), sample. Linux.'],
        ['<code>diskio</code>', 'host', 'warn, crit (% busy; 80 / 95), await_warn/crit (ms; off), devices (globs; default: whole disks, no loop/dm/ram), sample. Linux.'],
        ['<code>uptime</code>', 'host', 'warn_below (10m), crit_below (off), warn_above (off; e.g. 180d)'],
        ['<code>clock</code>', 'host', 'warn, crit (seconds off the IANN server; 5 / 30). Allows for the round trip. Needs a connection.'],
        ['<code>systemd</code>', 'host', 'warn, crit (failed units; 1 / off), ignore (unit globs). OK when systemd isn\'t running.'],
        ['<code>win_cpu</code>', 'Windows host', 'warn, crit (% busy; 90 / 98), sample (seconds, 1)'],
        ['<code>win_memory</code>', 'Windows host', 'warn, crit (% of physical memory used; 85 / 95). Also reports the commit charge.'],
        ['<code>win_disk</code>', 'Windows host', 'drive (comma-separated letters, or <code>all</code> fixed drives, the default), exclude, warn, crit (% used; 80 / 90)'],
        ['<code>win_uptime</code>', 'Windows host', 'warn_below (10m), crit_below (off), warn_above (off)'],
        ['<code>win_service</code>', 'Windows host', 'name (service names or globs, comma-separated): CRITICAL unless all are running. Without <code>name</code>: WARNING for automatic services that are stopped; ignore (globs) adds to the updaters and trigger-start services ignored by default.'],
      ])}
      <p>The host builtins (from <code>disk</code> on) run on the host, through its connection, and need a POSIX shell. The <code>win_*</code> builtins need a Windows host (<code>connection: winrm</code>). A builtin on the wrong kind of host is a configuration error.</p>
      <p>Shell commands follow the <b>Nagios plugin API</b>: the exit code is the state, the first line of stdout is the status text, and anything after <code>|</code> is performance data (shown as metrics). Existing <code>monitoring-plugins</code> work unchanged.</p>` },
    { id: 'connections', title: 'Connections', html: `
      <p class="lead">A host's <b>connection</b> is how IANN reaches it to run its checks, much as in Ansible: <code>ssh</code> for Linux and Unix hosts, <code>docker</code> for a container, <code>kubectl</code> for a pod, <code>winrm</code> for Windows, or <code>local</code>, which runs the checks on the IANN server itself.</p>
      ${dConn}
      <h3>Choosing one</h3>
      <ul>
        <li>Name it with <code>connection:</code>, and put its settings in a block named after the type: <code>ssh:</code>, <code>docker:</code>, <code>kubectl:</code> or <code>winrm:</code>.</li>
        <li>A block alone implies its type, so <code>ssh: { user: deploy }</code> means <code>connection: ssh</code>. Configurations written before connections existed work unchanged.</li>
        <li>A host with neither gets <code>defaults.connection</code>. If that is not set either, the host is <code>local</code>, as before. Set <code>defaults: { connection: ssh }</code> to give every host SSH. That replaces <code>ssh.enable_for_all_hosts</code>, which still works but warns. <code>ssh: { enabled: false }</code> keeps one host local.</li>
        <li>Blocks of two types, or a block that doesn't match <code>connection:</code>, are an error. So is a <code>run_on: remote</code> check on a host without a connection.</li>
        <li>The global sections <code>ssh:</code>, <code>docker:</code>, <code>kubectl:</code> and <code>winrm:</code> hold the defaults that a host's block overrides.</li>
      </ul>
      ${code(`
defaults:
  connection: ssh            # hosts that name no connection use SSH
ssh: { user: iann }
winrm: { user: 'LAB\\monitor', password_env: IANN_WINRM_PASSWORD }

hosts:
  - name: web01              # ssh, from defaults.connection
    profiles: [linux]
  - name: cache05
    connection: docker       # docker exec into the container "cache05"
    profiles: [linux]
  - name: api
    kubectl: { pod: api-0, namespace: shop, container: app }
  - name: win01
    address: 10.0.0.40
    connection: winrm
    profiles: [windows]
  - name: gateway
    connection: local        # checks run on the IANN server
`)}
      ${table(['Type', 'Runs', 'Needs on the IANN server', 'Settings (host block, or the global section)'], [
        ['<code>ssh</code>', '<code>/bin/sh</code> on the host', 'network access to sshd (or to a jump host)', 'user, port, key_file, password_env, <code>via</code>. See <a href="#/docs/ssh">SSH &amp; host keys</a>.'],
        ['<code>docker</code>', '<code>/bin/sh -c</code> in the container, like <code>docker exec</code>', 'the Docker API socket (no docker CLI)', '<code>container</code> (default: the host\'s address), <code>user</code>, <code>socket</code> (<code>unix:///var/run/docker.sock</code> or <code>$DOCKER_HOST</code>; <code>tcp://host:2375</code>), <code>via</code>'],
        ['<code>kubectl</code>', '<code>/bin/sh -c</code> in the pod, with <code>kubectl exec</code>', 'kubectl, and credentials that may <code>create pods/exec</code>', '<code>pod</code> (default: the host\'s address), <code>namespace</code> (default), <code>container</code>, <code>context</code>, <code>kubeconfig</code>, or <code>cluster</code> to reuse a <code>kubernetes:</code> entry\'s kubeconfig and context. Global: also <code>binary</code>., <code>via</code>'],
        ['<code>winrm</code>', 'PowerShell on a Windows host', 'network access to WinRM (5985, or 5986 with HTTPS)', '<code>user</code> (user, <code>DOMAIN\\user</code> or <code>user@domain</code>), <code>password_env</code>, <code>port</code>, <code>https</code>, <code>insecure</code>, <code>auth</code> (ntlm or basic). Global: also <code>ca_file</code>, <code>connect_timeout</code>.'],
        ['<code>local</code>', 'the IANN server\'s shell', '', 'none'],
      ])}
      <p>Every type runs the same checks: shell commands and Nagios plugins, and the <a href="#/docs/execution">host builtins</a>. Docker and kubectl need a shell in the container, so distroless and scratch images can only be checked from outside (<code>tcp</code>, <code>http</code>). The <code>connection</code> builtin logs in and runs a trivial command, whatever the type. <code>ssh</code> is another name for it. <b>Test connection</b> on a host's page goes through it step by step, and says which step fails and why.</p>
      <h3>Through a jump host (via)</h3>
      <p>Hosts, containers and clusters that the IANN server can't reach directly can be reached <b>through an SSH host that can</b>: a bastion, or the Docker host itself. Give the <code>ssh:</code>, <code>docker:</code> or <code>kubectl:</code> block <code>via:</code>.</p>
      ${dVia}
      <ul>
        <li><code>via</code> names another host in the configuration that IANN reaches with <code>ssh</code>: its user, port, key and approved host key are used, and its own <code>via</code> too, so jump hosts can be chained. Or it is an address, <code>[user@]address[:port]</code>, reached with the global <code>ssh:</code> settings.</li>
        <li><b>ssh</b>, like <code>ssh -J</code>: IANN logs in to the host through the jump host, with the host's own user and key, and checks the host's own key. The host's address is looked up from the jump host.</li>
        <li><b>docker</b>: the Docker API on the jump host, through SSH. Nothing needs to listen on a TCP port. <code>socket</code> is then the socket on the jump host (default <code>unix:///var/run/docker.sock</code>), and the jump host's SSH user must be allowed to use it (the <code>docker</code> group).</li>
        <li><b>kubectl</b>: kubectl still runs on the IANN server with its kubeconfig, and reaches the API server through the jump host. IANN gives it a SOCKS5 proxy on 127.0.0.1 with a random password, so no other program can use the tunnel. TLS is end to end, so the kubeconfig needs no change, and the server's name is looked up on the jump host.</li>
        <li>The jump host's sshd must allow forwarding: <code>AllowTcpForwarding</code> (ssh, kubectl, and docker on <code>tcp://</code>) and <code>AllowStreamLocalForwarding</code> (docker on a socket). Both are on by default.</li>
        <li>One SSH connection to the jump host carries every tunnel, and stays open while any of them is in use. <b>Test connection</b> checks each step: the jump host, then the target from there.</li>
        <li>The IANN server can't ping a host it reaches through a jump host, so unless the host sets <code>check:</code>, its host check is <code>connection</code> (logging in through the jump host) rather than <code>host-alive</code>. Checks that run on the IANN server (<code>tcp</code>, <code>http</code>, <code>tls</code>, <code>ping</code>) can't reach it either: check its ports with commands that run on the host, or from a host that can reach it.</li>
      </ul>
      ${code(`
ssh: { user: iann }
hosts:
  - name: bastion
    address: bastion.example.com
    ssh: { user: jump }
  - name: db01
    address: 10.20.0.5          # as the bastion sees it
    ssh: { via: bastion }
    profiles: [linux]
  - name: shop-api
    docker: { container: api, via: "ops@docker02.example.com" }   # docker02's own Docker
    profiles: [linux]
  - name: orders-0
    kubectl: { pod: orders-0, namespace: shop, via: bastion }     # a private API server
`)}
      <h3>Windows</h3>
      <p>On a <code>winrm</code> host, command lines run in <b>PowerShell</b> (5.1 or later), and the Linux builtins (<code>cpu</code>, <code>disk</code>…) are an error: use the <code>win_*</code> builtins, or the built-in <b><code>windows</code> profile</b>. It gives <code>cpu</code>, <code>memory</code>, <code>disk</code>, <code>uptime</code> and <code>services</code> (automatic services that are stopped). The built-in service group <code>windows-default</code> holds them on every host with the profile. The builtins read CIM classes, not performance counter names, so they work on Windows in any language. They also run locally when IANN itself runs on Windows.</p>
      <p>A fresh Windows has WinRM on HTTP after <code>winrm quickconfig</code>. IANN then uses NTLM, which encrypts every message, as Windows requires. Use HTTPS (<code>https: true</code>, with <code>ca_file</code> or <code>insecure</code> for a self-signed certificate) to also use <code>auth: basic</code>. Kerberos and CredSSP are not supported, and neither is channel binding (<code>CbtHardeningLevel: Strict</code>) over HTTPS. A local account other than the built-in Administrator needs <code>LocalAccountTokenFilterPolicy=1</code>, or membership of <i>Remote Management Users</i>. The host check <code>host-alive</code> pings, and Windows Firewall drops ping by default: allow it, or set the host's <code>check</code> to <code>connection</code>.</p>
      ${callout('info', '<b>Passwords</b> are never in the configuration: <code>password_env</code> names an environment variable that IANN reads (for systemd, <code>Environment=</code> in the unit, or an <code>EnvironmentFile</code>). WinRM sessions are pooled like SSH: one authenticated connection per host, with one command running on it at a time.')}` },
    { id: 'ssh', title: 'SSH & host keys', html: `
      ${dSSH}
      <ol class="doc-steps">
        <li>Give a host an <code>ssh:</code> block (or <code>connection: ssh</code>, or set <code>defaults: { connection: ssh }</code> for every host; see <a href="#/docs/connections">Connections</a>). Or let <a href="#/docs/add-hosts">the host wizard</a> do steps 1 and 2 for you.</li>
        <li>Install IANN's key: <b>SSH &amp; Keys → Install key</b>, or <code>iann ssh-install HOST</code>. You enter the password once; it is never stored.</li>
        <li>Click <b>Test</b>. It checks DNS → TCP → login → command (through a jump host: jump host → TCP from there → login → command), and tells you exactly which step failed and why.</li>
      </ol>
      ${table(['host_key_policy', 'New host', 'Changed key'], [
        ['<code>tofu</code> (default)', 'trusted automatically', 'blocked until approved in the UI'],
        ['<code>prompt</code>', 'needs approval', 'blocked until approved'],
        ['<code>strict</code>', 'refused', 'refused'],
        ['<code>insecure</code>', 'not verified', 'not verified (labs only)'],
      ])}
      ${callout('warn', '⚠ A changed host key may mean the host was rebuilt, or that someone is intercepting traffic. Compare the fingerprint with <code>ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub</code> on the host before you approve it.')}
      <p>Authentication tries, in order: the host's or global <code>key_file</code>, IANN's own key, ssh-agent keys, and a password from <code>password_env</code>. Connections are pooled and reused: IANN keeps <b>one connection per host</b> and runs up to 8 checks on it at once, as separate sessions. Checks that start together on a host with no connection yet (after a restart, or a host just added) wait for one handshake, so sshd's <code>MaxStartups</code> never drops them. If the host refuses a session (<code>MaxSessions</code>, default 10, can briefly count sessions that have just ended), IANN waits and tries again on the same connection.</p>
      <p><b>Through a jump host</b> (<code>ssh: { via: bastion }</code>, see <a href="#/docs/connections">Connections</a>), both host keys are checked: the jump host's, then the host's own, under its address as the jump host sees it. Install key and Test work the same way; the password is only ever sent to the host, never to the jump host, which IANN logs in to with its key.</p>` },
    { id: 'add-hosts', title: 'Adding hosts', html: `
      <p class="lead">The host wizard (<b>Hosts → Add hosts</b>, admins) takes you from a list of hosts to monitored hosts in about a minute. It reaches them through a <a href="#/docs/connections">connection</a>: <b>SSH</b> (the default), <b>Docker</b> containers, Kubernetes pods with <b>kubectl</b>, or Windows over <b>WinRM</b>. It reads what each host is and which TCP ports it listens on, works out which of those ports IANN can reach and what they speak, and suggests checks. When you confirm, it makes sure IANN can still reach each host (for SSH: installs IANN's key and proves it can log in <b>without a password</b>) and starts monitoring. Nothing else is installed on the host.</p>
      ${dRegister}
      <h3>Prepare the hosts</h3>
      <p>Each host needs an SSH user for IANN (by default <code>iann</code>; you can pick another in the wizard) that can log in with a password the first time, so that the wizard can install IANN's key. Passwordless sudo is optional: discovery uses it only to name the process behind each port (<code>sudo -n ss -ltnp</code>). The checks themselves never use sudo.</p>
      ${code(`
sudo useradd -m -s /bin/sh iann && sudo passwd iann
echo 'iann ALL=(ALL) NOPASSWD: ALL' | sudo tee /etc/sudoers.d/iann        # optional: process names
echo 'iann ALL=(root) NOPASSWD: /usr/sbin/ss, /usr/bin/ss' | sudo tee /etc/sudoers.d/iann   # or only what discovery needs
`)}
      <p>Hosts built with IANN's public key already in place (cloud-init, Ansible, an image) need no password: choose <b>IANN's key is already installed</b>. The key is shown in the wizard, under <b>SSH &amp; Keys</b>, and by <code>iann ssh-key</code>.</p>
      <h3>Containers, pods and Windows</h3>
      <p>At the top of the first step, choose how IANN reaches the hosts. One connection type per run: run the wizard again for another. Hosts written by the wizard get a block named after the type, exactly as you would write it yourself (see <a href="#/docs/connections">Connections</a>); the type's global section (<code>docker:</code>, <code>kubectl:</code>, <code>winrm:</code>) pre-fills the form.</p>
      ${table(['Type', 'You list', 'Settings', 'Needs'], [
        ['SSH', 'Addresses: <code>10.0.0.21</code>, ranges <code>10.0.0.30-39</code>, <code>host:2222</code>', 'User, port, a password once (or IANN\'s key already installed), a jump host (optional)', 'An SSH user and a POSIX shell'],
        ['Docker', 'Container names or IDs, as <code>docker ps</code> shows them', 'User in the container (optional), the Docker socket, a jump host (optional)', 'The Docker socket on the IANN server (or on the jump host), usable by IANN\'s user (or the jump host\'s SSH user); <code>/bin/sh</code> in the container'],
        ['kubectl', 'Pods: <code>web-0</code>, or <code>namespace/pod</code>', 'Namespace, container (optional), cluster: kubectl\'s own context or a <code>kubernetes:</code> entry with a kubeconfig, a jump host (optional)', '<code>kubectl</code> on the IANN server, RBAC <code>create</code> on <code>pods/exec</code>; <code>/bin/sh</code> in the pod'],
        ['WinRM', 'Windows hosts: addresses, ranges, <code>host:5986</code>', 'User (<code>DOMAIN\\user</code> works), the <b>name</b> of the environment variable that holds the password, port, NTLM or Basic, HTTPS', 'WinRM enabled (<code>winrm quickconfig</code>), PowerShell 3+, the variable set in IANN\'s environment'],
      ])}
      <ul class="doc-steps">
        <li><b>Addresses of containers and pods.</b> Port checks connect to the host's address. For a container that is its name if IANN can resolve it (IANN on the same Docker network), else its IP address; for a pod, its IP address. Container and pod IPs can change when they restart: edit the address in <code>data/hosts.yaml</code> if you want a stable name. Pods created by a Deployment change name too: register StatefulSet pods, and watch workloads in <b>Kubernetes</b>.</li>
        <li><b>Windows</b> hosts are discovered with a read-only PowerShell script (CIM, and <code>Get-NetTCPConnection</code> for the ports). Only profiles for Windows (<code>windows</code>) are offered for them, and only Linux ones for the others. The wizard never asks for a WinRM password: it reads it from the variable you name, and writes only that name.</li>
      </ul>
      <h3>Hosts behind a jump host</h3>
      <p>For hosts, containers or clusters the IANN server can't reach, fill in <b>Through a jump host</b> (SSH, Docker and kubectl). Pick a host of your configuration that IANN reaches with SSH (the field lists them), or type <code>[user@]address[:port]</code>. Discovery, key installation and the key-only login check all go through it, and the password only ever goes to the host being added. The hosts are written with <code>via:</code> in their connection block, exactly as in <a href="#/docs/connections">Through a jump host (via)</a>.</p>
      <ul class="doc-steps">
        <li><b>Addresses are as the jump host sees them</b>: a private IP or a name its DNS knows. For Docker, the socket is the one on the jump host (by default its <code>/var/run/docker.sock</code>), and its SSH user must be allowed to use it.</li>
        <li><b>No port probing.</b> The port checks (<code>tcp</code>, <code>http</code>, <code>tls</code>, <code>ssh</code>) run on the IANN server, so they couldn't reach these hosts. Each listening port with a known process becomes a <code>procs</code> check instead (ticked, except sshd), which runs on the host. Ports whose process IANN can't see are listed but not ticked.</li>
        <li><b>The host check is <code>connection</code></b>, not <code>host-alive</code>: IANN can't ping the host, so it logs in through the jump host instead.</li>
      </ul>
      ${code(`
# data/hosts.yaml, a host added through the jump host "bastion"
hosts:
  - name: db01
    address: 10.20.0.5                # as the bastion sees it
    description: Debian GNU/Linux 12 (bookworm) · 4 CPUs · 7.8 GiB
    ssh:
      user: iann
      via: bastion
    profiles: [linux]
    tags: [registered]
services:
  - name: postgres
    hosts: [db01]
    command: procs
    args:
      name: postgres
    description: Discovered on tcp/5432 (postgres)
`)}
      <h3>The four steps</h3>
      <ol class="doc-steps">
        <li><b>Connect.</b> Choose the connection type (above). For SSH, enter up to 100 addresses: one per line or separated by spaces or commas. <code>10.0.0.30-39</code> is a range, and <code>host:2222</code> uses another SSH port. Give the SSH user and either the password (the same for every host) or choose the key. IANN connects to all of them in parallel and changes nothing. For the other types, list containers, pods or Windows hosts instead.</li>
        <li><b>Hosts.</b> For each host you see the OS, CPUs, memory, kernel, whether it is a container or VM, whether sudo works (on Windows: whether the user is an administrator), how many ports it listens on and how IANN reaches it (<code>docker://web01</code>, <code>winrm://monitor@10.0.0.50:5985</code>…). Hosts that failed show why, with a hint (wrong password, password logins disabled, unreachable…) and a <b>Retry</b> button, and are listed first. <b>Retry N failed</b> above the list tries them all again. Some systems (Arch, RHEL, Fedora: <code>pam_faillock</code>) lock an account for a while after a few wrong passwords, so a host can keep refusing the right one: wait, or run <code>faillock --user iann --reset</code> on it. The name comes from the host's hostname; change it if you like. Then pick the <b>environment</b>, the <b>host groups</b> and, optionally, a <b>service group</b> for all of them. Groups are chosen from dropdowns of the groups that already exist; <b>New group…</b> at the bottom of each creates one, which is then offered for every host. Each host card shows where that host goes. Tick <b>Own settings</b> on a host to give just that one a different environment, host groups or service group (pre-filled with the common values); the others keep following the common settings.</li>
        <li><b>Checks.</b> Choose host profiles (<code>linux</code> by default: CPU, load, memory, swap, disks, inodes, disk I/O, processes, uptime, clock, systemd; <code>windows</code> for WinRM hosts: CPU, memory, disks, uptime, stopped automatic services) and untick any of their checks you don't want. Below, every listening port of every host, with what IANN found and the check it suggests. Rename a service or change its check as you like.</li>
        <li><b>Register.</b> Review the YAML that will be written, then <b>Register</b>. For each SSH host IANN installs its key with the password (if you gave one), then logs in again with the key alone; for the other types it runs a test command through the connection. Only hosts that pass are added. The result shows, per host, that the key was installed and that passwordless login works, or that the connection works. If the environment filter in the top bar would hide the new hosts (they went into another environment), the wizard switches it to <b>All environments</b> and says so. The <b>Hosts</b> page also tells you how many hosts the filter is hiding.</li>
      </ol>
      <h3>What a port becomes</h3>
      <p>Discovery reads listening ports from <code>/proc/net/tcp</code> and <code>/proc/net/tcp6</code>, so it works on any Linux, busybox included (on Windows: <code>Get-NetTCPConnection</code>, or <code>netstat</code> before Windows Server 2012). From the IANN server it then connects to each port, reads a banner if the port speaks first, and tries a TLS handshake and an HTTP <code>HEAD /</code>. It skips that last part for well-known database and broker ports.</p>
      ${table(['Found', 'Suggested check', 'Ticked'], [
        ['HTTP', '<code>http</code>, <code>url: http://$HOSTADDRESS$:PORT/</code>, <code>expect_status: 100-499</code> (it answers: a 401 or 404 still means it is up)', '✓'],
        ['HTTPS, trusted certificate', '<code>http</code> with an <code>https://</code> URL: the certificate and its expiry are checked too', '✓'],
        ['HTTPS, self-signed', 'the same with <code>insecure: true</code>', '✓'],
        ['TLS, not HTTP, trusted', '<code>tls</code> on the port (certificate validity and expiry)', '✓'],
        ['SSH on the port IANN logs in on', '<code>ssh</code>: IANN can log in', '✓'],
        ['Anything else that accepts connections', '<code>tcp</code> on the port', '✓'],
        ['Bound to 127.0.0.1 / ::1 only', '<code>procs</code> with the process name (needs sudo for the name). IANN can\'t connect to it', ''],
        ['Any port of a host behind a jump host', '<code>procs</code> with the process name: the port checks run on the IANN server and can\'t reach it. Without a process name: <code>tcp</code>, not ticked', '✓ (not sshd)'],
        ['Listening, but IANN can\'t connect', '<code>tcp</code>: probably a firewall between IANN and the host', ''],
      ])}
      <p>Service names come from well-known ports (<code>postgres</code>, <code>redis</code>, <code>https</code>, <code>smb</code>, <code>winrm</code>…), then the process name, then <code>tcp-PORT</code>. A name that clashes with a profile check gets the port added.</p>
      <p>The <code>ssh</code> check is only offered for SSH hosts. Windows has no process check, so on Windows a port bound to loopback only is listed but not monitored (watch its service with <code>win_service</code>), and the dynamic ports from 49152 up (RPC and the like, which change when Windows restarts) are not ticked.</p>
      <h3>What is written</h3>
      <p>Hosts are kept in <code>data/hosts.yaml</code> in the data directory, which IANN loads together with your configuration, the same way it keeps clusters in <code>data/kubernetes.yaml</code>. It is plain IANN YAML: you can edit it, or move entries into your own files and delete them there. For one web server it looks like this:</p>
      ${code(`
# data/hosts.yaml (written by the host wizard)
profiles:
  linux-without-systemd:              # you unticked a profile check
    description: linux without systemd (host wizard)
    include: [linux]
    exclude: [systemd]
hosts:
  - name: web01-ubuntu2404            # from the discovered hostname
    address: 10.0.0.21
    description: Ubuntu 24.04.1 LTS · 2 CPUs · 1.9 GiB
    environment: prod
    groups: [web]
    ssh: { user: iann }
    profiles: [linux-without-systemd]
    tags: [registered]
services:
  - name: http
    hosts: [web01-ubuntu2404]
    command: http
    args: { url: "http://$HOSTADDRESS$/", expect_status: 100-499 }
  - name: https                       # self-signed certificate
    hosts: [web01-ubuntu2404]
    command: http
    args: { url: "https://$HOSTADDRESS$/", expect_status: 100-499, insecure: "true" }
  - name: admin-api                   # listens on 127.0.0.1 only
    hosts: [web01-ubuntu2404]
    command: procs
    args: { name: admin-api }
service_groups:
  - name: web-stack
    extend: true                      # adds to web-stack if your config declares it
    members: ["web01-ubuntu2404/*"]   # every service of the host, profile checks too
`)}
      <p>Hosts reached another way get that connection's block instead of <code>ssh:</code>. A container, a pod and a Windows server look like this (the password stays in IANN's environment; the file names only the variable):</p>
      ${code(`
# data/hosts.yaml: other connections
hosts:
  - name: app01                       # connection: docker
    address: myapp-app-1              # the container's name: IANN resolves it
    docker:
      container: myapp-app-1
      user: app
    profiles: [linux]
    tags: [registered]
  - name: prometheus-0                # connection: kubectl
    address: 10.42.0.17               # the pod's IP address
    kubectl:
      pod: prometheus-0
      namespace: monitoring
      cluster: prod                   # kubectl through this kubernetes: entry's kubeconfig
    profiles: [linux]
    tags: [registered]
  - name: win-srv01                   # connection: winrm
    address: 10.0.0.50
    winrm:
      user: LAB\\monitor
      password_env: IANN_WINRM_PASSWORD
      https: false                    # always written: NTLM encrypts over HTTP
    profiles: [windows]
    tags: [registered]
`)}
      <p>A service group's <code>extend: true</code> adds members to a group of that name declared in another file, instead of being a duplicate (an error). If no file declares the group, the entry declares it. A host page shows <b>host wizard</b> next to <i>Defined at</i>, with a <b>Remove host</b> button that takes the host, its services and its group memberships out of the file. Registering a name again replaces the earlier registration. A name defined in your own files is refused.</p>
      ${callout('info', '<b>Security.</b> Only admins can use the wizard (permission <code>manage_hosts</code>). The SSH password is sent once, used for one login per host to append IANN\'s public key to <code>~/.ssh/authorized_keys</code>, and never stored or logged. A WinRM password is never sent to the wizard at all: IANN reads it from the environment variable you name. As with <b>Install key</b>, a host key IANN has never seen is trusted, because you are setting the host up. A <i>changed</i> key is refused and waits for approval under <b>SSH &amp; Keys</b>. Discovery runs one read-only shell command (PowerShell on Windows) on the host. Port probes only connect and send a TLS hello and <code>HEAD /</code>.')}
      ${callout('tip', '💡 To try it on 40 hosts without touching real ones, run the lab in <code>test/lab</code>: 30 Docker containers on 22 distribution images and 10 Vagrant VMs, each with an <code>iann</code> user. <code>test/lab/lab.sh test docker</code> registers them all through the wizard\'s API and checks the result.')}` },
    { id: 'edit-in-ui', title: 'Groups & services in the UI', html: `
      <p class="lead">Admins can add, change and delete <b>host groups</b>, <b>services</b> and <b>service groups</b> in the web UI. IANN checks every change against your whole configuration, the way <code>iann validate</code> does, and saves it only if the configuration has no errors.</p>
      ${dObjects}
      <h3>Where</h3>
      <ul class="doc-steps">
        <li><b>Host groups → New host group</b>: a name, members (hosts, or patterns such as <code>web*</code> that also catch hosts added later) and profiles every member gets (e.g. <code>linux</code>).</li>
        <li><b>Services → New service</b>: what to check (a built-in such as <code>tcp</code> or <code>http</code>, one of your commands, or a named check), its arguments (the form suggests the built-in's), where it runs (hosts, host groups, or neither: once, from the IANN server), environment, service groups, and optionally timings, <code>run_on</code> and a runbook link.</li>
        <li><b>Service groups → New service group</b>: members as <code>host/service</code>, a service name, or patterns (<code>*/https</code>, <code>db01/*</code>).</li>
        <li>To change or delete one, open its page (a group, or one of the service's checks) and use <b>Edit</b> or <b>Delete</b>. The Services page lists the services added in the UI, including any that match no host yet.</li>
      </ul>
      <p>Lists are chosen from dropdowns of what exists. Patterns are typed under <b>Pattern…</b>. <b>Check &amp; preview</b> runs the check and shows the file as it would be, without saving.</p>
      <h3>What is written</h3>
      <p>Changes go to <code>data/objects.yaml</code> in the data directory, a file IANN owns and loads together with your configuration (like <code>data/hosts.yaml</code> for the host wizard). <b>Your own YAML files are never written.</b> Objects defined there show their <i>Defined at</i> file and line and are changed in YAML. The <a href="#/docs/api">configuration API and Ansible</a> write the same file, for every kind of object. A name your files already use for a host group or service group is refused. For example:</p>
      ${code(`
# data/objects.yaml (written by the web UI)
host_groups:
  - name: web
    description: Web servers
    members: ["web*"]                # every host whose name starts with web
    profiles: [linux]
services:
  - name: https
    host_groups: [web]
    command: http
    args: { url: "https://$HOSTADDRESS$/", expect_status: 200-399 }
    interval: 30s
    groups: [web-stack]
service_groups:
  - name: web-stack
    description: Everything the website needs
    members: ["web*/https", "db*/postgres"]
`)}
      ${table(['When', 'What happens'], [
        ['The change has errors (unknown command, bad argument, a name already used…)', 'Nothing is saved. The form lists each problem with its line in <code>data/objects.yaml</code> and a hint.'],
        ['Your own files already have an error', 'Nothing can be saved until it is fixed, because IANN only runs a configuration without errors. The form marks those problems <i>not caused by this change</i>.'],
        ['A host group or service group is renamed', 'Services in <code>data/objects.yaml</code> that name it follow. References in your own files and in <code>data/hosts.yaml</code> do not: check them.'],
        ['A group is deleted', 'Services in <code>data/objects.yaml</code> stop naming it. The hosts and checks themselves stay.'],
        ['Warnings (a group that matches nothing yet)', 'Saved, and shown after saving.'],
      ])}
      ${callout('info', 'Only admins can do this (permission <code>edit_config</code>). Every change is recorded in <b>Events</b> with the user who made it. <code>data/objects.yaml</code> is plain IANN YAML: you can edit it by hand, or move entries into your own files and delete them there.')}` },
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
    user: iann@example.com
    password_env: IANN_SMTP_PASSWORD
    from: "IANN <iann@example.com>"
  subscriptions:
    - name: prod-oncall
      to: [oncall@example.com]
      environments: [prod]
      states: [CRITICAL, RECOVERY]
      rollup: 0s               # page immediately
      renotify: 30m            # and again every 30 minutes until someone acks it
    - name: db-team
      to: [dba@example.com]
      host_groups: [databases]
      services: ["postgres*", "*/disk"]
      rollup: 15m
`)}
      <p>Match criteria: <code>environments</code>, <code>hosts</code>, <code>host_groups</code>, <code>services</code>, <code>service_groups</code>, <code>namespaces</code> (Kubernetes), <code>states</code> (WARNING, CRITICAL, UNKNOWN, RECOVERY; ACK for <a href="#/docs/acknowledging">acknowledgements</a> and DOWNTIME for a <a href="#/docs/downtime">downtime</a> starting and ending, which only go to subscriptions that list them). Every user can also manage their own subscriptions under <b>Notifications</b>. These go to their profile email and are limited to the environments they can see.</p>
      <p><b>Roll-up:</b> <code>rollup: 5m</code> collects a subscription's alerts and sends one digest when the window closes. <code>rollup: 0s</code> sends every alert as soon as it happens. Leave <code>rollup</code> out to use <code>notifications.default_rollup</code>. Digests still waiting are sent when IANN shuts down.</p>
      <h3>Escalation</h3>
      <p>When nobody responds, tell more people. Each tier of <code>escalate</code> adds recipients once the problem has been notified for <code>after</code> and is still not acknowledged.</p>
      ${dEscalate}
      ${code(`
notifications:
  subscriptions:
    - name: oncall
      webhooks: [pagerduty]
      renotify: 1h
      escalate:
        - after: 30m                 # still unacknowledged after 30 minutes
          to: [team-lead@example.com]
        - after: 2h
          webhooks: [ops-managers-teams]
`)}
      <p>A tier gets the problem once when it is reached, with <i>unacknowledged for 30m</i> in the subject (and <code>escalation: 1</code> in webhook alerts). After that it also gets the subscription's repeats. <b>Acknowledging stops the escalation</b>, and so do a downtime, flapping or a blocked problem, as for repeats. When the problem recovers, the recovery goes to every tier it reached (if the subscription's <code>states</code> include RECOVERY). Tiers are listed in order, each with a later <code>after</code>. Escalation is set in the configuration only, not on users' own subscriptions. After a restart, tiers whose time had already passed aren't sent again, and a recovery goes only to the tiers reached since the restart.</p>
      <p><b>Repeats:</b> <code>renotify: 30m</code> sends a HARD problem again every 30 minutes until it is acknowledged or recovers. Repeats stop while the problem is in a downtime, flapping, unreachable or waiting for a dependency or its host, and resume afterwards. The subject ends with <code>#2</code>, <code>#3</code>…, and webhooks get the number in each alert's <code>notification</code> field. Repeats count from when the problem was first notified (a change from WARNING to CRITICAL starts again at #1). After a restart IANN waits for the next repeat that is due rather than catching up. <code>notifications.default_renotify</code> sets it for subscriptions that don't, and <code>renotify: 0s</code> turns it off for one. The default is never.</p>
      <h3>When IANN stays silent</h3>
      <p>Before matching subscriptions, IANN decides whether a HARD change should be sent at all. Only HARD changes are notified: SOFT changes never are, and neither is a new check's first OK result. A recovery is sent only if its problem was notified. A problem is held back when:</p>
      ${table(['Reason', 'Shown as', 'When'], [
        ['<code>acked</code>', 'not notified · acknowledged', 'Someone acknowledged the problem. It stays silent until it recovers'],
        ['<code>downtime</code>', 'not notified · downtime', 'The host or service is in a <a href="#/docs/downtime">downtime</a>. A recovery is sent only if the problem had been notified before the downtime'],
        ['<code>flapping</code>', 'not notified · flapping', 'The check keeps changing state. <a href="#/docs/flapping">Flapping</a> says when the alerts pause and resume'],
        ['<code>unreachable</code>', 'not notified · unreachable', 'Every parent of the host is down. The <a href="#/docs/dependencies">parent\'s</a> alert covers it'],
        ['<code>dependency</code>', 'not notified · dependency down', 'Something in the service\'s <code>depends_on</code> is failing, and its alert covers it'],
        ['<code>host_down</code>', 'not notified · host down', 'The service\'s host is down (HARD CRITICAL). The host\'s own alert covers it'],
        ['<code>not_notified</code>', 'not notified · never notified', 'A recovery of a problem nobody was told about'],
      ])}
      <p>The state change is still recorded in the <b>Events</b> log, marked <b>not notified</b> with the reason. Choose <b>Not notified</b> on the Events page to list them all. When the reason goes away (the downtime ends, the parent or the dependency recovers, the host comes back) and the problem is still there, it is notified then. Acknowledged problems stay silent until they recover. The reason is in the <code>suppressed</code> field of events from <code>/api/events</code>.</p>
      ${callout('info', 'Every delivery attempt is written to the <b>Events</b> log, including failures with the SMTP or HTTP error, so you can always see why an alert didn\'t arrive.')}
      <h3>Webhooks: Slack, Teams, Discord, Google Chat and more</h3>
      <p>Define each endpoint once under <code>notifications.webhooks</code>, then add <code>webhooks: [NAME]</code> to any subscription. The subscription's matching, states and roll-up apply exactly as for email; <code>to</code> is optional when a subscription has webhooks.</p>
      ${code(`
notifications:
  webhooks:
    - name: ops-slack
      type: slack                    # slack | teams | discord | google_chat | mattermost | generic
      url_env: IANN_SLACK_WEBHOOK    # keeps the secret URL out of the config
    - name: teams-oncall
      type: teams
      url_env: IANN_TEAMS_WEBHOOK
    - name: pagerduty
      type: generic                  # any HTTP API: you write the body
      url: https://events.pagerduty.com/v2/enqueue
      body: |
        {
          "routing_key": {{env "IANN_PAGERDUTY_KEY" | json}},
          "event_action": {{if eq .Worst "RECOVERY"}}"resolve"{{else if eq .Worst "ACKNOWLEDGED"}}"acknowledge"{{else}}"trigger"{{end}},
          "dedup_key": {{json (index .Alerts 0).Key}},
          "payload": {
            "summary": {{json .Title}},
            "source": {{json .Server}},
            "severity": {{if eq .Worst "CRITICAL"}}"critical"{{else if eq .Worst "WARNING"}}"warning"{{else}}"info"{{end}}
          }
        }
  subscriptions:
    - name: prod-oncall
      environments: [prod]
      states: [CRITICAL, RECOVERY]
      webhooks: [ops-slack, pagerduty]
      rollup: 0s
    - name: platform
      to: [platform@example.com]
      webhooks: [teams-oncall]
      rollup: 5m
`)}
      ${table(['type', 'Where to get the URL', 'What is sent'], [
        ['<code>slack</code>', 'Slack app → <b>Incoming Webhooks</b>', 'The title, then one coloured attachment per alert with the output, hint and a link'],
        ['<code>teams</code>', 'Teams channel → <b>Workflows</b> → “Post to a channel when a webhook request is received”', 'An Adaptive Card: one coloured container per alert, and an <b>Open</b> button'],
        ['<code>discord</code>', 'Channel settings → <b>Integrations → Webhooks</b>', 'One coloured embed per alert. Mentions are disabled'],
        ['<code>google_chat</code>', 'Space → <b>Apps &amp; integrations → Webhooks</b>', 'A formatted text message'],
        ['<code>mattermost</code>', '<b>Integrations → Incoming Webhooks</b>', 'Slack-style attachments, with Markdown left as is'],
        ['<code>generic</code>', 'Any service that accepts HTTP', 'The message as JSON (below), or your own <code>body</code> template'],
      ])}
      <h3>Webhook fields</h3>
      ${ref([['name', 'string', '', 'Subscriptions refer to it'], ['type', 'enum', 'generic', 'slack | teams | discord | google_chat | mattermost | generic'], ['url / url_env', 'string', '', 'The endpoint, or the environment variable holding it. Use url_env: these URLs are secrets'], ['headers', 'map', '', 'Extra HTTP headers. Values may use ${NAME} for environment variables'], ['timeout', 'duration', '10s', 'Per attempt'], ['method', 'enum', 'POST', 'generic only: POST | PUT | PATCH'], ['body', 'template', 'JSON', 'generic only: Go template for the request body'], ['content_type', 'string', 'application/json', 'generic only']])}
      <p><b>The generic message</b>, sent as JSON when there is no <code>body</code> and available in a body template: <code>.Title</code> (the email subject), <code>.Summary</code>, <code>.Server</code>, <code>.Subscription</code>, <code>.Worst</code> (most severe state), <code>.Count</code>, <code>.Link</code>, <code>.Test</code> and <code>.Alerts</code>. Each alert has <code>.Key .Kind .Host .Service .Environment .State .Previous .Output .Hint .ErrorKind .Link .NotesURL .Changes .Notification .Escalation .Time</code>. <code>.Notification</code> is 1 for the first notification of a problem and 2, 3… for <a href="#/docs/notifications">repeats</a>. <code>.State</code> is CRITICAL, WARNING, UNKNOWN or RECOVERY, or ACKNOWLEDGED, DOWNTIME STARTED or DOWNTIME ENDED for subscriptions that list ACK or DOWNTIME (those alerts also have <code>.By</code> and <code>.Comment</code>). Template functions: <code>json</code> (encode safely; use it for every string), <code>env</code>, <code>upper</code>, <code>lower</code>, <code>truncate N</code>.</p>
      <p><b>Delivery:</b> chat formats show up to 10 alerts and count the rest. Network errors, HTTP 429 and 5xx are retried twice (honouring <code>Retry-After</code>); other errors are not. Errors in the Events log never include the URL. Admins can send a test message from the <b>Notifications</b> page. Webhooks are set in the configuration only; personal subscriptions in the UI are email.</p>
      ${callout('warn', '⚠ With a roll-up, one message covers several alerts. Services that track incidents by key, like PagerDuty, should use <code>rollup: 0s</code> so each message is a single alert.')}` },
    { id: 'time-periods', title: 'Time periods', html: `
      <p>Not every alert should wake someone up. A <b>time period</b> names the times a subscription may send: business hours, a night shift, weekends. Outside it, the subscription stays quiet.</p>
      ${dPeriod}
      ${code(`
time_periods:
  - name: business-hours
    schedule: ["mon-fri 08:00-18:00"]
    timezone: Europe/London
    exclude: [uk-bank-holidays]
  - name: uk-bank-holidays
    dates: ["2026-12-25", "2026-12-28", "2027-01-01"]
notifications:
  subscriptions:
    - name: email-team
      to: [team@example.com]
      period: business-hours
      catch_up: true         # at 08:00, send what is still broken
`)}
      ${table(['Field', 'Means'], [
        ['<code>schedule</code>', 'Weekly windows, written as in <a href="#/docs/downtime">downtimes</a>: <code>daily 00:00-24:00</code>, <code>mon-fri 08:00-18:00</code>, <code>sat,sun 10:00-16:00</code>, <code>fri 22:00-06:00</code> (past midnight)'],
        ['<code>dates</code>', 'Whole days, <code>YYYY-MM-DD</code>, in the period\'s time zone'],
        ['<code>exclude</code>', 'Other time periods to take out, such as holidays. They can exclude others in turn (loops are errors)'],
        ['<code>timezone</code>', 'An IANA name such as <code>Europe/London</code>. Default: the server\'s'],
      ])}
      <p><b>On a subscription</b>, <code>period: business-hours</code> means it sends only inside the period: new problems, recoveries, repeats and escalation tiers alike. Each alert it holds back is logged on the Events page (<i>not sent to email-team (outside time period business-hours)</i>), so a missing alert can be explained. With <code>catch_up: true</code>, problems that are still open (HARD, notified, not acknowledged) when the period begins are sent in one message. Other subscriptions aren't affected. A night-shift pager without a period still gets everything.</p>
      <p>Users can choose a time period for their own subscriptions under <b>Notifications</b>, as quiet hours: only the periods in the configuration are offered.</p>` },
    { id: 'downtime', title: 'Downtime', html: `
      <p>A <b>downtime</b> is planned maintenance: patching, a reboot, a migration. Hosts and services in a downtime are still checked and shown, marked <span class="tag">🔧 downtime</span>, but their problems are <b>not notified</b>. They don't count as unhandled problems. Every downtime starting and ending is written to the <b>Events</b> log.</p>
      ${dDowntime}
      ${table(['What happens', 'In a downtime'], [
        ['A problem starts, or gets worse', 'Not notified. The event log marks it <i>not notified · downtime</i>'],
        ['It recovers, and nobody was told about it', 'Not notified'],
        ['It recovers, and it was notified before the downtime started', 'The recovery is sent, so a ticket or incident the alert opened is closed'],
        ['The downtime ends with a HARD problem nobody was told about', 'It is notified then, as <i>still CRITICAL after downtime NAME</i>. Acknowledged problems and services on a down host stay silent as usual'],
      ])}
      <h3>Telling people a downtime started or ended</h3>
      <p>Subscriptions that list <code>DOWNTIME</code> in <code>states</code> are told when a downtime starts and when it ends, so the people who get the alerts know why they've gone quiet. Each gets <b>one message per downtime</b>, listing the hosts and services it covers that the subscription matches, with the downtime's name, its end and its comment: <i>[IANN] Downtime patch-tuesday started, until Tue 2026-03-10 02:00: 12 objects (prod)</i>. It is sent straight away, not rolled up, repeated or escalated, and a time period still applies. Like <code>ACK</code>, <code>DOWNTIME</code> is sent only to subscriptions that list it. Webhook alerts have <code>state</code> <code>DOWNTIME STARTED</code> or <code>DOWNTIME ENDED</code>, with the downtime in <code>comment</code> (and, for an ad-hoc one, who scheduled it in <code>by</code>). Don't list <code>DOWNTIME</code> on a subscription whose webhook opens incidents, such as the PagerDuty example: it would open one.</p>
      ${code(`
notifications:
  subscriptions:
    - name: ops-channel
      webhooks: [ops-slack]
      environments: [prod]
      states: [CRITICAL, RECOVERY, DOWNTIME]   # and when maintenance starts and ends
`)}
      <h3>Recurring and planned downtimes</h3>
      <p>Put them in the configuration, or add them with the <a href="#/docs/api">configuration API</a> or the <code>iann.iann.downtime</code> Ansible module. A downtime is <b>recurring</b> (<code>schedule</code>) or <b>one-off</b> (<code>start</code> and <code>end</code>).</p>
      ${code(`
downtimes:
  - name: patch-tuesday
    host_groups: [web]               # these hosts and their services
    schedule: "tue 22:00-02:00"      # every Tuesday night, past midnight
    timezone: Europe/London
    comment: Monthly patching
  - name: backups
    services: ["*/disk-io", "db*/postgres"]
    schedule: ["daily 01:00-01:30", "sun 03:00-05:00"]
  - name: datacentre-move
    environments: [staging]
    start: "2027-02-06 08:00"
    end: "2027-02-07 20:00"
`)}
      ${table(['schedule', 'Means'], [
        ['<code>daily 01:00-02:00</code>', 'Every day from 01:00 to 02:00'],
        ['<code>mon-fri 12:00-13:00</code>', 'Weekdays. Ranges and lists of days: <code>sat,sun</code>, <code>fri-mon</code>'],
        ['<code>tue 22:00-02:00</code>', 'An end before the start runs past midnight: Tuesday 22:00 to Wednesday 02:00'],
        ['<code>sun 00:00-24:00</code>', 'All of Sunday'],
        ['<code>[daily 01:00-01:30, sun 03:00-05:00]</code>', 'A list: any of the windows. Windows that touch count as one'],
      ])}
      <p><b>What a downtime covers.</b> Every criterion you give must match, and lists and globs work as in subscriptions. <code>hosts</code> and <code>host_groups</code> cover those hosts <b>and their services</b> (set <code>include_services: false</code> for the host checks only). <code>services</code> (<code>"name"</code> or <code>"host/service"</code>) and <code>service_groups</code> cover services only. With both, a downtime covers those services on those hosts. <code>environments</code> narrows any of them, or on its own covers a whole environment. Times are in <code>timezone</code> (an IANA name), or the IANN server's time zone. <code>iann validate</code> rejects bad schedules, a start after the end and unknown time zones, and warns about a one-off downtime that has ended.</p>
      <h3>Ad hoc: "silence web01 for two hours"</h3>
      <p>Operators and admins can schedule a downtime from a host's or a service's page, from a host group's or service group's page (for the members you can see: hosts with their services, or the services), or for several at once by ticking them on the <b>Problems</b>, <b>Hosts</b> or <b>Services</b> page (<b>Schedule downtime</b>). The <b>Downtimes</b> page lists every downtime in effect and to come, and ends an ad-hoc one early. Ending a downtime early notifies problems nobody was told about. Ad-hoc downtimes are kept in <code>data/downtimes.json</code>, not in the configuration.</p>
      ${code(`
iann downtime add web01 web02 -for 2h -comment "kernel update"
iann downtime add db01/postgres -until "2027-01-05 02:00"
iann downtime list
iann downtime remove 3f9a1c2b7d4e
`)}
      <p>The same through the API, with an operator's or admin's <a href="#/docs/api">API token</a>: <code>POST /api/downtimes</code> with <code>{"keys": ["web01"], "duration": "2h", "comment": "reboot"}</code> (or <code>"end"</code> instead of <code>"duration"</code>; <code>"start"</code> defaults to now; <code>"include_services": false</code> for the host check only), <code>GET /api/downtimes</code> and <code>DELETE /api/downtimes/ID</code>. Keys are host names and <code>host/service</code> keys. Users limited to some environments can only schedule downtimes on, and see downtimes of, what they can see.</p>` },
    { id: 'flapping', title: 'Flapping', html: `
      <p>A check that keeps going between OK and a problem (a congested link, a full queue, a timeout set too tight) would send an alert on every change. IANN notices this and <b>pauses its alerts</b> until it settles.</p>
      ${dFlap}
      <p>After each result IANN looks at the check's last 21 results and works out how many changed state, giving recent changes more weight than old ones (0.8 for the oldest, 1.2 for the newest). With fewer than 10 results it doesn't decide.</p>
      ${table(['When', 'What happens'], [
        ['The share reaches <code>flap_threshold_high</code> (20%)', 'The check is <b>flapping</b>, tagged <span class="tag warn">⇅ flapping</span>. The state change that started it is notified, saying <i>started flapping: alerts pause until it settles</i>. A <code>flapping</code> event is logged'],
        ['While flapping', 'Changes are shown and logged but not notified (reason <code>flapping</code>)'],
        ['The share falls below <code>flap_threshold_low</code> (5%)', 'It stops flapping. If "started flapping" was sent, IANN sends <i>stopped flapping</i> with the current state: a recovery when it is OK, the problem when it is not. If not (it started in a downtime, say), a problem still there is notified as usual'],
      ])}
      ${code(`
defaults:
  flap_threshold_high: 25    # % of state changes that starts flapping (default 20)
  flap_threshold_low: 10     # % below which it stops (default 5)
checks:
  ping-wan:
    command: ping
    flap_detection: false    # this one should alert on every change
services:
  - name: queue
    hosts: [mq01]
    command: tcp
    args: { port: 5672 }
    flap_detection: false    # or per service
`)}
      <p>The object page shows the share of state changes under <b>State changes</b>, and <b>Flapping</b> on the Events page lists when checks started and stopped. A flapping problem still counts as unhandled: it is a real problem, only a noisy one.</p>` },
    { id: 'dependencies', title: 'Dependencies', html: `
      <p>When a router, a switch or a hypervisor fails, everything behind it fails too. Tell IANN how things depend on each other and it alerts <b>once, for the cause</b>, and marks the rest as a consequence.</p>
      ${dDeps}
      ${code(`
hosts:
  - name: core-sw1
    address: 10.0.0.1
  - name: rack-sw
    address: 10.0.1.1
    parents: [core-sw1]              # reached through core-sw1
  - name: db01
    address: 10.0.2.21
    parents: [core-sw1]
host_groups:
  - name: web
    members: ["web*"]
    parents: [rack-sw]               # every web host is reached through rack-sw
services:
  - name: postgres
    hosts: [db01]
    command: tcp
    args: { port: 5432 }
  - name: app
    host_groups: [web]
    command: http
    args: { url: "http://$HOSTADDRESS$/health" }
    depends_on: [db01/postgres]      # the app can't work without the database
`)}
      ${table(['Field', 'Means'], [
        ['<code>parents</code> (hosts, host groups)', 'The hosts this one is reached through. A host whose parents are <b>all</b> down (HARD CRITICAL) is <b>unreachable</b>: when its own check fails it is tagged <span class="tag">unreachable · core-sw1 down</span> and doesn\'t alert, and neither do its services. With two parents, one up is enough to reach it. Parents of parents work: the tag names the highest one that is down. A host without a host check of its own (<code>check: none</code>) is unreachable as soon as its parents are down'],
        ['<code>depends_on</code> (services)', 'What a service needs: <code>"postgres"</code> (a service on the same host), <code>"db01/postgres"</code>, or a host name (its host check). While any of them is a HARD problem, the service doesn\'t alert and is tagged <span class="tag">depends on db01/postgres</span>'],
      ])}
      <p><b>When the cause is fixed</b>, IANN checks the hosts and services that depend on it straight away instead of waiting for their interval. Anything still failing that nobody was told about is notified then (<i>still CRITICAL now that it can be reached</i>). The same happens when a host comes back and one of its services is still down. Recoveries are only sent for problems that were notified, so nothing reports "OK" about a problem it never mentioned.</p>
      <p>On the <b>Problems</b> page, problems with a cause are listed under it, and they don't count as unhandled. A host's page shows its parents and what it reaches, and a service's page shows what it depends on. <code>iann validate</code> rejects unknown names, a host that is its own parent, and loops (<i>parent loop: a → b → a</i>).</p>` },
    { id: 'users', title: 'Users & permissions', html: `
      ${table(['Permission', 'viewer', 'operator', 'admin'], [
        ['View dashboards, hosts, services, events', '✓', '✓', '✓'],
        ['Manage own profile & subscriptions', '✓', '✓', '✓'],
        ['Acknowledge, comment, recheck, run checks now', '', '✓', '✓'],
        ['Schedule and end downtimes (not the ones in the configuration)', '', '✓', '✓'],
        ['Test SSH connections, view configuration', '', '✓', '✓'],
        ['Approve host keys, install SSH keys', '', '', '✓'],
        ['Reload config, send test emails and webhooks, manage users, read the audit log', '', '', '✓'],
        ['Add, test and remove Kubernetes clusters', '', '', '✓'],
        ['Discover, register and remove hosts with the host wizard', '', '', '✓'],
        ['Add, change and delete host groups, services and service groups in the UI', '', '', '✓'],
        ['Create and revoke their own API tokens', '✓', '✓', '✓'],
        ['Read configuration through the API', '', '✓', '✓'],
        ['Change configuration through the API (and Ansible)', '', '', '✓'],
      ].map((r) => r.map((c, i) => (i && c ? `<span style="color:var(--ok);font-weight:800">${c}</span>` : c))))}
      <p>Accounts are local (created here or with <code>iann user add</code>) or come from your identity provider with <a href="#/docs/sso">single sign-on</a>, tagged <b>SSO</b>.</p>
      <p>Users can be limited to <b>environments</b>. They then see only those hosts, services, events and groups. Admins always see everything.</p>
      <p><b>Security:</b> passwords are hashed with bcrypt (cost 12). Sessions use random tokens in HttpOnly, SameSite=Strict cookies, and only hashes are stored. Changes require a CSRF header. Failed logins are rate-limited (after 10 failures in 10 minutes from one address, or for one username, sign-in is refused until older failures pass the 10 minutes; behind a reverse proxy set <code>server.trusted_proxies</code>), a strict Content-Security-Policy is applied, and generated passwords must be changed at first login.</p>
      ${code(`
iann user add alice -role operator -email alice@example.com -env prod,staging
iann user passwd alice
iann user list
`)}
      <p>Scripts and Ansible manage users through the <a href="#/docs/api">users API</a> and the <code>iann.iann.user</code> module, with an admin's API token.</p>` },
    { id: 'sso', title: 'Single sign-on (OIDC)', html: `
      <p class="lead">Let people sign in with your identity provider (Keycloak, Microsoft Entra ID, Okta, Google, Authentik, Dex, GitLab… anything that speaks <b>OpenID Connect</b>). It is off until you add <code>auth.oidc</code>; local accounts and the password sign-in keep working beside it, so the admin you created at setup can always get in.</p>
      ${dOIDC}
      <h3>Set it up</h3>
      <ol class="doc-steps">
        <li>Register IANN with your identity provider as a <b>confidential client</b> (web application) using the authorization code flow. Its redirect (callback) URL is <code>https://YOUR-IANN/api/oidc/callback</code>.</li>
        <li>Have the provider put the user's groups in the ID token or userinfo (a <code>groups</code> claim; see the table below).</li>
        <li>Add <code>auth.oidc</code> to your configuration, export the secret, and reload. The sign-in page shows the button.</li>
      </ol>
      ${code(`
server:
  base_url: https://iann.example.com     # the callback is base_url + /api/oidc/callback
auth:
  oidc:
    issuer: https://sso.example.com/realms/ops
    client_id: iann
    client_secret_env: IANN_OIDC_SECRET  # export IANN_OIDC_SECRET=… for the IANN server
    label: Sign in with Example SSO
    roles:                               # identity provider group → IANN role
      admin: [iann-admins]
      operator: [sre, oncall]
      viewer: [staff]
    # default_role: viewer               # for everyone else; leave out to refuse them
`)}
      <h3>Who gets which role</h3>
      ${table(['Situation', 'What happens'], [
        ['First sign-in', 'An IANN account is created, named after <code>username_claim</code> (default <code>preferred_username</code>, else the email), with the highest role whose groups include one of theirs. It is tagged <b>SSO</b> on the Users page.'],
        ['In none of the groups', 'They get <code>default_role</code>; without one they are refused and the sign-in page says why. No account is created.'],
        ['Later sign-ins, <code>roles</code> set', 'The role follows their groups every time: the identity provider decides. The last active admin is never demoted, so nobody is locked out.'],
        ['Later sign-ins, only <code>default_role</code>', 'The role an admin gives them on the Users page stays.'],
        ['Name and email', 'Updated from the provider at each sign-in (an email marked unverified is ignored). The email is where alert emails go.'],
        ['Environments', 'Set per user on the Users page, as for local accounts; they are kept across sign-ins.'],
        ['A local account already has that username', 'Refused: an SSO identity never takes over a local account. Rename or delete the local one first.'],
        ['Their username changes at the provider', 'Same account: accounts are linked by the issuer and the subject (<code>sub</code>), not the name.'],
        ['Disabled on the Users page', 'Refused. Deleting the account instead lets them back in with a new one at the next sign-in.'],
      ])}
      <p>SSO accounts have no IANN password: <b>Reset password</b> is hidden for them and the password sign-in refuses them. Signing out ends the IANN session only, not the one at your provider. Sessions last <code>server.session_ttl</code>; a role change applies at the next sign-in.</p>
      <h3>Providers</h3>
      ${table(['Provider', 'Issuer', 'Groups'], [
        ['Keycloak', '<code>https://HOST/realms/REALM</code>', 'Add a <i>Group Membership</i> mapper (claim <code>groups</code>, no full path), or use realm roles with <code>groups_claim: realm_access.roles</code>'],
        ['Microsoft Entra ID', '<code>https://login.microsoftonline.com/TENANT/v2.0</code>', 'App roles: <code>groups_claim: roles</code> and role values in <code>roles:</code>. Group claims hold object IDs, so list those.'],
        ['Okta', '<code>https://ORG.okta.com</code> (or an authorization server)', 'Add a <code>groups</code> claim to the app; add <code>scopes: [openid, profile, email, groups]</code> if your setup needs it'],
        ['Google', '<code>https://accounts.google.com</code>', 'No groups: use <code>default_role</code> and set roles on the Users page'],
        ['Authentik, Dex, GitLab', 'the provider\'s issuer URL', '<code>groups</code> claim (Dex and GitLab: request the <code>groups</code> scope)'],
      ])}
      <h3>Security</h3>
      <p>IANN uses the authorization code flow with <b>PKCE</b>, a one-time <b>state</b> bound to the browser by a short-lived cookie (no login CSRF), and a <b>nonce</b>. The ID token comes over the back channel and IANN checks its signature against the provider's published keys (RS, PS and ES 256/384/512, EdDSA; never <code>none</code> or HMAC), its issuer, audience, expiry and nonce. Keys are cached and refetched when the provider rotates them. Keep the client secret in <code>client_secret_env</code>, not in the file.</p>
      ${table(['Sign-in page says', 'Fix'], [
        ['the identity provider can\'t be reached', 'IANN must reach <code>ISSUER/.well-known/openid-configuration</code> (proxy, DNS, certificate)'],
        ['the provider calls itself …', 'Set <code>issuer</code> to exactly the value in the discovery document'],
        ['token endpoint refused the code: invalid_client', 'Wrong <code>client_id</code> or secret, or <code>client_secret_env</code> isn\'t exported for the server'],
        ['token endpoint refused the code: invalid_grant', 'Usually the redirect URL: register exactly the one IANN uses (<code>base_url</code> + <code>/api/oidc/callback</code>)'],
        ['none of the groups that get a role', 'The groups claim is missing or named differently: check <code>groups_claim</code> and the provider\'s mapper'],
        ['expired / not valid yet', 'The IANN server\'s clock is off (2 minutes of leeway)'],
      ])}` },
    { id: 'api', title: 'Configuration API & Ansible', html: `
      <p class="lead">Everything you can write in IANN's YAML can also be set through its <b>configuration API</b>, and so with the <b>iann.iann</b> Ansible collection: hosts, host groups, services, service groups, environments, commands, checks, profiles, Kubernetes clusters, webhooks, subscriptions and the global settings.</p>
      ${dAPI}
      <h3>API tokens</h3>
      <p>Scripts and Ansible sign in with an <b>API token</b>. Create one on <a href="#/profile">your profile page</a> (<b>API tokens</b>) or with <code>iann token create USER -name ansible -expires 90d</code>; it is shown once. Send it as <code>Authorization: Bearer iann_…</code>. A token acts as its user, with that user's role and environments at the time it is used, so changing configuration needs an <b>admin</b>'s token. Tokens are stored hashed (<code>data/tokens.json</code>), can expire, are listed with when they were last used, and can be revoked on the profile page, with <code>iann token revoke ID</code>, or by an admin (<code>DELETE /api/tokens/ID</code>). Deleting or disabling the user stops their tokens. A token can't create tokens.</p>
      <h3>Token scopes</h3>
      <p>A token can be limited to less than its user may do, so a leaked cron-job token can't change the configuration. Tick scopes when you create it on the profile page, or pass <code>-scopes</code> to <code>iann token create</code>. A token with no scopes may do everything its user may; tokens made before scopes existed work as before. The user's role still applies: a <code>config:write</code> token of a viewer can't change anything.</p>
      ${table(['Scope', 'Allows'], [
        ['<code>read</code>', 'Every GET: states, events, configuration, downtimes, <code>/metrics</code>'],
        ['<code>results:write</code>', 'Submitting passive check results, and nothing else. Not even reading, so the token reveals nothing'],
        ['<code>actions:write</code>', 'Acknowledge, comment, recheck, run a check, schedule and end downtimes (<code>/api/action</code>, <code>/api/downtimes</code>), and read'],
        ['<code>config:write</code>', 'Change and reload the configuration (<code>/api/v1/config</code>, the UI\'s objects, host registration, Kubernetes clusters), and read. Enough for the Ansible collection, except its <code>user</code> module'],
        ['<code>admin</code>', 'Everything the user may do, as no scopes: users, tokens, SSH host keys, notification tests'],
      ])}
      ${code(`
iann token create prometheus -name scrape -scopes read -expires 1y
iann token create backup -name cron -scopes results:write -expires never
`)}
      <p>A request outside the token's scopes gets <code>403</code> with the scopes it has and the one it needed.</p>
      <h3>Endpoints</h3>
      ${table(['Request', 'Does'], [
        ['<code>GET /api/v1/config</code>', 'Every kind and section: how many objects, how many the API manages, where sections are set'],
        ['<code>GET /api/v1/config/schema</code>', 'Every kind, section and field, with types'],
        ['<code>GET /api/v1/config/KIND</code>', 'All objects of a kind, from every file: <code>managed</code> (in <code>data/objects.yaml</code>) or with their <code>src</code> file:line'],
        ['<code>GET /api/v1/config/KIND/NAME</code>', 'One object, and any of the same name <code>elsewhere</code>'],
        ['<code>PUT /api/v1/config/KIND/NAME</code>', 'Make the object exactly the JSON body (fields left out are removed). Answers <code>changed</code>, <code>created</code>, the stored <code>object</code> and a <code>diff</code> (before/after YAML)'],
        ['<code>DELETE /api/v1/config/KIND/NAME</code>', 'Delete it; already absent is <code>changed: false</code>. A deleted group is also dropped from references in the file'],
        ['<code>GET|PUT|DELETE /api/v1/config/settings/SECTION</code>', 'A global section: <code>server</code>, <code>auth</code>, <code>defaults</code>, <code>ssh</code>, <code>smtp</code> or <code>notifications</code> (<code>default_rollup</code>). GET also returns the <code>effective</code> values'],
      ])}
      <p>KIND is the YAML key: <code>environments</code>, <code>commands</code>, <code>checks</code>, <code>profiles</code>, <code>hosts</code>, <code>host_groups</code>, <code>services</code>, <code>service_groups</code>, <code>kubernetes</code>, <code>downtimes</code>, <code>time_periods</code>, <code>webhooks</code>, <code>subscriptions</code>. Add <code>?dry_run=1</code> to PUT or DELETE to check a change without saving it. Reading needs the operator role (<code>view_config</code>), changing needs admin (<code>edit_config</code>).</p>
      ${code(`
curl -X PUT https://iann.example.com/api/v1/config/hosts/web01 \\
  -H "Authorization: Bearer $IANN_TOKEN" \\
  -d '{"address": "10.0.0.11", "environment": "prod", "profiles": ["linux"], "ssh": {"user": "iann"}}'
# {"changed": true, "created": true, "object": {...}, "diff": {"before": "", "after": "name: web01\\n..."}}
`)}
      ${table(['When', 'What happens'], [
        ['The change would make the configuration invalid', '<code>422</code> with IANN\'s <code>problems</code> (file:line, message, hint); nothing is saved. Problems that were already there are marked <code>new: false</code>'],
        ['A field IANN doesn\'t know, or of the wrong type', '<code>400</code> naming the field and listing the valid ones'],
        ['The name is defined in your own files', '<code>409</code> with where: the API only changes what it manages. Built-in checks and profiles can be replaced (e.g. <code>checks/linux-disk</code> for new thresholds)'],
        ['A section your own files set', '<code>409</code> with where; remove it there to manage it through the API. <code>server.listen</code>, <code>data_dir</code>, <code>tls_cert_file</code> and <code>tls_key_file</code> are read at start-up and stay in your file'],
        ['Secrets (webhook <code>url</code> and <code>headers</code>, SMTP <code>password</code>, OIDC <code>client_secret</code>)', 'Never returned: shown as <code>********</code>. Sending <code>********</code> back keeps the stored value. Prefer the <code>*_env</code> fields'],
      ])}
      <h3>Acting on checks</h3>
      <p><code>POST /api/action</code> acknowledges, comments on and rechecks hosts and services, by <code>keys</code> or by a <code>filter</code>, with an operator's or admin's token. It reaches only the environments the token's user can see. Downtimes have their own endpoint (<a href="#/docs/downtime">Downtime</a>). The UI's Problems, Hosts and Services pages do the same for the rows you tick.</p>
      ${code(`
curl -X POST https://iann.example.com/api/action \\
  -H "Authorization: Bearer $IANN_TOKEN" -H "Content-Type: application/json" \\
  -d '{"action": "ack", "filter": {"host_groups": ["web"], "states": ["CRITICAL"], "unhandled": true}, "comment": "Rolling restart", "expires": "1h"}'
`)}
      ${table(['Field', 'Means'], [
        ['<code>action</code>', '<code>ack</code>, <code>unack</code>, <code>comment</code>, <code>delete_comment</code> (with <code>id</code>) or <code>recheck</code>'],
        ['<code>keys</code>', 'Keys such as <code>web01</code> and <code>web01/disk</code>'],
        ['<code>filter</code>', 'Instead of keys: <code>hosts</code>, <code>services</code>, <code>host_groups</code>, <code>service_groups</code>, <code>environments</code> (globs), <code>states</code> and <code>unhandled: true</code> (HARD problems not acknowledged, in a downtime or explained by another problem). All given must match, and an empty filter is refused'],
        ['<code>comment</code>, <code>expires</code>, <code>sticky</code>', 'For <code>ack</code> and <code>comment</code>; see <a href="#/docs/acknowledging">Acknowledgements</a>'],
      ])}
      <p>The reply says how many objects <code>matched</code>, with any <code>errors</code> (such as <i>web01 is not in a problem state</i>), or how many rechecks were <code>scheduled</code>.</p>
      <h3>Users</h3>
      <p>Accounts have their own endpoints, as on the <b>Users</b> page. They need an admin's token (<code>manage_users</code>) and are kept in <code>data/users.json</code>, not in the configuration.</p>
      ${table(['Request', 'Does'], [
        ['<code>GET /api/users</code>', 'Every user, without password hashes'],
        ['<code>POST /api/users</code>', 'Create one: <code>username</code>, <code>name</code>, <code>email</code>, <code>role</code>, <code>environments</code>, <code>password</code> and <code>must_change_password</code>. Without a password IANN generates one, returns it once and asks for a new one at first sign-in'],
        ['<code>PUT /api/users/NAME</code>', 'Set <code>name</code>, <code>email</code>, <code>role</code>, <code>environments</code> and <code>disabled</code> (all of them: fields left out are cleared)'],
        ['<code>PUT /api/users/NAME/password</code>', 'Set the password to <code>password</code>, optionally with <code>must_change_password</code>. Ends the user\'s sessions. Not for single sign-on users'],
        ['<code>POST /api/users/NAME/reset</code>', 'Generate a password, returned once, that must be changed at first sign-in'],
        ['<code>DELETE /api/users/NAME</code>', 'Delete the user and their API tokens. Not your own account, and not the last admin'],
      ])}
      <h3>Ansible: the iann.iann collection</h3>
      <p>The collection is in <code>ansible/ansible_collections/iann/iann</code>. Install it with <code>ansible-galaxy collection install ansible/ansible_collections/iann/iann</code> (or <code>make ansible-build</code> for a tarball). There is a module per kind (<code>iann.iann.host</code>, <code>host_group</code>, <code>service</code>, <code>service_group</code>, <code>environment</code>, <code>check</code>, <code>command</code>, <code>profile</code>, <code>kubernetes_cluster</code>, <code>downtime</code>, <code>webhook</code>, <code>subscription</code>) whose options are the YAML fields, plus <code>iann.iann.settings</code>, <code>iann.iann.config_object</code> (any kind, fields as a dictionary), <code>iann.iann.config_info</code> (read) and <code>iann.iann.user</code> (accounts). They are idempotent, support check mode and <code>--diff</code>, and fail with IANN's problems and hints. Set <code>IANN_URL</code> and <code>IANN_TOKEN</code>, or the options once with <code>module_defaults</code>:</p>
      ${code(`
- hosts: localhost
  connection: local
  gather_facts: false
  module_defaults:
    group/iann.iann.iann:
      iann_url: https://iann.example.com
      iann_token: "{{ vault_iann_token }}"
  tasks:
    - name: Web servers
      iann.iann.host_group:
        name: web
        members: ["web*"]
        profiles: [linux]

    - name: Hosts from the inventory
      iann.iann.host:
        name: "{{ item }}"
        address: "{{ hostvars[item].ansible_host }}"
        environment: prod
        ssh: { user: iann }
      loop: "{{ groups['webservers'] }}"

    - name: HTTPS on every web server
      iann.iann.service:
        name: https
        host_groups: [web]
        command: http
        args: { url: "https://$HOSTADDRESS$/", expect_status: 200-399 }

    - name: Check defaults
      iann.iann.settings:
        section: defaults
        settings: { interval: 1m, max_attempts: 3 }

    - name: An operator for production
      iann.iann.user:
        name: alice
        email: alice@example.com
        role: operator
        environments: [prod]
        password: "{{ vault_alice_password }}"
        must_change_password: true
`)}
      ${callout('tip', 'A task describes the <b>whole</b> object, as the YAML does: options left out are removed. For an IANN run entirely by Ansible, keep <code>iann.yaml</code> to its <code>server:</code> block, so every other section can be set by Ansible.')}
      <p><code>iann.iann.user</code> is the exception: options left out keep their current value, so a task can change just the role of a single sign-on user. IANN stores only a hash, so the module sets <code>password</code> only when it creates the user, unless <code>update_password: always</code> (which then reports a change on every run). IANN refuses to delete, disable or demote the last admin.</p>` },
    { id: 'themes', title: 'Themes', html: `
      <p>Pick a theme with the palette button in the top bar, or under <b>Your profile → Appearance</b>. The choice is saved in your browser. Until you pick one, the server default applies.</p>
      ${table(['Theme', 'ID', 'Notes'], [
        ['System', '<code>system</code>', 'Midnight or Daylight, following your operating system. The default.'],
        ['Midnight', '<code>dark</code>', 'The original dark theme.'],
        ['Daylight', '<code>light</code>', 'Light, for bright rooms.'],
        ['Fjord', '<code>fjord</code>', 'Muted arctic blues, dark.'],
        ['Sand', '<code>sand</code>', 'Warm paper and ink, light.'],
        ['Phosphor', '<code>phosphor</code>', 'Green-screen terminal, monospace everywhere.'],
        ['High contrast', '<code>contrast</code>', 'Black and white. Status colours stay distinct with the common forms of colour blindness (OK blue, WARNING yellow, CRITICAL orange).'],
      ])}
      ${dThemes}
      <h3>Set the default</h3>
      ${code(`
server:
  theme: fjord                 # system (default) or any theme ID
  theme_css: themes/acme.css   # optional: your own themes (relative to this file)
`)}
      <h3>Add your own theme</h3>
      <p>A theme is one CSS block. Put it in the file named by <code>server.theme_css</code>; it appears in everyone's picker on their next page load. The file is re-read on every request, so you can edit it while IANN runs. <code>iann validate</code> reports a missing file or an unknown <code>server.theme</code>.</p>
      ${css(`
[data-theme="acme"] {
  --theme-label: "Acme";       /* name in the picker */
  color-scheme: light;         /* light or dark */
  --bg: #fafafa; --bg2: #f1f1f3; --panel: #fff; --panel-solid: #fff; --panel2: #f4f4f6;
  --border: rgba(0,0,0,.08); --border2: rgba(0,0,0,.16);
  --text: #18181b; --text2: #52525b; --text3: #a1a1aa; --hover: rgba(0,0,0,.04);
  --shadow: 0 8px 24px -12px rgba(0,0,0,.2); --glow: none;
  --accent: #e11d48; --accent2: #f59e0b;
  --ok: #16a34a; --warn: #d97706; --crit: #dc2626; --unk: #9333ea; --pend: #71717a;
}
`)}
      ${table(['Variable', 'Used for'], [
        ['<code>--bg --bg2</code>', 'Page background; inputs and code blocks'],
        ['<code>--panel --panel-solid --panel2</code>', 'Cards (may be translucent); menus and dialogs (opaque); buttons and raised areas'],
        ['<code>--border --border2</code>', 'Quiet and stronger borders'],
        ['<code>--text --text2 --text3</code>', 'Body text, secondary text, hints'],
        ['<code>--hover --shadow --glow</code>', 'Hover background, card shadow, page background image (<code>none</code> for flat)'],
        ['<code>--accent --accent2</code>', 'Links, focus, selection, the brand gradient and diagrams'],
        ['<code>--ok --warn --crit --unk --pend</code>', 'The status colours, everywhere: pills, charts, heat map, diagrams'],
      ])}
      <p>Everything else is derived from these, and a theme may override it too: <code>--brand-grad</code> (primary buttons), <code>--on-accent</code> and <code>--on-status</code> (text on the gradient and on solid status colours), <code>--err-text</code>, <code>--warn-text</code>, <code>--side-bg</code>, <code>--topbar-bg</code>, <code>--overlay</code>, <code>--syn-key --syn-str --syn-num --syn-var</code> (YAML highlighting), <code>--font</code> and <code>--mono</code>.</p>
      ${callout('tip', '💡 To adjust a built-in theme, use its ID and set only what you want to change: <code>[data-theme="dark"] { --accent: #e11d48; }</code>. A new theme must set every base colour above; <code>iann validate</code> warns if one is missing. Copy a theme from <code>/themes.css</code> as a starting point.')}` },
    { id: 'history', title: 'History', html: `
      <p>IANN keeps its history in <code>data/history/</code>, in append-only JSON lines with one file per day. Every event is written there as it happens: state changes, notifications, acks, comments, downtimes, flapping, configuration and SSH. So are the moments each object enters and leaves a downtime. <code>state.json</code> holds only the current state.</p>
      ${dHistory}
      <p>Days older than <code>server.history_retention</code> (default <code>400d</code>) are deleted, at start and every six hours. The files are plain text: <code>grep</code> them, back them up, or ship them elsewhere. When an older IANN's <code>state.json</code> still holds events, they move to the history the first time it starts.</p>
      ${code(`
server:
  history_retention: 400d   # at least 1d
`)}
      <h3>The event log</h3>
      <p>The <b>Events</b> page and <code>GET /api/v1/events</code> filter on the server, over the whole history, newest first. <b>Load older</b> fetches the next page.</p>
      ${table(['Parameter', 'What'], [
        ['<code>type</code>', '<code>state</code>, <code>notification</code>, <code>ack</code>, <code>comment</code>, <code>downtime</code>, <code>flapping</code>, <code>config</code>, <code>ssh</code> or <code>system</code>'],
        ['<code>problems=1</code>', 'Only state changes to a problem'],
        ['<code>suppressed=1</code>', 'Only problems that were not notified, and why'],
        ['<code>key</code>', 'One object, or every object on a host'],
        ['<code>q</code>', 'Text anywhere in the event'],
        ['<code>since</code>, <code>until</code>', 'RFC 3339, or back from now: <code>24h</code>, <code>7d</code>'],
        ['<code>limit</code>', 'Default 500, at most 5000'],
        ['<code>before</code>', 'Only events with a smaller <code>id</code>: pass the smallest id you have for the next page. Fewer than <code>limit</code> events means there are no more'],
      ])}
      ${code(`
curl -s -H "Authorization: Bearer $IANN_TOKEN" \\
  "https://iann.example.com/api/v1/events?problems=1&since=7d&limit=100"
`)}
      <p>Events come back oldest first, and you see only what your role and environments allow.</p>
      <h3>Timeline</h3>
      <p>Each host and service page has a <b>Timeline</b> of its HARD states over the last 24 hours, 7 days or 30 days, with the share of time in each state. Time in downtime is striped and not counted. SOFT states count as the HARD state before them, so a problem that recovered before it was confirmed does not show. <code>GET /api/v1/timeline?key=web01/disk&amp;since=7d</code> returns the same segments: <code>from</code>, <code>to</code>, <code>status</code> and <code>downtime</code>. PENDING means IANN has no result for that time, for example before its history starts.</p>` },
    { id: 'reports', title: 'Availability reports', html: `
      <p><b>Reports</b> in the sidebar shows how much of a period each check spent in each HARD state, built from the <a href="#/docs/history">history</a>. Pick the period (last 7, 30 or 90 days, this month or last month), whether to show hosts and services or roll them up by host group, service group or environment, and download the table as CSV.</p>
      ${dReport}
      <p><b>Availability</b> is the share of the <i>counted</i> time spent in OK. Time in downtime is not counted: it is shown in its own column, so planned maintenance does not lower the figure. Neither is time without results (<b>No data</b>), such as before the history starts or before a check first ran. SOFT states count as the HARD state before them. A row with nothing counted shows <i>no data</i>. Rows are sorted worst first.</p>
      <p>A group adds up the time of its checks: a host group covers its hosts' host checks and their services, a service group its services, an environment everything in it. You see only the environments your account may see. Hosts are DOWN when their check is CRITICAL.</p>
      ${table(['Parameter', 'What'], [
        ['<code>since</code>, <code>until</code>', 'RFC 3339, or back from now (<code>30d</code>). Default: the last 30 days'],
        ['<code>by</code>', '<code>object</code> (default), <code>host_group</code>, <code>service_group</code> or <code>environment</code>'],
        ['<code>kind</code>', '<code>host</code> or <code>service</code>; default both'],
        ['<code>environment</code>', 'Only this environment'],
        ['<code>format=csv</code>', 'A CSV file instead of JSON: percentages and seconds in each state'],
      ])}
      ${code(`
curl -s -H "Authorization: Bearer $IANN_TOKEN" \\
  "https://iann.example.com/api/v1/reports/availability?by=service_group&since=30d&format=csv"
`)}
      <p>Each JSON row has <code>name</code>, <code>objects</code>, <code>availability</code>, <code>ok_pct</code>, <code>warning_pct</code>, <code>critical_pct</code>, <code>unknown_pct</code>, and the seconds in <code>ok</code>, <code>warning</code>, <code>critical</code>, <code>unknown</code>, <code>downtime</code> and <code>no_data</code>. A token needs the <code>read</code> scope.</p>` },
    { id: 'passive', title: 'Passive checks', html: `
      <p>Some things IANN can't or shouldn't check itself: a nightly backup, a batch job, a host behind a firewall. A <b>passive</b> service runs nothing. Whatever does the work submits the result, and IANN treats it like any other check: SOFT and HARD states, notifications, acks, downtime, flapping, dependencies and <code>/metrics</code>.</p>
      ${dPassive}
      ${code(`
services:
  - name: nightly-backup
    hosts: [db01]
    passive: true
    freshness: 26h     # no result for 26h → CRITICAL "no result received"
`)}
      <p>A passive service has no <code>check</code>, <code>command</code>, <code>args</code> or <code>run_on</code>. A result counts at once (HARD) unless you set <code>max_attempts</code>. Without <code>freshness</code> it is never stale, and it stays PENDING until the first result arrives.</p>
      <h3>Freshness</h3>
      <p>With <code>freshness</code>, silence is a problem too: if no result arrives for that long, the service turns CRITICAL with the error kind <b>stale</b>. That happens once per freshness period, not every few seconds. The clock starts at the last result, or when IANN started, so a restart doesn't make everything stale at once. The next submitted result ends it.</p>
      <h3>Submitting results</h3>
      <p>Send results to <code>POST /api/v1/results</code> with an API token. Give the token the <code>results:write</code> scope: it can then submit results and do nothing else, not even read. The token's user needs the operator or admin role.</p>
      ${code(`
curl -s -H "Authorization: Bearer $IANN_TOKEN" -X POST https://iann.example.com/api/v1/results \\
  -d '{"host": "db01", "service": "nightly-backup", "status": 0, "output": "backup OK | size=12GB"}'
`)}
      ${table(['Field', 'What'], [
        ['<code>host</code> and <code>service</code>, or <code>key</code>', 'Which service: <code>"key": "db01/nightly-backup"</code>, or just the name of a service without a host'],
        ['<code>status</code>', '<code>0</code>–<code>3</code>, or <code>"OK"</code>, <code>"WARNING"</code>, <code>"CRITICAL"</code>, <code>"UNKNOWN"</code>'],
        ['<code>output</code>', 'Plugin output: the first line is the status text, perfdata goes after <code>|</code>, and more lines become the long output'],
      ])}
      <p>Send one result, a list, or <code>{"results": [...]}</code> (up to 1000). The reply says how many were accepted and gives each one's status or error. A single result that fails returns its error: <code>404</code> for an unknown service, <code>409</code> for a service that IANN runs itself (it takes no submitted results), <code>400</code> for a bad status.</p>
      <h3>From a script: iann submit</h3>
      ${code(`
export IANN_URL=https://iann.example.com IANN_TOKEN=iann_…
if /usr/local/bin/backup.sh; then
  iann submit db01/nightly-backup OK "backup finished"
else
  iann submit db01/nightly-backup CRITICAL "backup failed (exit $?)"
fi
`)}
      <p><code>iann submit KEY STATUS [OUTPUT]</code> takes <code>-url</code> and <code>-token</code> instead of the environment variables. An output of <code>-</code> reads standard input, so <code>backup.sh 2&gt;&amp;1 | iann submit db01/nightly-backup OK -</code> sends the job's own output.</p>
      <h3>Ping URLs</h3>
      <p>For the simplest cron jobs, a passive service can have a <b>ping URL</b>: no token, no JSON, just <code>curl</code>. On the service's page, <b>Create ping URL</b> (operators and admins, or <code>POST /api/v1/ping-urls</code> with <code>{"key": "db01/nightly-backup"}</code>). The URL is shown once and stored hashed. <b>New URL</b> replaces it, so a leaked URL is easy to rotate. Anyone with the URL can report results for that one service, and nothing else.</p>
      ${code(`
0 2 * * *  backup.sh && curl -fsS https://iann.example.com/api/v1/ping/SECRET >/dev/null \\
                     || curl -fsS https://iann.example.com/api/v1/ping/SECRET/fail >/dev/null
`)}
      ${table(['Request', 'Result'], [
        ['<code>GET</code> or <code>POST /api/v1/ping/SECRET</code>', 'OK'],
        ['<code>/api/v1/ping/SECRET/fail</code>', 'CRITICAL'],
        ['<code>/api/v1/ping/SECRET/0</code> … <code>/api/v1/ping/SECRET/3</code>, or a name such as <code>/api/v1/ping/SECRET/warning</code>', 'That state'],
        ['A <code>POST</code> body (up to 10 KiB)', 'The output, as plugin output: perfdata after <code>|</code>, more lines are long output. Without one: "ping received"'],
      ])}
      <p>Pings are recorded in the audit log as <code>results.ping</code>.</p>` },
    { id: 'self-monitoring', title: 'Monitoring IANN itself', html: `
      <p>Who watches the watcher? A monitor that has stopped looks just like one with nothing to report. IANN watches itself three ways.</p>
      ${dSelf}
      <h3>The iann-health service</h3>
      <p>Every IANN has a standalone service, <code>iann-health</code>, that checks IANN itself every 30 seconds. It alerts through your subscriptions like any other check.</p>
      ${table(['State', 'When'], [
        ['CRITICAL', 'Checks are more than 3× their interval late (the scheduler or the workers can\'t keep up), the last 3 notification deliveries failed (email or webhooks), or the state could not be saved'],
        ['WARNING', 'The work queue is 90% full, or the configuration on disk has errors (IANN keeps running the last good one)'],
        ['OK', 'Otherwise. The output and perfdata give the number of checks, overdue checks, lag, queue depth, busy workers and failed deliveries in a row'],
      ])}
      <p>Turn it off with <code>server.self_check: false</code>. Three failed deliveries in a row raise a CRITICAL, as well as the event log entry for each. A subscription with only webhooks will still hear about failing email, and the other way round.</p>
      <h3>GET /api/health</h3>
      <p>No login needed. It returns <code>200 {"ok": true, "reasons": []}</code> when IANN is healthy, and <code>503</code> with the reasons when it isn't: the scheduler has stopped, checks are overdue, the queue is full, notifications are failing, the state can't be saved, or the configuration has errors. <code>?verbose=1</code> adds the numbers (checks, overdue, lag, queue, workers, failures), never host or service names. Use <code>?live=1</code> for a Kubernetes liveness probe: it fails only when the scheduler has stopped, which a restart can fix and a configuration error can't.</p>
      <h3>Heartbeat to a dead man's switch</h3>
      <p>The first two can't tell you that IANN has died, or that the machine it runs on has. A <b>heartbeat</b> can: IANN pings a URL every minute, and an outside service such as healthchecks.io, Cronitor, or a PagerDuty or Opsgenie heartbeat alerts you when the pings stop. IANN pings only while it is healthy, so a hung or broken IANN goes quiet too.</p>
      ${code(`
server:
  heartbeat:
    url_env: IANN_HEARTBEAT_URL   # e.g. https://hc-ping.com/your-uuid; keep it out of the config
    every: 1m
`)}
      <p>The event log records when pings start failing and when they work again (not every ping), and when they are held back because IANN is unhealthy. The URL is never logged.</p>` },
    { id: 'metrics', title: 'Prometheus metrics', html: `
      <p><code>GET /metrics</code> serves every check's state and performance data, plus IANN's own internals, in the Prometheus text format. Prometheus keeps the history and Grafana draws the graphs. Any plugin that prints perfdata becomes a graph, with no time-series database in IANN.</p>
      ${dMetrics}
      <h3>Scraping</h3>
      <p>The endpoint needs an API token for a user with the <b>view</b> permission. A viewer restricted to some environments sees only those. Create a user such as <code>prometheus</code> with the viewer role, give it a token with <code>iann token create prometheus -name scrape -scopes read</code> (or sign in as it: <b>Profile</b> → <b>API tokens</b>), and save the token in a file Prometheus can read:</p>
      ${code(`
scrape_configs:
  - job_name: iann
    metrics_path: /metrics
    scheme: https
    authorization:
      credentials_file: /etc/prometheus/iann.token
    static_configs:
      - targets: ['iann.example.com:8080']
`)}
      <p>On a trusted network, <code>server.metrics.public: true</code> serves the endpoint without a token, and then it shows every environment. <code>server.metrics.enabled: false</code> turns it off (404).</p>
      <h3>What is exported</h3>
      ${table(['Metric', 'Labels', 'Value'], [
        ['<code>iann_check_state</code>', 'key, host, service, env, kind', '0 OK, 1 WARNING, 2 CRITICAL, 3 UNKNOWN. Pending checks are left out'],
        ['<code>iann_check_hard</code>', '〃', '1 when the state is HARD, 0 while SOFT'],
        ['<code>iann_check_acknowledged</code><br><code>iann_check_in_downtime</code><br><code>iann_check_flapping</code><br><code>iann_check_unreachable</code>', '〃', '1 or 0. Unreachable includes a dependency being down'],
        ['<code>iann_check_duration_seconds</code>', '〃', 'How long the last run took'],
        ['<code>iann_check_last_run_timestamp_seconds</code>', '〃', 'When it last ran (Unix time)'],
        ['<code>iann_perfdata</code>', 'key, host, service, env, label, uom', 'Each perfdata value, in its own unit'],
        ['<code>iann_perfdata_warn</code><br><code>_crit</code><br><code>_min</code><br><code>_max</code>', '〃', 'Its thresholds and bounds. A threshold appears only when it is one number (<code>80</code><br><code>80:</code><br><code>~:80</code>), not a range such as <code>10:20</code>'],
        ['<code>iann_healthy</code>', '', '1 when <code>GET /api/health</code> would say OK'],
        ['<code>iann_checks</code><br><code>iann_checks_overdue</code><br><code>iann_scheduler_lag_seconds</code>', '', 'See Monitoring IANN itself'],
        ['<code>iann_queue_depth</code><br><code>iann_queue_capacity</code><br><code>iann_workers</code><br><code>iann_workers_busy</code>', '', 'The work queue and workers'],
        ['<code>iann_notifications_total</code>', 'channel, result', 'Deliveries since start: channel <code>email</code> or <code>webhook NAME</code>, result <code>sent</code> or <code>failed</code>'],
        ['<code>iann_checks_run_total</code>', '', 'Check results processed since IANN started; <code>rate()</code> gives checks per second'],
        ['<code>iann_config_reloads_total</code>', 'result', 'Configuration loads: <code>ok</code> or <code>failed</code>'],
        ['<code>iann_config_errors</code>', '', 'Errors in the configuration on disk'],
        ['<code>iann_ssh_connections</code>', '', 'Open pooled SSH connections'],
        ['<code>iann_build_info</code><br><code>iann_start_time_seconds</code>', 'version', 'Version, and when IANN started'],
      ])}
      <h3>Grafana</h3>
      <p>Import <code>contrib/grafana/iann-dashboard.json</code> and pick your Prometheus data source. It shows IANN's health, counts by state, a table of problems, a perfdata graph you filter by environment, host, service and label, check durations, scheduler lag, the queue and notifications.</p>
      <p>Some useful queries: problems nobody is handling, <code>(iann_check_state &gt; 0) unless on(key) (iann_check_acknowledged == 1 or iann_check_in_downtime == 1)</code>; disk usage as a share of its critical threshold, <code>iann_perfdata{service="disk"} / on(key, label) iann_perfdata_crit</code>.</p>` },
    { id: 'audit', title: 'Audit log', html: `
      <p>IANN records every request that changes something, whether it succeeded or not, in an append-only audit log. Reading pages and the API is not recorded. Admins see it under <b>Audit log</b> in the sidebar.</p>
      ${dAudit}
      <p><b>Behind a reverse proxy</b> every request comes from the proxy. Set <code>server.trusted_proxies</code> to the proxy's address or network (<code>[10.0.0.0/8]</code>, <code>[192.168.1.5]</code>) and IANN takes the client's address from <code>X-Forwarded-For</code>, for the audit log, the session list and the sign-in rate limit. It reads the header from the right and skips trusted proxies, so the address is the first one a trusted proxy saw; a client that sends its own header cannot forge it. From any other peer the header is ignored. Make the proxy set (append to) <code>X-Forwarded-For</code>, as nginx's <code>$proxy_add_x_forwarded_for</code> and most ingress controllers do.</p>
      ${table(['Field', 'What'], [
        ['<code>time</code>', 'When, in UTC'],
        ['<code>user</code>', 'Who. For a failed sign-in, the user name that was tried'],
        ['<code>auth</code>', 'How: <code>password</code> or <code>oidc</code> for sign-ins, <code>session</code> for the web UI, <code>token:NAME</code> for the API (so changes made by Ansible show as <code>token:ansible</code>, or whatever you named its token)'],
        ['<code>ip</code>', 'The client\'s address. Behind a reverse proxy, list the proxy in <code>server.trusted_proxies</code>, or this is the proxy\'s address'],
        ['<code>action</code>', 'What was done (see below)'],
        ['<code>target</code>', 'What it was done to: <code>hosts/web01</code>, <code>settings/notifications</code>, check keys, a user, a token or a host:port'],
        ['<code>detail</code>', 'A summary: the fields a configuration change touched (<code>created</code>, <code>changed: address, groups</code>), an ack\'s comment and expiry, a role change, a key fingerprint. For a failure, the error. Never a password or a secret'],
        ['<code>status</code>, <code>ok</code>', 'The HTTP status, and whether it worked. Refusals (403) are recorded too'],
      ])}
      <p>Actions: <code>login</code>, <code>logout</code>; <code>config.put</code>, <code>config.delete</code>, <code>config.reload</code> (UI, API and Ansible); <code>ack</code>, <code>unack</code>, <code>comment</code>, <code>delete_comment</code>, <code>recheck</code>, <code>check.run</code>; <code>downtime.add</code>, <code>downtime.remove</code>; <code>user.create</code>, <code>user.update</code>, <code>user.delete</code>, <code>user.reset_password</code>, <code>user.set_password</code>, <code>password.change</code>, <code>profile.update</code>, <code>subscriptions.update</code>; <code>token.create</code>, <code>token.revoke</code>; <code>ssh.approve</code>, <code>ssh.reject</code>, <code>ssh.forget</code>, <code>ssh.install_key</code>, <code>connection.diagnose</code>; <code>hosts.discover</code>, <code>hosts.register</code>, <code>hosts.remove</code>; <code>k8s.add</code>, <code>k8s.remove</code>, <code>k8s.test</code>; <code>notifications.test</code>.</p>
      <h3>The file</h3>
      <p>The log is <code>data/audit.log</code>: one JSON object per line, readable only by IANN's user. At 10 MiB it moves to <code>audit.log.1</code>, and so on up to <code>audit.log.5</code>; the oldest is deleted. To keep it longer or ship it to a SIEM, tail the file with your log shipper.</p>
      <h3>The API</h3>
      <p><code>GET /api/v1/audit</code> needs an admin. It returns entries newest first, filtered by <code>user</code>, <code>action</code> (exact, or a prefix ending in a dot such as <code>config.</code>), <code>q</code> (text anywhere), <code>since</code> and <code>until</code> (RFC 3339, or back from now: <code>24h</code>, <code>7d</code>), <code>failed=1</code> and <code>limit</code> (default 200, at most 5000).</p>
      ${code(`
curl -s -H "Authorization: Bearer $IANN_TOKEN" \\
  "https://iann.example.com/api/v1/audit?action=config.&since=7d"
`)}` },
    { id: 'troubleshooting', title: 'Troubleshooting', html: `
      <p>Every failed check is classified. The error kind appears as a red tag next to the check, with a hint about what to do.</p>
      ${table(['Error kind', 'Meaning', 'Usual fix'], [
        ['<span class="tag err">exec_error</span>', 'The command could not run or ended abnormally: killed by a signal, an exit code outside 0–3, no <code>/bin/sh</code> in a container or pod, or the connection broke mid-command', 'Read the output and hint. An <i>internal error in check</i> is a bug in IANN: please report it'],
        ['<span class="tag err">command_not_found</span>', 'Exit 127: the binary doesn\'t exist on the target', 'Install the plugin or fix the path'],
        ['<span class="tag err">permission_denied</span>', 'Exit 126: not executable', '<code>chmod +x</code> the plugin'],
        ['<span class="tag err">timeout</span>', 'Didn\'t finish within <code>timeout</code>', 'Raise the timeout or find out why it\'s slow'],
        ['<span class="tag err">ssh_auth</span>', 'Key or password not accepted, or the account is locked after failed logins (pam_faillock)', 'Install IANN\'s key, check the user; for a lock, wait or run <code>faillock --user USER --reset</code>'],
        ['<span class="tag err">ssh_host_key</span>', 'Host key unknown or changed', 'Verify, then approve under SSH &amp; Keys'],
        ['<span class="tag err">ssh_connect</span>', 'Refused, DNS failure or timeout reaching sshd; or sshd hung up during login', 'Check the address, port, firewall, sshd. If sshd hung up, its log on the host says why: PAM account rules, a leftover <code>/run/nologin</code>, <code>AllowUsers</code>, <code>MaxStartups</code>'],
        ['<span class="tag err">conn_auth</span>', 'Docker, kubectl or WinRM credentials rejected: Docker socket permission, Kubernetes RBAC (pods/exec), WinRM user or password', 'Follow the hint: socket group, RBAC, the WinRM user and <code>password_env</code>'],
        ['<span class="tag err">conn_connect</span>', 'Cannot reach the target: no Docker socket, no such container or pod (or it is stopped), kubectl cannot reach the API server, nothing on the WinRM port', 'Check the name, that it runs, and the network. <b>Test connection</b> on the host page shows the failing step.'],
        ['<span class="tag err">network</span>', 'Built-in probe couldn\'t connect', 'Check DNS, the port, the TLS certificate'],
        ['<span class="tag err">bad_output</span>', 'Plugin printed nothing', 'Plugins must print a status line'],
        ['<span class="tag err">config</span>', 'Invalid argument or key file', 'Fix the configuration'],
        ['<span class="tag err">k8s_auth</span>', 'The cluster rejected IANN\'s credentials, or an exec plugin failed', 'Renew the token or log in again (e.g. <code>aws sso login</code>)'],
        ['<span class="tag err">k8s_forbidden</span>', 'RBAC doesn\'t allow IANN to list something', '<code>iann k8s rbac | kubectl apply -f -</code>'],
        ['<span class="tag err">k8s_api</span>', 'The API server answered with an error or isn\'t ready', 'Check the control plane; the output has the API\'s message'],
        ['<span class="tag err">k8s_workload</span>', 'A pod or workload is failing (the reason is shown)', 'Run the <code>kubectl</code> command next to it'],
        ['<span class="tag err">stale</span>', 'A passive service received no result within its <code>freshness</code>', 'Check that the job still runs and can reach IANN with its token (see Passive checks)'],
      ])}
      <div class="doc-grid">
        <div class="doc-card"><b>iann test KEY</b><p>Runs one check now and prints the output, the exact command, where it ran, the exit code, stderr and a hint.</p></div>
        <div class="doc-card"><b>Run now &amp; show output</b><p>The same thing from a check's page in the UI.</p></div>
        <div class="doc-card"><b>iann validate</b><p>Lists every configuration problem with file:line and suggestions.</p></div>
        <div class="doc-card"><b>Defined at</b><p>Every check links to the YAML line that created it.</p></div>
      </div>
      <h3>An alert didn't arrive</h3>
      <p>Open <b>Events</b> and filter on notifications: every delivery is logged as <i>emailed</i>, <i>sent to webhook</i>, <i>NOT SENT</i> or <i>FAILED</i> with the reason. Only HARD changes alert, and a roll-up sends when its window closes. A HARD change that was held back, because the problem was acknowledged or its host is down, is marked <i>not notified</i> with the reason: choose <b>Not notified</b> to list them (see <a href="#/docs/notifications">When IANN stays silent</a>).</p>
      ${table(['In the Events log', 'Meaning', 'Fix'], [
        ['<code>NOT SENT (no SMTP configured)</code>', 'The subscription has email recipients but no server', 'Add <code>notifications.smtp</code>, or use webhooks'],
        ['<code>environment variable … (url_env) is not set</code>', 'IANN was started without the webhook\'s variable', 'Export it where IANN runs (systemd <code>Environment=</code>, Docker <code>-e</code>)'],
        ['<code>HTTP 400</code>', 'The service rejected the message', 'Check <code>type</code> matches the service; for <code>generic</code>, check the body template'],
        ['<code>HTTP 401 / 403 / 404</code>', 'Bad, revoked or deleted webhook URL or token', 'Create a new webhook in the service and update the URL'],
        ['<code>HTTP 429 / 5xx</code>, timeouts', 'Rate limit or outage; retried twice', 'Usually passes on its own; raise <code>timeout</code> for slow endpoints'],
      ])}
      <p>Use <b>Send test</b> on the Notifications page to try an email server or webhook without waiting for a real alert.</p>
      <h3>Upgrading IANN</h3>
      <p>Coming from 0.x? Read <a href="#/docs/upgrading">Upgrading to 1.0</a> first. Replace the binary (or the image) and start it again. IANN keeps its own records in the data directory (<code>server.data_dir</code>, or <code>$IANN_DATA_DIR</code>). Each of these files carries a format version:</p>
      ${table(['File', 'Holds'], [
        ['<code>users.json</code>', 'Local accounts, roles, password hashes, personal subscriptions'],
        ['<code>sessions.json</code>', 'Signed-in browsers (hashed)'],
        ['<code>tokens.json</code>', 'API tokens (hashed)'],
        ['<code>audit.log</code>', 'The audit log (JSON lines; <code>audit.log.1</code>…<code>.5</code> are older)'],
        ['<code>pings.json</code>', 'Ping URLs of passive services (hashed)'],
        ['<code>state.json</code>', 'The current state of every check'],
        ['<code>history/</code>', 'The event log and downtime history, one JSON-lines file per stream and day (see History)'],
        ['<code>downtimes.json</code>', 'Ad-hoc downtimes (the UI, the API and <code>iann downtime</code>)'],
      ])}
      <p>When a new IANN finds a file in an older format, it first copies it to <code>NAME.vN.bak</code> (<code>N</code> is the old version), then upgrades it. A file written by a <b>newer</b> IANN is never touched: IANN refuses to start and says which file and versions are involved. To go back to an older IANN after an upgrade, stop IANN and put the <code>.bak</code> files back. Changes made since the upgrade are lost. The YAML IANN writes (<code>objects.yaml</code>, <code>hosts.yaml</code>, <code>kubernetes.yaml</code>) and the <code>ssh/</code> directory are not versioned. What changed in each release is in <code>CHANGELOG.md</code>.</p>` },
    { id: 'reference', title: 'Configuration reference', html: `
      <h3>Top level</h3>${ref([['version', 'int', '1', 'Configuration format, main file only (see Configuration)'], ['include', 'list', '', 'More files, globs or directories (relative to this file)']])}
      <h3>server</h3>${ref([['listen', 'string', ':8080', 'Address for the web UI'], ['data_dir', 'path', './data', 'State, users and keys (relative to the config file), and the configuration IANN writes itself: <code>kubernetes.yaml</code> (Add cluster), <code>hosts.yaml</code> (host wizard) and <code>objects.yaml</code> (groups and services added in the UI)'], ['title', 'string', 'IANN', 'UI and email title'], ['base_url', 'url', '', 'Used for links in emails'], ['tls_cert_file / tls_key_file', 'path', '', 'Serve HTTPS directly'], ['tls_cert / tls_key', 'path', '', 'Deprecated: use tls_cert_file / tls_key_file'], ['trusted_proxies', 'list', '', 'Reverse proxies (CIDRs or addresses) whose <code>X-Forwarded-For</code> gives the client\'s address, for the audit log, sessions and the sign-in limit (see Audit log)'], ['workers', 'int', '32', 'Checks run in parallel. Size it from checks per second × average check time × 2 (see Scale and tuning)'], ['session_ttl', 'duration', '12h', 'Login session lifetime'], ['theme', 'string', 'system', 'Default UI theme: system, dark, light, fjord, sand, phosphor, contrast or a custom ID'], ['theme_css', 'path', '', 'CSS file with your own themes (relative to the config file)'], ['self_check', 'bool', 'true', 'The iann-health service (see Monitoring IANN itself)'], ['history_retention', 'duration', '400d', 'How long data/history keeps events (see History)'], ['heartbeat', 'map', '', 'url or url_env, every (default 1m): ping a dead man\'s switch while IANN is healthy'], ['metrics', 'map', 'enabled', 'enabled (default true), public (default false: needs an API token). See Prometheus metrics']])}
      <h3>auth.oidc</h3>${ref([['issuer', 'url', '', 'Identity provider (https; http only for localhost)'], ['client_id', 'string', '', 'IANN\'s client ID at the provider'], ['client_secret_env / client_secret', 'string', '', 'Environment variable holding the secret (preferred), or the secret. Neither: a public client (PKCE only)'], ['redirect_url', 'url', 'base_url + /api/oidc/callback', 'Callback registered at the provider; the path must be /api/oidc/callback'], ['scopes', 'list', 'openid profile email', 'openid is always added'], ['label', 'string', 'Sign in with SSO', 'Button text'], ['username_claim', 'string', 'preferred_username', 'Claim for the IANN username (email if missing)'], ['groups_claim', 'string', 'groups', 'Claim with the groups; a dotted path works (realm_access.roles)'], ['roles', 'map', '', 'admin / operator / viewer → groups ("*" = everyone). Set: the role follows the groups at each sign-in'], ['default_role', 'string', '', 'Role for people in no listed group; empty refuses them']])}
      <h3>defaults</h3>${ref([['interval', 'duration', '60s', 'Normal check interval'], ['retry_interval', 'duration', '15s', 'Interval while SOFT'], ['max_attempts', 'int', '3', 'Failures before HARD'], ['timeout', 'duration', '30s', 'Per-check timeout'], ['environment', 'string', 'prod (starter) / default', 'For objects that don\'t name one'], ['host_check', 'string', 'host-alive', 'Check for hosts; "none" disables it'], ['connection', 'enum', 'local', 'Connection of hosts that name none and have no connection block: ssh | docker | kubectl | winrm | local (see Connections)'], ['flap_detection', 'bool', 'true', 'Pause the alerts of checks whose results keep changing state (see Flapping)'], ['flap_threshold_high', '%', '20', 'Share of state changes in the last 21 results that starts flapping'], ['flap_threshold_low', '%', '5', 'Share below which flapping stops; lower than flap_threshold_high']])}
      <h3>ssh</h3>${ref([['user', 'string', 'iann', 'Default SSH user'], ['port', 'int', '22', ''], ['key_file', 'path', '', 'Extra private key'], ['password_env', 'string', '', 'Env var holding a password'], ['use_agent', 'bool', 'true', 'Use ssh-agent keys'], ['host_key_policy', 'enum', 'tofu', 'tofu | prompt | strict | insecure'], ['enable_for_all_hosts', 'bool', 'false', 'Deprecated: use defaults.connection: ssh'], ['connect_timeout', 'duration', '10s', '']])}
      <h3>hosts[]</h3>${ref([['name', 'string', '', 'Unique; letters, digits, . _ - (no /)'], ['address', 'string', 'name', 'IP or DNS name'], ['environment', 'string', 'defaults', 'Environment the host and its checks belong to'], ['groups', 'list', '', 'Host groups (created if undeclared)'], ['parents', 'list', '', 'Hosts this one is reached through (router, switch, hypervisor). When all are down it is unreachable and does not alert. See Dependencies'], ['check', 'string', 'host-alive', 'Check/command, or "none"'], ['connection', 'enum', 'its block\'s type, else defaults.connection, else local', 'How IANN reaches the host: ssh | docker | kubectl | winrm | local (see Connections)'], ['ssh', 'map', '', 'SSH settings (below); implies connection: ssh'], ['docker', 'map', '', 'Docker settings (below); implies connection: docker'], ['kubectl', 'map', '', 'kubectl settings (below); implies connection: kubectl'], ['winrm', 'map', '', 'WinRM settings (below); implies connection: winrm'], ['profiles', 'list', '', 'Service bundles to add, e.g. [linux]'], ['vars', 'map', '', 'Custom macros'], ['tags, description, notes, notes_url', '', '', 'Shown in the UI; notes_url becomes a Runbook button']])}
      <h3>hosts[].ssh</h3>${ref([['enabled', 'bool', 'true with an ssh block', 'false: run this host\'s checks locally even though defaults.connection is ssh'], ['user', 'string', 'ssh.user', 'SSH login user'], ['port', 'int', '22', 'SSH port'], ['key_file', 'path', 'IANN\'s key', 'Private key for this host'], ['password_env', 'string', '', 'Environment variable with a password (key login is preferred)'], ['via', 'string', '', 'Jump host: an ssh host\'s name, or [user@]address[:port] (see Connections)']])}
      <h3>hosts[].docker</h3>${ref([['container', 'string', 'the host\'s address', 'Container name or ID'], ['user', 'string', 'the image\'s', 'User to run as in the container'], ['socket', 'string', 'docker.socket', 'Docker API: unix:///path or tcp://host:port. With via: on the via host (default unix:///var/run/docker.sock)'], ['via', 'string', '', 'Reach the Docker API through this SSH host: a host\'s name, or [user@]address[:port]']])}
      <h3>hosts[].kubectl</h3>${ref([['pod', 'string', 'the host\'s address', 'Pod name'], ['namespace', 'string', 'kubectl.namespace', 'Namespace of the pod'], ['container', 'string', 'the pod\'s default', 'Container in the pod'], ['cluster', 'string', '', 'A kubernetes[] entry whose kubeconfig and context to use'], ['context', 'string', 'kubectl.context', 'kubeconfig context'], ['kubeconfig', 'path', 'kubectl.kubeconfig', 'kubeconfig file'], ['via', 'string', '', 'Reach the API server through this SSH host: a host\'s name, or [user@]address[:port]']])}
      <h3>hosts[].winrm</h3>${ref([['user', 'string', 'winrm.user', 'user, DOMAIN\\user or user@domain'], ['password_env', 'string', 'winrm.password_env', 'Environment variable with the password'], ['port', 'int', '5985 / 5986 with https', 'WinRM port'], ['https', 'bool', 'winrm.https', 'Use the HTTPS listener'], ['insecure', 'bool', 'winrm.insecure', 'HTTPS: don\'t verify the certificate'], ['auth', 'enum', 'winrm.auth', 'ntlm | basic']])}
      <h3>docker</h3>${ref([['socket', 'string', 'unix:///var/run/docker.sock or $DOCKER_HOST', 'Docker API of the docker connection']])}
      <h3>kubectl</h3>${ref([['binary', 'path', 'kubectl', 'kubectl to run'], ['kubeconfig', 'path', 'kubectl\'s own', 'Default kubeconfig'], ['context', 'string', 'current context', 'Default context'], ['namespace', 'string', 'default', 'Default namespace']])}
      <h3>winrm</h3>${ref([['user', 'string', '', 'Default WinRM user'], ['password_env', 'string', '', 'Environment variable with the password'], ['port', 'int', '5985 / 5986 with https', ''], ['https', 'bool', 'false', 'HTTPS listener; over HTTP, NTLM encrypts every message'], ['insecure', 'bool', 'false', 'HTTPS: don\'t verify the certificate'], ['ca_file', 'path', 'system CAs', 'CA for the HTTPS certificate'], ['auth', 'enum', 'ntlm', 'ntlm | basic (basic needs https, or AllowUnencrypted on the host)'], ['connect_timeout', 'duration', '10s', '']])}
      <h3>environments[]</h3>${ref([['name', 'string', '', 'Referred to by hosts, services and clusters, and by users\' environment limits'], ['description', 'string', '', 'Shown in the UI'], ['color', 'string', 'a theme colour', 'CSS colour of the environment\'s tag, e.g. #d9534f']])}
      <h3>services[]</h3>${ref([['name', 'string', '', 'Unique per host'], ['hosts / host_groups', 'list', '', 'Where it runs (globs allowed). Neither = standalone'], ['check | command', 'string', '', 'Reference a check, or a command directly'], ['args', 'list|map', '', 'Merged over the check\'s args'], ['environment', 'string', '', 'Standalone services only'], ['interval, retry_interval, max_attempts, timeout, run_on, flap_detection', '', '', 'Override the check/defaults'], ['groups', 'list', '', 'Service groups'], ['depends_on', 'list', '', '"service" on the same host, "host/service" or a host: while one fails, this service does not alert. See Dependencies'], ['passive', 'bool', 'false', 'IANN runs nothing; results are submitted (see Passive checks). No check, command, args or run_on'], ['freshness', 'duration', '', 'Passive only: no result for this long makes it CRITICAL (stale)'], ['vars, description, notes, notes_url', '', '', 'Custom macros, and text shown in the UI; notes_url becomes a Runbook button']])}
      <h3>commands.NAME / checks.NAME</h3>${ref([['line', 'string', '', 'Command: shell line with macros'], ['builtin', 'string', '', 'Command: one of the built-ins'], ['run_on', 'enum', 'auto', 'auto | local | remote'], ['command', 'string', '', 'Check: command to use'], ['args, interval, retry_interval, max_attempts, timeout, description, flap_detection', '', '', 'Check: reusable settings']])}
      <h3>kubernetes[]</h3>${ref([['name', 'string', 'context name', 'Host name for the cluster'], ['context / kubeconfig', 'string', 'current context', 'Which kubeconfig context (KUBECONFIG or ~/.kube/config)'], ['all_contexts', 'bool', 'false', 'One cluster per context in the kubeconfig'], ['in_cluster', 'bool', 'false', 'Use the pod\'s service account'], ['server, token_env | token_file, ca_file, insecure', '', '', 'Direct API access without a kubeconfig'], ['environment', 'string', 'defaults', 'Environment of the cluster\'s checks'], ['namespace_environments', 'map', '', 'Namespace glob → environment'], ['namespaces / exclude_namespaces', 'list', 'all', 'Namespace globs'], ['workloads, node_checks, service_checks', 'bool', 'true', 'Create per-object checks'], ['interval, max_attempts', '', '1m, 2', 'How often to poll the cluster, and failures before HARD'], ['groups, description, notes_url', '', '', 'Service groups for its checks, and text shown in the UI'], ['thresholds', 'map', '', 'When workloads, nodes and capacity turn WARNING or CRITICAL (below)'], ['simulate', 'bool', 'false', 'A fake cluster for demos']])}
      <h3>kubernetes[].thresholds</h3>${ref([['restarts_warn / restart_window', 'int / duration', '3 / 1h', 'Restarts that make a workload WARNING'], ['pending_after', 'duration', '5m', 'How long a pod may stay Pending'], ['capacity_warn / capacity_crit', '%', '85 / 95', 'Cluster requests vs. allocatable'], ['node_usage_warn / node_usage_crit', '%', '90 / 97', 'Node CPU/memory usage (metrics-server)'], ['cert_warn_days', 'int', '14', 'API server / client certificate expiry']])}
      <h3>time_periods[]</h3>${ref([['name', 'string', '', 'Subscriptions refer to it with period:'], ['schedule', 'list', '', 'Weekly windows: "mon-fri 08:00-18:00"'], ['dates', 'list', '', 'Whole days: "2026-12-25"'], ['exclude', 'list', '', 'Time periods to take out, e.g. holidays'], ['timezone', 'string', 'the server\'s', 'IANA name, e.g. Europe/London'], ['description', 'string', '', 'Shown in the UI']])}
      <h3>downtimes[]</h3>${ref([['name', 'string', '', 'Shown in the UI, the event log and the after-downtime alert'], ['hosts', 'list', '', 'Host globs. Covers the hosts and, by default, their services'], ['host_groups', 'list', '', 'Host group globs, like hosts'], ['services', 'list', '', '"service" or "host/service" globs'], ['service_groups', 'list', '', 'Service group globs'], ['environments', 'list', '', 'Environment globs. Narrows the others, or covers a whole environment on its own'], ['include_services', 'bool', 'true', 'With hosts or host_groups: also cover the hosts\' services'], ['schedule', 'string or list', '', 'Recurring: "DAYS HH:MM-HH:MM", e.g. "tue 22:00-02:00", "daily 01:00-02:00", "mon-fri 12:00-13:00"'], ['start', 'string', '', 'One-off: "2006-01-02 15:04" or RFC 3339'], ['end', 'string', '', 'One-off: when it ends'], ['timezone', 'string', 'the server\'s', 'IANA name, e.g. Europe/London, for schedule, start and end'], ['comment', 'string', '', 'Why: shown with the downtime']])}
      <p>See <a href="#/docs/downtime">Downtime</a>. Every criterion given must match; a downtime needs at least one, and either <code>schedule</code> or <code>start</code> and <code>end</code>.</p>
      <h3>host_groups[] / service_groups[]</h3>${ref([['name', 'string', '', ''], ['description', 'string', '', ''], ['members', 'list', '', 'Host globs / "service" or "host/service" globs'], ['profiles', 'list', '', 'Host groups only: profiles applied to every member'], ['parents', 'list', '', 'Host groups only: parents of every member, added to the host\'s own'], ['extend', 'bool', 'false', 'Service groups only: add these members to the group of this name declared in another file, instead of declaring it again (an error). The host wizard uses it']])}
      <p>Built-in service groups: <code>linux-default</code> holds the <code>linux</code> profile's checks on every host that has it, and <code>windows-default</code> the <code>windows</code> profile's. A declaration of that name replaces it; <code>extend: true</code> adds to it.</p>
      <h3>profiles.NAME</h3>${ref([['description', 'string', '', ''], ['include', 'list', '', 'Profiles to start from'], ['exclude', 'list', '', 'Service names to drop (globs)'], ['services', 'list', '', 'Like services[], without hosts, host_groups or environment']])}
      <p>Built in: <code>linux</code> and <code>windows</code>. A profile you define with the same name replaces it.</p>
      <h3>notifications</h3>${ref([['default_rollup', 'duration', '0s', 'Roll-up for subscriptions that don\'t set one (the starter config uses 5m)'], ['default_renotify', 'duration', '0s', 'Repeat interval for subscriptions that don\'t set one; 0s never repeats'], ['smtp', 'map', '', 'Email server, below'], ['webhooks', 'list', '', 'Chat and HTTP endpoints, below'], ['subscriptions', 'list', '', 'Who gets which alerts, below']])}
      <h3>notifications.smtp</h3>${ref([['host', 'string', '', 'No host = alerts are logged, not emailed'], ['port', 'int', '587 / 465 / 25', 'By tls mode'], ['tls', 'enum', 'starttls if offered', 'starttls | tls | none'], ['user', 'string', '', 'Sign in as this user (none: no authentication)'], ['password_env', 'string', '', 'Env var holding the password'], ['from', 'string', 'iann@HOSTNAME', ''], ['insecure', 'bool', 'false', 'Accept any certificate'], ['username', 'string', '', 'Deprecated: use user'], ['password', 'string', '', 'Deprecated: use password_env'], ['insecure_skip_verify', 'bool', 'false', 'Deprecated: use insecure']])}
      <h3>notifications.webhooks[]</h3>${ref([['name', 'string', '', 'Subscriptions refer to it'], ['type', 'enum', 'generic', 'slack | teams | discord | google_chat | mattermost | generic'], ['url / url_env', 'string', '', 'One of the two; url_env names an environment variable'], ['headers', 'map', '', 'Values may use ${NAME}'], ['timeout', 'duration', '10s', 'Per attempt'], ['method, body, content_type', '', 'POST, JSON, application/json', 'generic only']])}
      <p>See <a href="#/docs/notifications">Notifications</a> for the formats and the body template.</p>
      <h3>notifications.subscriptions[]</h3>${ref([['name', 'string', 'subscription-N', 'Shown in the UI and in Events'], ['to', 'list', '', 'Email addresses'], ['webhooks', 'list', '', 'Webhook names. A subscription needs to, webhooks or both'], ['environments, hosts, host_groups, services, service_groups, namespaces', 'list', 'all', 'Match criteria (globs). All given must match'], ['states', 'list', 'all but ACK and DOWNTIME', 'WARNING, CRITICAL, UNKNOWN, RECOVERY, ACK, DOWNTIME'], ['rollup', 'duration', 'default_rollup', '0s = send immediately'], ['renotify', 'duration', 'default_renotify', 'Repeat a HARD problem this often until it is acknowledged or recovers; 0s = never. At least 1m'], ['escalate', 'list', '', 'Escalation tiers, each with after, to and webhooks (table below): more recipients while the problem stays unacknowledged'], ['period', 'string', '', 'A time period: send only inside it (see Time periods)'], ['catch_up', 'bool', 'false', 'With period: when it begins, send the problems still open']])}
      <h3>notifications.subscriptions[].escalate[]</h3>${ref([['after', 'duration', '', 'How long after the first notification, still unacknowledged, the tier is told. Later than the tier before'], ['to', 'list', '', 'Email addresses'], ['webhooks', 'list', '', 'Webhook names. A tier needs to, webhooks or both']])}
      <p>Durations accept <code>30s</code>, <code>5m</code>, <code>1h30m</code>, whole days such as <code>7d</code>, or a bare number of seconds. Unknown fields are errors, with a suggestion for what you probably meant.</p>` },
    { id: 'backup', title: 'Backup and restore', html: `
      <p><code>iann backup</code> writes one <code>.tar.gz</code> holding the configuration files and the data directory: users, API tokens, current state, the history, ad-hoc downtimes, ping URLs, the audit log, IANN's SSH key and the host keys it trusts. It runs while IANN is running: every JSON file is replaced whole when written, so the backup holds a consistent copy of each, at most 30 seconds behind for the state.</p>
      ${dBackup}
      ${code(`
iann backup -c /etc/iann/iann.yaml -o /backup/iann-$(date +%F).tar.gz
iann restore -list /backup/iann-2026-12-31.tar.gz          # what it holds
iann restore -to /etc/iann /backup/iann-2026-12-31.tar.gz  # on the new server, IANN stopped
iann validate -c /etc/iann/iann.yaml
`)}
      ${table(['', 'In the backup?'], [
        ['The YAML files the configuration loads, and files it names inside its directory (theme CSS, SSH keys, CA files)', 'Yes'],
        ['Files it names <b>outside</b> its directory', 'No: <code>iann backup</code> lists them, copy them yourself'],
        ['Secrets in environment variables (<code>password_env</code>, <code>token_env</code>, SMTP passwords …)', 'No: only their names are in the configuration. Set them on the new server too'],
        ['<code>data/history/</code>', 'Yes, unless <code>-no-history</code>'],
        ['<code>sessions.json</code>, <code>*.bak</code>', 'No: everyone signs in again'],
      ])}
      <p>The file is created with mode 0600 and never overwrites an existing one. It holds password and token hashes and IANN's SSH private key, so store it like a secret.</p>
      <p><b>Restoring</b> puts the configuration in <code>-to</code> (default: the current directory) and the data in <code>server.data_dir</code> from the backup, relative to it, or in <code>-data</code>. Before writing anything it checks that the backup is readable, that no data file was written by a newer IANN, and that no file would be overwritten. Stop IANN and pass <code>-force</code> to restore over an existing installation. Data from an older IANN is upgraded when it starts, as on any upgrade.</p>
      <h3>Moving IANN to a new server</h3>
      <ol>
        <li>Install the same or a newer IANN on the new server.</li>
        <li>On the old one: <code>iann backup -o move.tar.gz</code>, and stop IANN.</li>
        <li>Copy the file across, then <code>iann restore -to /etc/iann move.tar.gz</code>. Copy any files it lists as outside the configuration, and set the same environment variables.</li>
        <li><code>iann validate</code>, then start IANN. The monitored hosts already trust its SSH key, and its host-key trust came along, so nothing asks again.</li>
      </ol>
      <h3>Warm standby</h3>
      <p>IANN has no built-in high availability yet. For a standby, take a backup every few minutes from cron, copy it to the standby, and restore it there with <code>-force</code> while IANN is stopped. To fail over, start IANN on the standby. Never run both at once: each would notify every problem.</p>
      ${code(`
*/5 * * * *  cd /var/backups/iann && rm -f new.tar.gz && iann backup -c /etc/iann/iann.yaml -o new.tar.gz && mv new.tar.gz latest.tar.gz
`)}` },
    { id: 'scale', title: 'Scale and tuning', html: `
      <p>One IANN handles thousands of hosts. The scale test (<code>test/scale</code>) runs a simulated estate, using checks that take a set time, and measures it. These are its results for <b>2,000 hosts with 10 services each, every minute</b> (22,001 checks), with checks taking 50 ms and 1% of results problems, on a 12-core machine:</p>
      ${table(['Measure', 'Result'], [
        ['Checks per second', '367 needed, 377 run (median)'],
        ['Scheduler lag', '0.3 s median, 3.5 s at worst; no check overdue'],
        ['CPU', '0.1–0.2 cores'],
        ['Memory', 'about 400 MiB from the OS'],
        ['Live updates', 'about 210 KiB/s per open browser tab'],
        ['First page load', '19 MiB, served in 0.1 s'],
        ['Saving <code>state.json</code>', '23 MiB in 0.2 s, every 30 s'],
        ['Event log, availability report, <code>/metrics</code>', '3 ms, 45 ms, 0.2 s'],
      ])}
      <p>Adding <b>500 Kubernetes clusters</b> (simulated, 8,000 more checks plus their discovered objects) needed <code>workers: 64</code>: with 32 workers the queue stayed full and checks started up to 20 s late. With 64, the lag stayed under a second. That run used 0.5–0.8 cores and 900 MiB, saved <code>state.json</code> (58 MiB) in 0.5 s, and its first page load was 51 MiB.</p>
      ${dScale}
      <h3>Tuning</h3>
      ${table(['Symptom', 'What to do'], [
        ['Queue depth stays near its limit; checks start late (<code>iann_scheduler_lag_seconds</code>, <code>/api/health?verbose=1</code>)', 'Raise <code>server.workers</code>. Size it as checks per second × average check time × 2: 22,000 checks a minute at 200 ms each (typical over SSH) is 367 × 0.2 × 2 ≈ <b>150</b>. Workers are cheap: each waits on the network almost all the time'],
        ['Many SSH checks on the same host', 'IANN keeps one SSH connection per host and runs up to 8 checks on it at once, so more workers do not mean more logins'],
        ['Slow first page load for large estates', 'Each user loads every check they can see. Give users only the environments they need (roles and environments): they then load only those'],
        ['A busy live stream on a slow link', 'Longer intervals for checks that don\'t need a minute: the stream sends each change once'],
        ['Large <code>state.json</code>', 'It holds the current state and the last 30 results of each check; saving 20,000 checks takes a fraction of a second. The history (<code>data/history</code>) is separate and append-only'],
      ])}
      <p>After a start, IANN runs every check once within 10 seconds, so you see results quickly, then spreads them over their interval, so the load is even from the second round on.</p>
      ${code(`
IANN_SCALE=1 go test ./test/scale -run Scale -v -timeout 30m          # 2,000 hosts × 10 services
IANN_SCALE=1 IANN_SCALE_K8S=500 IANN_SCALE_WORKERS=64 go test ./test/scale -run Scale -v -timeout 30m
`)}
      <p>Run it on your own hardware with your own numbers: <code>IANN_SCALE_HOSTS</code>, <code>IANN_SCALE_SERVICES</code>, <code>IANN_SCALE_INTERVAL</code>, <code>IANN_SCALE_DELAY</code> (check time), <code>IANN_SCALE_PROBLEMS</code> (%), <code>IANN_SCALE_WORKERS</code> and <code>IANN_SCALE_DURATION</code>. It prints a report like the tables above.</p>` },
    { id: 'upgrading', title: 'Upgrading to 1.0', html: `
      <p>Going from a 0.x build (such as <code>v0.1.0-rc.1</code>) to 1.0 is replacing the binary or the image. Your configuration keeps working, IANN upgrades its data files itself, and you can go back. A few things behave differently, though, and some of them can page someone or fail a health probe, so read <b>What to check</b> below before you start.</p>
      ${dUpgrade}
      <h3>Steps</h3>
      <ol>
        <li><b>Stop IANN</b> (<code>systemctl stop iann</code>, or stop the container).</li>
        <li><b>Back up with the new binary.</b> 0.x has no <code>iann backup</code>, but 1.0's reads a 0.x configuration and data directory:${code(`
iann backup -c /etc/iann/iann.yaml -o pre-1.0.tar.gz`)}</li>
        <li><b>Validate with the new binary</b> before starting it: <code>iann validate -c /etc/iann/iann.yaml</code>. Errors stop a start; fix them. Warnings don't, but read them: a field renamed for 1.0 says what to use instead (below).</li>
        <li><b>Start 1.0.</b> On its first start it upgrades <code>users.json</code>, <code>sessions.json</code>, <code>tokens.json</code> and <code>state.json</code>, after copying each to <code>NAME.v0.bak</code>, and moves the event log out of <code>state.json</code> into <code>data/history/</code> (the log says <i>state: moved N events</i>).</li>
        <li><b>Check</b> the list below, then watch the Problems page and the <code>iann-health</code> service for a few minutes.</li>
      </ol>
      <h3>What to check</h3>
      ${table(['Area', 'What changed, and what to do'], [
        ['Health probes', '<code>GET /api/health</code> returns <code>503</code> when IANN is unhealthy (scheduler stopped, checks overdue, queue full, notifications failing, state not saved, configuration errors); it used to always return 200. <b>Point a Kubernetes liveness probe, or anything that restarts IANN on failure, at <code>/api/health?live=1</code></b>, which fails only when the scheduler has stopped. Keep plain <code>/api/health</code> for readiness and monitoring (see Self-monitoring)'],
        ['<code>/metrics</code>', 'Needs an API token. Give Prometheus one (a <code>read</code> scope is enough), or set <code>server.metrics.public: true</code> (see Prometheus metrics)'],
        ['<code>iann-health</code>', 'A built-in service that watches IANN itself, notified like any other. Expect it in matching subscriptions; turn it off with <code>server.self_check: false</code>, and consider <code>server.heartbeat</code> for a dead man\'s switch'],
        ['Flap detection', 'On: a check that changes state too often stops alerting until it settles. Turn it off for a check with <code>flap_detection: false</code>, or for all in <code>defaults</code>'],
        ['Recoveries', 'Sent only if their problem was notified. A problem held back (host down, downtime, parent, dependency) is notified when the hold ends if it is still there. Nothing to do'],
        ['Scheduling', 'Checks spread over their interval after the first round instead of running in step. Nothing to do'],
        ['API tokens', 'Existing tokens keep their user\'s full rights. Replace them with scoped ones (<code>read</code>, <code>results:write</code>, …) when you can (see API tokens)'],
        ['Disk', 'IANN keeps more: <code>data/history/</code> (400 days by default) and <code>data/audit.log</code> (up to 60 MiB). Set <code>server.history_retention</code> if that is too long, and size the volume'],
        ['Reverse proxy', 'The audit log and the sign-in limit see the proxy\'s address until you set <code>server.trusted_proxies</code> (see Audit log)'],
      ])}
      <h3>Configuration</h3>
      <p>Nothing you wrote for 0.x stops working. Five fields have new names or are deprecated (see <a href="#/docs/compatibility">Compatibility</a>); the old names work until 2.0, and <code>iann validate</code> says what to write instead:</p>
      ${code(`
WARNING [server.tls_cert]: server.tls_cert is deprecated since 1.0 and will be removed in 2.0
        hint: use server.tls_cert_file`)}
      <p>Add <code>version: 1</code> to the top of <code>iann.yaml</code> if you like (it's optional). Apart from what the table above lists, what is new in 1.0 (downtimes, dependencies, repeats, escalation, time periods, passive checks…) does nothing until you configure it; see <code>CHANGELOG.md</code> for the full list.</p>
      <p>Scripts keep working: every API path 0.x had still answers, and <code>/api/v1/…</code> is the stable name for each (see Compatibility).</p>
      <h3>Going back to 0.x</h3>
      <p>Stop IANN. Then either put the <code>.v0.bak</code> files back, which loses what changed since the upgrade:${code(`
cd /etc/iann/data            # server.data_dir
for f in *.v0.bak; do mv "$f" "\${f%.v0.bak}"; done`)}or restore the backup you took in step 2 into a fresh directory with the 1.0 binary, and point the old one at it:${code(`
iann restore -to /etc/iann-0.x pre-1.0.tar.gz`)}Then start the 0.x binary. It ignores <code>data/history/</code> and <code>audit.log</code>, which it doesn't know.</p>` },
    { id: 'compatibility', title: 'Compatibility', html: `
      <p>IANN follows <a href="https://semver.org/">semantic versioning</a>. Within 1.x, upgrading means replacing the binary: what is listed as stable below keeps working, so your configuration, scripts, dashboards and playbooks do too. New things are added in minor releases; something stable changes only in 2.0. Every release lists its changes in <code>CHANGELOG.md</code>.</p>
      ${table(['Stable within 1.x', 'What that means'], [
        ['The YAML configuration', 'Field names and what they do. New fields can appear. A default that would change what alerts is changed only in a major release. <code>version: 1</code> in the main file marks the format; it goes up only in a major release'],
        ['<code>/api/v1/*</code>', 'Paths, parameters and fields: configuration, results, ping URLs, events, timelines, reports, audit. New fields can appear in responses, so ignore fields you don\'t know'],
        ['<code>/api/health</code>', 'Its status codes (200, 503) and the <code>ok</code> field'],
        ['<code>/metrics</code>', 'Metric names, labels and their meaning'],
        ['The <code>iann.iann</code> Ansible collection', 'Module names and options; it follows the configuration'],
        ['CLI commands and flags', 'Names, flags and exit codes, and <code>iann token create</code> printing only the secret on standard output'],
        ['Webhooks', 'The template variables and the payload of the built-in types'],
        ['Themes', 'The theme variables, so a custom theme keeps working'],
        ['The data directory', 'A newer 1.x reads every older file, upgrading it on start (keeping <code>NAME.vN.bak</code>), and restores backups from older 1.x'],
      ])}
      ${table(['Not covered', 'Why'], [
        ['The web UI, its HTML, CSS and JavaScript', 'It changes freely. Script the API, not the pages'],
        ['<code>/api/*</code> without <code>v1</code>', 'The UI\'s own endpoints. Use the <code>/api/v1</code> names'],
        ['Log lines and human-readable CLI output', 'Wording improves. Use exit codes and the API'],
        ['The files inside the data directory', 'Read them through the API, back them up with <code>iann backup</code>'],
        ['Downgrades', 'An older IANN refuses files written by a newer one, rather than overwrite them. Restore a backup to go back'],
      ])}
      <h3>Deprecations</h3>
      <p>Before something stable is removed, it is <b>deprecated</b> in a minor release: it keeps working, and <code>iann validate</code> (and the Configuration page) warns about it and says what to use instead. It is removed only in the next major release, and at least one minor release after it was deprecated. A release that deprecates something says so in the changelog.</p>
      ${table(['Deprecated', 'Since', 'Removed in', 'Use instead'], [
        ['<code>ssh.enable_for_all_hosts</code>', '1.0', '2.0', '<code>defaults: { connection: ssh }</code>'],
        ['<code>server.tls_cert</code>', '1.0', '2.0', '<code>server.tls_cert_file</code>'],
        ['<code>server.tls_key</code>', '1.0', '2.0', '<code>server.tls_key_file</code>'],
        ['<code>notifications.smtp.username</code>', '1.0', '2.0', '<code>notifications.smtp.user</code>'],
        ['<code>notifications.smtp.password</code>', '1.0', '2.0', '<code>notifications.smtp.password_env</code>'],
        ['<code>notifications.smtp.insecure_skip_verify</code>', '1.0', '2.0', '<code>notifications.smtp.insecure</code>'],
      ])}
      <p>A renamed field keeps working under its old name until it is removed. Setting both names to different values is an error. <code>password_env</code> names an environment variable that holds the password, so the secret stays out of the file.</p>` },
    { id: 'cli', title: 'CLI reference', html: `
      ${table(['Command', 'Does'], [
        ['<code>iann init [dir]</code>', 'Write a commented starter configuration (never overwrites)'],
        ['<code>iann serve [-listen addr]</code>', 'Run the monitor and web UI (the default command)'],
        ['<code>iann validate</code>', 'Check configuration; exit 1 on errors'],
        ['<code>iann test KEY</code>', 'Run one check now and explain the result'],
        ['<code>iann list</code>', 'List every check, its environment and where it runs'],
        ['<code>iann user add NAME [-role R] [-email E] [-env E1,E2]</code><br><code>iann user passwd NAME</code> / <code>iann user list</code>', 'Manage users offline. <code>-role</code> is admin, operator or viewer (default viewer); <code>-env</code> limits the environments they see'],
        ['<code>iann token create USER -name N [-expires 90d] [-scopes S]</code>', 'Create an API token (printed once); <code>-expires never</code> for none; <code>-scopes</code> limits it (see Token scopes)'],
        ['<code>iann token list [USER]</code> / <code>iann token revoke ID</code>', 'List or revoke API tokens; a running server picks the change up at once'],
        ['<code>iann downtime add KEY... -for 2h | -until T [-start T] [-comment C] [-no-services]</code>', 'Silence hosts or services, now or from <code>-start</code>; a running server applies it within seconds'],
        ['<code>iann downtime list</code> / <code>iann downtime remove ID</code>', 'List downtimes in effect and to come; end an ad-hoc one now'],
        ['<code>iann submit KEY STATUS [OUTPUT] [-url U] [-token T] [-timeout 30s]</code>', 'Send a passive result to a running IANN; <code>-url</code> and <code>-token</code> default to <code>$IANN_URL</code> and <code>$IANN_TOKEN</code> (see Passive checks)'],
        ['<code>iann backup [-o FILE] [-no-history]</code>', 'Write the configuration and data directory to a .tar.gz (see Backup and restore)'],
        ['<code>iann restore [-to DIR] [-data DIR] [-force] [-list] FILE</code>', 'Restore a backup; refuses to overwrite without <code>-force</code>'],
        ['<code>iann ssh-key</code>', 'Print IANN\'s public key'],
        ['<code>iann version</code> / <code>iann help</code>', 'Print the version, or the list of commands'],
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
