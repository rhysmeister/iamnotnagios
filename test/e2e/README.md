# IANN end-to-end lab

Real Linux VMs that IANN monitors over SSH, with `profiles: [linux]`, the way a
user would set it up. The test checks that IANN's numbers match the VMs' own
tools, then breaks each VM in realistic ways and checks that IANN notices and
recovers.

```bash
make e2e                                    # all machines, destroyed afterwards
IANN_E2E_HOSTS=ubuntu,rocky make e2e        # a subset
IANN_E2E_KEEP=1 make e2e                    # keep the VMs (faster reruns)
make e2e-down                               # destroy kept VMs
IANN_E2E_PROVIDER=parallels make e2e        # another Vagrant provider
test/e2e/run.sh -run 'TestLab/rocky/faults' # extra args go to go test
```

Needs Vagrant and a provider (VirtualBox by default). The boxes are published for
amd64 and arm64, so the lab runs on Intel and Apple Silicon hosts. Each VM uses
2 CPUs and 1 GiB of RAM.

## Machines

| Name | Box | Why |
|---|---|---|
| `ubuntu` | bento/ubuntu-24.04 | apt, systemd, ext4 |
| `debian` | bento/debian-12 | apt, systemd, ext4 |
| `rocky` | bento/rockylinux-9 | dnf, systemd, xfs, LVM, SELinux |
| `opensuse` | bento/opensuse-leap-15.6 | zypper, systemd, btrfs (no inode limit) |

Use another box for one machine with `IANN_E2E_BOX_<NAME>=box/name`.

## What happens

1. `run.sh` creates a throwaway SSH key in `.work/`, runs `vagrant up`, and
   `provision.sh` creates an unprivileged `iann` user with that key. The `iann`
   user has no sudo, so the checks are proven to work without root.
2. `e2e_test.go` writes an IANN config (every VM: `profiles: [linux]`, SSH with
   trust-on-first-use host keys) and runs each check through the real engine,
   like `iann test` does.
3. **Baseline**: every check must succeed (no UNKNOWN, no error), and agree with
   the VM: memory vs `free`, `/` usage vs `df`, process count vs `ps`, CPU count
   vs `nproc`, failed units vs `systemctl`, no tmpfs in the disk check.
4. **Faults**, one at a time, each cleaned up afterwards:

   | Fault | How | IANN must report |
   |---|---|---|
   | Full filesystem, no inodes | 32 MiB ext4 loop mount, 96% filled, every inode used | `disk` and `inodes` CRITICAL for `/mnt/iann-e2e` |
   | CPU saturated | `yes` on every CPU | `cpu` WARNING or CRITICAL |
   | Disk saturated | four parallel `dd iflag=direct` readers per disk | `disk-io` WARNING or CRITICAL |
   | Zombies | a parent that never reaps 15 children | `processes` WARNING, ≥ 15 zombies |
   | Failed unit | `systemd-run /bin/false` | `systemd` WARNING naming the unit |
   | Clock skew | time sync stopped, clock +120 s | `clock` CRITICAL, "ahead" |
   | Memory pressure | swap off, tmpfs filled to ~90% used | `memory` WARNING or CRITICAL |

5. **Recovery**: with the faults removed, every check is healthy again.

Faults are injected as the `vagrant` user with sudo through the system `ssh`
client, never through IANN. Leftovers from an interrupted run are cleaned up at
the start of the next one.

Not covered: busybox-based distributions (no arm64 VirtualBox boxes exist for
Alpine), sustained swapping, and processes blocked in D state.
