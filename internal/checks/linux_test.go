package checks

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/status"
)

func TestEvalCPU(t *testing.T) {
	// deltas: user 600, system 200, idle 100, iowait 400, steal 100 → total 1400
	out := "4\n@\ncpu  1000 0 500 8000 100 0 0 0 0 0\n@\ncpu  1600 0 700 8100 500 0 0 100 0 0\n"
	r := evalCPU(out, cpuLimits{warn: 90, crit: 98, ioWarn: 30, stealWarn: 20})
	want := "OK - CPU 64.3% busy (user 42.9%, system 14.3%, iowait 28.6%, steal 7.1%) on 4 CPUs"
	if r.Status != status.OK || r.Output != want {
		t.Fatalf("got %v %q", r.Status, r.Output)
	}
}

func TestEvalCPUStates(t *testing.T) {
	mk := func(user, idle, iowait, steal int) string {
		return "2\n@\ncpu  0 0 0 0 0 0 0 0\n@\ncpu  " + itoa(user) + " 0 0 " + itoa(idle) + " " + itoa(iowait) + " 0 0 " + itoa(steal) + "\n"
	}
	l := cpuLimits{warn: 90, crit: 98, ioWarn: 30, stealWarn: 20}
	cases := []struct {
		out  string
		want status.Status
	}{
		{mk(50, 50, 0, 0), status.OK},
		{mk(95, 5, 0, 0), status.Warning},
		{mk(99, 1, 0, 0), status.Critical},
		{mk(10, 50, 40, 0), status.Warning}, // iowait
		{mk(10, 65, 0, 25), status.Warning}, // steal
	}
	for i, c := range cases {
		if r := evalCPU(c.out, l); r.Status != c.want {
			t.Errorf("case %d: got %v %q, want %v", i, r.Status, r.Output, c.want)
		}
	}
	if r := evalCPU("8\n@\n@\n", l); r.Status != status.Unknown || r.Hint == "" {
		t.Fatalf("non-Linux should be UNKNOWN with a hint: %+v", r)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestEvalSwap(t *testing.T) {
	out := "SwapTotal:       2097148 kB\nSwapFree:         524288 kB\n4096\n@\npswpin 100\npswpout 200\n1000.00\n@\npswpin 100\npswpout 200\n1001.00\n"
	r := evalSwap(out, swapLimits{warn: 75, crit: 90, rateWarn: 1000})
	if r.Status != status.Warning || !strings.Contains(r.Output, "75.0% used") {
		t.Fatalf("got %v %q", r.Status, r.Output)
	}
	busy := "SwapTotal: 1000 kB\nSwapFree: 900 kB\n4096\n@\npswpin 0\npswpout 0\n10.0\n@\npswpin 3000\npswpout 3000\n12.0\n"
	r = evalSwap(busy, swapLimits{warn: 75, crit: 90, rateWarn: 1000})
	if r.Status != status.Warning || r.Hint == "" || !strings.Contains(r.Perfdata, "swap_rate=3000.0") {
		t.Fatalf("swapping: got %v %q %q", r.Status, r.Output, r.Perfdata)
	}
	none := "SwapTotal: 0 kB\nSwapFree: 0 kB\n4096\n@\npswpin 0\npswpout 0\n1\n@\npswpin 0\npswpout 0\n2\n"
	if r = evalSwap(none, swapLimits{warn: 75, crit: 90}); r.Status != status.OK || !strings.Contains(r.Output, "no swap") {
		t.Fatalf("no swap: %v %q", r.Status, r.Output)
	}
}

const diskstats1 = `100.00
   8       0 sda 1000 0 80000 500 2000 0 160000 1500 0 3000 2000 0 0 0 0
   8       1 sda1 900 0 70000 400 1900 0 150000 1400 0 2900 1800 0 0 0 0
 259       0 nvme0n1 10 0 80 1 10 0 80 1 0 2 2 0 0 0 0
   7       0 loop0 50 0 400 10 0 0 0 0 0 10 10 0 0 0 0
 253       0 dm-0 900 0 70000 400 1900 0 150000 1400 0 2900 1800 0 0 0 0
   8      16 sdb 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0`

const diskstats2 = `102.00
   8       0 sda 1100 0 90000 600 2100 0 170000 2500 0 4900 2000 0 0 0 0
   8       1 sda1 1000 0 80000 500 2000 0 160000 2400 0 4800 1800 0 0 0 0
 259       0 nvme0n1 20 0 160 2 20 0 160 2 0 22 2 0 0 0 0
   7       0 loop0 60 0 480 10 0 0 0 0 0 20 10 0 0 0 0
 253       0 dm-0 1000 0 80000 500 2000 0 160000 2400 0 4800 1800 0 0 0 0
   8      16 sdb 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0`

func TestEvalDiskIO(t *testing.T) {
	out := "dm-0\nloop0\nnvme0n1\nsda\nsdb\n@\n" + diskstats1 + "\n@\n" + diskstats2 + "\n"
	r := evalDiskIO(out, ioLimits{warn: 80, crit: 95})
	// sda: io_ticks +1900ms over 2000ms = 95% → CRITICAL. await (100+1000)/200 = 5.5ms
	if r.Status != status.Critical || !strings.Contains(r.Output, "sda 95% busy") || !strings.Contains(r.Output, "nvme0n1 1% busy") {
		t.Fatalf("got %v %q", r.Status, r.Output)
	}
	for _, skip := range []string{"sda1", "loop0", "dm-0", "sdb"} {
		if strings.Contains(r.Output, skip+" ") {
			t.Errorf("%s should be skipped: %q", skip, r.Output)
		}
	}
	if !strings.Contains(r.LongOutput, "await 5.5ms") {
		t.Errorf("long output: %q", r.LongOutput)
	}
	r = evalDiskIO(out, ioLimits{warn: 99, awaitWarn: 5, devices: []string{"sd*"}})
	if r.Status != status.Warning || strings.Contains(r.Output, "nvme") || !strings.Contains(r.Output, "sda1") {
		t.Fatalf("devices filter / await: %v %q", r.Status, r.Output)
	}
}

func TestEvalUptime(t *testing.T) {
	l := uptimeLimits{warnBelow: 10 * time.Minute}
	if r := evalUptime("300.5 1000.0\nLinux 6.1.0\n", l); r.Status != status.Warning || !strings.Contains(r.Output, "up 5m00s (Linux 6.1.0)") {
		t.Fatalf("recent reboot: %v %q", r.Status, r.Output)
	}
	if r := evalUptime("200000\nLinux 6.1.0\n", l); r.Status != status.OK || !strings.Contains(r.Output, "2 days 7h33m") {
		t.Fatalf("normal: %v %q", r.Status, r.Output)
	}
	if r := evalUptime("200000\nLinux 6.1.0\n", uptimeLimits{warnAbove: 24 * time.Hour}); r.Status != status.Warning {
		t.Fatalf("warn_above: %v", r.Status)
	}
	if d, err := parseDays("180d"); err != nil || d != 180*24*time.Hour {
		t.Fatalf("parseDays: %v %v", d, err)
	}
}

func TestEvalClock(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	t1 := t0.Add(20 * time.Millisecond)
	if r := evalClock("1700000000.010000000", t0, t1, 5, 30); r.Status != status.OK {
		t.Fatalf("in sync: %v %q", r.Status, r.Output)
	}
	if r := evalClock("1700000040.010000000", t0, t1, 5, 30); r.Status != status.Critical || !strings.Contains(r.Output, "40.0s ahead") {
		t.Fatalf("ahead: %v %q", r.Status, r.Output)
	}
	if r := evalClock("1699999990.010000000", t0, t1, 5, 30); r.Status != status.Warning || !strings.Contains(r.Output, "behind") {
		t.Fatalf("behind: %v %q", r.Status, r.Output)
	}
	// busybox/BSD date prints a literal N: whole seconds, ±1s precision.
	if r := evalClock("1700000005.N", t0, t1, 5, 30); r.Status != status.OK {
		t.Fatalf("whole seconds within tolerance: %v %q", r.Status, r.Output)
	}
}

func TestEvalSystemd(t *testing.T) {
	if r := evalSystemd("NOSYSTEMD\n", 1, 0, nil); r.Status != status.OK {
		t.Fatal(r.Output)
	}
	if r := evalSystemd("SYSTEMD\n", 1, 0, nil); r.Status != status.OK || !strings.Contains(r.Output, "no failed") {
		t.Fatal(r.Output)
	}
	out := "SYSTEMD\n● nginx.service loaded failed failed A high performance web server\nfoo.timer loaded failed failed Foo\n"
	r := evalSystemd(out, 1, 0, nil)
	if r.Status != status.Warning || !strings.Contains(r.Output, "2 failed units: nginx.service, foo.timer") {
		t.Fatalf("%v %q", r.Status, r.Output)
	}
	if r = evalSystemd(out, 1, 0, []string{"foo.*"}); !strings.Contains(r.Output, "1 failed unit: nginx.service") {
		t.Fatalf("ignore: %q", r.Output)
	}
}

func TestEvalProcessTotals(t *testing.T) {
	out := "4194304\n3/812\n@\n    150 S\n      2 R\n      1 I\n     12 Z\n      1 D\n"
	r := evalProcessTotals(out, procLimits{zWarn: 10, dWarn: 10, pidWarn: 80, pidCrit: 90})
	if r.Status != status.Warning || !strings.Contains(r.Output, "166 processes, 812 threads") || !strings.Contains(r.Output, "12 zombies") {
		t.Fatalf("%v %q", r.Status, r.Output)
	}
	r = evalProcessTotals("1000\n1/950\n@\n 100 S\n", procLimits{pidWarn: 80, pidCrit: 90})
	if r.Status != status.Critical || !strings.Contains(r.Hint, "process IDs") {
		t.Fatalf("pid exhaustion: %v %q", r.Status, r.Output)
	}
}

func TestLocalMounts(t *testing.T) {
	mounts := `sysfs /sys sysfs rw 0 0
proc /proc proc rw 0 0
udev /dev devtmpfs rw 0 0
/dev/sda2 / ext4 rw,relatime 0 0
tmpfs /run tmpfs rw 0 0
/dev/sda1 /boot/efi vfat rw 0 0
/dev/sda3 /srv/my\040data xfs rw 0 0
/dev/sda2 /var/lib/bind-mount ext4 rw 0 0
/dev/loop3 /snap/core/123 squashfs ro 0 0
nfs01:/export /mnt/share nfs4 rw 0 0
overlay /var/lib/docker/overlay2/x/merged overlay rw 0 0
/dev/sdb1 /backup ext4 rw 0 0
gvfsd-fuse /run/user/1000/gvfs fuse.gvfsd-fuse rw 0 0
`
	got := localMounts(mounts, []string{"/backup"})
	want := []string{"/", "/boot/efi", "/srv/my data"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

// In a container, / is an overlay; files bind-mounted into /etc are not disks.
func TestLocalMountsContainer(t *testing.T) {
	mounts := `overlay / overlay rw,relatime,lowerdir=/var/lib/docker/overlay2/l/A,upperdir=/var/lib/docker/overlay2/b/diff 0 0
proc /proc proc rw 0 0
tmpfs /dev tmpfs rw 0 0
shm /dev/shm tmpfs rw 0 0
/dev/vda1 /etc/resolv.conf ext4 rw 0 0
/dev/vda1 /etc/hostname ext4 rw 0 0
/dev/vda1 /data ext4 rw 0 0
`
	if got, want := localMounts(mounts, nil), []string{"/", "/data"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestEvalDFInodes(t *testing.T) {
	out := "Filesystem Inodes IUsed IFree IUse% Mounted on\n/dev/sda2 1000 950 50 95% /\n/dev/sda1 0 0 0 - /boot/efi\n"
	r := evalDF(out, 80, 90, true)
	if r.Status != status.Critical || strings.Contains(r.Output, "/boot/efi") || !strings.Contains(r.Output, "95.0% inodes used") {
		t.Fatalf("%v %q", r.Status, r.Output)
	}
}

func TestEvalDFInodesBtrfsOnly(t *testing.T) {
	out := "Filesystem Inodes IUsed IFree IUse% Mounted on\n/dev/sda2 0 0 0 - /\n/dev/sda1 0 0 0 - /boot/efi\n"
	if r := evalDF(out, 80, 90, true); r.Status != status.OK || !strings.Contains(r.Output, "no filesystem here has an inode limit") {
		t.Fatalf("%v %q", r.Status, r.Output)
	}
}
