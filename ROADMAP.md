# IANN roadmap to 1.0

IANN already does the hard parts that most monitoring tools get wrong: getting started fast,
clear error messages, configuration as code and security. 1.0 adds the **operational core**
that teams need before they trust a monitor with on-call. Without it, a patch night or a core
switch failure buries people in alerts, and an outage of IANN itself goes unnoticed.

The work is in milestones, in order. Each milestone builds on the one before it, and each
can be released as a `v0.x` on its own. Tick the boxes as the work lands on `main`.

| Milestone | Theme | Release |
|---|---|---|
| [M1](#m1--foundations) | Foundations: the notification pipeline, versioned data | v0.9 |
| [M2](#m2--alert-noise-control) | Alert noise control: downtime, dependencies, flapping | v0.10 |
| [M3](#m3--alert-delivery) | Alert delivery: re-notification, escalation, time periods, acks | v0.11 |
| [M4](#m4--trust-the-monitor) | Trust the monitor: self-monitoring, `/metrics`, audit log | v0.12 |
| [M5](#m5--passive-checks) | Passive checks and freshness | v0.13 |
| [M6](#m6--history-and-reporting) | History and availability reporting | v0.14 |
| [M7](#m7--release-hardening) | Release hardening: scale, backup, stability promise | v1.0.0-rc → v1.0.0 |
| [Later](#after-10) | HA, pollers, SNMP, event handlers | 1.x |

Priorities from the review: **P0** items block 1.0, and **P1** items are expected in 1.0
but could slip to 1.1 if they have to. Every item below is tagged.

---

## Definition of done (every item)

An item is ticked only when all of these are true (see `CLAUDE.md`):

- [ ] Configured in YAML **and** via `/api/v1/config` (and so in Ansible). Anyone an action
      applies to can do it from the UI, the API and the CLI.
- [ ] `docs.js` has the section, the prose, the **diagram** and the reference rows. `DOCS_UPDATED` is bumped.
- [ ] `README.md` and the starter config in `internal/scaffold/files/` are updated where relevant.
- [ ] `make ansible-modules` has been run. New kinds go in `objects.Kinds`/`objects.Sections` and in the
      `settings`/`config_object`/`config_info` choices.
- [ ] There are tests for the logic, and doc-example tests for any new YAML or curl example.
- [ ] `gofmt -l . && go vet ./... && go test ./...` passes, and `iann init` + `iann validate` pass.
- [ ] `make e2e` adds a fault when the lab can reproduce the feature (dependencies, freshness, flapping).
- [ ] There is a CHANGELOG entry (from M1 on).

---

## M1 · Foundations

Two refactors that later milestones depend on. They make no visible changes, apart from the CHANGELOG.

### 1.1 Notification decision pipeline · P0 (enabler)

Today `engine.process` decides inline whether to notify (`HARD`, not acknowledged, not
Pending→OK), and `HostDown` is worked out separately. Downtime, dependencies, flapping,
time periods, re-notification and escalation all add reasons to stay silent or to send again.
Give them **one** place to live.

- [x] Extract `notifyDecision(ev, st) (notify bool, reason string)` (`internal/engine/decide.go`), which returns *why*
      a notification was suppressed (`acked`, `host_down`, later `downtime`, `unreachable`,
      `flapping`, `outside_period`).
- [x] Record suppressed notifications in the event log with their reason, so "why didn't I get
      paged?" can be answered in the UI.
- [x] Add table-driven tests that cover every reason, so later milestones only add rows.

### 1.2 Versioned data directory · P0

- [x] Add a `"version": N` field to `state.json`, `users.json`, `sessions.json` and `tokens.json`
      (stored as `{"version": N, "data": …}`).
- [x] Add a migration step on start (`internal/datadir`): older versions are upgraded in
      place, after a `.bak` copy. Refuse to start on a *newer* version with a clear message.
- [x] Add `version:` to `iann.yaml`, optional and defaulting to `1` (open question 5, decided).
      `iann validate` reports a version newer than this IANN reads, or below 1, as an **error**,
      and IANN won't load that configuration (a reload keeps the previous one), just as it
      refuses data files from a newer IANN. `version` in an included file is ignored, with a
      warning.
- [x] Add a `CHANGELOG.md` (Keep a Changelog format) at the root. The release workflow puts the
      relevant section into the GitHub release.

---

## M2 · Alert noise control

The three features whose absence makes IANN noisy in real life.

### 2.1 Scheduled downtime · P0

Silence planned work: one-off and recurring windows.

```yaml
downtimes:
  - name: patch-tuesday
    hosts: ["web*"]                  # also host_groups, services, service_groups, environments (globs)
    schedule: "Tue 22:00-02:00"      # recurring; or start:/end: for one-off
    timezone: Europe/London
    comment: Monthly patching
    services: true                   # include the hosts' services (default true)
```

- [x] Add the `downtimes:` kind to the config, plus ad-hoc downtimes created at runtime and stored
      in `data/downtimes.json` (runtime state, like acks: open question 2, decided), with an expiry.
- [x] Problems in downtime still change state and appear in the UI with a 🔧 badge,
      but are not notified. A HARD problem still present **when the window ends** is notified then.
- [x] Send notifications when a window starts and ends, to subscriptions that list `DOWNTIME` in
      `states` (like `ACK`, rather than a separate `downtime: true`): one message per downtime and
      subscription, with the objects it matches.
- [x] UI: a "Schedule downtime" action on a host or service, and in bulk from Problems
      (with M3.5), plus a Downtimes page that lists active and upcoming windows. (Not on group
      pages yet: a config downtime with `host_groups:` covers that case.)
- [x] CLI: `iann downtime add|list|remove`. API: `/api/v1/config/downtimes/NAME` and
      `/api/downtimes` for ad-hoc ones. Ansible: an `iann.iann.downtime` module.
- [x] The downtime appears in the event log. (Left out of availability: with M6.)

### 2.2 Host dependencies and UNREACHABLE · P0

When a router fails, send one alert, not hundreds.

```yaml
hosts:
  - name: core-sw1
  - name: web01
    parents: [core-sw1]              # host reachability
services:
  - name: app
    depends_on: [db01/postgres]      # service dependency: suppressed while the parent is not OK
```

- [x] Add `parents:` on hosts and host groups (inherited by members) and `depends_on:` on
      services, with cycle detection in `iann validate` (`file:line`).
- [x] **UNREACHABLE**: a host that fails while all its parents are down. Its notifications (and
      its services') are suppressed (reason `unreachable`). Implemented as a flag, like
      `host_down`, not a new status (open question 4, decided: it stays a flag).
- [x] When a parent comes back, recheck its children straight away. Problems held back are
      notified once the hold ends (`releaseHeldLocked`, shared with downtime).
- [x] UI: show the root cause ("unreachable · core-sw1 down"), and the Problems page groups
      problems under their root cause.
- [x] Add a dependency diagram to the docs. (A topology view: later.)
- [ ] e2e: block a "router" VM's traffic and check that its children go UNREACHABLE without alerts.
      **Not done**: needs a lab topology where one VM routes for others; the unit tests cover
      the logic.

### 2.3 Flap detection · P0

- [x] Count state changes over each object's last 21 results (Nagios-style, with weighting) and
      compare against `flap_threshold_high` and `flap_threshold_low` (in `defaults:`). Per-check
      thresholds were left out: `flap_detection: false` covers the usual need.
- [x] While an object is flapping: send one "started flapping" notification, then suppress
      (reason `flapping`), then send "stopped flapping" with the current state.
- [x] Show a flapping badge in the UI and a flap percentage on the object page.
- [x] Add `flap_detection: false` to turn it off for a check (or a service).

---

## M3 · Alert delivery

Get the right alert to the right person, and keep at it until someone responds.

### 3.1 Re-notification · P0

- [x] Add `renotify: 30m` on a subscription (with a default in `notifications.default_renotify`, off
      by default) to repeat a HARD problem until it is acknowledged, recovers or enters downtime.
- [x] Repeats are marked (`#2`, `#3`) in emails and webhook payloads. The template field is
      `.Notification` on each alert, since `.Count` already counts the alerts in a message.

### 3.2 Escalation · P1

```yaml
subscriptions:
  - name: oncall
    webhooks: [pagerduty]
    escalate:
      - after: 30m                   # still unacknowledged
        to: [team-lead@example.com]
      - after: 2h
        webhooks: [ops-managers-teams]
```

- [x] Add escalation tiers on a subscription, driven by how long a problem stays unacknowledged
      and still a problem. Acknowledging stops the escalation. Tiers also get later repeats and
      the recovery. Config only (not on users' own subscriptions).

### 3.3 Time periods · P1

```yaml
time_periods:
  business-hours: { mon-fri: "08:00-18:00", timezone: Europe/London, exclude: [uk-bank-holidays] }
subscriptions:
  - { name: email-team, to: [team@example.com], period: business-hours }
```

- [x] Add the `time_periods:` kind (weekday ranges, dates, exclusions) and a `period:` field on
      subscriptions. It shares M2.1's schedule parser. It is a list like `downtimes`
      (`schedule: ["mon-fri 08:00-18:00"]`), not the map with day keys sketched above, so it
      fits the API and the Ansible generator.
- [x] Problems that are still HARD when a period opens are notified then (optional `catch_up: true`).
- [x] Users can set quiet hours on their own email subscriptions (a configured period).

### 3.4 Acknowledgement options · P1

- [x] Add ack expiry ("acknowledge for 4h") and **sticky** acks (kept across WARNING↔CRITICAL changes;
      today any recovery clears the ack, which is right, but a change of severity should be configurable).
      Sticky stays the default, as before.
- [x] Add comments on hosts and services that don't depend on an ack, and appear in the event log.
- [x] Send notifications when a problem is acknowledged (`states: [ACK]` on subscriptions), so the team
      sees who has taken it. Only subscriptions that list ACK get them.

### 3.5 Bulk actions · P1

- [x] Problems, Hosts and Services get multi-select, with acknowledge, recheck, schedule downtime
      and comment.
- [x] The API accepts several keys or a filter in `/api/action`.

---

## M4 · Trust the monitor

### 4.1 Self-monitoring · P0

- [x] **Outbound heartbeat**: `server.heartbeat: { url_env: …, every: 1m }` pings a dead-man's
      switch (healthchecks.io, Cronitor, PagerDuty heartbeat, Opsgenie heartbeat). It is sent only
      while IANN is healthy, so a hung IANN stops pinging.
- [x] **`/api/health` reports real status**: returns `503` and a JSON reason when the scheduler is
      lagging (a check more than 3× its interval late), the work queue is saturated, notifications
      keep failing (3 in a row), the state can't be saved, or the config is not loading. Also
      `/api/health?verbose=1`, and `?live=1` for liveness probes (scheduler only).
- [x] A **built-in service** (on by default), named `iann-health` so it doesn't clash with a host
      called `iann`: overdue checks, lag, queue depth, busy workers, notification failures and
      state-save errors. It alerts like any other service.
- [x] Repeated notification-delivery failures raise a CRITICAL on `iann-health`, so they
      no longer stay hidden in the event log.

### 4.2 Prometheus `/metrics` · P0

- [x] Add `GET /metrics` (token or anonymous, set by `server.metrics: { enabled, public }`):
  - `iann_check_state{host,service,env}` (0–3), `iann_check_duration_seconds`,
    `iann_check_last_run_timestamp_seconds`
  - `iann_perfdata{host,service,label,uom}`: perfdata parsed with warn, crit, min and max as labels
    or series, which gives users Grafana graphs without a time-series database
  - internals: scheduler lag, queue depth, workers busy, notifications sent and failed by channel,
    config reloads and errors, SSH pool size
- [x] Docs: a Grafana dashboard JSON in `contrib/grafana/` and a scrape-config example
      (with a doc-example test).

### 4.3 Audit log · P1

- [x] Add an append-only `data/audit.log` (JSON lines) that records: config changes (UI, API or
      Ansible, with a diff summary), acks, downtimes, rechecks, user, role and token changes,
      logins (successful and failed, local and OIDC) and SSH host-key approvals.
- [x] Each entry records the user, the auth method (session, token name or OIDC) and the source IP.
- [x] Add an Audit page for admins with filters, plus `GET /api/v1/audit`. Rotate by size.

---

## M5 · Passive checks

### 5.1 Result submission API · P1

For cron jobs, backups, batch work and hosts that IANN can't reach.

```yaml
services:
  - name: nightly-backup
    hosts: [db01]
    passive: true
    freshness: 26h                   # no result in 26h → CRITICAL "no result received"
```

```bash
curl -H "Authorization: Bearer $IANN_TOKEN" -X POST $IANN_URL/api/v1/results \
  -d '{"host":"db01","service":"nightly-backup","status":0,"output":"backup OK | size=12GB"}'
```

- [x] Add `passive: true` and `freshness:` for user services. The engine already supports
      passive objects for Kubernetes: generalise that.
- [x] Add `POST /api/v1/results` (single result or batch), with a token scope (`results:write`) so a
      cron job's token can't change config.
- [x] Add `iann submit HOST/SERVICE STATUS "output"` for scripts, and a ping URL for the simplest
      cron jobs (`/api/v1/ping/{token}`: success on hit, `/fail` for failure).
- [x] Add the token scopes themselves (`read`, `results:write`, `config:write`, `admin`), which is
      also needed for M4.2 and M6. Added `actions:write` too (ack, comment, recheck, downtimes)
      for ChatOps bots. Existing tokens stay unscoped, with their user's full rights (open
      question 3, decided).

---

## M6 · History and reporting

### 6.1 Durable state history · P1

Today the event log is capped at 5,000 entries and stored in `state.json`, which is rewritten
in full every 30 seconds, and per-object history is short.

- [x] Move events and state changes into an append-only store (`data/history/` as JSON lines
      split by day, or an embedded database with no CGO). Keep `state.json` for current state only.
- [x] Add retention (`server.history_retention: 400d`) and a migration of existing events
      (through M1.2).
- [x] The object page shows a state timeline for 24h, 7d and 30d, and the event log is paginated
      with server-side filters.

### 6.2 Availability reports · P1

- [x] Calculate the percentage of time in OK, WARNING, CRITICAL, UNKNOWN and DOWN, per object, group
      and environment, over any range. Downtime is **excluded** (or shown separately).
- [x] Add a Reports page in the UI with CSV export and `GET /api/v1/reports/availability`.
- [ ] Optional: email a scheduled report every month to a subscription. *Deferred after 1.0:* it
      needs a report schedule in the configuration and an HTML email template; the CSV link and
      the API cover a cron job meanwhile.

---

## M7 · Release hardening

### 7.1 Scale testing and limits · P1

- [x] Add a benchmark harness (`test/scale`, building on `labctl`/sim) that runs the target of
      **2,000 hosts / 20,000 services** at a 1m interval, plus 500 clusters' worth of Kubernetes objects.
      *In-process, with the `dummy` builtin's new `delay` and `problem_pct` simulating check time.*
- [x] Measure scheduler lag, CPU, memory, SSH pool behaviour, UI and SSE update rate, and save
      time. Fix whatever breaks first (likely candidates: the whole-snapshot SSE broadcast and
      linear scans in `process` over `e.states`). *Found and fixed: checks stayed in step after a
      start (bursty load); every update and page load carried each check's 120 recent results;
      live updates repeated static fields. SSE was already incremental. SSH pool behaviour needs
      real hosts: not measured here (the e2e lab covers correctness, not scale).*
- [x] Publish the tested limits and tuning (`server.workers`, intervals) in the docs.

### 7.2 Backup and restore · P1

- [x] `iann backup -o iann-backup.tar.gz` and `iann restore`, which cover the config, the data
      directory, SSH trust and the (encrypted) secrets references, and check the version with M1.2.
      *Secrets in environment variables are references only: the docs say to set them again.*
- [x] Docs: what to back up, how to move IANN to a new server, and a warm-standby recipe.

### 7.3 The 1.0 stability promise · P0

- [x] Write a **Compatibility** section in the docs: what is stable within 1.x (YAML schema,
      `/api/v1/*`, the `/metrics` names, the Ansible collection, CLI commands and flags, the
      webhook template fields) and what isn't (UI internals, `/api/*` without `v1`).
- [x] Deprecation policy: deprecated fields warn in `iann validate` for at least one minor release
      before they are removed (in a major).
- [x] Review every config field name once before freezing it. Renames are cheap now and
      expensive after 1.0. *Done: four renames and one deprecation (open question 7).*
- [ ] Bump the collection's `galaxy.yml` to `1.0.0` alongside the release, and publish to Galaxy.
      *At release time (M7.4); publishing needs the maintainer's Galaxy account.*

### 7.4 Release candidate

- [ ] `v1.0.0-rc.1` → run it on a real estate for at least two weeks → fix → `v1.0.0`.
- [x] Freeze the docs: read every `docs.js` section and diagram against the behaviour. *Reviewed
      before the rc (CLI, API paths, metrics, builtins, defaults, permissions, error kinds and scopes
      checked against the code); freeze them when `v1.0.0-rc.1` is tagged.*
- [x] Write an upgrade guide from the last 0.x: Documentation → Upgrading to 1.0, rehearsed
      from `v0.1.0-rc.1` (upgrade, then both ways back).

---

## After 1.0

Not committed. Ordered roughly by demand.

- **High availability**: active/passive with leader election and replicated state.
- **Remote pollers / satellites**: run checks in networks the server can't reach, and send results
  back through the M5 API.
- **SNMP**: native `snmp` builtin plus interface and bandwidth profiles for network gear.
- **Event handlers**: run a command on a state change (restart a service, open a ticket).
- **Dashboards and status pages**: custom boards, plus a public status page for an environment.
- **Notification channels**: native PagerDuty Events v2 and Opsgenie types (today a generic template),
  Telegram, SMS through Twilio, and push notifications.
- **Topology map**: drawn from M2.2's dependencies.

---

## Open questions

Decide these before the milestone that needs them starts.

1. ~~**History store (M6.1):** JSON lines split by day, or an embedded database with no CGO (e.g. bbolt)?
   JSON lines are easy to inspect and back up. A database makes range queries simpler.~~
   *Decided: JSON lines, one file per stream and day, in `data/history/`.* No new dependency,
   files can be grepped, backed up and shipped, and retention deletes whole files. Range
   queries read only the days they touch. Revisit (behind the same `internal/history` API)
   if reports over 400 days of a large estate get slow.
2. ~~**Downtime storage (M2.1):** should ad-hoc downtimes live in `data/downtimes.yaml` (config-like,
   visible in diffs) or in state (runtime-only, like acks)?~~ *Decided: in state
   (`data/downtimes.json`), as built.* An ad-hoc downtime is an operator's action, like an ack,
   not configuration. Downtimes that belong in diffs and reviews are the recurring ones, and those
   already live in the configuration under `downtimes:`.
3. ~~**Token scopes (M5.1):** add scopes to existing tokens as `admin` (backward compatible), or require
   them to be issued again?~~ Decided: existing tokens stay unscoped, which means `admin`.
4. ~~**Is UNREACHABLE a new status value** (that changes `/metrics`, templates and the UI colours),
   or a flag on DOWN? Nagios makes it a state; a flag is less disruptive.~~ *Decided: a flag, as
   built.* A new status would change `iann_object_status`, notification templates, webhook
   payloads, the UI colours and every theme for 1.0. The flag (`unreachable`, with its root cause)
   already suppresses alerts and shows in the UI, the API and the `iann_check_unreachable` gauge.
5. ~~**Config `version:` (M1.2, deferred to M7.3):**~~ *Decided: only in the main file, file-only; an unknown version is an error (see M1.2).* Was: should it go only in the main `iann.yaml`,
   or in every included file and in the files IANN writes (`data/objects.yaml`, `hosts.yaml`)?
   Is it exposed through `/api/v1/config` and Ansible, or is it file-only? A schema version is
   only useful once there is a first incompatible change to the YAML, which the 1.0 field review
   (M7.3) will tell us.
6. ~~**Client IP behind a reverse proxy (M4.3):**~~ *Decided and built: `server.trusted_proxies`.* Was: the audit log, the login rate limiter and the
   sign-in event record the TCP peer, which is the proxy when there is one. Add a
   `server.trusted_proxies` list (CIDRs) and honour `X-Forwarded-For` only from those?
   Trusting the header from anyone would let a client forge its address.
7. ~~**Field names to settle before 1.0 (M7.3):**~~ *Decided: as suggested below.* The review of every YAML field found these
   inconsistencies. Each rename would keep the old name as a deprecated alias (warned by
   `iann validate`, removed in 2.0), so nobody's configuration breaks:
   - `notifications.smtp.insecure_skip_verify`, where `winrm`, `kubernetes[]` and hosts' `winrm`
     say `insecure`. *Suggest `insecure`.*
   - `server.tls_cert` / `server.tls_key`, where every other file is `*_file` (`key_file`,
     `ca_file`, `token_file`). *Suggest `tls_cert_file` / `tls_key_file`.*
   - `notifications.smtp.username`, where `ssh` and `winrm` say `user`. *Suggest `user`.*
   - `notifications.smtp.password`: the only secret that can be written inline; everything else
     takes `*_env`. *Suggest deprecating it in favour of `password_env`.*
   - `notifications.default_rollup` / `default_renotify`, while other defaults live under
     `defaults:`. *Suggest leaving them: they are notification settings, and moving them gains
     little.*
