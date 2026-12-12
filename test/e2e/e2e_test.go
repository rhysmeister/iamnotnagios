//go:build e2e

package e2e

// End-to-end tests against real Linux VMs. run.sh brings the VMs up and
// writes .work/ssh-config; this test then:
//
//  1. writes an IANN configuration that monitors every VM with
//     `profiles: [linux]` over SSH as the unprivileged "iann" user, exactly
//     as a user would, and runs the checks through the real engine;
//  2. compares the results with independent measurements taken on the VM
//     (df, free, ps, systemctl …) — the "baseline";
//  3. breaks each VM in realistic ways (full filesystem, inode exhaustion,
//     CPU saturation, disk I/O, zombies, a failed unit, clock skew, memory
//     pressure) and checks that IANN notices, then that it recovers.
//
// Faults are injected as the "vagrant" user with sudo, over the system ssh
// client, never through IANN.

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/sshx"
	"github.com/iann/iann/internal/status"
)

var profileServices = []string{"cpu", "load", "memory", "swap", "disk", "inodes", "disk-io", "processes", "uptime", "clock", "systemd"}

type vm struct {
	name, addr string
	port       int
}

// parseSSHConfig reads the output of `vagrant ssh-config`.
func parseSSHConfig(t *testing.T, path string) []vm {
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("%v (run the lab with test/e2e/run.sh or make e2e)", err)
	}
	defer f.Close()
	var vms []vm
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, _ := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		v = strings.TrimSpace(v)
		switch k {
		case "Host":
			vms = append(vms, vm{name: v})
		case "HostName":
			vms[len(vms)-1].addr = v
		case "Port":
			vms[len(vms)-1].port, _ = strconv.Atoi(v)
		}
	}
	if len(vms) == 0 {
		t.Fatalf("no machines in %s", path)
	}
	return vms
}

type lab struct {
	dir string
	eng *engine.Engine
}

func TestLab(t *testing.T) {
	dir := os.Getenv("IANN_E2E_DIR")
	if dir == "" {
		t.Skip("IANN_E2E_DIR not set; run with make e2e")
	}
	vms := parseSSHConfig(t, filepath.Join(dir, "ssh-config"))

	// The configuration a user would write.
	cfgDir := t.TempDir()
	var b strings.Builder
	fmt.Fprintf(&b, `server: { data_dir: %q }
ssh: { user: iann, key_file: %q, use_agent: false, host_key_policy: tofu }
defaults: { timeout: 60s, environment: e2e }
checks:
  uptime-strict: { command: uptime, args: { warn_below: 3650d } }   # always WARNING: proves thresholds apply
services:
  - { name: uptime-strict, hosts: ["*"], check: uptime-strict }
hosts:
`, filepath.Join(cfgDir, "data"), filepath.Join(dir, "id_ed25519"))
	for _, v := range vms {
		fmt.Fprintf(&b, "  - { name: %s, address: %s, ssh: { port: %d }, check: ssh, profiles: [linux] }\n", v.name, v.addr, v.port)
	}
	cfgPath := filepath.Join(cfgDir, "iann.yaml")
	if err := os.WriteFile(cfgPath, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, files, probs := config.Load(cfgPath)
	m := config.Resolve(cfg, files)
	for _, p := range append(probs, m.Problems...) {
		t.Errorf("config: %s", p)
	}
	if t.Failed() {
		t.FailNow()
	}
	ssh, err := sshx.New(filepath.Join(cfgDir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	ssh.SetConfig(m.Cfg.SSH)
	eng := engine.New(cfgPath, filepath.Join(cfgDir, "data"), ssh)
	eng.SetModel(m)
	l := &lab{dir: dir, eng: eng}

	for _, v := range vms {
		v := v
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			h := &host{lab: l, name: v.name}
			h.prepare(t)
			t.Run("baseline", h.baseline)
			t.Run("faults", h.faults)
			t.Run("recovery", h.recovery)
		})
	}
}

type host struct {
	*lab
	name string
	ncpu int
}

// ---------------------------------------------------------------- helpers

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// sudo runs a shell command as root on the VM (as vagrant, with sudo).
func (h *host) sudo(t *testing.T, cmd string) string {
	t.Helper()
	out, err := h.trySudo(cmd)
	if err != nil {
		t.Fatalf("%s: %q: %v\n%s", h.name, cmd, err, out)
	}
	return out
}

func (h *host) trySudo(cmd string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, "ssh", "-F", filepath.Join(h.dir, "ssh-config"), "-o", "LogLevel=ERROR", "-o", "BatchMode=yes",
		h.name, "sudo sh -c "+shq(cmd))
	out, err := c.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func rank(s status.Status) int {
	switch s {
	case status.OK:
		return 0
	case status.Warning:
		return 1
	case status.Critical:
		return 2
	}
	return -1
}

// run executes one check through the engine, exactly like `iann test`.
func (h *host) run(t *testing.T, svc string) status.Result {
	t.Helper()
	key := h.name + "/" + svc
	if svc == "" {
		key = h.name
	}
	res, _, err := h.eng.RunOnce(context.Background(), key)
	if err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	t.Logf("%-24s %-8s %s", key, res.Status, res.Output)
	return res
}

// expect runs a check until its state is within [lo, hi] — up to four
// attempts, 3s apart, like IANN's SOFT retries — and fails otherwise.
// UNKNOWN or a classified error always fails.
func (h *host) expect(t *testing.T, svc string, lo, hi status.Status, contains ...string) status.Result {
	t.Helper()
	var r status.Result
	for attempt := 1; attempt <= 4; attempt++ {
		r = h.run(t, svc)
		if r.Status == status.Unknown || r.ErrorKind != "" {
			t.Fatalf("%s/%s: %s (%s) %s\nhint: %s\nstderr: %s", h.name, svc, r.Status, r.ErrorKind, r.Output, r.Hint, r.Stderr)
		}
		ok := rank(r.Status) >= rank(lo) && rank(r.Status) <= rank(hi)
		for _, c := range contains {
			ok = ok && strings.Contains(r.Output, c)
		}
		if ok {
			return r
		}
		time.Sleep(3 * time.Second)
	}
	t.Errorf("%s/%s: want %s..%s containing %q, got %s %q", h.name, svc, lo, hi, contains, r.Status, r.Output)
	return r
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		t.Fatalf("not a number: %q", s)
	}
	return n
}

var pctRe = regexp.MustCompile(`([\d.]+)%`)

func firstPct(t *testing.T, s string) float64 {
	t.Helper()
	m := pctRe.FindStringSubmatch(s)
	if m == nil {
		t.Fatalf("no percentage in %q", s)
	}
	v, _ := strconv.ParseFloat(m[1], 64)
	return v
}

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if d := got - want; d > tol || d < -tol {
		t.Errorf("%s: IANN says %.1f, the VM says %.1f (tolerance %.1f)", what, got, want, tol)
	}
}

// ---------------------------------------------------------------- phases

func (h *host) prepare(t *testing.T) {
	// Leftovers from an interrupted earlier run.
	h.cleanupAll()
	h.ncpu = atoi(t, h.sudo(t, "nproc"))
	t.Logf("%s: %s, kernel %s, %d CPUs", h.name, h.sudo(t, `. /etc/os-release; echo "$PRETTY_NAME"`), h.sudo(t, "uname -r"), h.ncpu)
}

// baseline compares IANN's view of a healthy VM with the VM's own tools.
func (h *host) baseline(t *testing.T) {
	h.expect(t, "", status.OK, status.OK, "SSH login as iann@") // host check: the ssh builtin

	r := h.expect(t, "cpu", status.OK, status.Critical, "busy")
	if !strings.Contains(r.Output, fmt.Sprintf("on %d CPUs", h.ncpu)) {
		t.Errorf("cpu: expected %d CPUs in %q", h.ncpu, r.Output)
	}
	h.expect(t, "load", status.OK, status.Warning, fmt.Sprintf("(%d CPUs)", h.ncpu))

	// memory: used = total - available, as free(1) reports it
	r = h.expect(t, "memory", status.OK, status.OK)
	f := strings.Fields(h.sudo(t, "free -b | awk '/^Mem:/{print $2, $7}'"))
	total, avail := float64(atoi(t, f[0])), float64(atoi(t, f[1]))
	near(t, "memory used %", firstPct(t, r.Output), (total-avail)/total*100, 3)

	// swap: configured or not, as free(1) reports it
	r = h.expect(t, "swap", status.OK, status.OK)
	if swapTotal := atoi(t, h.sudo(t, "free -b | awk '/^Swap:/{print $2}'")); swapTotal == 0 {
		if !strings.Contains(r.Output, "no swap configured") {
			t.Errorf("swap: the VM has no swap but IANN says %q", r.Output)
		}
	} else if strings.Contains(r.Output, "no swap") {
		t.Errorf("swap: the VM has %d bytes of swap but IANN says %q", swapTotal, r.Output)
	}

	// disk: "/" must be there with df's numbers; memory filesystems must not
	r = h.expect(t, "disk", status.OK, status.OK, "/ ")
	df := strings.Fields(h.sudo(t, "df -Pk / | awk 'NR==2{print $3, $4}'"))
	used, free := float64(atoi(t, df[0])), float64(atoi(t, df[1]))
	if m := regexp.MustCompile(`(?:^|, |- )/ ([\d.]+)% used`).FindStringSubmatch(r.Output); m == nil {
		t.Errorf("disk: no entry for / in %q", r.Output)
	} else {
		v, _ := strconv.ParseFloat(m[1], 64)
		near(t, "disk / used %", v, used/(used+free)*100, 1)
	}
	for _, bad := range []string{"/dev/shm", "/run ", "/sys", "/proc", "tmpfs"} {
		if strings.Contains(r.Output, bad) {
			t.Errorf("disk: %s should not be checked: %q", bad, r.Output)
		}
	}

	// inodes: "/" if its filesystem has an inode limit (not btrfs)
	r = h.expect(t, "inodes", status.OK, status.OK)
	if fstype := h.sudo(t, "stat -f -c %T /"); fstype == "btrfs" {
		if strings.Contains(r.Output, "/ ") && !strings.Contains(r.Output, "no filesystem here") {
			t.Logf("inodes: btrfs root, IANN checked other filesystems: %q", r.Output)
		}
	} else if !strings.Contains(r.Output, "/ ") {
		t.Errorf("inodes: %s root not in %q", fstype, r.Output)
	}

	// disk-io: at least one of the VM's whole disks is listed
	r = h.expect(t, "disk-io", status.OK, status.Critical, "busy")
	disks := strings.Fields(h.sudo(t, "lsblk -dno NAME,TYPE | awk '$2==\"disk\"{print $1}'"))
	found := false
	for _, d := range disks {
		found = found || strings.Contains(r.Output, d+" ")
	}
	if !found {
		t.Errorf("disk-io: none of the VM's disks %v in %q", disks, r.Output)
	}

	// processes: count close to ps(1)
	r = h.expect(t, "processes", status.OK, status.OK, "processes")
	n, _ := strconv.Atoi(strings.Fields(strings.TrimPrefix(r.Output, "OK - "))[0])
	near(t, "process count", float64(n), float64(atoi(t, h.sudo(t, "ps -e --no-headers | wc -l"))), 15)

	h.expect(t, "uptime", status.OK, status.Warning, h.sudo(t, "uname -r"))
	h.expect(t, "uptime-strict", status.Warning, status.Warning, "up ")
	h.expect(t, "clock", status.OK, status.OK, "the IANN server")

	// systemd: the same failed units as systemctl
	failed := strings.Fields(h.sudo(t, "systemctl list-units --state=failed --no-legend --plain --no-pager | awk '{print $1}'"))
	if len(failed) == 0 {
		h.expect(t, "systemd", status.OK, status.OK, "no failed systemd units")
	} else {
		t.Logf("%s already has failed units: %v", h.name, failed)
		h.expect(t, "systemd", status.Warning, status.Warning, failed...)
	}
}

// fault is one way of breaking a VM.
type fault struct {
	name    string
	needs   string // a command that must exist on the VM
	inject  string
	cleanup string
	check   func(h *host, t *testing.T)
}

var faults = []fault{
	{
		name:  "full filesystem and no inodes",
		needs: "mkfs.ext4",
		inject: `set -e
truncate -s 32M /var/tmp/iann-e2e.img
mkfs.ext4 -q -F -m 0 -N 128 /var/tmp/iann-e2e.img
mkdir -p /mnt/iann-e2e
mount -o loop /var/tmp/iann-e2e.img /mnt/iann-e2e
avail=$(df -Pk /mnt/iann-e2e | awk 'NR==2{print $4}')
dd if=/dev/zero of=/mnt/iann-e2e/fill bs=1024 count=$((avail * 96 / 100)) 2>/dev/null
i=0; while touch /mnt/iann-e2e/f$i 2>/dev/null; do i=$((i+1)); done; sync`,
		cleanup: `umount /mnt/iann-e2e 2>/dev/null; rmdir /mnt/iann-e2e 2>/dev/null; rm -f /var/tmp/iann-e2e.img`,
		check: func(h *host, t *testing.T) {
			h.expect(t, "disk", status.Critical, status.Critical, "/mnt/iann-e2e")
			h.expect(t, "inodes", status.Critical, status.Critical, "/mnt/iann-e2e 100.0% inodes used")
		},
	},
	{
		name:    "cpu saturated",
		inject:  `for i in $(seq $(nproc)); do setsid yes iann-e2e-cpu >/dev/null 2>&1 < /dev/null & done; sleep 3`,
		cleanup: `pkill -f 'iann-e2e-cp[u]'; true`,
		check: func(h *host, t *testing.T) {
			h.expect(t, "cpu", status.Warning, status.Critical, "busy")
		},
	},
	{
		// Four parallel direct readers on every whole disk: a single dd leaves
		// the disk idle for a third of the time between requests. The odd
		// block size is what cleanup finds both the loops and their dd by.
		name:  "disk saturated",
		needs: "dd",
		inject: `for d in $(lsblk -dno NAME,TYPE | awk '$2=="disk"{print $1}'); do for i in 1 2 3 4; do
  setsid sh -c "while :; do dd if=/dev/$d of=/dev/null bs=1048576 iflag=direct skip=$((i*1000)) 2>/dev/null || sleep 1; done" >/dev/null 2>&1 < /dev/null &
done; done; sleep 3`,
		cleanup: `pkill -f 'bs=104857[6]'; true`,
		check: func(h *host, t *testing.T) {
			h.expect(t, "disk-io", status.Warning, status.Critical, "busy")
		},
	},
	{
		// The subshell forks 15 children, then becomes "sleep", which never
		// reaps them: 15 zombies until it is killed. The children must outlive
		// the loop: bash (sh on Rocky and openSUSE) reaps finished ones while
		// it is still forking.
		name:    "zombie processes",
		inject:  `setsid sh -c '(for i in $(seq 15); do sleep 1 & done; exec sleep 3071)' >/dev/null 2>&1 < /dev/null & sleep 3`,
		cleanup: `pkill -f 'sleep 307[1]'; true`,
		check: func(h *host, t *testing.T) {
			r := h.expect(t, "processes", status.Warning, status.Critical, "zombie")
			if m := regexp.MustCompile(`(\d+) zombies`).FindStringSubmatch(r.Output); m == nil || atoi(t, m[1]) < 15 {
				t.Errorf("processes: expected at least 15 zombies in %q", r.Output)
			}
		},
	},
	{
		name:    "failed systemd unit",
		needs:   "systemd-run",
		inject:  `systemd-run --quiet --unit=iann-e2e-fail -p Type=oneshot /bin/false; sleep 1`,
		cleanup: `systemctl reset-failed iann-e2e-fail.service 2>/dev/null; true`,
		check: func(h *host, t *testing.T) {
			h.expect(t, "systemd", status.Warning, status.Warning, "iann-e2e-fail.service")
		},
	},
	{
		// Stop every time-sync service (including VirtualBox's), then set
		// the clock two minutes ahead.
		name: "clock skew",
		inject: `rm -f /run/iann-e2e-stopped
for s in chronyd chrony systemd-timesyncd ntpd ntp ntpsec vboxadd-service; do
  if systemctl is-active -q $s 2>/dev/null; then echo $s >> /run/iann-e2e-stopped; systemctl stop $s; fi
done
date -s @$(( $(date +%s) + 120 )) >/dev/null`,
		cleanup: `if [ -f /run/iann-e2e-stopped ]; then date -s @$(( $(date +%s) - 120 )) >/dev/null; for s in $(cat /run/iann-e2e-stopped); do systemctl start $s; done; rm -f /run/iann-e2e-stopped; fi; true`,
		check: func(h *host, t *testing.T) {
			h.expect(t, "clock", status.Critical, status.Critical, "ahead of the IANN server")
		},
	},
	{
		// Pin memory in a tmpfs until ~90% is used (between the 85% WARNING
		// and 95% CRITICAL defaults). Swap is turned off first, or the
		// kernel would just swap the tmpfs out.
		name: "memory pressure",
		inject: `set -e
swapon --show=NAME --noheadings > /run/iann-e2e-swaps 2>/dev/null || true
swapoff -a
total=$(awk '/^MemTotal:/{print $2}' /proc/meminfo)
avail=$(awk '/^MemAvailable:/{print $2}' /proc/meminfo)
fill=$(( (avail - total / 10) / 1024 ))
[ $fill -gt 50 ] || { echo "only ${fill}MiB to fill"; exit 1; }
mkdir -p /mnt/iann-e2e-mem
mount -t tmpfs -o size=$((fill + 16))m iann-e2e-mem /mnt/iann-e2e-mem
dd if=/dev/zero of=/mnt/iann-e2e-mem/fill bs=1M count=$fill 2>/dev/null`,
		cleanup: `umount /mnt/iann-e2e-mem 2>/dev/null; rmdir /mnt/iann-e2e-mem 2>/dev/null; if [ -f /run/iann-e2e-swaps ]; then for s in $(cat /run/iann-e2e-swaps); do swapon $s; done; rm -f /run/iann-e2e-swaps; fi; true`,
		check: func(h *host, t *testing.T) {
			h.expect(t, "memory", status.Warning, status.Critical, "memory")
		},
	},
}

func (h *host) cleanupAll() {
	for _, f := range faults {
		_, _ = h.trySudo(f.cleanup)
	}
}

func (h *host) faults(t *testing.T) {
	for _, f := range faults {
		f := f
		t.Run(f.name, func(t *testing.T) {
			if f.needs != "" {
				if _, err := h.trySudo("command -v " + f.needs); err != nil {
					t.Skipf("%s is not installed on %s", f.needs, h.name)
				}
			}
			defer func() {
				if out, err := h.trySudo(f.cleanup); err != nil {
					t.Errorf("cleanup failed: %v\n%s", err, out)
				}
			}()
			if out, err := h.trySudo(f.inject); err != nil {
				t.Fatalf("could not inject the fault: %v\n%s", err, out)
			}
			f.check(h, t)
		})
	}
}

// recovery checks that every profile check is healthy again once the
// faults are gone (OK, apart from uptime right after boot and units that
// were failed before the test started).
func (h *host) recovery(t *testing.T) {
	failed := strings.Fields(h.sudo(t, "systemctl list-units --state=failed --no-legend --plain --no-pager | awk '{print $1}'"))
	for _, svc := range profileServices {
		switch {
		case svc == "uptime":
			h.expect(t, svc, status.OK, status.Warning)
		case svc == "systemd" && len(failed) > 0:
			h.expect(t, svc, status.Warning, status.Warning)
		case svc == "load" || svc == "disk-io":
			h.expect(t, svc, status.OK, status.Warning) // the faults leave some load behind
		default:
			h.expect(t, svc, status.OK, status.OK)
		}
	}
}
