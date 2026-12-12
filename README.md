# IANN – I Am Not Nagios

A modern infrastructure monitor in the spirit of Nagios / Icinga: a single Go binary
with a live web UI, a small YAML configuration language, SSH-based remote checks,
users with permissions and email alerting with roll-ups.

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
| **Web UI** | Live (Server-Sent Events) dark/light UI: overview with health score, per-environment health cards, host-group heat map, problems list, hosts, services, groups, event log, global search (`/` or `⌘K`), environment filter. |
| **Errors are easy to find** | Every failure is classified (`command_not_found`, `ssh_auth`, `ssh_host_key`, `timeout`, `network`, …) and comes with a plain-English hint. The UI shows output, stderr, the exact command line, where it ran, exit code, and a link to the `file:line` that defined it. Services on a down host are grouped under the host and their alerts are suppressed. |
| **Config language** | YAML for environments, hosts, host groups, services, service groups, checks and commands. Services can be bound to hosts/groups (globs allowed) or stand alone. Errors are reported with `file:line` and "did you mean …?" suggestions. |
| **Hot reload** | Config files are watched. An invalid change never takes monitoring down: IANN keeps running the last good config and shows the errors in a banner. |
| **Remote execution** | Checks run over SSH with pooled connections. IANN generates its own key, can install it on a host with a one-time password (UI or `iann ssh-install HOST`), trusts host keys on first use and asks you in the UI when a key changes. "Test SSH connection" diagnoses DNS → TCP → auth → exec step by step. |
| **Built-in checks** | `ping tcp http tls dns ssh dummy` run from the server; `disk inodes load memory procs cpu swap diskio uptime clock systemd` run on the host (locally or over SSH) with **no plugins needed on the target**. |
| **Host profiles** | `profiles: [linux]` on a host or host group adds 11 health checks in one line: CPU, load, memory, swap, disk space, inodes, disk I/O, processes, reboots, clock skew and failed systemd units. Works on any distro, busybox included. Tune thresholds globally or per host, or build your own profiles. |
| **Users & security** | Roles `admin` / `operator` / `viewer`, per-user environment restrictions, bcrypt passwords, HttpOnly SameSite=Strict session cookies, CSRF protection, login rate limiting, strict CSP, forced change of generated passwords. |
| **Kubernetes** | Add a cluster in a minute: pick a kubeconfig context in the UI (**Kubernetes → Add cluster**) or run `iann k8s add`. Nodes, Deployments, StatefulSets, DaemonSets, CronJobs and Services are discovered and checked automatically, with the reason something is broken (CrashLoopBackOff, OOMKilled, ImagePullBackOff, Unschedulable…) and the `kubectl` command to look closer. Read-only, no agent in the cluster; `iann k8s rbac` prints a least-privilege ServiceAccount. |
| **Email alerts** | Subscriptions by environment, host, host group, service, service group and state, with globs. Per-subscription roll-up (e.g. one digest every 5 minutes). Users manage their own subscriptions in the UI. HTML and plain-text emails. |

## Documentation

Full documentation, with diagrams of the architecture, configuration model, state machine,
SSH key flow and alert routing, is built into the web UI under **Documentation**
(`/#/docs`). Its source is `internal/web/static/docs.js`.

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
  smtp: { host: smtp.example.com, port: 587, username: iann, password_env: IANN_SMTP_PASSWORD, from: "IANN <iann@example.com>" }
  subscriptions:
    - { name: oncall, to: [oncall@example.com], environments: [prod], states: [CRITICAL, RECOVERY], rollup: 0s }
```

**Profiles**: `profiles: [linux]` on a host or host group adds the services `cpu load memory
swap disk inodes disk-io processes uptime clock systemd`. Change thresholds for every host by
defining a check with the built-in name (`checks: { linux-disk: { command: disk, args: { path: all, warn: 85 } } }`),
for one host by defining a service with the same name on it, or write your own profile with
`profiles: { NAME: { include: [linux], exclude: [systemd], services: [...] } }`.

**Macros**: `$HOSTNAME$ $HOSTADDRESS$ $SERVICENAME$ $ENVIRONMENT$ $ARG1$…` (list args),
`$NAME$` for named args and host/service `vars`; `$$` is a literal `$`.

**run_on: auto** runs a check on the host over SSH when the host has SSH configured,
otherwise on the IANN server. Network builtins always run from the server.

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
- **TLS**: set `server.tls_cert` / `server.tls_key`, or put IANN behind a reverse proxy
  (SSE needs proxy buffering disabled; IANN sends `X-Accel-Buffering: no`).

The data directory holds `users.json`, `sessions.json` (hashed tokens), `state.json`
(states + event log) and `ssh/` (IANN's key, trusted and pending host keys).

### Releasing

Push a version tag for a commit on `main`:

```bash
git tag v1.2.3 && git push origin v1.2.3
```

`.github/workflows/release.yml` runs the unit tests, then publishes the image as `1.2.3`,
`1.2` and `latest`. Pre-releases such as `v1.2.3-rc.1` only get their exact version. Tags
on commits that aren't on `main` are refused.

## Testing

`make test` runs the unit tests. `make e2e` brings up real Linux VMs with Vagrant
(Ubuntu, Debian, Rocky, openSUSE), monitors them over SSH with `profiles: [linux]`,
compares IANN's results with the VMs' own tools, then injects faults (full disk,
CPU and disk saturation, zombies, failed units, clock skew, memory pressure) and
checks that IANN catches each one. See `test/e2e/README.md`.

## Layout

```
cmd/iann            CLI
internal/config     YAML language: loading, validation, resolution, macros
internal/engine     scheduler, SOFT/HARD state machine, events, persistence, hot reload
internal/checks     local/SSH execution, Nagios plugin parsing, builtin checks
internal/sshx       keys, TOFU host keys, connection pool, key install, diagnostics
internal/auth       users, roles, sessions, rate limiting
internal/notify     subscription matching, roll-ups, SMTP
internal/web        REST API, SSE stream, embedded UI (static/, no build step)
internal/scaffold   files written by `iann init`
test/e2e            end-to-end lab: Vagrant VMs + fault injection (make e2e)
```
