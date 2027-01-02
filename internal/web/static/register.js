/* IANN – host wizard: Hosts → Add hosts (#/hosts/add).
 * Connect (SSH, Docker, kubectl or WinRM) → review the discovered hosts → choose checks → register.
 * Uses app.js helpers at run time ($, esc, api, …). Colours: theme variables only. */
'use strict';

const W = {
  step: 1, meta: null, busy: false, err: '',
  addrs: '', user: '', port: 22, auth: 'password', password: '',
  // How IANN reaches the hosts: ssh, or docker / kubectl / winrm with their settings.
  conn: 'ssh', via: '', dk: { user: '', socket: '' }, kc: { namespace: '', container: '', cluster: '' },
  wr: { user: '', password_env: '', port: '', https: false, insecure: false, auth: 'ntlm' }, connInit: false, profilesOS: 'linux',
  // Discovery results plus the user's choices: { include, name, description, ports[],
  // own, env, hostGroups, serviceGroup }. With own set, the host uses its own
  // environment and groups instead of the common ones below.
  hosts: [],
  env: '', hostGroups: '', serviceGroup: '', profiles: null, exclude: new Set(),
  created: { hg: [], sg: [] }, // groups named in this wizard, offered in every dropdown
  naming: null, // { key, kind }: a "New group…" name being typed (key 'c' = common, or a host index)
  yaml: '', done: null,
};
// The password lives only in this page's memory, and only while you are on it.
window.addEventListener('hashchange', () => { if (!location.hash.startsWith('#/hosts/add')) W.password = ''; });

const CONN_TYPES = [
  ['ssh', 'SSH', 'Linux and Unix hosts. IANN installs its key and logs in with it.'],
  ['docker', 'Docker', 'Containers, through the Docker API on the IANN server. No SSH in them.'],
  ['kubectl', 'kubectl', 'Pods in Kubernetes, with kubectl exec. No SSH in them.'],
  ['winrm', 'WinRM', 'Windows hosts: PowerShell over WinRM, the windows profile.'],
];
const wOS = () => (W.conn === 'winrm' ? 'windows' : 'linux');
const wConnName = () => (CONN_TYPES.find((c) => c[0] === W.conn) || CONN_TYPES[0])[1];
// Where IANN reaches a discovered host, as on the host page: docker://web01, winrm://admin@10.0.0.5:5985…
function wConnLabel(h) {
  const via = h.via || (h.conn && (h.conn.docker || h.conn.kubectl || {}).via);
  return wConnTarget(h) + (via ? ` via ${via}` : '');
}
function wConnTarget(h) {
  const c = h.conn;
  if (!c) return `${h.address}${h.port !== W.port ? ':' + h.port : ''}`;
  if (c.type === 'docker') return `docker://${c.docker.user ? c.docker.user + '@' : ''}${c.docker.container}`;
  if (c.type === 'kubectl') return `kubectl://${c.kubectl.namespace || W.kc.namespace || 'default'}/${c.kubectl.pod}${c.kubectl.container ? '/' + c.kubectl.container : ''}`;
  if (c.type === 'winrm') { const w = c.winrm; return `${w.https ? 'winrms' : 'winrm'}://${w.user}@${h.address}:${w.port || (w.https ? 5986 : 5985)}`; }
  return h.address;
}
// The wizard's profiles for this kind of host: the other OS's profiles would not load.
const wProfiles = () => W.meta.profiles.filter((p) => !p.os || p.os === wOS());

const KIND_LABEL = { tcp: 'TCP connect', http: 'HTTP', https: 'HTTPS', 'https-noverify': 'HTTPS (no cert check)', tls: 'TLS certificate', ssh: 'SSH login', procs: 'Process running' };
const W_NAME_RE = /^[A-Za-z0-9][A-Za-z0-9._@:-]*$/;

function wBytes(b) {
  if (!b) return '';
  const u = ['B', 'KiB', 'MiB', 'GiB', 'TiB']; let i = 0;
  while (b >= 1024 && i < u.length - 1) { b /= 1024; i++; }
  return (b >= 10 || i === 0 ? b.toFixed(0) : b.toFixed(1)) + ' ' + u[i];
}
// "10.0.0.10-14" expands to five addresses; anything else is taken as is.
function parseAddresses(text) {
  const out = [];
  for (const tok of text.split(/[\s,;]+/).map((s) => s.trim()).filter(Boolean)) {
    const m = tok.match(/^(\d+\.\d+\.\d+\.)(\d+)-(\d+)(:\d+)?$/);
    if (m && +m[3] >= +m[2] && +m[3] - +m[2] < 256) { for (let i = +m[2]; i <= +m[3]; i++) out.push(m[1] + i + (m[4] || '')); } else out.push(tok);
  }
  return [...new Set(out)];
}
const splitList = (s) => [...new Set(String(s || '').split(/[\s,]+/).map((x) => x.trim()).filter(Boolean))];

// Where a host goes: its own settings, or the common ones.
function wPlace(h) {
  const src = h.own ? h : W;
  return { env: (src.env || '').trim(), groups: splitList(src.hostGroups), sg: (src.serviceGroup || '').trim() };
}
function wPlaceSummary(h) {
  const p = wPlace(h);
  const env = p.env || (W.meta && W.meta.default_environment) || 'default';
  return `<b>${esc(env)}</b> · ${p.groups.length ? p.groups.map((g) => esc(g)).join(', ') : '<span class="dim">no host groups</span>'} · ${p.sg ? esc(p.sg) : '<span class="dim">no service group</span>'}`;
}
const includedHosts = () => W.hosts.filter((h) => h.ok && h.include);
function describe(f) {
  if (!f) return '';
  return [f.os || f.kernel, f.cpus ? f.cpus + (f.cpus > 1 ? ' CPUs' : ' CPU') : '', wBytes(f.memory_bytes), f.container || f.virtualization || ''].filter(Boolean).join(' · ');
}

function viewAddHosts() {
  return {
    live: false,
    head: pageHead('Add hosts', 'Connect to hosts over SSH, to containers and pods, or to Windows over WinRM; see what runs on them, and start monitoring them in a minute.', '', '<a href="#/hosts">Hosts</a> / Add hosts'),
    async mount() {
      if (!can('manage_hosts')) { $('#content').innerHTML = emptyBox('🔒', 'Only administrators can add hosts.'); return; }
      if (!W.meta) {
        $('#content').innerHTML = `<div class="empty">${spinner} Loading…</div>`;
        try { W.meta = await api('GET', '/api/hosts/wizard'); } catch (e) { $('#content').innerHTML = `<div class="err-box">${esc(e.message)}</div>`; return; }
        W.user = W.user || W.meta.ssh_user; W.port = W.meta.ssh_port || 22; W.env = W.env || W.meta.default_environment || '';
        W.profiles = W.profiles || new Set(W.meta.default_profiles.filter((p) => W.meta.profiles.some((x) => x.name === p)));
        const cn = W.meta.connections;
        if (cn && !W.connInit) {
          W.connInit = true;
          W.dk.socket = cn.docker.socket || '';
          W.kc.namespace = cn.kubectl.namespace || '';
          Object.assign(W.wr, { user: cn.winrm.user || '', password_env: cn.winrm.password_env || '', port: cn.winrm.port || '', https: !!cn.winrm.https, insecure: !!cn.winrm.insecure, auth: cn.winrm.auth || 'ntlm' });
        }
      }
      wRender();
    },
  };
}

function wRender() {
  const c = $('#content'); if (!c) return;
  const steps = ['Connect', 'Hosts', 'Checks', 'Register'];
  const reach = W.done ? 4 : W.hosts.length ? (W.yaml ? 4 : 3) : 1;
  c.innerHTML = `<div class="wz">
    <div class="wz-steps">${steps.map((s, i) => `<button class="wz-step ${W.step === i + 1 ? 'on' : ''} ${i + 1 < W.step ? 'done' : ''}" data-wstep="${i + 1}" ${i + 1 > reach || W.busy || W.done ? 'disabled' : ''}><b>${i + 1 < W.step ? '✓' : i + 1}</b>${s}</button>`).join('<span class="wz-sep"></span>')}</div>
    ${W.err ? `<div class="err-box mt">${W.err}</div>` : ''}
    <div class="mt">${[wConnect, wHosts, wChecks, wReview][W.step - 1]()}</div></div>`;
  const f = $('input:not([type=checkbox]):not([type=radio]),textarea', c); if (f && W.step === 1) f.focus();
}

// ── step 1: connect
function wConnect() {
  const types = `<div class="wz-conns">${CONN_TYPES.map(([v, l, d]) => `<label class="wz-opt ${W.conn === v ? 'on' : ''}"><input type="radio" name="w-conn" value="${v}" ${W.conn === v ? 'checked' : ''}><div><b>${l}</b><div class="dim small">${d}</div></div></label>`).join('')}</div>`;
  const body = { ssh: wConnectSSH, docker: wConnectDocker, kubectl: wConnectKubectl, winrm: wConnectWinRM }[W.conn]();
  return `<div class="grid g-main"><div class="card wz-connect"><div class="card-h"><h3>How does IANN reach them?</h3></div><div class="card-b">${types}${body}
      <div class="row end mt"><button class="btn primary" id="w-discover" ${W.busy ? 'disabled' : ''}>${W.busy ? spinner + ' Connecting…' : 'Connect &amp; discover →'}</button></div>
    </div></div>
    <div class="grid" style="align-content:start"><div class="card"><div class="card-h"><h3>What happens</h3></div><div class="card-b wz-what">
      <div class="steps">${wWhat().map((t, i) => `<div class="step"><b>${i + 1}</b><div>${t}</div></div>`).join('')}</div>
      ${W.conn === 'ssh' ? `<details class="adv"><summary>IANN's public key</summary><pre class="code-pre small" id="w-pub">${esc(W.meta.public_key)}</pre><button class="btn sm" data-act="copy" data-target="w-pub">${I.copy.replace('<svg', '<svg width="13" height="13"')} Copy</button></details>` : ''}
    </div></div></div></div>`;
}

function wAddrField(label, placeholder, hint) {
  return `<label class="field"><span>${label}</span><textarea id="w-addrs" rows="6" class="mono" placeholder="${placeholder}">${esc(W.addrs)}</textarea><div class="hint">${hint} Up to 100 at a time.</div></label>`;
}

// The jump host (via) for ssh, docker and kubectl: a host of the
// configuration that IANN reaches with SSH, or [user@]address[:port].
function wViaField() {
  const hosts = (W.meta.connections && W.meta.connections.ssh_hosts) || [];
  const what = { ssh: 'IANN logs in to each host through it, like <span class="mono">ssh -J</span>', docker: 'IANN reaches the Docker socket on it through SSH', kubectl: 'kubectl reaches the API server through it' }[W.conn];
  return `<label class="field"><span>Through a jump host <span class="dim">(optional)</span></span><input id="w-via" class="mono" list="w-via-hosts" value="${esc(W.via)}" autocomplete="off" spellcheck="false" placeholder="bastion or jump@10.0.0.1:22">
      <datalist id="w-via-hosts">${hosts.map((n) => `<option value="${esc(n)}">`).join('')}</datalist>
      <div class="hint">For hosts the IANN server can't reach. ${what}. A host of your configuration that IANN reaches with SSH, or <span class="mono">[user@]address[:port]</span>.</div></label>`;
}

function wConnectSSH() {
  const pw = W.auth === 'password';
  return `${wAddrField('Addresses', '10.0.0.21&#10;db01.example.com&#10;10.0.0.30-39&#10;web05:2222', 'One per line (or separated by spaces or commas). <span class="mono">10.0.0.30-39</span> is a range; <span class="mono">host:port</span> uses another SSH port.')}
      <div class="grid g2"><label class="field"><span>SSH user</span><input id="w-user" value="${esc(W.user)}" autocomplete="off"><div class="hint">IANN logs in as this user from now on. It needs no root, but passwordless sudo lets discovery name the process behind each port.</div></label>
        <label class="field"><span>SSH port</span><input id="w-port" type="number" min="1" max="65535" value="${W.port}"></label></div>
      ${wViaField()}
      <div class="sec-title" style="margin-top:6px">How does IANN log in the first time?</div>
      <div class="wz-auth">
        <label class="wz-opt ${pw ? 'on' : ''}"><input type="radio" name="w-auth" value="password" ${pw ? 'checked' : ''}><div><b>With a password</b><div class="dim small">IANN logs in once with it, installs its own key in <span class="mono">~/.ssh/authorized_keys</span> and never needs the password again. It is not stored.</div></div></label>
        <label class="wz-opt ${!pw ? 'on' : ''}"><input type="radio" name="w-auth" value="key" ${!pw ? 'checked' : ''}><div><b>IANN's key is already installed</b><div class="dim small">For hosts built with IANN's public key (cloud-init, Ansible, an image…).</div></div></label>
      </div>
      ${pw ? `<label class="field mt"><span>Password for <span id="w-user-echo">${esc(W.user)}</span></span><input id="w-pass" type="password" autocomplete="off" value="${esc(W.password)}"><div class="hint">The same password for every host in the list.</div></label>` : ''}`;
}

function wConnectDocker() {
  return `${wAddrField('Containers', 'web01&#10;myapp-db-1', 'Container names or IDs, one per line, as <span class="mono">docker ps</span> shows them.')}
      <div class="grid g2"><label class="field"><span>User in the container <span class="dim">(optional)</span></span><input id="w-dk-user" value="${esc(W.dk.user)}" autocomplete="off" placeholder="the image's user"><div class="hint">Like <span class="mono">docker exec --user</span>.</div></label>
        <label class="field"><span>Docker socket</span><input id="w-dk-socket" class="mono" value="${esc(W.dk.socket)}" spellcheck="false"><div class="hint">On the IANN server, or with a jump host, on the jump host (leave the default for its <span class="mono">/var/run/docker.sock</span>). The user must be allowed to use it (the docker group).</div></label></div>
      ${wViaField()}
      <div class="callout tip">The containers need <span class="mono">/bin/sh</span>; distroless images have no shell to run checks in.</div>`;
}

function wConnectKubectl() {
  const k = W.meta.connections ? W.meta.connections.kubectl : {};
  const clusters = k.clusters || [];
  return `${k.found === false ? `<div class="callout warn">IANN can't find <span class="mono">${esc(k.binary || 'kubectl')}</span> on the IANN server: install kubectl, or set <span class="mono">kubectl.binary</span>.</div>` : ''}
      ${wAddrField('Pods', 'web-0&#10;monitoring/prometheus-0', 'Pod names, one per line; <span class="mono">namespace/pod</span> for another namespace. Pods named by a Deployment change name when they restart: register StatefulSet pods, or monitor workloads in <b>Kubernetes</b>.')}
      <div class="grid g3"><label class="field"><span>Namespace</span><input id="w-kc-ns" class="mono" value="${esc(W.kc.namespace)}" spellcheck="false"></label>
        <label class="field"><span>Container <span class="dim">(optional)</span></span><input id="w-kc-ctr" class="mono" value="${esc(W.kc.container)}" spellcheck="false" placeholder="the pod's default"></label>
        <label class="field"><span>Cluster</span><select id="w-kc-cluster"><option value="">kubectl's own context${k.context ? ' (' + esc(k.context) + ')' : ''}</option>${clusters.map((c) => `<option value="${esc(c)}" ${W.kc.cluster === c ? 'selected' : ''}>${esc(c)}</option>`).join('')}</select><div class="hint">Or a cluster from the <span class="mono">kubernetes:</span> section, with its kubeconfig.</div></label></div>
      ${wViaField()}`;
}

function wConnectWinRM() {
  const w = W.wr;
  return `${wAddrField('Windows hosts', '10.0.0.50&#10;win01.example.com&#10;10.0.0.60-69&#10;win02:5986', 'One per line. <span class="mono">10.0.0.60-69</span> is a range; <span class="mono">host:port</span> uses another WinRM port.')}
      <div class="grid g2"><label class="field"><span>User</span><input id="w-wr-user" value="${esc(w.user)}" autocomplete="off" placeholder="monitor, DOMAIN\\monitor or monitor@domain"></label>
        <label class="field"><span>Password environment variable</span><input id="w-wr-env" class="mono" value="${esc(w.password_env)}" spellcheck="false" placeholder="IANN_WINRM_PASSWORD"><div class="hint">The <b>name</b> of a variable set in IANN's environment on the server (e.g. in its systemd unit). IANN reads the password from it; it is never typed here or written to a file.</div></label></div>
      <div class="grid g3"><label class="field"><span>Port</span><input id="w-wr-port" type="number" min="1" max="65535" value="${esc(String(w.port || ''))}" placeholder="${w.https ? 5986 : 5985}"></label>
        <label class="field"><span>Authentication</span><select id="w-wr-auth"><option value="ntlm" ${w.auth !== 'basic' ? 'selected' : ''}>NTLM (encrypted, works over HTTP)</option><option value="basic" ${w.auth === 'basic' ? 'selected' : ''}>Basic (local accounts, HTTPS only)</option></select></label>
        <div class="field"><span>Transport</span><label class="wz-check"><input type="checkbox" id="w-wr-https" ${w.https ? 'checked' : ''}> HTTPS</label>${w.https ? `<label class="wz-check"><input type="checkbox" id="w-wr-insecure" ${w.insecure ? 'checked' : ''}> Don't verify the certificate</label>` : ''}</div></div>
      <div class="callout tip">Run <span class="mono">winrm quickconfig</span> on hosts where WinRM is not enabled. The user needs to be an administrator, or in <b>Remote Management Users</b> and <b>Performance Monitor Users</b>.</div>`;
}

function wWhat() {
  const profile = W.conn === 'winrm' ? 'The <b>windows</b> profile covers CPU, memory, disks, uptime and stopped services.' : 'The <b>linux</b> profile covers CPU, memory, disks, processes and more.';
  const ports = wVia()
    ? 'Port checks run from the IANN server, which can\'t reach hosts behind a jump host: IANN suggests a <b>process check</b> for each listening port instead, and checks the host by logging in through the jump host.'
    : 'It tries each port from the IANN server: can it get there, and does the port speak HTTP, TLS or SSH?';
  const pick = `You pick a name, groups and checks. ${profile}`;
  switch (W.conn) {
    case 'docker': return ['IANN runs a read-only script in each container through the Docker API: OS, CPUs, memory and the <b>listening ports</b>. It changes nothing.', ports, pick,
      'IANN checks that it can still run commands in the container, writes a <span class="mono">docker:</span> block for each host and starts monitoring.'];
    case 'kubectl': return ['IANN runs a read-only script in each pod with <span class="mono">kubectl exec</span>: OS, CPUs, memory and the <b>listening ports</b>. It changes nothing.', ports, pick,
      'IANN checks that <span class="mono">kubectl exec</span> still works, writes a <span class="mono">kubectl:</span> block for each host and starts monitoring.'];
    case 'winrm': return ['IANN logs in over WinRM and runs a read-only PowerShell script: Windows version, CPUs, memory and the <b>listening ports</b>. It changes nothing.', ports, pick,
      'IANN checks the login again, writes a <span class="mono">winrm:</span> block for each host (with the variable name, never the password) and starts monitoring.'];
  }
  return ['IANN connects over SSH and reads the OS, CPUs, memory and the <b>listening ports</b>. It changes nothing on the host.', ports, pick,
    'IANN installs its key, proves it can log in <b>without a password</b>, and starts monitoring.'];
}

function wReadConnect() {
  const v = (id) => { const el = $('#' + id); return el ? el.value : null; };
  const set = (id, fn) => { const x = v(id); if (x !== null) fn(x); };
  set('w-addrs', (x) => { W.addrs = x; });
  set('w-user', (x) => { W.user = x.trim(); });
  set('w-port', (x) => { W.port = +x || 22; });
  set('w-pass', (x) => { W.password = x; });
  set('w-via', (x) => { W.via = x.trim(); });
  set('w-dk-user', (x) => { W.dk.user = x.trim(); });
  set('w-dk-socket', (x) => { W.dk.socket = x.trim(); });
  set('w-kc-ns', (x) => { W.kc.namespace = x.trim(); });
  set('w-kc-ctr', (x) => { W.kc.container = x.trim(); });
  set('w-kc-cluster', (x) => { W.kc.cluster = x; });
  set('w-wr-user', (x) => { W.wr.user = x.trim(); });
  set('w-wr-env', (x) => { W.wr.password_env = x.trim(); });
  set('w-wr-port', (x) => { W.wr.port = +x || ''; });
  set('w-wr-auth', (x) => { W.wr.auth = x; });
  const https = $('#w-wr-https'); if (https) W.wr.https = https.checked;
  const ins = $('#w-wr-insecure'); if (ins) W.wr.insecure = ins.checked;
}

// The jump host, for the connection types that can have one.
const wVia = () => (W.conn === 'winrm' ? '' : W.via);

// The connection settings sent to discovery (null: SSH).
function wConnReq() {
  switch (W.conn) {
    case 'docker': {
      // Through a jump host, the global socket setting is the IANN server's:
      // leave it out so the jump host's default socket is used.
      const def = W.meta.connections ? W.meta.connections.docker.socket : '';
      return { type: 'docker', docker: { container: '', user: W.dk.user, socket: wVia() && W.dk.socket === def ? '' : W.dk.socket } };
    }
    case 'kubectl': return { type: 'kubectl', kubectl: { pod: '', namespace: W.kc.namespace, container: W.kc.container, cluster: W.kc.cluster } };
    case 'winrm': return { type: 'winrm', winrm: { user: W.wr.user, password_env: W.wr.password_env, port: +W.wr.port || 0, https: W.wr.https, insecure: W.wr.https && W.wr.insecure, auth: W.wr.auth } };
  }
  return null;
}

function wConnError() {
  if (W.conn === 'ssh' && W.auth === 'password' && !W.password) return 'Enter the password, or choose “IANN\'s key is already installed”.';
  if (W.conn === 'winrm') {
    if (!W.wr.user) return 'Enter the Windows user IANN logs in as.';
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(W.wr.password_env)) return 'Enter the <b>name</b> of the environment variable that holds the password (like IANN_WINRM_PASSWORD), not the password.';
  }
  return '';
}

async function wDiscover(addrs, merge) {
  W.err = '';
  if (!addrs.length) { W.err = 'Enter at least one address.'; wRender(); return; }
  if (addrs.length > 100) { W.err = `That is ${addrs.length} addresses; add at most 100 at a time.`; wRender(); return; }
  const ce = wConnError(); if (ce) { W.err = ce; wRender(); return; }
  W.busy = true; wRender();
  try {
    const ssh = W.conn === 'ssh';
    const r = await api('POST', '/api/hosts/discover', { addresses: addrs, user: W.user, port: W.port, password: ssh && W.auth === 'password' ? W.password : '', connection: wConnReq(), via: wVia() });
    // The profiles must suit the OS: switch to the defaults for it.
    if (W.profilesOS !== wOS()) {
      const defs = (W.meta.connections && W.meta.connections.default_profiles[wOS()]) || [];
      W.profiles = new Set(defs.filter((p) => W.meta.profiles.some((x) => x.name === p)));
      W.exclude = new Set(); W.profilesOS = wOS();
    }
    const fresh = r.results.map((x) => ({ ...x, include: x.ok && !(x.exists && !x.replaces), description: describe(x.facts), ports: (x.ports || []).map((p) => ({ ...p })) }));
    if (merge) {
      const same = (o, h) => (h.conn ? o.target === h.target : o.address === h.address && o.port === h.port);
      for (const h of fresh) { const i = W.hosts.findIndex((o) => same(o, h)); if (i >= 0) W.hosts[i] = h; else W.hosts.push(h); }
    } else W.hosts = fresh;
    W.yaml = ''; W.step = 2;
  } catch (e) { W.err = esc(e.message); } finally { W.busy = false; wRender(); }
}

// ── step 2: hosts
// The address to discover a host again: host, host:port or [v6]:port.
const wAddr = (h) => (h.conn ? h.target : h.port !== W.port ? `${h.address.includes(':') ? `[${h.address}]` : h.address}:${h.port}` : h.address);

function wHosts() {
  const ok = W.hosts.filter((h) => h.ok); const bad = W.hosts.filter((h) => !h.ok);
  const opts = (list) => (list || []).map((x) => `<option value="${esc(x)}">`).join('');
  return `<div class="card"><div class="card-h"><h3>Found ${ok.length} of ${W.hosts.length} host${W.hosts.length === 1 ? '' : 's'}</h3>
      <div class="tools">${bad.length ? `<button class="btn sm" id="w-retry" ${W.busy ? 'disabled' : ''}>${W.busy ? spinner : I.refresh.replace('<svg', '<svg width="13" height="13"')} Retry ${bad.length} failed</button>` : ''}</div></div>
    <div class="card-b wz-hosts">${[...bad, ...ok].map((h) => wHostCard(h, W.hosts.indexOf(h))).join('')}</div></div>
    <div class="card mt"><div class="card-h"><h3>Where they go</h3><span class="dim small">For every host above that has no settings of its own (tick <b>Own settings</b> on a host to change just that one). Pick existing groups, or <b>New group…</b> to create one.</span></div><div class="card-b"><div class="grid g3">
      <label class="field"><span>Environment</span><input id="w-env" list="w-envs" value="${esc(W.env)}"><datalist id="w-envs">${opts(W.meta.environments)}</datalist></label>
      <div class="field"><span>Host groups</span>${wGroupPicker('c')}</div>
      <div class="field"><span>Service group <span class="dim">(optional)</span></span>${wSgPicker('c')}<div class="hint">Every service of these hosts joins it, profile checks included.</div></div>
    </div></div></div>
    <div class="row mt"><button class="btn" data-wstep="1">← Back</button><span class="grow"></span><button class="btn primary" id="w-next2" ${ok.length ? '' : 'disabled'}>Choose checks →</button></div>`;
}

function wHostCard(h, i) {
  if (!h.ok) {
    return `<div class="wz-host bad"><div class="wz-host-h">${pill('CRITICAL')}<b class="mono">${esc(h.conn || !h.address ? h.target : wConnLabel(h))}</b>${h.error_kind ? `<span class="tag err">${esc(h.error_kind)}</span>` : ''}<span class="grow"></span>
      <button class="btn sm" data-wretry="${i}" ${W.busy ? 'disabled' : ''}>${W.busy ? spinner : I.refresh.replace('<svg', '<svg width="13" height="13"')} Retry</button></div>
      <div class="mono small muted">${esc(h.error)}</div>${h.hint ? `<div class="hnt">💡 ${esc(h.hint)}</div>` : ''}</div>`;
  }
  const f = h.facts || {};
  const conflict = h.exists && !h.replaces;
  const n = (h.ports || []).length;
  return `<div class="wz-host ${h.include ? '' : 'off'}"><div class="wz-host-h">
      <input type="checkbox" data-whost="${i}" ${h.include ? 'checked' : ''} title="Register this host">
      <input class="wz-name mono" data-wname="${i}" value="${esc(h.name)}" maxlength="63" spellcheck="false">
      <span class="mono dim small" title="${h.conn ? 'How IANN reaches the host · the address its port checks connect to' : 'Address'}">${esc(wConnLabel(h))}${h.conn && h.conn.type !== 'winrm' ? ' · ' + esc(h.address) : ''}</span>
      <span class="grow"></span>
      ${f.container ? `<span class="tag">${esc(f.container)}</span>` : ''}${f.virtualization ? `<span class="tag">${esc(f.virtualization)}</span>` : ''}
      ${h.os === 'windows' ? `<span class="tag ${f.sudo ? 'ok' : ''}" title="${f.sudo ? 'The user is an administrator' : 'Not an administrator: some checks may lack permission'}">admin ${f.sudo ? '✓' : '✗'}</span>`
    : `<span class="tag ${f.sudo ? 'ok' : ''}" title="${f.sudo ? 'Passwordless sudo works: discovery could name the process behind each port' : 'No passwordless sudo: process names may be missing'}">sudo ${f.sudo ? '✓' : '✗'}</span>`}
      <span class="tag">${n} port${n === 1 ? '' : 's'}</span><span class="dim small">${h.took_ms} ms</span></div>
    <div class="wz-facts"><span class="os">${esc(f.os || 'Unknown OS')}</span>${f.cpus ? `<span>${f.cpus} CPU${f.cpus > 1 ? 's' : ''}</span>` : ''}${f.memory_bytes ? `<span>${wBytes(f.memory_bytes)}</span>` : ''}<span class="mono">${esc(f.kernel || '')} ${esc(f.arch || '')}</span>${h.os === 'windows' ? '' : f.systemd ? '<span>systemd</span>' : '<span class="dim">no systemd</span>'}</div>
    <input class="wz-desc" data-wdesc="${i}" value="${esc(h.description)}" placeholder="Description">
    ${wPlaceRow(h, i)}
    ${conflict ? `<div class="callout warn" style="margin:8px 0 0">A host called <b>${esc(h.name)}</b> is already defined in <span class="mono">${esc(h.exists)}</span>. Rename this one to register it.</div>` : ''}
    ${h.replaces ? `<div class="hnt">↻ <b>${esc(h.name)}</b> was added with the wizard before; registering replaces it.</div>` : ''}
    ${h.monitored_as ? `<div class="hnt">ℹ This address is already monitored as <a href="#/host/${enc(h.monitored_as)}">${esc(h.monitored_as)}</a>.</div>` : ''}</div>`;
}

function wPlaceRow(h, i) {
  const own = `<label class="wz-own" title="Give this host its own environment and groups"><input type="checkbox" data-wown="${i}" ${h.own ? 'checked' : ''}> Own settings</label>`;
  if (!h.own) return `<div class="wz-place">${own}<span class="dim small">Common:</span><span class="wz-place-sum small" data-wsum="${i}">${wPlaceSummary(h)}</span></div>`;
  return `<div class="wz-place on">${own}
    <input class="wz-in" data-wenv="${i}" list="w-envs" value="${esc(h.env)}" placeholder="Environment" title="Environment" spellcheck="false">
    ${wGroupPicker(i)}${wSgPicker(i)}</div>`;
}

// ── group dropdowns (key: 'c' for the common settings, or a host index)
const wTarget = (key) => (key === 'c' ? W : W.hosts[+key]);
const wNaming = (key, kind) => W.naming && W.naming.key === String(key) && W.naming.kind === kind;

function wNewName(key, kind) {
  return `<span class="wz-newname-row"><input class="wz-in wz-newname" data-wnew="${key}" data-kind="${kind}" placeholder="${kind === 'hg' ? 'New host group' : 'New service group'}" spellcheck="false" maxlength="63">
    <button type="button" class="btn sm" data-wnewok="${key}" data-kind="${kind}">Add</button><button type="button" class="btn sm" data-wnewx="1">Cancel</button></span>`;
}

function wGroupPicker(key) {
  const chosen = splitList(wTarget(key).hostGroups);
  const avail = [...new Set([...(W.meta.host_groups || []), ...W.created.hg])].filter((g) => !chosen.includes(g)).sort();
  const chips = chosen.map((g) => `<span class="wz-chip">${esc(g)}<button type="button" data-wchipdel="${key}" data-v="${esc(g)}" title="Remove ${esc(g)}" aria-label="Remove ${esc(g)}">×</button></span>`).join('');
  const ctl = wNaming(key, 'hg') ? wNewName(key, 'hg')
    : `<select class="wz-in wz-sel" data-wchipadd="${key}" title="Add a host group"><option value="">+ Add host group</option>${avail.map((g) => `<option value="${esc(g)}">${esc(g)}</option>`).join('')}<option value="__new">New group…</option></select>`;
  return `<div class="wz-chips">${chips}${ctl}</div>`;
}

function wSgPicker(key) {
  if (wNaming(key, 'sg')) return wNewName(key, 'sg');
  const cur = (wTarget(key).serviceGroup || '').trim();
  const all = [...new Set([...(W.meta.service_groups || []), ...W.created.sg, cur].filter(Boolean))].sort();
  return `<select class="wz-in wz-sel" data-wsgsel="${key}" title="Service group"><option value="">— no service group —</option>${all.map((g) => `<option value="${esc(g)}" ${g === cur ? 'selected' : ''}>${esc(g)}</option>`).join('')}<option value="__new">New service group…</option></select>`;
}

// Adds the name typed after "New group…" to the dropdowns and selects it.
function wCommitName(key, kind) {
  const el = $(`.wz-newname[data-wnew="${key}"][data-kind="${kind}"]`);
  const name = el ? el.value.trim() : '';
  if (!name) { W.naming = null; wRender(); return; }
  if (!W_NAME_RE.test(name)) { W.err = `“${esc(name)}” is not a valid group name: use letters, digits, '.', '-', '_'.`; wRender(); wFocusName(name); return; }
  const known = (kind === 'hg' ? W.meta.host_groups : W.meta.service_groups) || [];
  if (!known.includes(name) && !W.created[kind].includes(name)) W.created[kind].push(name);
  const o = wTarget(key);
  if (kind === 'hg') o.hostGroups = splitList(`${o.hostGroups || ''}, ${name}`).join(', ');
  else o.serviceGroup = name;
  W.naming = null; W.err = ''; wRender();
}

function wFocusName(value) {
  const el = $('.wz-newname');
  if (!el) return;
  if (value !== undefined) el.value = value;
  el.focus();
}

function wReadHosts() {
  $$('[data-wname]').forEach((el) => { W.hosts[+el.dataset.wname].name = el.value.trim(); });
  $$('[data-wdesc]').forEach((el) => { W.hosts[+el.dataset.wdesc].description = el.value; });
  $$('[data-whost]').forEach((el) => { W.hosts[+el.dataset.whost].include = el.checked; });
  $$('[data-wenv]').forEach((el) => { W.hosts[+el.dataset.wenv].env = el.value.trim(); });
  // Groups are not read here: their dropdowns update W as you choose.
  const envEl = $('#w-env');
  if (envEl) W.env = envEl.value.trim();
}

function wValidateHosts() {
  const inc = includedHosts();
  if (!inc.length) return 'Tick at least one host.';
  const seen = new Set();
  for (const h of inc) {
    if (!W_NAME_RE.test(h.name)) return `“${esc(h.name)}” is not a valid name: use letters, digits, '.', '-', '_'.`;
    if (seen.has(h.name)) return `Two hosts are called <b>${esc(h.name)}</b>: rename one.`;
    seen.add(h.name);
    const ex = D.hostMap.get(h.name);
    if (ex && !ex.registered) return `A host called <b>${esc(h.name)}</b> is already defined in your configuration: rename it.`;
  }
  for (const g of [...splitList(W.hostGroups), W.serviceGroup, W.env].filter(Boolean)) if (!W_NAME_RE.test(g)) return `“${esc(g)}” is not a valid group or environment name.`;
  for (const h of inc.filter((x) => x.own)) {
    const p = wPlace(h);
    for (const g of [...p.groups, p.sg, p.env].filter(Boolean)) if (!W_NAME_RE.test(g)) return `${esc(h.name)}: “${esc(g)}” is not a valid group or environment name.`;
  }
  return '';
}

// ── step 3: checks
function wProfileServices() {
  const out = new Map();
  for (const p of wProfiles()) if (W.profiles.has(p.name)) for (const s of p.services) if (!out.has(s.name)) out.set(s.name, s);
  return [...out.values()];
}
function wChecks() {
  const svcs = wProfileServices();
  const inc = includedHosts();
  const nPorts = inc.reduce((a, h) => a + h.ports.filter((p) => p.selected).length, 0);
  return `<div class="card"><div class="card-h"><h3>Health checks for every host</h3><span class="dim small">From host profiles; they run on the host through its ${esc(wConnName())} connection, nothing to install.</span></div><div class="card-b">
      <div class="chk-list">${wProfiles().map((p) => `<label title="${esc(p.description || '')}"><input type="checkbox" data-wprof="${esc(p.name)}" ${W.profiles.has(p.name) ? 'checked' : ''}> <b>${esc(p.name)}</b> <span class="dim small">${p.services.length} checks</span></label>`).join('')}</div>
      ${svcs.length ? `<div class="wz-svcs mt">${svcs.map((s) => `<label class="wz-svc ${W.exclude.has(s.name) ? 'off' : ''}"><input type="checkbox" data-wsvc="${esc(s.name)}" ${W.exclude.has(s.name) ? '' : 'checked'}><div><b class="mono">${esc(s.name)}</b><div class="dim small">${esc(s.description || s.check)}</div></div></label>`).join('')}</div>` : '<div class="dim small mt">No profile: only the port checks below and the host check.</div>'}
    </div></div>
    <div class="card mt"><div class="card-h"><h3>Listening ports</h3><span class="dim small">${nPorts} selected on ${inc.length} host${inc.length === 1 ? '' : 's'}</span>
      <div class="tools"><button class="btn sm ghost" data-wports="all">Select reachable</button><button class="btn sm ghost" data-wports="none">Select none</button></div></div>
      <div class="card-b flush">${inc.map((h) => wPortTable(h)).join('') || emptyBox('∅', 'No hosts selected')}</div></div>
    <div class="row mt"><button class="btn" data-wstep="2">← Back</button><span class="grow"></span><button class="btn primary" id="w-next3" ${W.busy ? 'disabled' : ''}>${W.busy ? spinner + ' Preparing…' : 'Review →'}</button></div>`;
}

function wPortTable(h) {
  const hi = W.hosts.indexOf(h);
  if (!h.ports.length) return `<div class="wz-ports"><div class="wz-ports-h"><b class="mono">${esc(h.name)}</b><span class="dim small">no listening TCP ports found</span></div></div>`;
  const kinds = (W.meta.kinds || Object.keys(KIND_LABEL));
  return `<details class="wz-ports" open><summary class="wz-ports-h"><b class="mono">${esc(h.name)}</b><span class="dim small">${esc(h.facts && h.facts.os || '')}</span><span class="grow"></span><span class="dim small">${h.ports.filter((p) => p.selected).length} of ${h.ports.length} monitored</span></summary>
    <div class="table-wrap"><table class="tbl wz-tbl"><thead><tr><th></th><th>Port</th><th>Process</th><th>From IANN</th><th>Service name</th><th>Check</th></tr></thead><tbody>
    ${h.ports.map((p, pi) => `<tr class="${p.selected ? '' : 'off'}"><td><input type="checkbox" data-wport="${hi}:${pi}" ${p.selected ? 'checked' : ''}></td>
      <td class="mono nowrap"><b>${p.port}</b><div class="dim small">${esc((p.addresses || []).join(' '))}</div></td>
      <td class="mono small">${esc(p.process || '—')}</td>
      <td>${wReach(p)}</td>
      <td><input class="mono wz-in" data-wpname="${hi}:${pi}" value="${esc(p.service)}" spellcheck="false"></td>
      <td><select class="wz-in" data-wpkind="${hi}:${pi}">${kinds.map((k) => `<option value="${k}" ${p.kind === k ? 'selected' : ''} ${(k === 'procs' && (!p.process || h.os === 'windows')) || (k === 'ssh' && h.conn) ? 'disabled' : ''}>${esc(KIND_LABEL[k] || k)}</option>`).join('')}</select>${p.note ? `<div class="dim small wz-note">${esc(p.note)}</div>` : ''}</td></tr>`).join('')}
    </tbody></table></div></details>`;
}
function wReach(p) {
  if (p.local_only) return '<span class="tag">localhost only</span>';
  if (p.jump) return `<span class="tag" title="IANN reaches this host through ${esc(p.jump)}">via ${esc(p.jump)}</span>`;
  if (!p.reachable) return `<span class="tag err" title="${esc(p.error || '')}">unreachable</span>`;
  const proto = p.protocol === 'https' && !p.tls_trusted ? 'https · self-signed' : p.protocol;
  return `<span class="tag ok">✓ ${esc(proto || 'tcp')}</span>${p.banner ? `<div class="dim small mono ellipsis" style="max-width:200px" title="${esc(p.banner)}">${esc(p.banner)}</div>` : ''}`;
}

function wReadChecks() {
  $$('[data-wport]').forEach((el) => { const [h, p] = el.dataset.wport.split(':').map(Number); W.hosts[h].ports[p].selected = el.checked; });
  $$('[data-wpname]').forEach((el) => { const [h, p] = el.dataset.wpname.split(':').map(Number); W.hosts[h].ports[p].service = el.value.trim(); });
  $$('[data-wpkind]').forEach((el) => { const [h, p] = el.dataset.wpkind.split(':').map(Number); W.hosts[h].ports[p].kind = el.value; });
}

function wPayload(dry) {
  const svcNames = new Set(wProfileServices().map((s) => s.name));
  return {
    user: W.user, port: W.port, password: W.conn === 'ssh' && W.auth === 'password' ? W.password : '', install_key: W.conn === 'ssh' && W.auth === 'password', via: wVia(),
    environment: W.env, host_groups: splitList(W.hostGroups), service_group: W.serviceGroup,
    profiles: [...W.profiles], exclude: [...W.exclude].filter((s) => svcNames.has(s)), dry_run: dry,
    hosts: includedHosts().map((h) => ({ name: h.name, address: h.address, port: h.port, description: h.description, conn: h.conn || null,
      ...(h.own ? { environment: wPlace(h).env, host_groups: wPlace(h).groups, service_group: wPlace(h).sg } : {}),
      services: h.ports.filter((p) => p.selected).map((p) => ({ name: p.service, kind: p.kind, port: p.port, process: p.process || '' })) })),
  };
}

function wValidateChecks() {
  const reserved = new Set(wProfileServices().filter((s) => !W.exclude.has(s.name)).map((s) => s.name));
  for (const h of includedHosts()) {
    const seen = new Set();
    for (const p of h.ports.filter((x) => x.selected)) {
      if (!W_NAME_RE.test(p.service)) return `${esc(h.name)}: “${esc(p.service)}” is not a valid service name.`;
      if (seen.has(p.service)) return `${esc(h.name)}: two services are called <b>${esc(p.service)}</b>.`;
      if (reserved.has(p.service)) return `${esc(h.name)}: <b>${esc(p.service)}</b> is already a profile check; rename the port's service.`;
      seen.add(p.service);
    }
  }
  return '';
}

// ── step 4: review & register
function wReview() {
  if (W.done) return wDone();
  const inc = includedHosts();
  const nPorts = inc.reduce((a, h) => a + h.ports.filter((p) => p.selected).length, 0);
  const nProf = wProfileServices().filter((s) => !W.exclude.has(s.name)).length;
  const file = (W.meta.file || 'data/hosts.yaml').split('/').slice(-2).join('/');
  const envs = [...new Set(inc.map((h) => wPlace(h).env || W.meta.default_environment || 'default'))];
  return `<div class="kpis sm"><div class="kpi"><b>${inc.length}</b><small>hosts</small></div><div class="kpi"><b>${nProf * inc.length}</b><small>profile checks</small></div>
      <div class="kpi"><b>${nPorts}</b><small>port checks</small></div><div class="kpi"><b>${envs.length === 1 ? esc(envs[0]) : envs.length}</b><small>${envs.length === 1 ? 'environment' : 'environments'}</small></div></div>
    <div class="callout tip">${W.conn !== 'ssh'
    ? `IANN checks that it can still run commands on each host through its ${esc(wConnName())} connection. Only hosts that pass are registered.${W.conn === 'winrm' ? ` The file names the variable <span class="mono">${esc(W.wr.password_env)}</span>, never the password: keep it set in IANN's environment.` : ''}`
    : W.auth === 'password'
    ? `IANN logs in to each host <b>once</b> as <b class="mono">${esc(W.user)}</b> with the password, adds its key to <span class="mono">~${esc(W.user)}/.ssh/authorized_keys</span>, then logs in again with the key alone to prove it works. Only hosts that pass are registered. The password is not stored.`
    : `IANN checks that it can log in to each host as <b class="mono">${esc(W.user)}</b> with its key. Only hosts that pass are registered.`}</div>
    <div class="card"><div class="card-h"><h3>Configuration</h3><span class="dim small">Written to <span class="mono">${esc(file)}</span>; IANN reloads at once.</span><div class="tools"><button class="btn sm" data-act="copy" data-target="w-yaml">${I.copy.replace('<svg', '<svg width="13" height="13"')} Copy</button></div></div>
      <pre class="code-pre wz-yaml" id="w-yaml">${W.yaml.split('\n').map(highlightYAML).join('\n')}</pre></div>
    <div class="row mt"><button class="btn" data-wstep="3">← Back</button><span class="grow"></span><button class="btn primary" id="w-register" ${W.busy ? 'disabled' : ''}>${W.busy ? spinner + ' Registering…' : `Register ${inc.length} host${inc.length === 1 ? '' : 's'}`}</button></div>`;
}

function wDone() {
  const r = W.done;
  const okN = r.results.filter((x) => x.ok).length;
  return `<div class="card"><div class="card-h"><h3>${okN === r.results.length ? `✓ ${okN} host${okN === 1 ? '' : 's'} registered` : `${okN} of ${r.results.length} hosts registered`}</h3></div>
    <div class="table-wrap"><table class="tbl"><thead><tr><th></th><th>Host</th>${W.conn === 'ssh' ? '<th>Key installed</th><th>Passwordless login</th>' : `<th>${esc(wConnName())} connection</th>`}<th>Checks</th><th></th></tr></thead><tbody>
    ${r.results.map((x) => `<tr><td style="width:100px">${pill(x.ok ? 'OK' : 'CRITICAL')}</td><td class="mono">${x.ok ? `<a href="#/host/${enc(x.name)}">${esc(x.name)}</a>` : esc(x.name)}</td>
      ${W.conn === 'ssh' ? `<td>${x.key_installed ? '<span class="tag ok">✓ installed</span>' : W.auth === 'password' && !x.ok ? '<span class="tag err">✗</span>' : '<span class="dim small">already there</span>'}</td>
      <td>${x.passwordless ? '<span class="tag ok">✓ works</span>' : '<span class="tag err">✗</span>'}</td>` : `<td>${x.connected ? '<span class="tag ok">✓ works</span>' : '<span class="tag err">✗</span>'}</td>`}<td>${x.ok ? x.services : ''}</td>
      <td class="small">${x.error ? `<div class="mono err-text">${esc(x.error)}</div>` : ''}${x.hint ? `<div class="dim">💡 ${esc(x.hint)}</div>` : ''}</td></tr>`).join('')}
    </tbody></table></div></div>
    <div class="row mt"><a class="btn" href="#/hosts">View hosts</a>${wDoneGroups().map((g) => `<a class="btn" href="#/servicegroup/${enc(g)}">Service group ${esc(g)}</a>`).join('')}<span class="grow"></span><button class="btn primary" id="w-more">Add more hosts</button></div>`;
}

async function wPreview() {
  W.busy = true; W.err = ''; wRender();
  try { const r = await api('POST', '/api/hosts/register', wPayload(true)); W.yaml = r.yaml; W.step = 4; } catch (e) { W.err = esc(e.message); } finally { W.busy = false; wRender(); }
}

async function wRegister() {
  W.busy = true; W.err = ''; wRender();
  try {
    const r = await api('POST', '/api/hosts/register', wPayload(false));
    W.done = r;
    const n = (r.added || []).length;
    if (n) toast(`${n} host${n === 1 ? '' : 's'} registered: first checks running`, 'ok');
    await reloadSnapshot().catch(() => {});
    wShowAdded(r.added || []);
  } catch (e) { W.err = esc(e.message); } finally { W.busy = false; wRender(); }
}

// The environment filter in the top bar would hide hosts just added to
// another environment: show all environments instead, and say so.
function wShowAdded(added) {
  if (!S.env || !added.length) return;
  const hidden = added.filter((n) => { const h = D.hostMap.get(n); return h && h.environment !== S.env; });
  if (!hidden.length) return;
  const was = S.env;
  setEnv('');
  renderChrome();
  toast(`Showing all environments: ${hidden.length === 1 ? 'the new host is' : 'the new hosts are'} not in <b>${esc(was)}</b>`, 'info', 6000);
}

// Service groups the registered hosts joined.
function wDoneGroups() {
  const ok = new Set(W.done.results.filter((x) => x.ok).map((x) => x.name));
  return [...new Set(includedHosts().filter((h) => ok.has(h.name)).map((h) => wPlace(h).sg).filter(Boolean))];
}

function wGo(step) {
  if (W.step === 1) wReadConnect();
  if (W.step === 2) wReadHosts();
  if (W.step === 3) wReadChecks();
  if (step > 2 && W.step <= 2) { const e = wValidateHosts(); if (e) { W.err = e; wRender(); return; } }
  W.err = ''; W.step = step; wRender();
}

// Events (only while the wizard is on screen).
document.addEventListener('click', (e) => {
  if (!$('.wz')) return;
  const t = e.target;
  const st = t.closest('[data-wstep]');
  if (st && !st.disabled) { e.preventDefault(); wGo(+st.dataset.wstep); return; }
  if (t.closest('#w-discover')) { wReadConnect(); wDiscover(parseAddresses(W.addrs), false); return; }
  if (t.closest('#w-retry')) { wReadHosts(); wDiscover(W.hosts.filter((h) => !h.ok).map(wAddr), true); return; }
  const one = t.closest('[data-wretry]');
  if (one) { wReadHosts(); wDiscover([wAddr(W.hosts[+one.dataset.wretry])], true); return; }
  if (t.closest('#w-next2')) { wReadHosts(); const err = wValidateHosts(); if (err) { W.err = err; wRender(); return; } W.err = ''; W.step = 3; wRender(); return; }
  if (t.closest('#w-next3')) { wReadChecks(); const err = wValidateChecks(); if (err) { W.err = err; wRender(); return; } wPreview(); return; }
  if (t.closest('#w-register')) { wRegister(); return; }
  if (t.closest('#w-more')) { Object.assign(W, { step: 1, hosts: [], addrs: '', yaml: '', done: null, err: '', naming: null, created: { hg: [], sg: [] } }); W.meta = null; S.view.mount(); return; }
  const removeBtn = t.closest('[data-wchipdel]');
  if (removeBtn) {
    wReadHosts();
    const o = wTarget(removeBtn.dataset.wchipdel);
    o.hostGroups = splitList(o.hostGroups).filter((g) => g !== removeBtn.dataset.v).join(', ');
    wRender(); return;
  }
  const okBtn = t.closest('[data-wnewok]');
  if (okBtn) { wReadHosts(); wCommitName(okBtn.dataset.wnewok, okBtn.dataset.kind); return; }
  if (t.closest('[data-wnewx]')) { wReadHosts(); W.naming = null; W.err = ''; wRender(); return; }
  const ap = t.closest('[data-wports]');
  if (ap) { wReadChecks(); for (const h of includedHosts()) for (const p of h.ports) p.selected = ap.dataset.wports === 'all' && (p.reachable || (p.jump && p.process)) && !p.local_only; wRender(); }
});
document.addEventListener('change', (e) => {
  if (!$('.wz')) return;
  const t = e.target;
  if (t.name === 'w-auth') { wReadConnect(); W.auth = t.value; wRender(); return; }
  if (t.name === 'w-conn') {
    wReadConnect(); W.conn = t.value;
    // Hosts found with another connection type would be registered with it: start again.
    if (W.hosts.length) Object.assign(W, { hosts: [], yaml: '' });
    W.err = ''; wRender(); return;
  }
  if (t.id === 'w-wr-https') { wReadConnect(); wRender(); return; }
  if (t.dataset.wprof !== undefined) { wReadChecks(); if (t.checked) W.profiles.add(t.dataset.wprof); else W.profiles.delete(t.dataset.wprof); wRender(); return; }
  if (t.dataset.wsvc !== undefined) { if (t.checked) W.exclude.delete(t.dataset.wsvc); else W.exclude.add(t.dataset.wsvc); t.closest('.wz-svc').classList.toggle('off', !t.checked); return; }
  if (t.dataset.wport !== undefined) { t.closest('tr').classList.toggle('off', !t.checked); return; }
  if (t.dataset.whost !== undefined) { t.closest('.wz-host').classList.toggle('off', !t.checked); return; }
  if (t.dataset.wchipadd !== undefined || t.dataset.wsgsel !== undefined) {
    const kind = t.dataset.wchipadd !== undefined ? 'hg' : 'sg';
    const key = kind === 'hg' ? t.dataset.wchipadd : t.dataset.wsgsel;
    wReadHosts();
    if (t.value === '__new') { W.naming = { key, kind }; wRender(); wFocusName(); return; }
    const o = wTarget(key);
    if (kind === 'hg') { if (t.value) o.hostGroups = splitList(`${o.hostGroups || ''}, ${t.value}`).join(', '); } else o.serviceGroup = t.value;
    wRender(); return;
  }
  if (t.dataset.wown !== undefined) {
    wReadHosts();
    const h = W.hosts[+t.dataset.wown];
    h.own = t.checked;
    // Start from the common settings, unless this host has its own from before.
    if (h.own && h.env === undefined) Object.assign(h, { env: W.env, hostGroups: W.hostGroups, serviceGroup: W.serviceGroup });
    wRender();
  }
});
document.addEventListener('input', (e) => {
  if (e.target.id === 'w-user' && $('#w-user-echo')) $('#w-user-echo').textContent = e.target.value;
  if (e.target.id === 'w-env') {
    wReadHosts();
    $$('[data-wsum]').forEach((el) => { el.innerHTML = wPlaceSummary(W.hosts[+el.dataset.wsum]); });
  }
});
document.addEventListener('keydown', (e) => {
  const t = e.target;
  if (t.classList && t.classList.contains('wz-newname')) {
    if (e.key === 'Enter') { e.preventDefault(); wReadHosts(); wCommitName(t.dataset.wnew, t.dataset.kind); return; }
    if (e.key === 'Escape') { e.preventDefault(); wReadHosts(); W.naming = null; W.err = ''; wRender(); return; }
  }
  if (e.key === 'Enter' && t.tagName === 'INPUT' && t.closest('.wz-connect') && $('#w-discover')) { e.preventDefault(); $('#w-discover').click(); }
});

// data-act actions from app.js doAction.
async function wizardAction(el) {
  if (el.dataset.act !== 'remove-registered') return false;
  const n = el.dataset.host;
  if (!(await confirmBox('Remove host?', `Stop monitoring <b>${esc(n)}</b>? Its checks and their history are removed from IANN. Nothing changes on the host (for an SSH host, IANN's key stays in its authorized_keys).`, 'Remove', true))) return true;
  await api('DELETE', '/api/hosts/registered/' + enc(n));
  toast(`${esc(n)} removed`, 'ok');
  await reloadSnapshot().catch(() => {});
  location.hash = '#/hosts';
  return true;
}
