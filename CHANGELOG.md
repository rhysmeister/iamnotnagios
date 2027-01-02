# Changelog

All notable changes to IANN are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and IANN uses
[semantic versioning](https://semver.org/). Add an entry under **Unreleased** with every
user-visible change. Before tagging a release, move them under a heading
`## [X.Y.Z] - YYYY-MM-DD`: the release workflow uses that section as the GitHub release notes.

## [Unreleased]

### Added

- **Hostless checks** are now a documented, first-class concept: a service with no `hosts` or
  `host_groups` runs on the IANN server for something that isn't one machine (a website, an
  API, a script that checks many things, or a passive job result).
  - **Documentation → Hostless checks** explains how they differ from services on hosts
    (key, environment, macros, dependencies, groups, subscriptions, downtimes) and the two ways
    to report on "a script that checks many things".
  - The Hosts page lists them in a **Hostless checks** card. The Services page can filter to
    them (or to services on hosts). A hostless check's page says it runs on the IANN server.
  - The service editor explains what leaving hosts empty means.
  - `iann validate` warns when a hostless check uses a host builtin (`disk`, `memory`, `cpu`…),
    because that measures the IANN server itself. `run_on: local` says that's intended.

### Changed

- A hostless check can't have the name of a host, because both use the name as their key. This
  used to pass when the host had `check: none`. It is now an error that says so, with a hint.

## [1.0.0-rc.1] - 2026-12-31

The first release candidate for 1.0. Coming from 0.x, read **Documentation → Upgrading to 1.0**
first: `/api/health` now returns 503 when IANN is unhealthy (use `?live=1` for liveness probes),
`/metrics` needs a token, and the new `iann-health` service alerts.

### Deprecated

- Renamed for consistency before 1.0. The old names still work until 2.0; `iann validate`
  warns about them, and setting both names to different values is an error.
  - `server.tls_cert` / `server.tls_key` → `server.tls_cert_file` / `server.tls_key_file`
  - `notifications.smtp.username` → `notifications.smtp.user`
  - `notifications.smtp.insecure_skip_verify` → `notifications.smtp.insecure`
- `notifications.smtp.password`, the only secret that can be written in the file: use
  `password_env`.

### Added

- **Upgrading to 1.0** in the docs: the steps from 0.x (back up with the new binary, validate,
  start), what behaves differently (health probes, `/metrics` tokens, `iann-health`, flap
  detection) and how to go back.
- Downtime notifications: subscriptions that list `DOWNTIME` in `states` are told when a downtime
  starts and ends, in one message per downtime with the hosts and services it covers.
- `server.trusted_proxies`: behind a reverse proxy, the audit log, sessions and the sign-in rate
  limit use the client's address from `X-Forwarded-For`, believed only from the listed proxies.
- `version: 1` at the top of the main configuration file: optional, and it says which format the
  configuration is written for. A newer version than IANN reads is an error. It is ignored, with a
  warning, in an included file.
- **Schedule downtime** on host group and service group pages, for the members you can see.
- **Scale test and tuning**: `test/scale` runs IANN against a simulated estate and reports
  lag, throughput, CPU, memory, live-update bandwidth, save time and API latency; the docs
  have a **Scale and tuning** section with the tested limits (2,000 hosts × 10 services, and
  with 500 Kubernetes clusters) and how to size `server.workers`. The `dummy` builtin takes
  `delay` (simulated check time) and `problem_pct`. `/metrics` has `iann_checks_run_total`.

- **Compatibility**: a docs section on what is stable within 1.x (the YAML configuration,
  `/api/v1/*`, `/api/health`, `/metrics`, the Ansible collection, CLI commands and flags,
  webhooks, theme variables, reading older data) and what is not (the UI, `/api/*` without
  `v1`, log text, data-directory files, downgrades), and the deprecation policy: deprecated
  fields warn in `iann validate` and are removed only in the next major release. The event
  log and timelines are also at `/api/v1/events` and `/api/v1/timeline`.
- **Backup and restore**: `iann backup` writes the configuration files and the data
  directory (users, tokens, state, history, downtimes, ping URLs, audit log, SSH key and
  trust; not sessions) to one `.tar.gz` (mode 0600), safely while IANN runs. `iann restore`
  checks the backup's versions and refuses to overwrite files without `-force`; `-list`
  shows what a backup holds. Files the configuration names outside its directory are listed
  for you to copy. Docs: moving to a new server and a warm standby.
- **Availability reports**: **Reports** in the sidebar and `GET /api/v1/reports/availability`
  give the share of time each check spent in each HARD state over a period (last 7/30/90
  days, this or last month, or any `since`/`until`), per check or rolled up by host group,
  service group or environment, worst first, with CSV export. Time in downtime and time
  without results are shown apart and not counted.
- **History**: the event log and the times each object enters and leaves a downtime are
  appended to `data/history/` (JSON lines, one file per day), and kept for
  `server.history_retention` (default `400d`). `state.json` holds only the current state;
  events in an older one move to the history on the first start. The Events page and
  `GET /api/events` filter on the server over the whole history (`type`, `problems`,
  `suppressed`, `key`, `q`, `since`, `until`) and page with `before`. Host and service pages
  have a **Timeline** of HARD states over 24h, 7 or 30 days (`GET /api/timeline`).
  Durations accept days (`7d`).

- The event log marks a HARD state change that was not notified, with the reason
  (acknowledged, host down), and the Events page has a **Not notified** filter. The
  reason is in the `suppressed` field of `/api/events`.
- The data directory's JSON files (`users.json`, `sessions.json`, `tokens.json`,
  `state.json`) carry a format version. IANN upgrades older files when it starts, after
  copying each to `NAME.vN.bak`, and refuses to start on a file written by a newer IANN.
- This changelog. Releases fail without a section for their version.
- **Downtime**: planned maintenance windows. `downtimes:` in the configuration (also the
  configuration API and the new `iann.iann.downtime` Ansible module) are recurring
  (`schedule: "tue 22:00-02:00"`, with a `timezone`) or one-off (`start`/`end`), and cover
  hosts (with their services), host groups, services, service groups or environments.
  Ad-hoc downtimes come from **Schedule downtime** on a host, a service or the Problems
  page, `iann downtime add|list|remove` and `/api/downtimes`, and are listed on the new
  **Downtimes** page. Problems in a downtime are checked and shown but not notified; one
  still there when the downtime ends is notified then. Operators and admins can schedule
  downtimes (new `downtime` permission).
- The binary embeds the time zone database, so time zones work in minimal images.
- **Ping URLs**: a passive service can have a secret URL (created on its page or with
  `POST /api/v1/ping-urls`, shown once, stored hashed, rotatable). `GET` or `POST` to it reports
  OK; `/fail`, `/0`–`/3` or a state name report that state; a POST body is the output.
- **Passive checks**: services with `passive: true` run nothing; results are submitted with
  `POST /api/v1/results` (one, a list or `{"results": [...]}`) or `iann submit`. With
  `freshness`, no result for that long is CRITICAL (error kind `stale`). The Ansible `service`
  module has `passive` and `freshness`.
- **Token scopes**: an API token can be limited to `read`, `results:write`, `actions:write`,
  `config:write` or `admin` (profile page, `iann token create -scopes`, `scopes` in
  `POST /api/me/tokens`). Tokens without scopes, including existing ones, keep their user's full
  rights.
- **Audit log**: every request that changes something (configuration through the UI, API or
  Ansible, acks, comments, downtimes, rechecks, users, roles, tokens, SSH host keys, host
  registration) and every sign-in (password or OIDC, successful or not) and sign-out is recorded
  in `data/audit.log`, with the user, auth method, IP, target, a summary and the result. It is
  rotated at 10 MiB (5 files). Admins read it on the new Audit log page or with
  `GET /api/v1/audit`.
- **Prometheus `/metrics`**: check states and flags, durations, perfdata with warn, crit,
  min and max, and internals (scheduler lag, queue, workers, notifications by channel, config
  reloads, SSH connections). Needs an API token unless `server.metrics.public: true`;
  `server.metrics.enabled: false` turns it off. A Grafana dashboard ships in `contrib/grafana/`.
- **Self-monitoring**: a built-in `iann-health` service (on by default, `server.self_check`)
  goes CRITICAL when checks are more than 3× their interval late, three notification deliveries
  in a row fail, or the state can't be saved, and WARNING on configuration errors or a nearly full
  queue. `server.heartbeat` (`url` or `url_env`, `every`) pings a dead man's switch while IANN is
  healthy.
- **Acknowledgement options**: an ack can expire (1h, 4h, 8h, 1d, or `expires` in the API) and
  can be non-sticky (a change of severity ends it). When an ack expires, repeats resume and a
  problem nobody was told about is notified. Subscriptions with `ACK` in `states` are told who
  acknowledged what (`ACKNOWLEDGED`, with `by` and `comment` in webhook alerts); the PagerDuty
  example acknowledges the incident.
- **Bulk actions** on the Hosts and Services pages as well as Problems: tick rows (or select all
  that the filters show) to acknowledge, remove acks, comment, schedule downtime or recheck.
  Rechecking hosts rechecks their services too. `POST /api/action` accepts a `filter` (hosts,
  services, groups, environments, states, unhandled) instead of keys and reports how many matched.
- "Select all" on the Problems page selects only the problems the filters show.
- **Comments** on hosts and services, independent of acks: kept with the check (the 50
  newest), logged, and added or deleted by operators (`comment` and `delete_comment` actions).
- **Time periods**: the `time_periods` kind (weekly `schedule`, whole `dates`, `exclude` other
  periods, `timezone`) and `period:` on subscriptions, which then send only inside it; alerts
  held back are logged. `catch_up: true` sends the problems still open when the period begins.
  Users can choose a period (quiet hours) for their own subscriptions. New Ansible module
  `iann.iann.time_period`.
- **Escalation**: `escalate:` tiers on a subscription (`after`, `to`, `webhooks`) are told
  when a problem has been notified for `after` and nobody has acknowledged it. They get later
  repeats and the recovery too. Subjects say "unacknowledged for 30m"; webhook alerts carry
  `escalation`.
- **Repeat notifications**: `renotify: 30m` on a subscription (or
  `notifications.default_renotify`) sends a HARD problem again until it is acknowledged or
  recovers. Repeats pause in a downtime, while flapping, unreachable or waiting for a
  dependency. Emails are marked `#2`, `#3`…, and webhook alerts carry a `notification` number.
  Users can choose a repeat interval for their own subscriptions.
- **Flap detection**: a check whose last 21 results change state too often (weighted,
  `defaults.flap_threshold_high`, default 20%) is *flapping*. The change that starts it is
  notified, then alerts pause (reason `flapping`) until the share falls below
  `flap_threshold_low` (5%), when "stopped flapping" is sent with the current state.
  `flap_detection: false` on a check or service turns it off. The object page shows the
  share of state changes, and the Events page has a Flapping filter.
- **Dependencies**: `parents:` on hosts and host groups, `depends_on:` on services. A host
  whose parents are all down is *unreachable* and doesn't alert, nor do its services; a
  service doesn't alert while something it depends on fails. The Problems page lists them
  under the cause. When the cause recovers, its children and dependents are checked at
  once, and anything still failing that nobody was told about is notified. `iann validate`
  rejects unknown parents and dependencies and loops.

### Changed

- After a start, checks run once within 10 seconds as before, then spread over their
  interval instead of staying in step, so the load is even. The page load and live updates
  no longer carry each check's recent results (the object page loads them), live updates send
  only the fields that change, and `state.json` keeps the last 30 results per check. At
  22,000 checks this cut live updates per browser tab by about 60%.
- `GET /api/health` reports real health: `503` with `reasons` when the scheduler has stopped,
  checks are overdue, the queue is full, notifications keep failing, the state can't be saved
  or the configuration has errors. `?live=1` fails only when the scheduler has stopped;
  `?verbose=1` adds the numbers.

- A recovery is sent only if its problem was notified. Before, services on a down host,
  for example, sent a recovery for a problem that was never mentioned.
- A problem held back because its host was down (or a downtime, a parent or a dependency)
  is notified when that ends if it is still there, instead of staying silent.

- **Upgrading from an earlier build changes the format of the files above.** An older
  IANN can't read them afterwards: to downgrade, stop IANN and restore the `.v0.bak` files.

### Fixed

- Documentation checked against the code before 1.0: the CLI reference lists every command and
  flag, the `http` builtin documents `body` and `follow_redirects`, the error kinds include
  `exec_error`, and the architecture and notification diagrams show what was added since.
- A script on the update stream (`/api/stream`) with an API token was disconnected after 20
  seconds: the keep-alive check looked only for a session cookie. It now checks the token,
  and still cuts off a revoked one.

- The Hosts page and a host's page failed to show when a host belonged to no group.
