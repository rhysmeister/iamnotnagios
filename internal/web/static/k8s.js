/* IANN – Kubernetes pages. Loaded before app.js; only defines functions. */
'use strict';

const K8S_ICON = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 2.5 20.2 6.4l2 8.9-5.7 7.2H7.5L1.8 15.3l2-8.9z"/><circle cx="12" cy="12" r="3"/><path d="M12 5v4M12 15v4M5.3 9.8l3.9 1.3M14.8 12.9l3.9 1.3M7.6 17.6l2.6-3.2M13.8 9.6l2.6-3.2"/></svg>';
const K = { list: null, inv: {}, ctx: null, lastFetch: 0, fetching: false };
const KIND_SHORT = { Deployment: 'deploy', StatefulSet: 'sts', DaemonSet: 'ds', CronJob: 'cron', Node: 'node', Service: 'svc' };

function kIcon(size = 16) { return K8S_ICON.replace('<svg', `<svg width="${size}" height="${size}"`); }
const pctOf = (a, b) => (b > 0 ? Math.min(999, (a / b) * 100) : 0);
function bytes(b) {
  if (!b) return '0';
  const u = ['B', 'Ki', 'Mi', 'Gi', 'Ti']; let i = 0;
  while (b >= 1024 && i < u.length - 1) { b /= 1024; i++; }
  return (b >= 100 || i === 0 ? b.toFixed(0) : b.toFixed(1)) + u[i];
}
const cores = (c) => (c >= 10 ? c.toFixed(0) : c >= 1 ? c.toFixed(1) : (c * 1000).toFixed(0) + 'm');
const platformTag = (p) => (p ? `<span class="tag plat">${esc(p)}</span>` : '');
const levelOf = (p, warn = 85, crit = 95) => (p >= crit ? 'CRITICAL' : p >= warn ? 'WARNING' : 'OK');

// A ring gauge: requests (solid) and usage (thin inner ring).
function ring(label, req, use, size = 74) {
  const r = 30; const C = 2 * Math.PI * r; const r2 = 22; const C2 = 2 * Math.PI * r2;
  const st = levelOf(req);
  const reqLen = Math.min(100, req) / 100 * C; const useLen = Math.min(100, use || 0) / 100 * C2;
  return `<div class="ring" title="${esc(label)}: ${req.toFixed(0)}% requested${use != null ? `, ${use.toFixed(0)}% used` : ''}">
    <svg width="${size}" height="${size}" viewBox="0 0 74 74"><g transform="rotate(-90 37 37)">
      <circle r="${r}" cx="37" cy="37" fill="none" stroke="var(--bg2)" stroke-width="7"/>
      <circle r="${r}" cx="37" cy="37" fill="none" stroke="${COLORS[st]}" stroke-width="7" stroke-linecap="round" stroke-dasharray="${reqLen} ${C}"/>
      ${use != null ? `<circle r="${r2}" cx="37" cy="37" fill="none" style="stroke:var(--bg2)" stroke-width="3"/><circle r="${r2}" cx="37" cy="37" fill="none" style="stroke:var(--accent)" stroke-width="3" stroke-linecap="round" stroke-dasharray="${useLen} ${C2}"/>` : ''}
    </g><text x="37" y="41" text-anchor="middle" class="ring-v">${req.toFixed(0)}%</text></svg><div class="ring-l">${esc(label)}</div></div>`;
}
// A horizontal bar: requested vs allocatable, with a usage marker.
function capBar(label, req, alloc, use, fmt) {
  const p = pctOf(req, alloc); const u = use != null ? pctOf(use, alloc) : null;
  return `<div class="capbar"><div class="capbar-h"><b>${esc(label)}</b><span class="dim small">${fmt(req)} of ${fmt(alloc)} requested${u != null ? ` · ${fmt(use)} used` : ''}</span><span class="capbar-p s-${levelOf(p)}">${p.toFixed(0)}%</span></div>
    <div class="capbar-t"><span class="req s-${levelOf(p)}" style="width:${Math.min(100, p)}%"></span>${u != null ? `<span class="use" style="left:${Math.min(100, u)}%" title="${u.toFixed(0)}% in use"></span>` : ''}</div></div>`;
}
function podDots(pods, desired) {
  if (!pods || !pods.length) return desired ? '<span class="dim small">no pods</span>' : '';
  return `<span class="pods">${pods.map((p) => `<i class="pd s-${p.status}${p.ready ? '' : ' nr'}" title="${esc(p.name)} · ${esc(p.phase)}${p.reason ? ' · ' + esc(p.reason) : ''}${p.restarts ? ' · ' + p.restarts + ' restarts' : ''}${p.node ? ' · on ' + esc(p.node) : ''}"></i>`).join('')}</span>`;
}
function issueList(issues, limit = 50) {
  if (!issues.length) return emptyBox('✓', 'No problems found in this cluster', true);
  return issues.slice(0, limit).map((i) => `<div class="issue s-${i.severity}">
    <div class="issue-h">${pill(i.severity)} <span class="tag">${esc(i.kind)}</span> <b class="mono">${i.namespace ? esc(i.namespace) + '/' : ''}${esc(i.object)}</b>${i.container ? ` <span class="dim small">[${esc(i.container)}]</span>` : ''}
      <span class="reason">${esc(i.reason)}</span>${i.since && !zeroTime(i.since) ? `<span class="dim small" style="margin-left:auto">for ${since(i.since)}</span>` : ''}</div>
    ${i.message ? `<div class="issue-m mono">${esc(i.message)}</div>` : ''}
    ${i.hint ? `<div class="hnt">💡 ${esc(i.hint)}</div>` : ''}
    <div class="row" style="gap:8px;margin-top:6px">${i.command ? `<code class="cmd">${esc(i.command)}</code><button class="btn sm ghost" data-act="copy-text" data-text="${esc(i.command)}" title="Copy">${I.copy.replace('<svg', '<svg width="13" height="13"')}</button>` : ''}
      ${i.key ? `<a class="btn sm ghost" href="${objLink(i.key)}">Check details →</a>` : ''}</div></div>`).join('') + (issues.length > limit ? `<div class="dim small" style="padding:10px 16px">… and ${issues.length - limit} more</div>` : '');
}

async function k8sFetchList() {
  K.list = await api('GET', '/api/k8s');
  return K.list;
}
// Called from refresh() on every live update: refetch, throttled.
function k8sLive() {
  const now = Date.now();
  if (K.fetching || now - K.lastFetch < 4000) return;
  K.fetching = true; K.lastFetch = now;
  const m = S.route.match(/^#\/k8s(?:\/(.+))?$/);
  const p = m && m[1] ? api('GET', '/api/k8s/clusters/' + m[1]).then((d) => { K.inv[decodeURIComponent(m[1])] = d; }) : k8sFetchList();
  p.then(() => { const c = $('#content'); if (c && S.view && S.view.k8s) S.view.render(); }).catch(() => {}).finally(() => { K.fetching = false; });
}

// ───────────────────────────────────────────── cluster list
function viewK8s() {
  const view = {
    live: false, k8s: true, onLive: k8sLive,
    head: pageHead(`${kIcon(22)} Kubernetes`, 'Clusters, nodes and workloads – discovered automatically, checked every minute, explained when something breaks.',
      `${can('manage_k8s') ? `<button class="btn primary" data-act="k8s-add">+ Add cluster</button>` : ''}<button class="btn" data-act="k8s-rbac">Read-only access…</button>`),
    async mount() {
      const c = $('#content'); if (!K.list) c.innerHTML = `<div class="empty">${spinner}</div>`;
      try { await k8sFetchList(); } catch (e) { c.innerHTML = `<div class="err-box">${esc(e.message)}</div>`; return; }
      view.render();
    },
    render() {
      const c = $('#content'); if (!c || !K.list) return;
      const list = K.list.clusters.filter((k) => inEnv(k.environment) || !S.env);
      c.innerHTML = list.length ? `<div class="k8s-grid">${list.map(clusterCard).join('')}</div>${k8sTips()}` : k8sEmpty();
    },
  };
  return view;
}
function clusterCard(k) {
  const t = k.totals;
  const st = k.status;
  const n = k.counts || {};
  const c = { OK: n.OK || 0, WARNING: n.WARNING || 0, CRITICAL: n.CRITICAL || 0, UNKNOWN: n.UNKNOWN || 0, PENDING: n.PENDING || 0 };
  const stats = t ? `<div class="kc-stats">
      <div><b>${t.nodes_ready}<span class="dim">/${t.nodes}</span></b><small>nodes ready</small></div>
      <div><b>${t.pods_running}</b><small>pods running</small></div>
      <div><b>${t.workloads}</b><small>workloads</small></div>
      <div class="${k.problems ? 'bad' : ''}"><b>${k.problems}</b><small>problems</small></div></div>
    <div class="kc-rings">${ring('CPU', pctOf(t.cpu_req, t.cpu_alloc), k.metrics_available ? pctOf(t.cpu_use, t.cpu_alloc) : null)}${ring('Memory', pctOf(t.mem_req, t.mem_alloc), k.metrics_available ? pctOf(t.mem_use, t.mem_alloc) : null)}${ring('Pods', pctOf(t.pods_running + t.pods_pending, t.pod_capacity), null)}</div>` : `<div class="empty" style="padding:22px">${k.error ? '' : spinner + ' Collecting…'}</div>`;
  return `<div class="card kc s-${st}" data-go="#/k8s/${enc(k.name)}">
    <div class="kc-h"><div class="kc-ico s-${st}">${kIcon(22)}</div><div class="kc-t"><div class="row" style="gap:8px"><b class="kc-name">${esc(k.name)}</b>${envTag(k.environment)}${platformTag(k.platform)}${k.simulated ? '<span class="tag">simulated</span>' : ''}</div>
      <div class="dim small mono ellipsis">${esc(k.version || '')}${k.api_ms ? ` · API ${k.api_ms.toFixed(0)} ms` : ''}${k.server ? ' · ' + esc(k.server.replace(/^https?:\/\//, '')) : ''}</div></div>${pill(st)}</div>
    ${k.error ? `<div class="kc-err"><b>${esc(k.error)}</b>${k.hint ? `<div class="hnt">💡 ${esc(k.hint)}</div>` : ''}</div>` : ''}
    ${stats}
    <div style="padding:0 18px 4px">${sbar(c)}</div>
    ${(k.top_issues || []).length ? `<div class="kc-issues">${k.top_issues.map((i) => `<div class="ellipsis">${dot(i.severity)} <span class="mono">${i.namespace ? esc(i.namespace) + '/' : ''}${esc(i.object)}</span> <span class="reason">${esc(i.reason)}</span></div>`).join('')}</div>` : (t ? '<div class="kc-issues good">✓ No problems</div>' : '')}
    <div class="kc-f dim small">${k.collected_at ? 'collected ' + ago(k.collected_at) : 'waiting for first collection'}${k.managed ? ' · added in IANN' : ''}</div></div>`;
}
function k8sEmpty() {
  const m = can('manage_k8s');
  return `<div class="card k8s-hero"><div class="k8s-hero-art">${k8sArt()}</div><div>
    <h2>Monitor your first cluster in about a minute</h2>
    <p class="muted">IANN reads your cluster's API with read-only access and turns what it finds into checks: every node, Deployment, StatefulSet, DaemonSet, CronJob and Service, plus capacity, storage and the API server itself. New workloads are picked up automatically. When something breaks, IANN tells you <b>why</b> (CrashLoopBackOff, OOMKilled, unschedulable…) and how to look closer.</p>
    ${m ? `<div class="method-grid">
      <button class="method" data-act="k8s-add" data-mode="context"><b>Use a kubeconfig context</b><span>Pick a cluster from the IANN server's ~/.kube/config. EKS, GKE and AKS logins work.</span></button>
      <button class="method" data-act="k8s-add" data-mode="kubeconfig"><b>Paste a kubeconfig</b><span>Or an API URL and token. Best with IANN's read-only service account.</span></button>
      <button class="method" data-act="k8s-add" data-mode="simulate"><b>Try a simulated cluster</b><span>See everything IANN does with a realistic demo cluster: no cluster needed.</span></button>
    </div>
    <div class="dim small" style="margin-top:14px">Or from a shell on the IANN server: <code>iann k8s add</code> · or in the configuration: <code>kubernetes: [{ context: prod-eks, environment: prod }]</code></div>`
    : '<div class="callout tip">Ask an administrator to add a cluster (Kubernetes → Add cluster), or add <code>kubernetes:</code> to the configuration.</div>'}
  </div></div>`;
}
function k8sTips() {
  return `<div class="dim small" style="margin-top:18px">Kubernetes checks appear everywhere else in IANN too: each cluster is a host, and nodes, workloads and services are its services (for example <span class="mono">prod-eks/deploy:payments/api</span>). Subscribe to alerts by cluster, environment, namespace or name pattern under <a href="#/notifications">Notifications</a>.</div>`;
}
function k8sArt() {
  return `<svg viewBox="0 0 220 170" width="220" height="170"><defs><linearGradient id="kg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" style="stop-color:var(--accent)"/><stop offset="1" style="stop-color:var(--accent2)"/></linearGradient></defs>
    <g fill="none" stroke="url(#kg)" stroke-width="3" stroke-linejoin="round"><path d="M110 14 168 42l14 63-40 50H78L38 105l14-63z"/><circle cx="110" cy="88" r="18"/>
    <path d="M110 34v34M110 106v30M58 74l34 9M128 93l36 10M74 132l24-30M122 74l24-30" stroke-linecap="round"/></g>
    <g class="k8s-art-dots"><circle cx="30" cy="30" r="5" fill="var(--ok)"/><circle cx="196" cy="28" r="5" fill="var(--ok)"/><circle cx="200" cy="140" r="5" fill="var(--warn)"/><circle cx="20" cy="140" r="5" fill="var(--ok)"/></g></svg>`;
}

// ───────────────────────────────────────────── one cluster
function viewK8sCluster(name) {
  S.f.ktab = S.f.ktab || 'overview';
  const view = {
    live: false, k8s: true, onLive: k8sLive,
    head: '',
    async mount() {
      const c = $('#content'); if (!K.inv[name]) c.innerHTML = `<div class="empty">${spinner}</div>`;
      try { K.inv[name] = await api('GET', '/api/k8s/clusters/' + enc(name)); } catch (e) { c.innerHTML = `<div class="err-box">${esc(e.message)}</div>`; return; }
      view.render();
    },
    render() {
      const c = $('#content'); if (!c) return;
      const a = document.activeElement; const focus = a && a.dataset && a.dataset.kf ? a.dataset.kf : null; const pos = focus ? a.selectionStart : 0;
      c.innerHTML = clusterPage(name, K.inv[name] || {});
      if (focus) { const el = $(`[data-kf="${focus}"]`, c); if (el) { el.focus(); try { el.setSelectionRange(pos, pos); } catch (_) { /* select */ } } }
    },
  };
  return view;
}
function clusterPage(name, inv) {
  const rs = S.states.get(name) || { status: 'PENDING', output: '' };
  const st = rs.status;
  const tools = `${can('recheck') ? `<button class="btn" data-act="recheck" data-key="${esc(name)}">${I.refresh.replace('<svg', '<svg width="15" height="15"')} Collect now</button>` : ''}
    <a class="btn" href="#/host/${enc(name)}">All checks</a>${inv.managed && can('manage_k8s') ? `<button class="btn danger" data-act="k8s-remove" data-name="${esc(name)}">Remove</button>` : ''}`;
  const head = `<div class="crumbs"><a href="#/k8s">Kubernetes</a> / ${esc(name)}</div>
    <div class="card detail-hero s-${st}"><div class="big-state">${kIcon(30)}</div>
      <div><h2>${esc(name)} ${envTag(inv.environment || '')} ${platformTag(inv.platform)} ${inv.simulated ? '<span class="tag">simulated</span>' : ''}</h2>
      <div class="muted mono small">${esc(inv.version || '')}${inv.server ? ' · ' + esc(inv.server) : ''}${inv.context ? ' · context ' + esc(inv.context) : ''}</div>
      <div class="row small" style="margin-top:8px;gap:14px">${pill(st)} <span class="mono dim ellipsis" style="max-width:640px">${esc(rs.output)}</span></div></div>
      <div class="row">${tools}</div></div>`;
  if (inv.pending) return head + `<div class="card mt">${emptyBox(spinner, 'Waiting for the first collection… this takes a few seconds.')}</div>`;
  const t = inv.totals || {};
  const issues = inv.issues || [];
  const err = inv.error ? `<div class="error-panel mt"><div class="row" style="gap:10px"><span class="tag err">${esc(inv.error_kind || 'error')}</span><b>Cannot reach the cluster</b></div>
      <div class="mono small" style="margin-top:6px">${esc(inv.error)}</div>${inv.hint ? `<div class="hnt">💡 ${esc(inv.hint)}</div>` : ''}<div class="dim small" style="margin-top:6px">IANN keeps trying every collection interval${t.nodes ? '; the data below is from the last successful collection' : ''}.</div></div>` : '';
  const wl = (inv.workloads || []);
  const wlBad = wl.filter((w) => w.status !== 'OK').length;
  const kpi = (v, l, bad, go) => `<div class="kpi ${bad ? 'bad' : ''}" ${go ? `data-ktab="${go}"` : ''}><b>${v}</b><small>${l}</small></div>`;
  const kpis = `<div class="kpis mt">
    ${kpi(`${t.nodes_ready ?? 0}<span class="dim">/${t.nodes ?? 0}</span>`, 'nodes ready', t.nodes_ready < t.nodes, 'nodes')}
    ${kpi(`${t.pods_running ?? 0}<span class="dim">/${t.pods ?? 0}</span>`, `pods running${t.pods_pending ? ` · ${t.pods_pending} pending` : ''}`, t.pods_problem > 0, 'workloads')}
    ${kpi(`${wl.length - wlBad}<span class="dim">/${wl.length}</span>`, 'workloads healthy', wlBad > 0, 'workloads')}
    ${kpi(t.services ?? 0, 'services', (inv.services || []).some((s) => s.key && s.status !== 'OK'), 'services')}
    ${kpi(`${t.pvcs_bound ?? 0}<span class="dim">/${t.pvcs ?? 0}</span>`, 'volumes bound', t.pvcs_bound < t.pvcs)}
    ${kpi(t.namespaces ?? 0, 'namespaces', false, 'namespaces')}</div>`;
  const tabs = [['overview', 'Overview'], ['workloads', `Workloads <span class="n">${wl.length}</span>`], ['nodes', `Nodes <span class="n">${(inv.nodes || []).length}</span>`],
    ['namespaces', 'Namespaces'], ['services', 'Services'], ['events', `Events <span class="n">${(inv.events || []).length}</span>`], ['access', 'Access']];
  const tabBar = `<div class="tabs mt">${tabs.map(([k, l]) => `<button class="${S.f.ktab === k ? 'on' : ''}" data-ktab="${k}">${l}</button>`).join('')}</div>`;
  let body = '';
  switch (S.f.ktab) {
    case 'workloads': body = workloadsTab(inv); break;
    case 'nodes': body = nodesTab(inv); break;
    case 'namespaces': body = namespacesTab(inv); break;
    case 'services': body = servicesTab(inv); break;
    case 'events': body = eventsTab(inv); break;
    case 'access': body = accessTab(inv); break;
    default: body = overviewTab(inv, issues);
  }
  return head + err + kpis + tabBar + `<div class="mt">${body}</div><div class="dim small mt">Collected ${ago(inv.collected_at)} in ${(inv.duration_ms || 0).toFixed(0)} ms${inv.src && inv.src.file ? ' · defined at ' + srcLink(inv.src) : ''}</div>`;
}
function overviewTab(inv, issues) {
  const t = inv.totals || {};
  const m = inv.metrics_available;
  return `<div class="grid k8s-ov"><div class="card"><div class="card-h"><h3>Problems</h3>${issues.length ? `<span class="badge">${issues.length}</span>` : ''}<div class="tools dim small">most severe first</div></div><div class="card-b flush">${issueList(issues, 25)}</div></div>
    <div class="grid" style="align-content:start">
      <div class="card"><div class="card-h"><h3>Capacity</h3><div class="tools dim small">${m ? '<span class="use-key"></span> in use' : 'install metrics-server to see usage'}</div></div><div class="card-b">
        ${capBar('CPU', t.cpu_req, t.cpu_alloc, m ? t.cpu_use : null, (v) => cores(v || 0) + (v >= 1 ? ' cores' : ''))}
        ${capBar('Memory', t.mem_req, t.mem_alloc, m ? t.mem_use : null, bytes)}
        ${capBar('Pods', (t.pods_running || 0) + (t.pods_pending || 0), t.pod_capacity, null, (v) => String(v || 0))}
        <div class="dim small" style="margin-top:8px">Requests are what pods have reserved: when they reach 100%, new pods cannot be scheduled, however idle the nodes are.</div></div></div>
      <div class="card"><div class="card-h"><h3>Nodes</h3></div><div class="card-b"><div class="node-mini">${(inv.nodes || []).map((n) => `<i class="s-${n.status}" data-go="${objLink(n.key)}" title="${esc(n.name)} · ${esc(n.summary)}"></i>`).join('')}</div></div></div>
      <div class="card"><div class="card-h"><h3>Recent warnings</h3><div class="tools"><a class="small" href="#" data-ktab="events">all →</a></div></div><div class="card-b flush">${eventRows((inv.events || []).slice(0, 6), true)}</div></div>
    </div></div>`;
}
function nsOptions(inv) {
  const nss = [...new Set((inv.workloads || []).map((w) => w.namespace))].sort();
  return `<select data-kf="kns" data-kfilter="kns"><option value="">All namespaces</option>${nss.map((n) => `<option ${S.f.kns === n ? 'selected' : ''}>${esc(n)}</option>`).join('')}</select>`;
}
function workloadsTab(inv) {
  let list = (inv.workloads || []).slice();
  const c = counts(list.map((w) => w.status));
  if (S.f.kns) list = list.filter((w) => w.namespace === S.f.kns);
  if (S.f.kst) list = list.filter((w) => w.status === S.f.kst);
  if (S.f.kq) { const q = S.f.kq.toLowerCase(); list = list.filter((w) => (w.namespace + '/' + w.name + ' ' + w.kind + ' ' + (w.images || []).join(' ') + ' ' + w.summary).toLowerCase().includes(q)); }
  list.sort((a, b) => RANK[b.status] - RANK[a.status] || a.namespace.localeCompare(b.namespace) || a.name.localeCompare(b.name));
  const m = inv.metrics_available;
  return `<div class="filters">${kseg('kst', [['', 'All', (inv.workloads || []).length], ['CRITICAL', 'Critical', c.CRITICAL], ['WARNING', 'Warning', c.WARNING], ['OK', 'OK', c.OK]], S.f.kst || '')}
      ${nsOptions(inv)}<input type="search" placeholder="Filter by name, image…" value="${esc(S.f.kq || '')}" data-kf="kq" data-kfilter="kq"></div>
    <div class="card k8s-wl"><div class="table-wrap"><table class="tbl"><thead><tr><th></th><th>Workload</th><th>Ready</th><th>Pods</th><th>Restarts</th>${m ? '<th>CPU</th><th>Memory</th>' : ''}<th>Status</th></tr></thead><tbody>
    ${list.map((w) => `<tr class="click st-row s-${w.status}" data-go="${objLink(w.key)}"><td style="width:96px">${pill(w.status)}</td>
      <td><div class="name"><span class="tag kind">${KIND_SHORT[w.kind] || esc(w.kind)}</span> <span class="dim">${esc(w.namespace)}/</span>${esc(w.name)} ${w.environment !== inv.environment ? envTag(w.environment) : ''}</div><div class="dim small mono ellipsis" style="max-width:300px" title="${esc((w.images || []).join(', '))}">${esc((w.images || [])[0] || w.schedule || '')}</div></td>
      <td class="nowrap">${w.kind === 'CronJob' ? '<span class="dim">—</span>' : `${w.ready}/${w.desired}`}</td><td>${podDots(w.pods, w.desired)}</td>
      <td class="${w.restarts > 5 ? 'warn-txt' : 'dim'}">${w.kind === 'CronJob' ? '' : w.restarts}</td>
      ${m ? `<td class="small nowrap">${w.cpu_use ? cores(w.cpu_use) : '<span class="dim">–</span>'}${w.cpu_req ? `<span class="dim"> / ${cores(w.cpu_req)}</span>` : ''}</td><td class="small nowrap">${w.mem_use ? bytes(w.mem_use) : '<span class="dim">–</span>'}${w.mem_limit ? `<span class="dim"> / ${bytes(w.mem_limit)}</span>` : ''}</td>` : ''}
      <td class="out" title="${esc(w.summary)}">${esc(w.summary)}</td></tr>`).join('') || `<tr><td colspan="8">${emptyBox('∅', 'No workloads match')}</td></tr>`}
    </tbody></table></div></div>`;
}
function kseg(name, options, cur) {
  return `<div class="seg">${options.map(([v, l, n]) => `<button data-kseg="${name}" data-v="${esc(v)}" class="${cur === v ? 'on' : ''}">${l}${n !== undefined ? ` <span class="n">${n}</span>` : ''}</button>`).join('')}</div>`;
}
function nodesTab(inv) {
  const nodes = inv.nodes || [];
  if (!nodes.length) return emptyBox('∅', 'No nodes visible (they belong to the cluster\'s own environment).');
  const m = inv.metrics_available;
  return `<div class="node-grid">${nodes.map((n) => {
    const cpuR = pctOf(n.cpu_req, n.cpu_alloc); const memR = pctOf(n.mem_req, n.mem_alloc);
    const bar = (lbl, r, u) => `<div class="nbar"><span>${lbl}</span><div class="capbar-t sm"><span class="req s-${levelOf(r)}" style="width:${Math.min(100, r)}%"></span>${u != null ? `<span class="use" style="left:${Math.min(100, u)}%"></span>` : ''}</div><span class="dim">${r.toFixed(0)}%</span></div>`;
    return `<div class="card node s-${n.status}" data-go="${objLink(n.key)}">
      <div class="row" style="gap:8px">${dot(n.status)}<b class="mono ellipsis" title="${esc(n.name)}">${esc(n.name)}</b></div>
      <div class="dim small" style="margin:4px 0 8px">${[n.instance_type, n.zone, (n.roles || []).join(',')].filter(Boolean).map(esc).join(' · ') || '&nbsp;'}</div>
      ${bar('CPU', cpuR, m ? pctOf(n.cpu_use, n.cpu_alloc) : null)}${bar('Mem', memR, m ? pctOf(n.mem_use, n.mem_alloc) : null)}${bar('Pods', pctOf(n.pods, n.pod_capacity), null)}
      <div class="row small" style="gap:6px;margin-top:8px;flex-wrap:wrap">${n.ready ? '<span class="tag ok">Ready</span>' : '<span class="tag err">NotReady</span>'}${(n.conditions || []).filter((x) => x !== 'NotReady').map((x) => `<span class="tag warn">${esc(x)}</span>`).join('')}<span class="dim mono" style="margin-left:auto">${esc(n.kubelet || '')}</span></div></div>`;
  }).join('')}</div>`;
}
function namespacesTab(inv) {
  const nss = (inv.namespaces || []).slice().sort((a, b) => RANK[b.status] - RANK[a.status] || a.name.localeCompare(b.name));
  return `<div class="ns-grid">${nss.map((n) => `<div class="ns-tile s-${n.status} ${n.excluded ? 'excluded' : ''}" data-kns="${esc(n.name)}" title="${n.excluded ? 'excluded from monitoring' : ''}">
    <div class="row" style="gap:6px">${dot(n.status)}<b class="ellipsis">${esc(n.name)}</b></div>
    <div class="row small" style="gap:6px;margin-top:6px">${envTag(n.environment)}<span class="dim">${n.pods} pods · ${n.workloads} workloads</span></div>
    ${n.problems ? `<div class="small crit-txt" style="margin-top:4px">${n.problems} with problems</div>` : ''}${n.mem_use ? `<div class="dim small">${cores(n.cpu_use)} cpu · ${bytes(n.mem_use)}</div>` : ''}</div>`).join('')}</div>
    <div class="dim small mt">Click a namespace to see its workloads. Map namespaces to environments with <span class="mono">namespace_environments</span>, e.g. <span class="mono">"*-staging": staging</span>.</div>`;
}
function servicesTab(inv) {
  const list = (inv.services || []).slice().sort((a, b) => RANK[b.status] - RANK[a.status] || (a.namespace + a.name).localeCompare(b.namespace + b.name));
  return `<div class="card k8s-wl"><div class="table-wrap"><table class="tbl"><thead><tr><th></th><th>Service</th><th>Type</th><th>Endpoints</th><th>Ports</th><th>Address</th><th>Status</th></tr></thead><tbody>
    ${list.map((s) => `<tr class="${s.key ? 'click ' : ''}st-row s-${s.status}" ${s.key ? `data-go="${objLink(s.key)}"` : ''}><td style="width:96px">${pill(s.status)}</td>
      <td class="name"><span class="dim">${esc(s.namespace)}/</span>${esc(s.name)}</td><td class="small">${esc(s.type)}</td>
      <td class="nowrap">${s.total ? `${s.ready}/${s.total}` : '<span class="dim">0</span>'}</td><td class="mono small">${esc((s.ports || []).join(', '))}</td>
      <td class="mono small ellipsis" style="max-width:240px">${esc(s.external || '')}</td><td class="out">${esc(s.summary)}</td></tr>`).join('') || `<tr><td colspan="7">${emptyBox('∅', 'No services')}</td></tr>`}
    </tbody></table></div></div>`;
}
function eventRows(evs, compact) {
  if (!evs.length) return emptyBox('✓', 'No warning events in the last hour', true);
  if (compact) {
    return `<div class="ev-list">${evs.map((e) => `<div class="ev"><div class="row" style="gap:8px"><span class="reason">${esc(e.reason)}</span>${e.count > 1 ? `<span class="dim small">×${e.count}</span>` : ''}
      <span class="mono small ellipsis">${e.namespace ? esc(e.namespace) + '/' : ''}${esc(e.object)}</span><span class="dim small nowrap" style="margin-left:auto">${ago(e.time)}</span></div>
      <div class="dim mono small ellipsis" title="${esc(e.message)}">${esc(e.message)}</div></div>`).join('')}</div>`;
  }
  return `<div class="table-wrap"><table class="tbl"><tbody>${evs.map((e) => `<tr><td class="dim small nowrap" title="${esc(dateTime(e.time))}">${ago(e.time)}</td>
    <td class="nowrap"><span class="reason">${esc(e.reason)}</span>${e.count > 1 ? ` <span class="dim small">×${e.count}</span>` : ''}</td>
    <td class="small"><span class="tag">${esc(e.kind)}</span> <span class="mono">${e.namespace ? esc(e.namespace) + '/' : ''}${esc(e.object)}</span>${compact ? '' : ''}<div class="dim mono small ${compact ? 'ellipsis' : ''}" style="${compact ? 'max-width:100%' : ''}">${esc(e.message)}</div></td></tr>`).join('')}</tbody></table></div>`;
}
function eventsTab(inv) {
  return `<div class="card"><div class="card-h"><h3>Warning events</h3><div class="tools dim small">last hour, newest first</div></div><div class="card-b flush">${eventRows(inv.events || [], false)}</div></div>`;
}
function accessTab(inv) {
  const perms = inv.permissions || [];
  const missing = perms.filter((p) => !p.ok && !p.optional);
  return `<div class="grid g2"><div class="card"><div class="card-h"><h3>What IANN can read</h3></div><div class="card-b flush"><div class="table-wrap"><table class="tbl"><tbody>
    ${perms.map((p) => `<tr><td style="width:30px">${p.ok ? `<span class="ok-txt">${I.check.replace('<svg', '<svg width="15" height="15"')}</span>` : `<span class="${p.optional ? 'dim' : 'crit-txt'}">${I.x.replace('<svg', '<svg width="15" height="15"')}</span>`}</td>
      <td class="mono small">${esc(p.resource)}${p.optional ? ' <span class="dim">(optional)</span>' : ''}</td><td class="dim small">${esc(p.error || '')}</td></tr>`).join('') || `<tr><td>${emptyBox('·', 'Not collected yet')}</td></tr>`}
    </tbody></table></div></div></div>
    <div class="card"><div class="card-h"><h3>Read-only access</h3></div><div class="card-b">
      <p class="muted small" style="margin-top:0">IANN only ever <b>gets and lists</b>. It never changes anything in the cluster and never reads Secrets or ConfigMaps. ${missing.length ? `<b class="crit-txt">It can't read ${esc(missing.map((p) => p.resource).join(', '))} yet.</b>` : ''}</p>
      <p class="muted small">The recommended setup is a dedicated service account with IANN's read-only ClusterRole:</p>
      <button class="btn" data-act="k8s-rbac">Show the RBAC manifest</button>
      ${inv.server_cert_expires && !zeroTime(inv.server_cert_expires) ? `<dl class="kv mt"><dt>API certificate expires</dt><dd>${esc(new Date(inv.server_cert_expires).toLocaleDateString())}</dd>${inv.client_cert_expires && !zeroTime(inv.client_cert_expires) ? `<dt>Client certificate expires</dt><dd>${esc(new Date(inv.client_cert_expires).toLocaleDateString())}</dd>` : ''}</dl>` : ''}
    </div></div></div>`;
}

// ───────────────────────────────────────────── add cluster dialog
const ADD = { mode: 'context', ctx: null, test: null };
async function k8sAddDialog(mode) {
  ADD.mode = mode || 'context'; ADD.test = null; ADD.sel = '';
  const envs = (S.data && S.data.envs || []).map((e) => e.name);
  const list = K.list || await k8sFetchList().catch(() => ({}));
  const modes = [['context', 'kubeconfig context'], ['kubeconfig', 'Paste kubeconfig'], ['token', 'API URL + token']]
    .concat(list.in_cluster_available ? [['in_cluster', 'This cluster (in-cluster)']] : []).concat([['simulate', 'Simulated demo']]);
  modal({
    title: `${kIcon(18)} Add a Kubernetes cluster`, wide: true,
    body: `<div class="seg" id="addmodes">${modes.map(([v, l]) => `<button data-mode="${v}" class="${ADD.mode === v ? 'on' : ''}">${l}</button>`).join('')}</div>
      <div id="addsrc" class="mt"></div>
      <div class="grid g2 mt">
        <label class="field"><span>Name in IANN</span><input id="add-name" placeholder="prod-eks" maxlength="63"><div class="hint">Used for the cluster's host and check names.</div></label>
        <label class="field"><span>Environment</span><input id="add-env" list="add-envs" placeholder="prod"><datalist id="add-envs">${envs.map((e) => `<option value="${esc(e)}">`).join('')}</datalist><div class="hint">Pick one or type a new one.</div></label>
      </div>
      <details class="adv"><summary>Namespaces (optional)</summary><div class="grid g2 mt">
        <label class="field"><span>Namespace → environment</span><textarea id="add-nsenv" rows="3" placeholder="*-staging=staging&#10;dev-*=dev"></textarea><div class="hint">One <span class="mono">pattern=environment</span> per line. Namespaces without a match use the cluster's environment.</div></label>
        <label class="field"><span>Ignore namespaces</span><textarea id="add-excl" rows="3" placeholder="kube-node-lease&#10;sandbox-*"></textarea><div class="hint">One name or pattern per line.</div></label></div></details>
      <div id="addres" class="mt"></div>`,
    foot: `<span class="dim small" style="margin-right:auto">Saved to <span class="mono">${esc((list.managed_file || 'data/kubernetes.yaml').split('/').slice(-2).join('/'))}</span>; IANN reloads automatically.</span>
      <button class="btn" id="add-test">Test connection</button><button class="btn primary" id="add-go">Add cluster</button>`,
    onMount: (m) => {
      $$('#addmodes button', m).forEach((b) => { b.onclick = () => { ADD.mode = b.dataset.mode; ADD.test = null; $$('#addmodes button', m).forEach((x) => x.classList.toggle('on', x === b)); renderAddSource(m); $('#addres', m).innerHTML = ''; }; });
      $('#add-test', m).onclick = () => runAdd(m, false);
      $('#add-go', m).onclick = () => runAdd(m, true);
      renderAddSource(m);
    },
  });
}
async function renderAddSource(m) {
  const box = $('#addsrc', m);
  const name = $('#add-name', m);
  if (ADD.mode === 'simulate') {
    if (!name.value) name.value = 'demo-k8s';
    if (!$('#add-env', m).value) $('#add-env', m).value = 'prod';
    box.innerHTML = '<div class="callout tip">A realistic EKS-style cluster with 5 nodes, 17 workloads and a few things going wrong (a crash-looping worker that comes and goes, a missing image in staging, an unschedulable pod, a failed CronJob). Perfect for a tour; remove it whenever you like.</div>';
    return;
  }
  if (ADD.mode === 'in_cluster') {
    box.innerHTML = '<div class="callout tip">IANN is running inside a Kubernetes pod and will use its own service account. Bind it to IANN\'s read-only ClusterRole (<a href="#" data-act="k8s-rbac">show manifest</a>).</div>';
    if (!name.value) name.value = 'this-cluster';
    return;
  }
  if (ADD.mode === 'kubeconfig') {
    box.innerHTML = `<label class="field"><span>kubeconfig</span><textarea id="add-kc" rows="9" class="mono small" placeholder="apiVersion: v1&#10;kind: Config&#10;clusters: …"></textarea>
      <div class="hint">Must be self-contained (inline certificates and a token). Exec plugins and file paths are refused for safety: use the <b>kubeconfig context</b> option for EKS/GKE/AKS logins on the IANN server, or create a read-only token (<a href="#" data-act="k8s-rbac">how</a>).</div></label>
      <label class="field"><span>Context <span class="dim">(optional: defaults to current-context)</span></span><input id="add-ctx"></label>`;
    return;
  }
  if (ADD.mode === 'token') {
    box.innerHTML = `<div class="grid g2"><label class="field"><span>API server URL</span><input id="add-server" placeholder="https://1.2.3.4:6443"></label>
      <label class="field"><span>Bearer token</span><input id="add-token" type="password" autocomplete="off" placeholder="eyJhbGciOi…"></label></div>
      <label class="field"><span>CA certificate (PEM) <span class="dim">(optional)</span></span><textarea id="add-ca" rows="3" class="mono small" placeholder="-----BEGIN CERTIFICATE-----"></textarea></label>
      <label class="row small" style="gap:8px"><input type="checkbox" id="add-insecure" style="width:auto"> Skip TLS verification (labs only)</label>
      <div class="hint">Get a token for IANN's read-only service account: <a href="#" data-act="k8s-rbac">show the manifest and commands</a>.</div>`;
    return;
  }
  // context
  box.innerHTML = `<div class="empty" style="padding:16px">${spinner} Reading the IANN server's kubeconfig…</div>`;
  let d;
  try { d = await api('GET', '/api/k8s/contexts'); } catch (e) { box.innerHTML = `<div class="err-box">${esc(e.message)}</div>`; return; }
  ADD.ctx = d;
  if (d.error || !d.contexts.length) {
    box.innerHTML = `<div class="callout tip">No kubeconfig contexts found on the IANN server${d.error ? `: <span class="mono">${esc(d.error)}</span>` : ''}.<br>IANN reads <span class="mono">${esc((d.paths || []).join(', '))}</span> as the user it runs as. Copy a kubeconfig there, or use <b>Paste kubeconfig</b> / <b>API URL + token</b>.</div>`;
    return;
  }
  box.innerHTML = `<div class="ctx-list">${d.contexts.map((c, i) => `<label class="ctx ${c.monitored ? 'done' : ''}"><input type="radio" name="ctx" value="${esc(c.name)}" ${c.monitored ? 'disabled' : ''} ${!c.monitored && (c.current || i === 0) && !ADD.sel ? 'checked' : ''}>
      <div class="ellipsis"><b class="mono">${esc(c.name)}</b> ${c.current ? '<span class="tag">current</span>' : ''} ${platformTag(c.platform)} ${c.monitored ? `<span class="tag ok">monitored as ${esc(c.monitored)}</span>` : ''}
      <div class="dim small mono ellipsis">${esc(c.server || c.problem || '')} · ${esc(c.auth || '')}</div></div></label>`).join('')}</div>`;
  const pick = () => {
    const r = $('input[name=ctx]:checked', box); if (!r) return;
    ADD.sel = r.value;
    const info = d.contexts.find((c) => c.name === r.value) || {};
    name.value = k8sDefaultName(r.value);
    const env = $('#add-env', m);
    if (!env.dataset.touched) env.value = guessEnvJS(name.value + ' ' + (info.platform || ''));
  };
  $$('input[name=ctx]', box).forEach((r) => { r.onchange = pick; });
  $('#add-env', m).oninput = (e) => { e.target.dataset.touched = '1'; };
  pick();
}
function k8sDefaultName(ctx) {
  const arn = ctx.match(/^arn:aws[\w-]*:eks:[^:]+:\d+:cluster\/(.+)$/);
  if (arn) ctx = arn[1];
  return ctx.replace(/[^A-Za-z0-9._@:-]+/g, '-').replace(/^[-.:@_]+|[-.:@_]+$/g, '') || 'cluster';
}
function guessEnvJS(s) {
  s = s.toLowerCase();
  const known = ((S.data && S.data.envs) || []).map((e) => e.name).filter((e) => e !== 'default');
  for (const e of known) if (s.includes(e.toLowerCase())) return e;
  for (const [k, v] of [['prod', 'prod'], ['prd', 'prod'], ['stag', 'staging'], ['stg', 'staging'], ['test', 'test'], ['qa', 'test'], ['dev', 'dev'], ['kind', 'dev'], ['minikube', 'dev'], ['docker', 'dev'], ['rancher', 'dev'], ['k3d', 'dev']]) if (s.includes(k)) return v;
  return 'default';
}
function addPayload(m) {
  const v = (id) => { const el = $('#' + id, m); return el ? el.value.trim() : ''; };
  const p = { mode: ADD.mode, name: v('add-name'), environment: v('add-env') };
  if (ADD.mode === 'context') p.context = ADD.sel;
  if (ADD.mode === 'kubeconfig') { p.kubeconfig = $('#add-kc', m).value; p.context = v('add-ctx'); }
  if (ADD.mode === 'token') { p.server = v('add-server'); p.token = v('add-token'); p.ca = v('add-ca'); p.insecure = $('#add-insecure', m).checked; }
  const nsenv = {};
  for (const line of v('add-nsenv').split('\n')) { const [k, e] = line.split('=').map((x) => (x || '').trim()); if (k && e) nsenv[k] = e; }
  if (Object.keys(nsenv).length) p.namespace_environments = nsenv;
  const excl = v('add-excl').split('\n').map((x) => x.trim()).filter(Boolean);
  if (excl.length) p.exclude_namespaces = excl;
  return p;
}
async function runAdd(m, commit) {
  const res = $('#addres', m);
  const p = addPayload(m);
  if (ADD.mode === 'context' && !p.context) { res.innerHTML = '<div class="err-box">Choose a context.</div>'; return; }
  const btn = $(commit ? '#add-go' : '#add-test', m); const label = btn.textContent;
  btn.disabled = true; btn.innerHTML = spinner + (commit ? ' Adding…' : ' Connecting…');
  try {
    if (!commit) {
      const r = await api('POST', '/api/k8s/test', p);
      ADD.test = r; res.innerHTML = testResult(r);
    } else {
      const r = await api('POST', '/api/k8s/clusters', p);
      closeModal(); toast(`Cluster <b>${esc(r.name)}</b> added: first collection running`, 'ok');
      K.list = null; delete K.inv[r.name];
      await reloadSnapshot().catch(() => {});
      location.hash = '#/k8s/' + enc(r.name);
    }
  } catch (e) { res.innerHTML = `<div class="err-box">${esc(e.message)}</div>`; } finally { btn.disabled = false; btn.textContent = label; }
}
function testResult(r) {
  if (!r.ok) {
    return `<div class="error-panel"><div class="row" style="gap:8px">${pill('CRITICAL')}<b>Cannot connect</b>${r.error_kind ? `<span class="tag err">${esc(r.error_kind)}</span>` : ''}</div>
      <div class="mono small" style="margin-top:6px">${esc(r.error)}</div>${r.hint ? `<div class="hnt">💡 ${esc(r.hint)}</div>` : ''}
      <div class="dim small" style="margin-top:6px">You can still add the cluster; IANN will keep trying and show this error until it connects.</div></div>`;
  }
  const missing = r.missing || [];
  return `<div class="test-ok ${missing.length ? 'partial' : ''}"><div class="row" style="gap:10px">${pill(missing.length ? 'WARNING' : 'OK')}<b>Connected</b> <span class="mono small">${esc(r.version)}</span> ${platformTag(r.platform)}<span class="dim small" style="margin-left:auto">API ${r.latency_ms.toFixed(0)} ms</span></div>
    <div class="kpis sm mt"><div class="kpi"><b>${r.nodes}</b><small>nodes</small></div><div class="kpi"><b>${r.pods}</b><small>pods</small></div><div class="kpi"><b>${r.workloads}</b><small>workloads</small></div><div class="kpi"><b>${r.namespaces}</b><small>namespaces</small></div></div>
    ${missing.length ? `<div class="hnt">💡 ${esc(r.hint)}</div>` : '<div class="dim small" style="margin-top:8px">✓ IANN can read everything it needs.</div>'}
    <details class="adv"><summary>Permissions</summary><div class="perm-list">${(r.permissions || []).map((p) => `<span class="tag ${p.ok ? 'ok' : p.optional ? '' : 'err'}" title="${esc(p.error || '')}">${p.ok ? '✓' : '✗'} ${esc(p.resource)}</span>`).join(' ')}</div></details></div>`;
}
async function k8sRBACDialog() {
  const d = await api('GET', '/api/k8s/rbac');
  modal({ title: 'Read-only access for IANN', wide: true,
    body: `<p class="muted small" style="margin-top:0">This creates a <b>iann-monitor</b> service account that can only <b>get and list</b> nodes, pods, workloads, services, volumes, jobs, events and metrics. No Secrets, no ConfigMaps, no writes.</p>
      <div class="steps"><div class="step"><b>1</b><div>Apply it with kubectl (as a cluster admin):<code class="cmd block">iann k8s rbac | kubectl apply -f -</code><span class="dim small">…or save the manifest below and <span class="mono">kubectl apply -f</span> it.</span></div></div>
      <div class="step"><b>2</b><div>Build a kubeconfig from its token (script below) and paste it into <b>Add cluster → Paste kubeconfig</b>. If IANN runs inside the cluster, choose <b>in-cluster</b> instead.</div></div></div>
      <div class="row mt" style="justify-content:space-between"><b class="small">Manifest</b><button class="btn sm" data-act="copy" data-target="rbac-m">${I.copy.replace('<svg', '<svg width="13" height="13"')} Copy</button></div>
      <pre class="code-pre" id="rbac-m">${esc(d.manifest)}</pre>
      <div class="row mt" style="justify-content:space-between"><b class="small">Kubeconfig for IANN</b><button class="btn sm" data-act="copy" data-target="rbac-s">${I.copy.replace('<svg', '<svg width="13" height="13"')} Copy</button></div>
      <pre class="code-pre" id="rbac-s">${esc(d.kubeconfig_script)}</pre>`,
    foot: '<button class="btn primary" data-close>Done</button>' });
}

// Actions from data-act attributes (called by app.js doAction).
async function k8sAction(el) {
  switch (el.dataset.act) {
    case 'k8s-add': await k8sAddDialog(el.dataset.mode); return true;
    case 'k8s-rbac': await k8sRBACDialog(); return true;
    case 'copy-text': await navigator.clipboard.writeText(el.dataset.text); toast('Copied', 'ok', 1500); return true;
    case 'k8s-remove': {
      const n = el.dataset.name;
      if (!(await confirmBox('Remove cluster?', `Stop monitoring <b>${esc(n)}</b>? Its checks and their history are removed from IANN. Nothing changes in the cluster.`, 'Remove', true))) return true;
      await api('DELETE', '/api/k8s/clusters/' + enc(n));
      toast(`${esc(n)} removed`, 'ok'); K.list = null; delete K.inv[n];
      await reloadSnapshot().catch(() => {}); location.hash = '#/k8s'; return true;
    }
    default: return false;
  }
}
// Clicks on tabs, segments and namespace tiles inside the cluster page.
document.addEventListener('click', (e) => {
  const tab = e.target.closest('[data-ktab]');
  if (tab && S.view && S.view.k8s) { e.preventDefault(); S.f.ktab = tab.dataset.ktab; S.view.render(); return; }
  const sg = e.target.closest('[data-kseg]');
  if (sg && S.view && S.view.k8s) { S.f[sg.dataset.kseg] = sg.dataset.v; S.view.render(); return; }
  const ns = e.target.closest('[data-kns]');
  if (ns && S.view && S.view.k8s) { S.f.kns = ns.dataset.kns; S.f.ktab = 'workloads'; S.view.render(); }
});
document.addEventListener('input', (e) => {
  const el = e.target.closest('[data-kfilter]');
  if (el && S.view && S.view.k8s) { S.f[el.dataset.kfilter] = el.value; S.view.render(); }
});

// Overview widget: one row per cluster (from live states; no extra request).
function k8sOverviewCard() {
  const clusters = D.hosts.filter((h) => h.kube && inEnv(h.environment));
  if (!clusters.length) return '';
  return `<div class="card mt"><div class="card-h"><h3>${kIcon(16)} Kubernetes</h3><div class="tools"><a class="small" href="#/k8s">all clusters →</a></div></div><div class="card-b k8s-strip">
    ${clusters.map((h) => {
      const svcs = D.svcByHost.get(h.name) || []; const c = counts(svcs); const st = hostRollup(h.name);
      const bad = svcs.filter((s) => isProblem(s) && !s.acked).length;
      const nodes = svcs.filter((s) => s.k8s_kind === 'Node'); const wls = svcs.filter((s) => ['Deployment', 'StatefulSet', 'DaemonSet', 'CronJob'].includes(s.k8s_kind));
      return `<div class="k8s-row" data-go="#/k8s/${enc(h.name)}">${dot(st)}<b>${esc(h.name)}</b>${envTag(h.environment)}<span class="dim small">${nodes.length} nodes · ${wls.length} workloads</span>
        <span class="small ${bad ? 'crit-txt' : 'ok-txt'}">${bad ? bad + ' problem' + (bad > 1 ? 's' : '') : '✓ healthy'}</span><div style="flex:1;min-width:120px">${sbar(c)}</div></div>`;
    }).join('')}</div></div>`;
}
