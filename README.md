# IANN – I Am Not Nagios

A modern infrastructure monitor in the spirit of Nagios / Icinga: a single Go binary
with a live web UI, a small YAML configuration language, SSH-based remote checks,
users with permissions, and alerts by email, Slack, Teams and other webhooks, with roll-ups.

It uses the Nagios states (**OK, WARNING, CRITICAL, UNKNOWN**), SOFT/HARD state logic,
and runs standard Nagios plugins unchanged.

## Quick start (about 60 seconds)

```bash
make build                 # or: go build -o iann ./cmd/iann
./iann init mymon          # writes a commented starter config + demo infrastructure
cd mymon && ../iann serve  # prints the admin password on first start
```

Open http://localhost:8080 and sign in as `admin`. You'll be asked to change the password.
The starter config monitors the local machine, a public website, and a simulated
infrastructure (`conf.d/demo.yaml`) so you can explore the UI immediately. Delete
`demo.yaml` when you add real hosts; IANN reloads automatically.

## Features

| | |
|---|---|
| **Web UI** | Live (Server-Sent Events) UI with six built-in themes (Midnight, Daylight, Fjord, Sand, Phosphor, High contrast) and your own themes in plain CSS: overview with health score, per-environment health cards, host-group heat map, problems list, hosts, services, groups, event log, global search (`/` or `⌘K`), environment filter. |
| **Errors are easy to find** | Every failure is classified (`command_not_found`, `ssh_auth`, `ssh_host_key`, `timeout`, `network`, …) and comes with a plain-English hint. The UI shows output, stderr, the exact command line, where it ran, exit code, and a link to the `file:line` that defined it. Services on a down host are grouped under the host and their alerts are suppressed. |
| **Config language** | YAML for environments, hosts, host groups, services, service groups, checks and commands. Services can be bound to hosts/groups (globs allowed) or stand alone. Errors are reported with `file:line` and "did you mean …?" suggestions. |
| **Hot reload** | Config files are watched. An invalid change never takes monitoring down: IANN keeps running the last good config and shows the errors in a banner. |
| **Add hosts in a minute** | **Hosts → Add hosts**: paste up to 100 addresses (ranges like `10.0.0.30-39` work) and a password. IANN logs in over SSH, shows each host's OS, CPUs, memory and **listening ports**, probes the ports from the server (reachable? HTTP, TLS, SSH?), and suggests checks: the `linux` profile plus one check per port. It installs its key, proves it can log in **without a password**, and writes the hosts to `data/hosts.yaml`. Containers (**Docker**), pods (**kubectl**) and Windows hosts (**WinRM**, with the `windows` profile) can be added the same way, through their connection: nothing to install in them. Place them in an environment, host groups and a service group as you go: all at once, or per host. |
| **Configuration API & Ansible** | Every configuration option is also available at `/api/v1/config`: read, idempotent upsert and delete for each kind, plus the global sections, with dry runs and diffs. Changes are checked against the whole configuration first. Scripts authenticate with **API tokens** (`iann token create`, or the profile page). The **`iann.iann` Ansible collection** (`ansible/`) has a module per kind, plus `settings`, `config_object`, `config_info` and `user` (accounts), all with check and diff modes. |
| **Edit in the UI** | Add, change and delete host groups, services and service groups from the web UI. Every change is checked against the whole configuration before it is saved, and goes to `data/objects.yaml`: your own YAML is never rewritten. |
| **Connections** | Like Ansible, each host has a `connection`: `ssh` (the usual), `docker` (exec into a container through the Docker API), `kubectl` (exec into a pod), `winrm` (PowerShell on Windows: NTLM or Basic, HTTP or HTTPS) or `local`. A block such as `ssh: { user: iann }` implies its type; `defaults.connection` covers the rest. SSH connections are pooled; IANN generates its own key, can install it with a one-time password (UI or `iann ssh-install HOST`), trusts host keys on first use and asks you in the UI when a key changes. "Test connection" diagnoses any type step by step. |
| **Built-in checks** | `ping tcp http tls dns connection dummy` run from the server; `disk inodes load memory procs cpu swap diskio uptime clock systemd` run on the host (locally or through its connection) with **no plugins needed on the target**; `win_cpu win_memory win_disk win_uptime win_service` do the same on Windows. |
| **Host profiles** | `profiles: [linux]` on a host or host group adds 11 health checks in one line: CPU, load, memory, swap, disk space, inodes, disk I/O, processes, reboots, clock skew and failed systemd units. Works on any distro, busybox included. Tune thresholds globally or per host, or build your own profiles. The built-in service group `linux-default` gathers these basics from every Linux host. `profiles: [windows]` does the same for Windows hosts (CPU, memory, disks, uptime, automatic services; group `windows-default`). |
| **Users & security** | Roles `admin` / `operator` / `viewer`, per-user environment restrictions, optional **single sign-on with OpenID Connect** (Keycloak, Entra ID, Okta, Google…; groups map to roles, local accounts keep working), bcrypt passwords, HttpOnly SameSite=Strict session cookies, CSRF protection, login rate limiting, strict CSP, forced change of generated passwords. |
| **Kubernetes** | Add a cluster in a minute: pick a kubeconfig context in the UI (**Kubernetes → Add cluster**) or run `iann k8s add`. Nodes, Deployments, StatefulSets, DaemonSets, CronJobs and Services are discovered and checked automatically, with the reason something is broken (CrashLoopBackOff, OOMKilled, ImagePullBackOff, Unschedulable…) and the `kubectl` command to look closer. Read-only, no agent in the cluster; `iann k8s rbac` prints a least-privilege ServiceAccount. |
| **History and reports** | Every event is kept in `data/history/` (JSON lines, one file a day, 400 days by default). The event log filters over all of it, each check has a 24h/7d/30d timeline, and **Reports** gives availability per check, host group, service group or environment over any period, with downtime shown apart, as a table, CSV or `GET /api/v1/reports/availability`. |
| **Downtime** | Planned maintenance windows: recurring (`schedule: "tue 22:00-02:00"`, with a time zone) or one-off, for hosts, groups, services or environments, in YAML, the API or Ansible. Or silence a host for two hours from the UI, `iann downtime add` or `POST /api/downtimes`. Problems are still checked and shown, but notified only if still there when the window ends. |
| **Flap detection** | A check whose recent results keep changing state is tagged *flapping*: one "started flapping" alert, then silence until it settles, then "stopped flapping" with the current state. Thresholds in `defaults:`, `flap_detection: false` per check or service. |
| **Dependencies** | `parents: [core-sw1]` on hosts (or host groups) and `depends_on: [db01/postgres]` on services: when a switch fails, only the switch alerts. Hosts behind it are tagged *unreachable*, services wait for what they depend on, the Problems page lists them under the cause, and anything still failing once the cause is fixed is notified then. |
| **Alerts** | Email and webhooks: **Slack, Microsoft Teams, Discord, Google Chat, Mattermost**, or any HTTP API with your own JSON body template (PagerDuty, Opsgenie, ntfy…). Subscriptions by environment, host, host group, service, service group and state, with globs. Per-subscription roll-up (e.g. one digest every 5 minutes). Users manage their own email subscriptions in the UI. HTML and plain-text emails. |

## Documentation

Full documentation, with diagrams of the architecture, configuration model, state machine,
SSH key flow and alert routing, is built into the web UI under **Documentation**
(`/#/docs`). Its source is `internal/web/static/docs.js`.

**Compatibility.** IANN uses semantic versioning. Within 1.x the YAML configuration,
`/api/v1/*`, `/api/health`, `/metrics`, the Ansible collection, CLI commands and flags, webhook
templates and theme variables stay compatible; the web UI and `/api/*` without `v1` may change.
Deprecated fields keep working, with a warning from `iann validate`, until the next major
release. Details: **Documentation → Compatibility**.

> **Keep the docs up to date.** Every change to user-visible behaviour (config fields,
> builtins, state logic, SSH, notifications, roles, CLI) must update `docs.js`, including
> its diagrams, in the same change. See `CLAUDE.md`.

## Configuration language

Everything can live in one `iann.yaml`, or be split into files with `include:`.
See the files written by `iann init`; they are fully commented.

```yaml
environments:
  - { name: prod, description: Production }   # colours default by name

commands:                                     # HOW to run something
  check_pg:
    line: /usr/lib/nagios/plugins/check_pgsql -H $HOSTADDRESS$ -d $DB$
    run_on: local                             # auto (default) | local | remote

checks:                                       # reusable WHAT + WHEN
  root-disk:
    command: disk                             # builtin, runs on the host
    args: { path: /, warn: 80, crit: 90 }
    interval: 1m

hosts:
  - name: db01
    address: 10.0.2.21
    environment: prod
    groups: [databases]
    ssh: { user: iann }                       # checks on this host run over SSH
    profiles: [linux]                         # CPU, memory, swap, disks, processes… in one line
    vars: { db: orders }                      # available as $DB$

host_groups:
  - name: databases
    members: ["db*"]                          # globs; hosts can also list groups

services:
  - name: disk                                # bound to hosts
    host_groups: [databases]
    check: root-disk
    groups: [capacity]
  - name: postgres
    hosts: [db01]
    command: check_pg
  - name: shop.example.com                    # standalone (no host)
    environment: prod
    command: http
    args: { url: "https://shop.example.com/health", contains: ok, warn_ms: 800 }

service_groups:
  - name: capacity
    members: ["*/disk"]                       # "service" or "host/service" globs

notifications:
  default_rollup: 5m
  smtp: { host: smtp.example.com, port: 587, user: iann, password_env: IANN_SMTP_PASSWORD, from: "IANN <iann@example.com>" }
  webhooks:
    - { name: ops-slack, type: slack, url_env: IANN_SLACK_WEBHOOK }   # slack teams discord google_chat mattermost generic
  subscriptions:
    - { name: oncall, to: [oncall@example.com], webhooks: [ops-slack], environments: [prod], states: [CRITICAL, RECOVERY], rollup: 0s }
```

**Host wizard**: hosts added under **Hosts → Add hosts** are kept in `data/hosts.yaml`, plain IANN YAML that is
loaded with your configuration (like clusters in `data/kubernetes.yaml`). A service group entry there uses
`extend: true` to add members to a group you declared elsewhere. See **Documentation → Adding hosts**.

**Groups and services in the UI**: admins can add, change and delete host groups, services and service groups
in the web UI (**New host group**, **New service**, **New service group**, and **Edit**/**Delete** on their pages).
IANN checks each change against the whole configuration, like `iann validate`, and saves it only if there are
no errors, to `data/objects.yaml`. Your own YAML files are never written; objects defined there are edited in
YAML. See **Documentation → Groups & services in the UI**.

**Configuration API and Ansible**: `/api/v1/config/KIND/NAME` (`PUT` = the whole object, `DELETE`,
`?dry_run=1`) and `/api/v1/config/settings/SECTION` cover every configuration option and write the
same `data/objects.yaml`, after the same check. Authenticate with an API token:

```bash
iann token create admin -name ansible -expires 90d     # or Profile → API tokens; -scopes config:write to limit it
export IANN_URL=https://iann.example.com IANN_TOKEN=iann_…
ansible-galaxy collection install ansible/ansible_collections/iann/iann
```

```yaml
- iann.iann.host:
    name: web01
    address: 10.0.0.11
    profiles: [linux]
    ssh: { user: iann }
```

Users have their own API (`/api/users`) and module, `iann.iann.user`. See **Documentation → Configuration API & Ansible** and `ansible-doc iann.iann.host`.

**Profiles**: `profiles: [linux]` on a host or host group adds the services `cpu load memory
swap disk inodes disk-io processes uptime clock systemd`. Change thresholds for every host by
defining a check with the built-in name (`checks: { linux-disk: { command: disk, args: { path: all, warn: 85 } } }`),
for one host by defining a service with the same name on it, or write your own profile with
`profiles: { NAME: { include: [linux], exclude: [systemd], services: [...] } }`.
These checks are in the built-in service group `linux-default` (every host whose profile is or includes
`linux`); declare a group of that name to replace it, or use `extend: true` to add to it.

**Themes**: each user picks a theme with the palette button in the top bar (saved in their
browser). `server.theme` sets the default (`system` follows the OS light/dark setting), and
`server.theme_css` names a CSS file with your own `[data-theme="ID"] { … }` blocks, which
appear in everyone's picker. See **Documentation → Themes** for the variables.

**Macros**: `$HOSTNAME$ $HOSTADDRESS$ $SERVICENAME$ $ENVIRONMENT$ $ARG1$…` (list args),
`$NAME$` for named args and host/service `vars`; `$$` is a literal `$`.

**run_on: auto** runs a check on the host, through its connection, when the host has one
(`ssh`, `docker`, `kubectl` or `winrm`), otherwise on the IANN server. Network builtins
always run from the server. A host's `connection:` (or a block such as `ssh:` or
`docker:`) picks the type; `defaults.connection` covers hosts that name none.

**Downtime**: `downtimes:` silences planned maintenance. Problems are checked and shown but not
notified; one still there when the window ends is notified then.

```yaml
downtimes:
  - name: patch-tuesday
    host_groups: [web]               # these hosts and their services
    schedule: "tue 22:00-02:00"      # or start: / end: for one-off
    timezone: Europe/London
```

Ad hoc: **Schedule downtime** on a host, a service, a group or the Problems page, `iann downtime add web01 -for 2h`,
or `POST /api/downtimes`. Subscriptions that list `DOWNTIME` in `states` are told when one starts and
ends (one message per downtime). See **Documentation → Downtime**.

**Dependencies**: `parents:` on a host (or a host group) names the hosts it is reached through;
when they are all down it is *unreachable* and doesn't alert. `depends_on:` on a service names
what it needs (`postgres` on the same host, `db01/postgres`, or a host). See **Documentation →
Dependencies**.

**Repeats**: `renotify: 30m` on a subscription sends a HARD problem again every 30 minutes
(subject `#2`, `#3`…) until it is acknowledged or recovers; downtime, flapping and dependencies
pause it. `notifications.default_renotify` sets it for all subscriptions. `escalate:` adds
tiers (`after: 30m`, `to:` / `webhooks:`) that are told while a problem stays unacknowledged.

**Passive checks**: `passive: true` services run nothing; cron jobs and scripts submit results
with `POST /api/v1/results` or `iann submit HOST/SERVICE STATUS "output"`, using a token with the
`results:write` scope, or a plain `curl` of the service's secret ping URL. With `freshness: 26h`,
no result for that long is CRITICAL.

**Monitoring IANN itself**: the built-in `iann-health` service alerts when checks fall behind,
notifications keep failing or the state can't be saved. `GET /api/health` returns 503 with the
reasons (`?live=1` for liveness probes, `?verbose=1` for numbers), and `server.heartbeat` pings
a dead man's switch while IANN is healthy.

**Audit log**: every change, from the UI, the API, Ansible or a sign-in, is recorded with the
user, how they authenticated (session, `token:NAME`, password or OIDC), their IP, a summary
and the result, in `data/audit.log`. Admins read it on the Audit log page or with
`GET /api/v1/audit`.

**Prometheus metrics**: `GET /metrics` exports every check's state, its perfdata (with
thresholds) and IANN's internals, for an API token (or anyone, with `server.metrics.public`).
Import `contrib/grafana/iann-dashboard.json` into Grafana for graphs.

**Acknowledgements**: acknowledge a problem until it recovers or for a time (1h…1d), sticky
across WARNING↔CRITICAL or not. Subscriptions with `states: [..., ACK]` are told who took it
(webhook alerts carry `by` and `comment`). Each check's page shows **who gets notified** about it: the matching subscriptions, for which states, the recipients and escalation tiers, and warnings when nobody would be told (`GET /api/v1/routes?key=…`). Operators can also leave **comments** on any check.
Tick rows on the Problems, Hosts or Services page to acknowledge, comment, schedule downtime
or recheck them together; `POST /api/action` does the same by keys or by a `filter`.

**Time periods**: `time_periods:` names times such as business hours (`schedule:`, `dates:`,
`exclude:` other periods, `timezone:`). `period: business-hours` on a subscription sends only
inside it, and `catch_up: true` sends what is still broken when it begins. Users can pick a
period for their own subscriptions.

**Roll-ups**: `rollup: 5m` on a subscription sends one digest per window; `rollup: 0s` sends
each alert immediately. Leave it out to use `notifications.default_rollup`.

**State logic**: a failing check is retried every `retry_interval` until it has failed
`max_attempts` times (SOFT), then it becomes HARD and alerts. Recoveries alert immediately.

## Kubernetes

```bash
iann k8s add                         # pick a context from ~/.kube/config
iann k8s add prod-eks -env prod      # or name it directly
iann k8s add -simulate               # a demo cluster, no Kubernetes needed
```

Or in the UI: **Kubernetes → Add cluster**, then **Test connection** and **Add**. Clusters
added this way are saved in `data/kubernetes.yaml`. You can also declare them in YAML:

```yaml
kubernetes:
  - context: prod-eks
    environment: prod
    namespace_environments: { "*-staging": staging }
```

See **Documentation → Kubernetes** in the UI for every option, the checks IANN creates and
the RBAC it needs.

## CLI

```
iann init [dir]            starter configuration
iann serve                 run monitor + web UI
iann validate              check the configuration, print problems with file:line
iann test web01/disk       run one check now and show output, command, exit code, hint
iann list                  list every host/service check and where it runs
iann user add NAME -role operator -email a@b.c -env prod,staging
iann user passwd NAME | iann user list
iann downtime add web01 -for 2h -comment "reboot"
iann downtime list | iann downtime remove ID
iann submit db01/backup OK "done"   send a passive result ($IANN_URL, $IANN_TOKEN)
iann backup -o iann.tar.gz          configuration + data directory in one file (mode 0600)
iann restore -to /etc/iann FILE     restore it (IANN stopped; -list shows what it holds)
iann ssh-key               print IANN's public key
iann ssh-install HOST      install the key using a one-time password
iann k8s contexts          list kubeconfig contexts and whether they are monitored
iann k8s add [CONTEXT]     add a Kubernetes cluster (interactive without arguments)
iann k8s test NAME         connect, check RBAC and show what IANN would report
iann k8s list | remove NAME
iann k8s rbac | kubectl apply -f -   read-only ServiceAccount for IANN
```

Config path: `-c`, `$IANN_CONFIG`, `./iann.yaml`, then `/etc/iann/iann.yaml`.
`$IANN_DATA_DIR` overrides `server.data_dir`; `$IANN_ADMIN_PASSWORD` sets the first admin password.

## Deployment

- **Binary**: `make dist` cross-compiles static binaries (no CGO). Copy one to the server.
- **systemd**: `contrib/iann.service` (grants `CAP_NET_RAW` so ping works unprivileged).
- **Docker**: images for amd64 and arm64 are published to the GitHub Container Registry:
  ```bash
  IMAGE=ghcr.io/rhysmeister/iamnotnagios:latest
  mkdir -p conf
  docker run --rm --user "$(id -u)" -v "$PWD/conf:/etc/iann" $IMAGE init /etc/iann   # starter config
  docker run -d --name iann -p 8080:8080 -v "$PWD/conf:/etc/iann" -v iann-data:/var/lib/iann $IMAGE
  docker logs iann                                                # the first admin password
  ```
  To build it yourself: `docker build -t iann .`
- **TLS**: set `server.tls_cert_file` / `server.tls_key_file`, or put IANN behind a reverse proxy
  (SSE needs proxy buffering disabled; IANN sends `X-Accel-Buffering: no`). List the proxy in
  `server.trusted_proxies` so the audit log and the sign-in limit see the client's address.

The data directory holds `users.json`, `sessions.json` (hashed tokens), `tokens.json` (API tokens,
hashed), `state.json` (current states), `history/` (the event log and downtime history, one JSON-lines file a day, kept for `server.history_retention`, default 400d), `downtimes.json` (ad-hoc downtimes), `audit.log` (who changed what; rotated at 10 MiB), `pings.json` (ping URLs, hashed) and `ssh/` (IANN's key, trusted and pending host keys),
plus the configuration IANN writes itself: `objects.yaml` (the UI's forms, the API and Ansible),
`hosts.yaml` (host wizard) and `kubernetes.yaml` (Add cluster).

**Upgrading**: replace the binary or image and restart. The JSON files carry a format version;
a newer IANN upgrades older ones in place after copying each to `NAME.vN.bak`, and IANN refuses
to start on a file written by a newer version. To downgrade, restore the `.bak` files. See
`CHANGELOG.md` and **Documentation → Troubleshooting → Upgrading IANN**. **From 0.x to 1.0**, read
**Documentation → Upgrading to 1.0** first: `/api/health` now returns 503 when IANN is unhealthy
(use `?live=1` for liveness probes), `/metrics` needs a token, and `iann-health` is a new service
that alerts.

### Releasing

Push a version tag for a commit on `main`:

```bash
git tag v1.2.3 && git push origin v1.2.3
```

Before tagging, move the `Unreleased` entries in `CHANGELOG.md` under a `## [1.2.3] - DATE`
heading. `.github/workflows/release.yml` refuses a tag without one, runs the unit tests,
publishes the image as `1.2.3`, `1.2` and `latest`, and creates the GitHub release with that
section as its notes. Pre-releases such as `v1.2.3-rc.1` only get their exact version. Tags
on commits that aren't on `main` are refused.

## Testing

`make test` runs the unit tests. `make e2e` brings up real Linux VMs with Vagrant
(Ubuntu, Debian, Rocky, openSUSE), monitors them over SSH with `profiles: [linux]`,
compares IANN's results with the VMs' own tools, then injects faults (full disk,
CPU and disk saturation, zombies, failed units, clock skew, memory pressure) and
checks that IANN catches each one. See `test/e2e/README.md`.

`test/lab/lab.sh test docker` (and `… vm`, `… all`) builds a bigger lab for the host wizard: **30 Docker
containers on 22 distribution images** (Ubuntu, Debian, Rocky, Alma, Oracle, Fedora, CentOS Stream, Amazon
Linux, openSUSE, Alpine, Arch) and **10 Vagrant VMs**, each with an `iann` user with a password and
passwordless sudo, and stand-in services on realistic ports. It registers every host through the wizard's API
and checks discovery, key installation, passwordless login and the resulting checks. See `test/lab/README.md`.

`make ansible-test` runs `ansible-test sanity` on the `iann.iann` collection, then `test/ansible/run.sh`:
a real IANN configured by playbooks, which checks idempotency (a second run changes nothing), check mode,
refusals and cleanup. The per-kind modules are generated from IANN's config types and the configuration
reference in the docs; `make ansible-modules` regenerates them (`go test` fails when they are stale).

`IANN_SCALE=1 go test ./test/scale -run Scale -v -timeout 30m` runs IANN against a simulated estate
(by default 2,000 hosts × 10 services every minute; `IANN_SCALE_K8S=500` adds simulated clusters) and
reports scheduler lag, throughput, CPU, memory, live-update bandwidth, save time and API latency. The
tested limits and tuning advice are in **Documentation → Scale and tuning**.

## Layout

```
cmd/iann            CLI
internal/config     YAML language: loading, validation, resolution, macros
internal/engine     scheduler, SOFT/HARD state machine, events, persistence, hot reload
internal/checks     local/SSH execution, Nagios plugin parsing, builtin checks
internal/sshx       keys, TOFU host keys, connection pool, key install, diagnostics
internal/auth       users, roles, sessions, rate limiting, SSO accounts
internal/notify     subscription matching, roll-ups, SMTP, webhooks (Slack, Teams, …)
internal/web        REST API, SSE stream, embedded UI (static/, no build step)
internal/themes     built-in UI themes (themes.css) and theme parsing
internal/register   host wizard: discovery (SSH, docker, kubectl, winrm), port probing, check suggestions, data/hosts.yaml
internal/objects    configuration from the UI and the API (every kind and section): data/objects.yaml
internal/scaffold   files written by `iann init`
test/e2e            end-to-end lab: Vagrant VMs + fault injection (make e2e)
test/ansible        the iann.iann collection against a real IANN (make ansible-test)
ansible/            the iann.iann Ansible collection (modules generated from internal/config)
test/lab            host wizard lab: 30 containers + 10 VMs registered through the wizard (make lab)
```
