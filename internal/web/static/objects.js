/* IANN – add, edit and delete host groups, services and service groups in
 * the web UI (#/new/KIND, #/edit/KIND/NAME). They are written to
 * data/objects.yaml; the server checks every change against the whole
 * configuration before saving it. Uses app.js helpers at run time.
 * Colours: theme variables only. */
'use strict';

const OBJ_KINDS = {
  hostgroup: { label: 'host group', title: 'Host group', list: '#/hostgroups', listLabel: 'Host groups', page: (n) => `#/hostgroup/${enc(n)}` },
  service: { label: 'service', title: 'Service', list: '#/services', listLabel: 'Services', page: () => '#/services' },
  servicegroup: { label: 'service group', title: 'Service group', list: '#/servicegroups', listLabel: 'Service groups', page: (n) => `#/servicegroup/${enc(n)}` },
};
const OBJ_NAME_RE = /^[A-Za-z0-9][A-Za-z0-9._@:-]*$/;

// The form's state. obj holds the object as the API takes it.
const O = { kind: '', original: '', obj: null, meta: null, err: '', problems: [], warnings: [], yaml: '', busy: false, custom: null };

function oBlank(kind) {
  if (kind === 'hostgroup') return { name: '', description: '', members: [], profiles: [] };
  if (kind === 'servicegroup') return { name: '', description: '', members: [] };
  return { name: '', description: '', hosts: [], host_groups: [], environment: '', command: '', check: '', args: {}, interval: '', retry_interval: '', max_attempts: 0, timeout: '', run_on: '', groups: [], notes: '', notes_url: '', _mode: 'command', _args: [] };
}

function viewObjectForm(kind, name) {
  const k = OBJ_KINDS[kind];
  const editing = name !== undefined;
  return {
    live: false,
    head: pageHead(editing ? `Edit ${k.label}` : `New ${k.label}`, `Saved to IANN's own file <span class="mono">data/objects.yaml</span>, after checking it against your whole configuration. Your own YAML files are never changed.`, '',
      `<a href="${k.list}">${k.listLabel}</a> / ${editing ? esc(name) : 'New'}`),
    async mount() {
      if (!can('edit_config')) { $('#content').innerHTML = emptyBox('🔒', 'Only administrators can change the configuration.'); return; }
      $('#content').innerHTML = `<div class="empty">${spinner} Loading…</div>`;
      try { O.meta = await api('GET', '/api/objects'); } catch (e) { $('#content').innerHTML = `<div class="err-box">${esc(e.message)}</div>`; return; }
      Object.assign(O, { kind, original: editing ? name : '', err: '', problems: [], warnings: [], yaml: '', busy: false, custom: null });
      const list = { hostgroup: O.meta.objects.host_groups, service: O.meta.objects.services, servicegroup: O.meta.objects.service_groups }[kind] || [];
      const found = editing ? list.find((o) => o.name === name) : null;
      if (editing && !found) { $('#content').innerHTML = emptyBox('?', `${esc(name)} was not added in the web UI, so it can't be edited here. ${oWhere(kind, name)}`); return; }
      O.obj = Object.assign(oBlank(kind), found ? JSON.parse(JSON.stringify(found)) : {});
      for (const f of ['members', 'profiles', 'hosts', 'host_groups', 'groups']) if (f in O.obj && !Array.isArray(O.obj[f])) O.obj[f] = [];
      if (kind === 'service') {
        O.obj._mode = O.obj.check ? 'check' : 'command';
        O.obj._args = Object.entries(O.obj.args || {}).map(([key, value]) => ({ key, value }));
        if (!O.obj.run_on) O.obj.run_on = '';
      }
      oRender();
    },
  };
}

// Where an object that isn't the UI's is defined, as a sentence.
function oWhere(kind, name) {
  const opts = O.meta && O.meta.options;
  const list = opts ? { hostgroup: opts.host_groups, servicegroup: opts.service_groups, service: opts.services }[kind] || [] : [];
  const r = list.find((x) => x.name === name);
  return r && r.src && r.src.file ? `It is defined in ${srcLink(r.src)}.` : '';
}

function oRender() {
  const c = $('#content'); if (!c || !O.obj) return;
  const k = OBJ_KINDS[O.kind];
  const body = O.kind === 'hostgroup' ? oHostGroup() : O.kind === 'service' ? oService() : oServiceGroup();
  c.innerHTML = `<div class="oform">
    ${O.err ? `<div class="err-box">${O.err}</div>` : ''}
    ${O.problems.length ? oProblems(O.problems, 'err') : ''}
    ${body}
    ${O.warnings.length ? `<div class="mt">${oProblems(O.warnings, 'warn')}</div>` : ''}
    ${O.yaml ? `<div class="card mt"><div class="card-h"><h3>data/objects.yaml after this change</h3></div><pre class="code-pre wz-yaml">${O.yaml.split('\n').map(highlightYAML).join('\n')}</pre></div>` : ''}
    <div class="row mt">
      <a class="btn" href="${O.original ? k.page(O.original) : k.list}">Cancel</a>
      ${O.original ? `<button class="btn danger" id="o-delete" ${O.busy ? 'disabled' : ''}>Delete ${k.label}…</button>` : ''}
      <span class="grow"></span>
      <button class="btn" id="o-preview" ${O.busy ? 'disabled' : ''}>Check &amp; preview</button>
      <button class="btn primary" id="o-save" ${O.busy ? 'disabled' : ''}>${O.busy ? spinner + ' Saving…' : O.original ? 'Save changes' : `Add ${k.label}`}</button>
    </div></div>`;
}

function oProblems(list, kind) {
  const n = list.filter((p) => p.new !== false).length;
  return `<div class="callout ${kind === 'err' ? 'warn' : 'tip'}"><b>${kind === 'err' ? (n ? 'The configuration would have these errors:' : 'Your configuration already has errors elsewhere. Fix them first:') : 'Saved with warnings:'}</b>
    <ul class="o-probs">${list.map((p) => `<li><span class="tag ${p.severity === 'error' ? 'err' : 'warn'}">${esc(p.severity)}</span>
      ${p.file ? `<span class="mono small">${esc(p.file.split('/').slice(-2).join('/'))}${p.line ? ':' + p.line : ''}</span>` : ''}
      ${p.object ? `<b class="mono small">${esc(p.object)}</b>` : ''} ${esc(p.message)}${p.new === false ? ' <span class="dim small">(not caused by this change)</span>' : ''}
      ${p.hint ? `<div class="dim small">💡 ${esc(p.hint)}</div>` : ''}</li>`).join('')}</ul></div>`;
}

// ── fields
const oText = (field, label, opts = {}) => `<label class="field"><span>${label}</span><input data-of="${field}" value="${esc(O.obj[field] ?? '')}" ${opts.ph ? `placeholder="${esc(opts.ph)}"` : ''} ${opts.list ? `list="${opts.list}"` : ''} spellcheck="false">${opts.hint ? `<div class="hint">${opts.hint}</div>` : ''}</label>`;

// A list field shown as chips, with a dropdown of known values and, if
// custom is set, an entry for anything else (globs such as web*).
function oChips(field, label, options, { custom = '', hint = '' } = {}) {
  const chosen = O.obj[field] || [];
  const avail = [...new Set(options)].filter((v) => !chosen.includes(v)).sort();
  const typing = O.custom === field;
  const chips = chosen.map((v) => `<span class="wz-chip">${esc(v)}<button type="button" data-ochipdel="${field}" data-v="${esc(v)}" title="Remove ${esc(v)}" aria-label="Remove ${esc(v)}">×</button></span>`).join('');
  const ctl = typing
    ? `<span class="wz-newname-row"><input class="wz-in o-custom" data-field="${field}" placeholder="${esc(custom)}" spellcheck="false"><button type="button" class="btn sm" data-ocustomok="${field}">Add</button><button type="button" class="btn sm" data-ocustomx="1">Cancel</button></span>`
    : `<select class="wz-in wz-sel" data-ochipadd="${field}"><option value="">+ Add</option>${avail.map((v) => `<option value="${esc(v)}">${esc(v)}</option>`).join('')}${custom ? `<option value="__custom">${esc(custom)}…</option>` : ''}</select>`;
  return `<div class="field"><span>${label}</span><div class="wz-chips">${chips}${ctl}</div>${hint ? `<div class="hint">${hint}</div>` : ''}</div>`;
}

const oNames = (refs) => (refs || []).map((r) => (typeof r === 'string' ? r : r.name));

function oHostGroup() {
  const o = O.meta.options || {};
  return `<div class="card"><div class="card-b"><div class="grid g2">
      ${oText('name', 'Name', { ph: 'web' })}${oText('description', 'Description <span class="dim">(optional)</span>', { ph: 'Web servers' })}</div>
    ${oChips('members', 'Members', o.hosts || [], { custom: 'Pattern, e.g. web*', hint: 'Hosts, or name patterns (<span class="mono">web*</span>) that also match hosts added later. A host can also join a group with <span class="mono">groups:</span> on the host, or in the host wizard.' })}
    ${oChips('profiles', 'Profiles <span class="dim">(optional)</span>', o.profiles || [], { hint: 'Every member gets the checks of these profiles, e.g. <span class="mono">linux</span> for CPU, memory, disks and more.' })}
  </div></div>`;
}

function oServiceGroup() {
  const o = O.meta.options || {};
  return `<div class="card"><div class="card-b"><div class="grid g2">
      ${oText('name', 'Name', { ph: 'web-stack' })}${oText('description', 'Description <span class="dim">(optional)</span>')}</div>
    ${oChips('members', 'Members', o.object_keys || [], { custom: 'Pattern, e.g. */https', hint: 'Checks as <span class="mono">host/service</span>, a service name on every host (<span class="mono">https</span>), or patterns (<span class="mono">web*/https</span>, <span class="mono">db01/*</span>). Services can also join with <span class="mono">groups:</span> on the service.' })}
  </div></div>`;
}

function oService() {
  const o = O.meta.options || {};
  const s = O.obj;
  const bi = (o.builtins || []).find((b) => b.name === s.command);
  const argKeys = bi ? bi.args : [];
  const cmdOpts = [...(o.builtins || []).map((b) => [b.name, `${b.name} – ${b.description.split(' (')[0]}`]), ...(o.commands || []).filter((n) => !(o.builtins || []).some((b) => b.name === n)).map((n) => [n, `${n} (command)`])];
  const where = s.hosts.length || s.host_groups.length ? '' : '<div class="callout tip" style="margin:0">No hosts or host groups: this is a <b>hostless check</b>. It runs once, on the IANN server, for something that isn\'t one machine: a public website, a third-party API, a script that checks many things. Its name is its key, so it can\'t share one with a host. Host macros such as <span class="mono">$HOSTADDRESS$</span> don\'t exist here: give network checks (http, tcp, ping, tls, dns) a literal <span class="mono">host</span> or <span class="mono">url</span>. <a href="#/docs/hostless">Hostless checks</a></div>';
  return `<div class="card"><div class="card-h"><h3>Service</h3></div><div class="card-b"><div class="grid g2">
      ${oText('name', 'Name', { ph: 'https', hint: 'Shown as <span class="mono">host/name</span> on each host, or as just <span class="mono">name</span> for a hostless check.' })}${oText('description', 'Description <span class="dim">(optional)</span>')}</div></div></div>
    <div class="card mt"><div class="card-h"><h3>What to check</h3></div><div class="card-b">
      <div class="seg-inline"><label class="wz-own"><input type="radio" name="o-mode" value="command" ${s._mode === 'command' ? 'checked' : ''}> A built-in check or command</label>
        <label class="wz-own"><input type="radio" name="o-mode" value="check" ${s._mode === 'check' ? 'checked' : ''} ${(o.checks || []).length ? '' : 'disabled'}> A named check from your configuration</label></div>
      ${s._mode === 'check'
    ? `<label class="field mt"><span>Check</span><select data-of="check"><option value="">Choose…</option>${(o.checks || []).map((n) => `<option ${n === s.check ? 'selected' : ''}>${esc(n)}</option>`).join('')}</select><div class="hint">Its command, arguments and timings come from <span class="mono">checks:</span>; arguments below override them.</div></label>`
    : `<label class="field mt"><span>Check</span><select data-of="command" id="o-command"><option value="">Choose…</option>${cmdOpts.map(([v, l]) => `<option value="${esc(v)}" ${v === s.command ? 'selected' : ''}>${esc(l)}</option>`).join('')}</select>${bi ? `<div class="hint">${esc(bi.description)}${bi.network ? ' Runs from the IANN server.' : ' Runs on the host, through its connection (ssh, docker, kubectl or winrm) if it has one.'}</div>` : ''}</label>`}
      <div class="field mt"><span>Arguments</span>
        <table class="tbl o-args"><tbody>${s._args.map((a, i) => `<tr><td><input class="wz-in" data-oargk="${i}" value="${esc(a.key)}" list="o-argkeys" placeholder="name" spellcheck="false"></td><td><input class="wz-in" data-oargv="${i}" value="${esc(a.value)}" placeholder="value, e.g. 443 or $HOSTADDRESS$" spellcheck="false"></td><td style="width:40px"><button type="button" class="btn sm" data-oargdel="${i}" title="Remove argument" aria-label="Remove argument">×</button></td></tr>`).join('')}</tbody></table>
        <datalist id="o-argkeys">${argKeys.map((a) => `<option value="${esc(a)}">`).join('')}</datalist>
        <div class="row" style="gap:6px;flex-wrap:wrap"><button type="button" class="btn sm" id="o-argadd">+ Add argument</button>${argKeys.filter((a) => !s._args.some((x) => x.key === a)).slice(0, 12).map((a) => `<button type="button" class="btn sm ghost" data-oargquick="${esc(a)}">${esc(a)}</button>`).join('')}</div>
        <div class="hint">Macros such as <span class="mono">$HOSTADDRESS$</span> and <span class="mono">$HOSTNAME$</span> work in values.</div></div>
    </div></div>
    <div class="card mt"><div class="card-h"><h3>Where it runs</h3></div><div class="card-b">
      <div class="grid g2">${oChips('hosts', 'Hosts', o.hosts || [], { custom: 'Pattern, e.g. web*' })}${oChips('host_groups', 'Host groups', oNames(o.host_groups), { hint: 'Every host in these groups, now and later.' })}</div>
      ${where}
      <div class="grid g2 mt">${oText('environment', 'Environment <span class="dim">(optional)</span>', { list: 'o-envs', ph: o.default_environment ? `the host's, or ${o.default_environment}` : '' })}
        ${oChips('groups', 'Service groups <span class="dim">(optional)</span>', oNames(o.service_groups))}</div>
      <datalist id="o-envs">${(o.environments || []).map((e) => `<option value="${esc(e)}">`).join('')}</datalist>
    </div></div>
    <details class="card mt o-adv" ${s.interval || s.retry_interval || s.max_attempts || s.timeout || s.run_on || s.notes || s.notes_url ? 'open' : ''}><summary class="card-h"><h3>Timing, run location and runbook</h3><span class="dim small">optional: defaults come from <span class="mono">defaults:</span></span></summary><div class="card-b">
      <div class="grid g3">${oText('interval', 'Interval', { ph: 'e.g. 1m' })}${oText('retry_interval', 'Retry interval', { ph: 'e.g. 15s' })}
        <label class="field"><span>Max attempts</span><input data-of="max_attempts" type="number" min="0" value="${s.max_attempts || ''}" placeholder="e.g. 3"></label>
        ${oText('timeout', 'Timeout', { ph: 'e.g. 30s' })}
        <label class="field"><span>Run on</span><select data-of="run_on"><option value="" ${!s.run_on ? 'selected' : ''}>auto</option><option value="local" ${s.run_on === 'local' ? 'selected' : ''}>local (IANN server)</option><option value="remote" ${s.run_on === 'remote' ? 'selected' : ''}>remote (through the host’s connection)</option></select></label></div>
      <div class="grid g2">${oText('notes', 'Notes')}${oText('notes_url', 'Runbook URL', { ph: 'https://…' })}</div>
    </div></details>`;
}

// ── reading the form into O.obj
function oRead() {
  const s = O.obj; if (!s) return;
  $$('[data-of]').forEach((el) => {
    const f = el.dataset.of;
    s[f] = f === 'max_attempts' ? (parseInt(el.value, 10) || 0) : el.value.trim();
  });
  if (O.kind === 'service') {
    $$('[data-oargk]').forEach((el) => { s._args[+el.dataset.oargk].key = el.value.trim(); });
    $$('[data-oargv]').forEach((el) => { s._args[+el.dataset.oargv].value = el.value; });
  }
}

function oPayload() {
  const s = { ...O.obj };
  if (O.kind === 'service') {
    if (s._mode === 'check') s.command = ''; else s.check = '';
    s.args = {};
    for (const a of s._args) if (a.key) s.args[a.key] = a.value;
    delete s._mode; delete s._args;
  }
  return s;
}

function oValidate() {
  const s = O.obj;
  if (!OBJ_NAME_RE.test(s.name || '')) return 'Give it a name: letters, digits, <span class="mono">. - _</span>.';
  if (O.kind === 'service') {
    if (s._mode === 'check' ? !s.check : !s.command) return 'Choose what to check.';
    const keys = s._args.map((a) => a.key).filter(Boolean);
    if (new Set(keys).size !== keys.length) return 'Two arguments have the same name.';
  }
  return '';
}

async function oSubmit(dry) {
  oRead();
  const err = oValidate();
  if (err) { O.err = err; oRender(); return; }
  Object.assign(O, { err: '', problems: [], warnings: [], busy: true });
  oRender();
  const k = OBJ_KINDS[O.kind];
  try {
    const r = await api('POST', '/api/objects/' + O.kind, { original: O.original, object: oPayload(), dry_run: dry });
    O.yaml = r.yaml || ''; O.warnings = r.warnings || [];
    if (!dry) {
      toast(`${esc(k.title)} <b>${esc(O.obj.name)}</b> ${O.original ? 'saved' : 'added'}`, 'ok');
      await reloadSnapshot().catch(() => {});
      location.hash = k.page(O.obj.name);
      return;
    }
  } catch (e) {
    O.err = esc(e.message);
    if (e.data && e.data.problems) { O.problems = e.data.problems; O.yaml = e.data.yaml || ''; O.err = ''; }
  } finally { O.busy = false; }
  oRender();
}

// Delete an object the UI added (from the form or a detail page).
async function oDelete(kind, name) {
  const k = OBJ_KINDS[kind];
  const what = kind === 'service' ? 'Its checks on every host, and their history, are removed.' : kind === 'hostgroup' ? 'The hosts stay; services that name this group no longer run on them.' : 'The checks stay; only the grouping goes.';
  if (!(await confirmBox(`Delete ${k.label}?`, `Delete <b>${esc(name)}</b>? ${what}`, 'Delete', true))) return false;
  try {
    await api('DELETE', `/api/objects/${kind}/${enc(name)}`);
  } catch (e) {
    const probs = e.data && e.data.problems;
    toast(probs ? `Can't delete ${esc(name)}: ${esc(probs[0].message)}` : esc(e.message), 'err', 8000);
    return false;
  }
  toast(`${esc(k.title)} <b>${esc(name)}</b> deleted`, 'ok');
  await reloadSnapshot().catch(() => {});
  location.hash = k.list;
  return true;
}

// Is this group or check defined in the UI's file (so it can be edited here)?
const uiDefined = (src) => !!(src && S.data && S.data.objects_file && src.file === S.data.objects_file);

// Edit / Delete buttons for a detail page.
function objectEditButtons(kind, name, src) {
  if (!can('edit_config') || !uiDefined(src)) return '';
  return `<a class="btn" href="#/edit/${kind}/${enc(name)}">${I.config ? I.config.replace('<svg', '<svg width="14" height="14"') : ''} Edit</a><button class="btn danger" data-act="delete-object" data-kind="${kind}" data-name="${esc(name)}">Delete</button>`;
}

// ── events (only while the form is on screen)
document.addEventListener('click', (e) => {
  if (!$('.oform')) return;
  const t = e.target;
  if (t.closest('#o-save')) { oSubmit(false); return; }
  if (t.closest('#o-preview')) { oSubmit(true); return; }
  if (t.closest('#o-delete')) { oDelete(O.kind, O.original); return; }
  if (t.closest('#o-argadd')) { oRead(); O.obj._args.push({ key: '', value: '' }); oRender(); const ins = $$('[data-oargk]'); if (ins.length) ins[ins.length - 1].focus(); return; }
  const q = t.closest('[data-oargquick]');
  if (q) { oRead(); O.obj._args.push({ key: q.dataset.oargquick, value: '' }); oRender(); const ins = $$('[data-oargv]'); if (ins.length) ins[ins.length - 1].focus(); return; }
  const ad = t.closest('[data-oargdel]');
  if (ad) { oRead(); O.obj._args.splice(+ad.dataset.oargdel, 1); oRender(); return; }
  const del = t.closest('[data-ochipdel]');
  if (del) { oRead(); const f = del.dataset.ochipdel; O.obj[f] = O.obj[f].filter((v) => v !== del.dataset.v); oRender(); return; }
  const ok = t.closest('[data-ocustomok]');
  if (ok) { oCustomCommit(ok.dataset.ocustomok); return; }
  if (t.closest('[data-ocustomx]')) { oRead(); O.custom = null; oRender(); }
});
document.addEventListener('change', (e) => {
  if (!$('.oform')) return;
  const t = e.target;
  if (t.name === 'o-mode') { oRead(); O.obj._mode = t.value; oRender(); return; }
  if (t.id === 'o-command') { oRead(); oRender(); return; } // show the built-in's arguments
  if (t.dataset.ochipadd !== undefined) {
    oRead();
    const f = t.dataset.ochipadd;
    if (t.value === '__custom') { O.custom = f; oRender(); const el = $('.o-custom'); if (el) el.focus(); return; }
    if (t.value && !O.obj[f].includes(t.value)) O.obj[f].push(t.value);
    oRender();
  }
});
document.addEventListener('keydown', (e) => {
  const t = e.target;
  if (!t.classList || !t.classList.contains('o-custom')) return;
  if (e.key === 'Enter') { e.preventDefault(); oCustomCommit(t.dataset.field); }
  if (e.key === 'Escape') { e.preventDefault(); oRead(); O.custom = null; oRender(); }
});

function oCustomCommit(field) {
  const el = $(`.o-custom[data-field="${field}"]`);
  const v = el ? el.value.trim() : '';
  oRead();
  if (v && !O.obj[field].includes(v)) O.obj[field].push(v);
  O.custom = null; oRender();
}

// data-act actions from app.js doAction.
async function objectsAction(el) {
  if (el.dataset.act !== 'delete-object') return false;
  await oDelete(el.dataset.kind, el.dataset.name);
  return true;
}
