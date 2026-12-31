# IANN host wizard lab

Forty Linux hosts to register with the host wizard (**Hosts → Add hosts**):

- **30 Docker containers** on 22 distribution images (`docker/`), and IANN itself in a
  container on the same network, built from this checkout;
- **10 Vagrant VMs** (`vm/`) on a host-only network.

Every host has an **`iann` user with a password and passwordless sudo**, and SSH password
logins enabled, the way you would prepare a real host for the wizard. Each one runs services
on realistic ports, so discovery has something to find. `labctl` then registers every host
through the wizard's HTTP API (the calls the UI makes) and checks the result.

```bash
test/lab/lab.sh test docker      # 30 containers: up, register, verify, down   (make lab)
test/lab/lab.sh test vm          # 10 VMs                                      (make lab-vm)
test/lab/lab.sh test all         # both, in one IANN                           (make lab-all)

IANN_LAB_KEEP=1 test/lab/lab.sh test docker   # keep it running afterwards
test/lab/lab.sh up docker        # just start the lab, then use the wizard yourself
test/lab/lab.sh register docker  # register + verify the running hosts
test/lab/lab.sh verify docker    # only check what IANN reports now
test/lab/lab.sh reset            # forget every registered host (fresh IANN data)
test/lab/lab.sh status
test/lab/lab.sh down all         # (make lab-down)
test/lab/lab.sh clean            # down, and delete the lab's images and build cache (several GB)
```

The Docker lab also has two hosts that IANN reaches with **`connection: docker`** instead of
SSH: `web01-docker` and `db01-docker` (`iann/conf.d/docker-connection.yaml`). IANN runs their
`linux` profile checks in the containers through the Docker API, on the socket mounted into
its container (with group 0, so the unprivileged `iann` user may use it: fine for a lab, but it
gives IANN control of Docker). Compare them with the same containers registered over SSH.

IANN is at **http://localhost:8080** (`admin` / `iann-lab-admin`). The lab hosts' SSH
login is `iann` / `iann-lab`.

## Use the wizard yourself (Docker)

The lab runs IANN for you: `lab.sh up docker` builds it from this checkout into a
container on the same Docker network as the hosts, so it reaches every host by name.
An IANN started natively on macOS can't reach them: Docker Desktop doesn't route
container IPs to the Mac, and the hosts publish no ports.

1. **Start Docker Desktop** (`open -a Docker`). If the build hangs at the start, see
   *Troubleshooting* (credential helper).
2. **Start IANN and the hosts:**
   ```bash
   test/lab/lab.sh up docker
   # or a few hosts only (faster first build):
   IANN_LAB_ONLY=web01,web02,db01,cache05,app06 test/lab/lab.sh up docker
   ```
3. **Open http://localhost:8080** and log in as `admin` / `iann-lab-admin`.
4. **Hosts → Add hosts:**
   - **Connect:** paste host names (see [What to paste](#what-to-paste)). User `iann`,
     **Password** `iann-lab`. Discover.
   - **Hosts:** check each host's OS, CPUs, memory and ports. Set the environment
     (`lab-docker`), host groups (e.g. `web`) and optionally a service group (e.g. `web-stack`).
     A fresh lab has no groups yet: pick **New group…** in the dropdown to create one.
     These apply to every host. To place one host differently, tick **Own settings** on its
     card (e.g. put `db01` in host group `db` and service group `db-stack`).
   - **Checks:** keep the `linux` profile and tick the port checks you want. Ports bound to
     localhost (admin-api, gunicorn) are offered as unticked process checks.
   - **Review → Register:** each host should report *key installed, passwordless login works*.
5. After about a minute the checks show on the dashboard. To register everything
   automatically instead, run `test/lab/lab.sh register docker`.
6. **Changed IANN's code?** Run `test/lab/lab.sh up docker` again. It rebuilds IANN and
   keeps the registered hosts (`lab.sh reset` forgets them).
7. **Finished:** `test/lab/lab.sh down docker`, or `clean` to also delete the images.

The hosts' `disk` check reports Docker's own disk, so WARNING or CRITICAL there means
Docker's disk really is filling up.

For the VMs (`lab.sh up vm`), paste `192.168.56.11-20` in step 4 and use environment `lab-vm`.

### What to paste

**Docker lab** (after `lab.sh up docker`): all 30 hosts at once:

```
web01 web02 web03 web04 web05 web06 db01 db02 db03 db04 db05 db06 cache01 cache02 cache03 cache04 cache05 cache06 app01 app02 app03 app04 app05 app06 mq01 mq02 mq03 mq04 mq05 mq06
```

Or one role at a time, so each batch can share its groups:

| Role | Paste | Listening |
|---|---|---|
| web | `web01 web02 web03 web04 web05 web06` | 80 HTTP, 443 HTTPS (self-signed), 127.0.0.1:8081 |
| db | `db01 db02 db03 db04 db05 db06` | 5432, 9187 HTTP |
| cache | `cache01 cache02 cache03 cache04 cache05 cache06` | 6379, 11211 |
| app | `app01 app02 app03 app04 app05 app06` | 8080 HTTP, 9100 HTTP, 127.0.0.1:5000 |
| mq | `mq01 mq02 mq03 mq04 mq05 mq06` | 5672, 15672 HTTP, 4369 |

The wizard names each host after its hostname, for example `web01` becomes `web01-ubuntu2404`.

**VM lab** (after `lab.sh up vm`): paste the range `192.168.56.11-20`:

| Address | VM | Address | VM |
|---|---|---|---|
| 192.168.56.11 | vm01-ubuntu2404 | 192.168.56.16 | vm06-alma9 |
| 192.168.56.12 | vm02-ubuntu2204 | 192.168.56.17 | vm07-oracle9 |
| 192.168.56.13 | vm03-debian12 | 192.168.56.18 | vm08-fedora |
| 192.168.56.14 | vm04-debian13 | 192.168.56.19 | vm09-leap16 |
| 192.168.56.15 | vm05-rocky9 | 192.168.56.20 | vm10-stream9 |

If you started only some hosts (`IANN_LAB_ONLY`, `IANN_LAB_VMS`), paste just those: hosts that
aren't running show up as failed.

### Settings

| Variable | Default | |
|---|---|---|
| `IANN_LAB_PASSWORD` | `iann-lab` | the `iann` user's password on every lab host |
| `IANN_LAB_ADMIN_PASSWORD` | `iann-lab-admin` | IANN's `admin` password (first start of a fresh lab) |
| `IANN_LAB_PORT` | `8080` | where IANN listens on localhost |
| `IANN_LAB_ONLY` | all 30 | a subset of containers: `web01,db03,cache05` |
| `IANN_LAB_VMS` | all 10 | a subset of VMs: `vm01-ubuntu2404,vm05-rocky9` |
| `LAB_BASE_<HOST>` | see below | another image for one container, e.g. `LAB_BASE_WEB05=fedora:43` |
| `IANN_LAB_BOX_<VM>` | see below | another box for one VM, e.g. `IANN_LAB_BOX_VM09_LEAP16=bento/opensuse-leap-15.6` |
| `IANN_LAB_PROVIDER` | `virtualbox` | or `parallels`, `libvirt`, `vmware_desktop` (needs private networks, so not `qemu`) |
| `IANN_LAB_VM_MEMORY` | `1024` | MiB per VM |
| `IANN_LAB_KEEP` | `0` | `1`: `test` leaves the lab running |

Extra arguments after the target go to `labctl`, e.g. `lab.sh register docker -timeout 10m -churn=false`.

## Hosts

### Docker (`docker/compose.yaml`)

| Role | Hosts | Listening (stand-in services, see `docker/entrypoint.sh`) |
|---|---|---|
| web | web01 Ubuntu 24.04 · web02 Debian 12 · web03 Rocky 9 · web04 Alpine 3.23 · web05 Fedora · web06 openSUSE Leap 16 | nginx :80 (HTTP), nginx :443 (HTTPS, self-signed), admin-api 127.0.0.1:8081 |
| db | db01 Ubuntu 22.04 · db02 Debian 13 · db03 AlmaLinux 9 · db04 Oracle Linux 9 · db05 Amazon Linux 2023 · db06 openSUSE Tumbleweed | postgres :5432, pg_exporter :9187 (HTTP) |
| cache | cache01 Alpine 3.21 · cache02 Ubuntu 26.04 · cache03 CentOS Stream 9 · cache04 Debian 12 · cache05 Arch (Manjaro on arm64) · cache06 Rocky 8 | redis-server :6379, memcached :11211 |
| app | app01 Ubuntu 24.04 · app02 AlmaLinux 10 · app03 Rocky 10 · app04 Debian 13 · app05 Oracle Linux 8 · app06 Alpine 3.22 | java :8080 (HTTP), node_exporter :9100 (HTTP), gunicorn 127.0.0.1:5000 |
| mq | mq01 Ubuntu 22.04 · mq02 CentOS Stream 10 · mq03 Fedora · mq04 Amazon Linux 2023 · mq05 openSUSE Leap 16 · mq06 Rocky 9 | beam.smp :5672 and :15672 (HTTP), epmd :4369 |

The services are `labsvc` (`docker/labsvc/main.go`, standard library only), run under each
daemon's name, so `ps` and `ss -p` show `nginx`, `postgres` and so on. `docker/setup.sh` installs sshd,
sudo, ps and ss with whichever of apt, dnf, microdnf, yum, zypper, apk or pacman the image
has. It runs sshd with its own config (`/etc/ssh/sshd_config_lab`), so distribution
defaults don't matter. Host keys are generated when a container starts, so each host has its own.

The address IANN connects to is the service name (`web01`). The wizard names the host after
its hostname (`web01-ubuntu2404`).

### VMs (`vm/machines.txt`)

`vm01-ubuntu2404`, `vm02-ubuntu2204`, `vm03-debian12`, `vm04-debian13`, `vm05-rocky9`,
`vm06-alma9`, `vm07-oracle9`, `vm08-fedora`, `vm09-leap16`, `vm10-stream9`, at
192.168.56.11 to .20, with bento's multi-architecture boxes. 1 CPU and 1 GiB each. `vm/provision.sh` sets
up the `iann` user and password logins, installs **nginx** on :80, and for role `app` adds an HTTP app on
:8080 and an admin endpoint on 127.0.0.1:5000. If firewalld is running it opens 80 and 8080. The other ports a
distribution listens on (rpcbind, cockpit…) show up in the wizard too, and if the firewall blocks them they
are listed as unreachable, as on a real network.

IANN, in its container, reaches the VMs through Docker Desktop's (or the Linux host's) routing to the
host-only network. To use an IANN running elsewhere, point labctl at it:
`go run ./test/lab/labctl -url http://… -admin-password … test/lab/.work/vm.inventory`.

## What labctl checks

1. **A wrong password is refused** with `ssh_auth` and a hint.
2. **Discovery** of every host with the password. It must find the OS, CPUs, memory and kernel,
   passwordless sudo, and every port of the host's role. Each port needs the right protocol
   (`http`, `https` self-signed, `ssh`, `tcp`), process name and suggested check. The
   localhost-only port must be marked local and suggested as a `procs` check.
3. **Registration** per role (`environment: lab-docker` / `lab-vm`, host groups `ROLE` and the
   environment, service group `ENV-ROLE`, `profiles: [linux]`, the suggested port checks).
   Every host must report **key installed** and **passwordless login**.
4. **Discovery again without a password**: IANN's key alone must work on every host.
5. **Churn**: registering a host again replaces it; removing one and adding it back works.
6. **Results**: once every check has run, the host check and all port checks must be OK, and
   no check may be UNKNOWN or fail over SSH. Profile checks that WARN (a busy laptop) are
   reported but don't fail the run.

## Troubleshooting

- **The build hangs at the start** (`docker-credential-desktop get` never returns): Docker's
  credential helper is stuck, often on a keychain prompt. Public images need no credentials, so
  run with a config that has no `credsStore`:
  `mkdir -p /tmp/dcfg && echo '{"currentContext":"desktop-linux"}' > /tmp/dcfg/config.json && cp -R ~/.docker/contexts /tmp/dcfg/ && DOCKER_CONFIG=/tmp/dcfg test/lab/lab.sh up docker`
  (keep `cliPluginsExtraDirs` from your own config if `docker compose` lives in a plugin directory).
- **cache05 on Apple silicon / arm64**: Arch publishes amd64 images only, and under emulation its
  sshd crashes. On an arm64 Docker, `lab.sh` uses Manjaro (Arch-based, pacman, multi-arch) instead,
  named `cache05-manjaro`. Set `LAB_BASE_CACHE05=archlinux:latest` to force Arch (with
  `setup.sh` masking systemd's pacman hooks, which also hang under emulation).
- **Disk space**: the 30 images and their build cache take several GB of Docker's disk. A host's
  `disk` check reports Docker's disk, so if it goes CRITICAL in the lab, Docker is really running
  out. `lab.sh clean` removes everything the lab built.
- **An image no longer builds** (a release reached end of life and its mirrors moved): `lab.sh`
  builds the rest and names the failed host and its log. Swap the image with `LAB_BASE_<HOST>`.
- **A box doesn't exist for your architecture**: use `IANN_LAB_BOX_<VM>`, or `IANN_LAB_VMS` to skip it.
- **VMs are unreachable from IANN**: check that `nc -z 192.168.56.11 22` works from your machine.
  On Linux with libvirt, the IANN container may need `network_mode: host` instead.
