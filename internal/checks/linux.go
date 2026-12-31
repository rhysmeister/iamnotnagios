package checks

// Linux host-health builtins: cpu, swap, diskio, uptime, clock, systemd and
// the process totals of procs. Each one runs a short POSIX shell command on
// the host (locally or over SSH) that only reads /proc and /sys or calls
// coreutils/busybox basics, so they work on any distribution, including
// minimal ones, without plugins. The output is evaluated here, and the
// evaluation lives in separate functions so it can be tested with captured
// output.

import (
	"context"
	"fmt"
	"math"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/iann/iann/internal/status"
)

// sample returns the sampling time in whole seconds (1–10, default 1).
func sample(e *Env) int {
	n, err := strconv.Atoi(e.Arg("sample", 0, "1"))
	if err != nil || n < 1 {
		return 1
	}
	if n > 10 {
		return 10
	}
	return n
}

// sections splits command output on lines that are exactly "@".
func sections(out string) []string {
	var secs []string
	var cur []string
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(l) == "@" {
			secs = append(secs, strings.Join(cur, "\n"))
			cur = nil
			continue
		}
		cur = append(cur, l)
	}
	return append(secs, strings.Join(cur, "\n"))
}

func unknown(kind, out, format string, a ...any) status.Result {
	return status.Result{Status: status.Unknown, Output: "UNKNOWN - " + fmt.Sprintf(format, a...), LongOutput: out, ErrorKind: kind, ExitCode: 3}
}

func linuxOnly(builtin, what, out string) status.Result {
	r := unknown(status.ErrBadOutput, out, "cannot read %s", what)
	r.Hint = fmt.Sprintf("The %s builtin reads %s, which only exists on Linux.", builtin, what)
	return r
}

// thresholds reads "<prefix>warn" and "<prefix>crit".
func thresholds(e *Env, prefix string, w, c float64) (float64, float64, *status.Result) {
	warn, rr := num(e, prefix+"warn", 0, w)
	if rr != nil {
		return 0, 0, rr
	}
	crit, rr := num(e, prefix+"crit", 0, c)
	return warn, crit, rr
}

func posLimit(v float64) string {
	if v <= 0 {
		return ""
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// ---------------------------------------------------------------- cpu

type cpuLimits struct{ warn, crit, ioWarn, ioCrit, stealWarn, stealCrit float64 }

func checkCPU(ctx context.Context, e *Env) status.Result {
	var l cpuLimits
	var rr *status.Result
	if l.warn, l.crit, rr = thresholds(e, "", 90, 98); rr != nil {
		return *rr
	}
	if l.ioWarn, l.ioCrit, rr = thresholds(e, "iowait_", 30, 0); rr != nil {
		return *rr
	}
	if l.stealWarn, l.stealCrit, rr = thresholds(e, "steal_", 20, 0); rr != nil {
		return *rr
	}
	cmd := fmt.Sprintf("getconf _NPROCESSORS_ONLN 2>/dev/null; echo @; head -n1 /proc/stat; sleep %d; echo @; head -n1 /proc/stat", sample(e))
	out, r := remote(ctx, e, cmd)
	if r != nil {
		return *r
	}
	return evalCPU(out, l)
}

func cpuFields(line string) ([]float64, bool) {
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return nil, false
	}
	var v []float64
	for _, s := range f[1:] {
		n, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, false
		}
		v = append(v, n)
	}
	for len(v) < 8 {
		v = append(v, 0)
	}
	return v[:8], true // user nice system idle iowait irq softirq steal (guest is counted in user)
}

func evalCPU(out string, l cpuLimits) status.Result {
	s := sections(out)
	if len(s) < 3 {
		return linuxOnly("cpu", "/proc/stat", out)
	}
	a, ok1 := cpuFields(strings.TrimSpace(s[1]))
	b, ok2 := cpuFields(strings.TrimSpace(s[2]))
	if !ok1 || !ok2 {
		return linuxOnly("cpu", "/proc/stat", out)
	}
	var d [8]float64
	total := 0.0
	for i := range d {
		d[i] = math.Max(0, b[i]-a[i])
		total += d[i]
	}
	if total == 0 {
		return unknown(status.ErrBadOutput, out, "CPU counters did not change during the sample")
	}
	pct := func(v float64) float64 { return math.Round(v/total*1000) / 10 }
	user, system, idle, iowait, steal := pct(d[0]+d[1]), pct(d[2]+d[5]+d[6]), pct(d[3]), pct(d[4]), pct(d[7])
	busy := math.Round((100-idle-iowait)*10) / 10
	cpus := strings.TrimSpace(s[0])
	st := status.Worst(threshold(busy, l.warn, l.crit), status.Worst(threshold(iowait, l.ioWarn, l.ioCrit), threshold(steal, l.stealWarn, l.stealCrit)))
	perf := fmt.Sprintf("cpu_busy=%.1f%%;%s;%s;0;100 cpu_user=%.1f%%;;;0;100 cpu_system=%.1f%%;;;0;100 cpu_iowait=%.1f%%;%s;%s;0;100 cpu_steal=%.1f%%;%s;%s;0;100",
		busy, posLimit(l.warn), posLimit(l.crit), user, system, iowait, posLimit(l.ioWarn), posLimit(l.ioCrit), steal, posLimit(l.stealWarn), posLimit(l.stealCrit))
	msg := fmt.Sprintf("CPU %.1f%% busy (user %.1f%%, system %.1f%%, iowait %.1f%%, steal %.1f%%)", busy, user, system, iowait, steal)
	if cpus != "" {
		msg += " on " + cpus + " CPUs"
	}
	r := res(st, perf, "%s", msg)
	switch {
	case threshold(iowait, l.ioWarn, l.ioCrit) != status.OK:
		r.Hint = "High iowait: CPUs are idle waiting for disk. Look at the disk-io check, or run: iostat -x 1 / iotop"
	case threshold(steal, l.stealWarn, l.stealCrit) != status.OK:
		r.Hint = "High steal: the hypervisor is giving this VM's CPU time to others. Resize the VM or move it to a less busy host."
	case st != status.OK:
		r.Hint = "Find the busiest processes with: top -o %CPU (or ps -eo pid,pcpu,comm --sort=-pcpu | head)"
	}
	return r
}

// ---------------------------------------------------------------- swap

type swapLimits struct{ warn, crit, rateWarn, rateCrit float64 }

func checkSwap(ctx context.Context, e *Env) status.Result {
	var l swapLimits
	var rr *status.Result
	if l.warn, l.crit, rr = thresholds(e, "", 75, 90); rr != nil {
		return *rr
	}
	if l.rateWarn, l.rateCrit, rr = thresholds(e, "rate_", 1000, 0); rr != nil {
		return *rr
	}
	vm := "grep -E '^pswp(in|out) ' /proc/vmstat; cut -d' ' -f1 /proc/uptime"
	cmd := fmt.Sprintf("grep -E '^(SwapTotal|SwapFree):' /proc/meminfo; getconf PAGESIZE; echo @; %s; sleep %d; echo @; %s", vm, sample(e), vm)
	out, r := remote(ctx, e, cmd)
	if r != nil {
		return *r
	}
	return evalSwap(out, l)
}

// keyVals parses "key value" / "key: value kB" lines; a lone number is
// stored under "".
func keyVals(s string) map[string]float64 {
	m := map[string]float64{}
	for _, l := range strings.Split(s, "\n") {
		f := strings.Fields(l)
		switch {
		case len(f) == 1:
			if v, err := strconv.ParseFloat(f[0], 64); err == nil {
				m[""] = v
			}
		case len(f) >= 2:
			if v, err := strconv.ParseFloat(f[1], 64); err == nil {
				m[strings.TrimSuffix(f[0], ":")] = v
			}
		}
	}
	return m
}

func evalSwap(out string, l swapLimits) status.Result {
	s := sections(out)
	if len(s) < 3 {
		return linuxOnly("swap", "/proc/meminfo and /proc/vmstat", out)
	}
	mem, a, b := keyVals(s[0]), keyVals(s[1]), keyVals(s[2])
	totalKB, ok := mem["SwapTotal"]
	if !ok {
		return linuxOnly("swap", "/proc/meminfo", out)
	}
	page := mem[""]
	if page <= 0 {
		page = 4096
	}
	elapsed := b[""] - a[""]
	if elapsed <= 0 {
		elapsed = 1
	}
	in := math.Max(0, b["pswpin"]-a["pswpin"]) / elapsed
	outR := math.Max(0, b["pswpout"]-a["pswpout"]) / elapsed
	rate := in + outR
	rateSt := threshold(rate, l.rateWarn, l.rateCrit)
	ratePerf := fmt.Sprintf("swap_in=%.1f;;;0 swap_out=%.1f;;;0 swap_rate=%.1f;%s;%s;0", in, outR, rate, posLimit(l.rateWarn), posLimit(l.rateCrit))
	activity := fmt.Sprintf("swapping in %s/s, out %s/s", human(in*page), human(outR*page))
	if totalKB == 0 {
		r := res(rateSt, "swap_used=0%;;;0;100 "+ratePerf, "no swap configured")
		return r
	}
	usedKB := totalKB - mem["SwapFree"]
	pct := math.Round(usedKB/totalKB*1000) / 10
	st := status.Worst(threshold(pct, l.warn, l.crit), rateSt)
	perf := fmt.Sprintf("swap_used=%.1f%%;%s;%s;0;100 swap_used_bytes=%.0fB;;;0;%.0f %s", pct, posLimit(l.warn), posLimit(l.crit), usedKB*1024, totalKB*1024, ratePerf)
	r := res(st, perf, "swap %.1f%% used (%s of %s), %s", pct, human(usedKB*1024), human(totalKB*1024), activity)
	if rateSt != status.OK {
		r.Hint = "The host is actively swapping, which means it is short of memory. Find the biggest processes with: ps -eo pid,rss,comm --sort=-rss | head"
	} else if st != status.OK {
		r.Hint = "Swap is nearly full; when it runs out the kernel's OOM killer starts killing processes. Check the memory check and the largest processes."
	}
	return r
}

// ---------------------------------------------------------------- diskio

type ioLimits struct {
	warn, crit, awaitWarn, awaitCrit float64
	devices                          []string
}

func checkDiskIO(ctx context.Context, e *Env) status.Result {
	var l ioLimits
	var rr *status.Result
	if l.warn, l.crit, rr = thresholds(e, "", 80, 95); rr != nil {
		return *rr
	}
	if l.awaitWarn, l.awaitCrit, rr = thresholds(e, "await_", 0, 0); rr != nil {
		return *rr
	}
	l.devices = splitList(e.Arg("devices", 0, ""))
	snap := "cut -d' ' -f1 /proc/uptime; cat /proc/diskstats"
	cmd := fmt.Sprintf("ls /sys/block 2>/dev/null; echo @; %s; sleep %d; echo @; %s", snap, sample(e), snap)
	out, r := remote(ctx, e, cmd)
	if r != nil {
		return *r
	}
	return evalDiskIO(out, l)
}

// Devices that are skipped unless named in "devices": virtual, optical and
// device-mapper devices (whose I/O is already counted on the disks below).
var ioSkipPrefixes = []string{"loop", "ram", "zram", "sr", "fd", "nbd", "dm-"}

type diskStat struct{ reads, rsect, rms, writes, wsect, wms, ticks float64 }

func parseDiskstats(s string) (float64, map[string]diskStat) {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	m := map[string]diskStat{}
	if len(lines) == 0 {
		return 0, m
	}
	up, _ := strconv.ParseFloat(strings.TrimSpace(lines[0]), 64)
	for _, l := range lines[1:] {
		f := strings.Fields(l)
		if len(f) < 14 {
			continue
		}
		v := func(i int) float64 { n, _ := strconv.ParseFloat(f[i], 64); return n }
		m[f[2]] = diskStat{reads: v(3), rsect: v(5), rms: v(6), writes: v(7), wsect: v(9), wms: v(10), ticks: v(12)}
	}
	return up, m
}

func evalDiskIO(out string, l ioLimits) status.Result {
	s := sections(out)
	if len(s) < 3 {
		return linuxOnly("diskio", "/proc/diskstats", out)
	}
	whole := map[string]bool{}
	for _, n := range strings.Fields(s[0]) {
		whole[n] = true
	}
	up1, a := parseDiskstats(s[1])
	up2, b := parseDiskstats(s[2])
	if len(b) == 0 {
		return linuxOnly("diskio", "/proc/diskstats", out)
	}
	elapsedMS := (up2 - up1) * 1000
	if elapsedMS <= 0 {
		elapsedMS = 1000
	}
	var names []string
	for n, st := range b {
		if len(l.devices) > 0 {
			match := false
			for _, p := range l.devices {
				if ok, _ := path.Match(p, n); ok {
					match = true
				}
			}
			if !match {
				continue
			}
		} else {
			if len(whole) > 0 && !whole[n] {
				continue // a partition: its I/O is counted on the disk
			}
			skip := st.reads+st.writes == 0
			for _, p := range ioSkipPrefixes {
				if strings.HasPrefix(n, p) {
					skip = true
				}
			}
			if skip {
				continue
			}
		}
		if _, ok := a[n]; ok {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		r := unknown(status.ErrBadOutput, out, "no disks found in /proc/diskstats")
		if len(l.devices) > 0 {
			r.Hint = "No device matches 'devices: " + strings.Join(l.devices, ",") + "'. See ls /sys/block on the host."
		}
		return r
	}
	sort.Strings(names)
	worst := status.OK
	var parts, perfs, long []string
	sec := elapsedMS / 1000
	for _, n := range names {
		x, y := a[n], b[n]
		ios := (y.reads - x.reads) + (y.writes - x.writes)
		util := math.Min(100, math.Round((y.ticks-x.ticks)/elapsedMS*1000)/10)
		await := 0.0
		if ios > 0 {
			await = ((y.rms - x.rms) + (y.wms - x.wms)) / ios
		}
		rd, wr := (y.rsect-x.rsect)*512/sec, (y.wsect-x.wsect)*512/sec
		st := status.Worst(threshold(util, l.warn, l.crit), threshold(await, l.awaitWarn, l.awaitCrit))
		worst = status.Worst(worst, st)
		parts = append(parts, fmt.Sprintf("%s %.0f%% busy", n, util))
		long = append(long, fmt.Sprintf("[%s] %s: %.1f%% busy, read %s/s, write %s/s, %.0f IO/s, await %.1fms", st, n, util, human(rd), human(wr), ios/sec, await))
		perfs = append(perfs, fmt.Sprintf("'%s_util'=%.1f%%;%s;%s;0;100 '%s_read'=%.0fB;;;0 '%s_write'=%.0fB;;;0 '%s_await'=%.2fms;%s;%s;0",
			n, util, posLimit(l.warn), posLimit(l.crit), n, rd, n, wr, n, await, posLimit(l.awaitWarn), posLimit(l.awaitCrit)))
	}
	r := res(worst, strings.Join(perfs, " "), "%s", strings.Join(parts, ", "))
	r.LongOutput = strings.Join(long, "\n")
	if worst != status.OK {
		r.Hint = "A disk is saturated. Find who is doing I/O with: iotop -o, or pidstat -d 1. (On SSD/NVMe and RAID, % busy can read high while the device still has headroom; await_warn is often the better signal there.)"
	}
	return r
}

// ---------------------------------------------------------------- uptime

// parseDays accepts Go durations plus a "d" (days) suffix: 10m, 2h, 90d.
func parseDays(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" {
		return 0, nil
	}
	if strings.HasSuffix(s, "d") {
		n, err := strconv.ParseFloat(strings.TrimSuffix(s, "d"), 64)
		return time.Duration(n * float64(24*time.Hour)), err
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		return time.Duration(n * float64(time.Second)), nil
	}
	return time.ParseDuration(s)
}

type uptimeLimits struct{ warnBelow, critBelow, warnAbove time.Duration }

func checkUptime(ctx context.Context, e *Env) status.Result {
	var l uptimeLimits
	for _, a := range []struct {
		name, def string
		dst       *time.Duration
	}{{"warn_below", "10m", &l.warnBelow}, {"crit_below", "0", &l.critBelow}, {"warn_above", "0", &l.warnAbove}} {
		v := e.Arg(a.name, 0, a.def)
		d, err := parseDays(v)
		if err != nil {
			return badArg(a.name, v, "use a duration such as 10m, 12h or 180d")
		}
		*a.dst = d
	}
	out, r := remote(ctx, e, `cut -d' ' -f1 /proc/uptime 2>/dev/null || echo $(( $(date +%s) - $(sysctl -n kern.boottime | sed 's/.*sec = \([0-9]*\).*/\1/') )); uname -sr`)
	if r != nil {
		return *r
	}
	return evalUptime(out, l)
}

func fmtUptime(d time.Duration) string {
	days := int(d.Hours()) / 24
	h, m := int(d.Hours())%24, int(d.Minutes())%60
	switch {
	case days > 0:
		return fmt.Sprintf("%d day%s %dh%02dm", days, plural(days), h, m)
	case h > 0:
		return fmt.Sprintf("%dh%02dm", h, m)
	}
	return fmt.Sprintf("%dm%02ds", m, int(d.Seconds())%60)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func evalUptime(out string, l uptimeLimits) status.Result {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	first := strings.Fields(lines[0])
	if len(first) == 0 {
		return linuxOnly("uptime", "/proc/uptime", out)
	}
	secs, err := strconv.ParseFloat(first[0], 64)
	if err != nil || secs <= 0 {
		return linuxOnly("uptime", "/proc/uptime", out)
	}
	up := time.Duration(secs * float64(time.Second))
	kernel := ""
	if len(lines) > 1 {
		kernel = " (" + strings.TrimSpace(lines[len(lines)-1]) + ")"
	}
	st := status.OK
	var hint string
	switch {
	case l.critBelow > 0 && up < l.critBelow:
		st = status.Critical
	case l.warnBelow > 0 && up < l.warnBelow:
		st = status.Warning
	}
	if st != status.OK {
		hint = "The host rebooted recently. This clears by itself once it has been up for " + l.warnBelow.String() + ". Find out why with: last -x reboot | head; journalctl --list-boots"
	} else if l.warnAbove > 0 && up > l.warnAbove {
		st = status.Warning
		hint = "The host has not rebooted in a long time, so it is probably missing kernel updates."
	}
	r := res(st, fmt.Sprintf("uptime=%.0fs;;;0", secs), "up %s%s", fmtUptime(up), kernel)
	r.Hint = hint
	return r
}

// ---------------------------------------------------------------- clock

func checkClock(ctx context.Context, e *Env) status.Result {
	warn, crit, rr := thresholds(e, "", 5, 30)
	if rr != nil {
		return *rr
	}
	if e.Target == "local" {
		return res(status.OK, "", "check runs on the IANN server, so there is no remote clock to compare (give the host a connection, e.g. an ssh: block)")
	}
	t0 := time.Now()
	out, r := remote(ctx, e, "date -u +%s.%N")
	t1 := time.Now()
	if r != nil {
		return *r
	}
	return evalClock(out, t0, t1, warn, crit)
}

// evalClock compares the host's "date +%s.%N" with the midpoint of the
// local send/receive times. The error bound is half the round trip, plus a
// second when the host's date can't print fractions (busybox, BSD).
func evalClock(out string, t0, t1 time.Time, warn, crit float64) status.Result {
	s := strings.TrimSpace(out)
	ip, frac, _ := strings.Cut(s, ".")
	sec, err := strconv.ParseInt(ip, 10, 64)
	if err != nil {
		return unknown(status.ErrBadOutput, out, "cannot parse the host's time %q", s)
	}
	remoteT := float64(sec)
	precision := 1.0
	if frac != "" && strings.Trim(frac, "0123456789") == "" {
		if f, err := strconv.ParseFloat("0."+frac, 64); err == nil {
			remoteT += f
			precision = 0
		}
	}
	mid := float64(t0.UnixNano()+t1.Sub(t0).Nanoseconds()/2) / 1e9
	offset := remoteT - mid
	bound := t1.Sub(t0).Seconds()/2 + precision
	// Only the part of the offset we're sure about counts against thresholds.
	sure := math.Max(0, math.Abs(offset)-bound)
	st := threshold(sure, warn, crit)
	dir := "ahead of"
	if offset < 0 {
		dir = "behind"
	}
	perf := fmt.Sprintf("offset=%.3fs;%s;%s", offset, posLimit(warn), posLimit(crit))
	r := res(st, perf, "clock %.1fs %s the IANN server (±%.1fs)", math.Abs(offset), dir, bound)
	if st != status.OK {
		r.Hint = "Time sync is not working on this host (or on the IANN server). Check with: timedatectl, chronyc tracking, or ntpq -p"
	}
	return r
}

// ---------------------------------------------------------------- systemd

func checkSystemd(ctx context.Context, e *Env) status.Result {
	warn, crit, rr := thresholds(e, "", 1, 0)
	if rr != nil {
		return *rr
	}
	cmd := `if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then echo SYSTEMD; ` +
		`systemctl list-units --state=failed --no-legend --plain --no-pager 2>/dev/null || systemctl --failed --no-legend --no-pager; ` +
		`else echo NOSYSTEMD; fi`
	out, r := remote(ctx, e, cmd)
	if r != nil {
		return *r
	}
	return evalSystemd(out, warn, crit, splitList(e.Arg("ignore", 0, "")))
}

func evalSystemd(out string, warn, crit float64, ignore []string) status.Result {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	switch strings.TrimSpace(lines[0]) {
	case "NOSYSTEMD":
		return res(status.OK, "", "systemd is not running on this host; nothing to check")
	case "SYSTEMD":
	default:
		return unknown(status.ErrBadOutput, out, "unexpected output from systemctl")
	}
	var failed []string
	for _, l := range lines[1:] {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "●*× "))
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		u := f[0]
		skip := false
		for _, p := range ignore {
			if ok, _ := path.Match(p, u); ok {
				skip = true
			}
		}
		if !skip {
			failed = append(failed, u)
		}
	}
	n := float64(len(failed))
	st := threshold(n, warn, crit)
	perf := fmt.Sprintf("failed=%d;%s;%s;0", len(failed), posLimit(warn), posLimit(crit))
	if len(failed) == 0 {
		return res(st, perf, "no failed systemd units")
	}
	r := res(st, perf, "%d failed unit%s: %s", len(failed), plural(len(failed)), strings.Join(failed, ", "))
	r.Hint = fmt.Sprintf("See why with: systemctl status %s; journalctl -u %s -n 50. Once fixed (or if it doesn't matter), clear it with systemctl reset-failed %s, or add it to 'ignore'.", failed[0], failed[0], failed[0])
	return r
}

// ---------------------------------------------------------------- process totals

type procLimits struct{ warn, crit, zWarn, zCrit, dWarn, dCrit, pidWarn, pidCrit float64 }

// checkProcessTotals is the procs builtin without a name: how many
// processes and threads exist, and how many are zombies or blocked in
// uninterruptible sleep (D, usually waiting on a disk or a hung NFS mount).
func checkProcessTotals(ctx context.Context, e *Env) status.Result {
	var l procLimits
	var rr *status.Result
	if l.warn, l.crit, rr = thresholds(e, "", 0, 0); rr != nil {
		return *rr
	}
	if l.zWarn, l.zCrit, rr = thresholds(e, "zombie_", 10, 0); rr != nil {
		return *rr
	}
	if l.dWarn, l.dCrit, rr = thresholds(e, "blocked_", 10, 0); rr != nil {
		return *rr
	}
	if l.pidWarn, l.pidCrit, rr = thresholds(e, "pid_", 80, 90); rr != nil {
		return *rr
	}
	// /proc/PID/stat is "pid (comm) S ..."; comm may contain spaces and
	// parentheses, so take the state after the last ") ".
	cmd := `cat /proc/sys/kernel/pid_max; cut -d' ' -f4 /proc/loadavg; echo @; cat /proc/[0-9]*/stat 2>/dev/null | sed 's/.*) \(.\).*/\1/' | sort | uniq -c`
	out, r := remote(ctx, e, cmd)
	if r != nil {
		return *r
	}
	return evalProcessTotals(out, l)
}

func evalProcessTotals(out string, l procLimits) status.Result {
	s := sections(out)
	if len(s) < 2 {
		return linuxOnly("procs", "/proc", out)
	}
	head := strings.Fields(s[0])
	pidMax, threads := 0.0, 0.0
	if len(head) >= 1 {
		pidMax, _ = strconv.ParseFloat(head[0], 64)
	}
	if len(head) >= 2 {
		if _, t, ok := strings.Cut(head[1], "/"); ok {
			threads, _ = strconv.ParseFloat(t, 64)
		}
	}
	states := map[string]float64{}
	total := 0.0
	for _, l := range strings.Split(s[1], "\n") {
		f := strings.Fields(l)
		if len(f) != 2 {
			continue
		}
		n, err := strconv.ParseFloat(f[0], 64)
		if err != nil {
			continue
		}
		states[f[1]] += n
		total += n
	}
	if total == 0 {
		return linuxOnly("procs", "/proc/[pid]/stat", out)
	}
	z, d, run := states["Z"], states["D"], states["R"]
	pidPct := 0.0
	if pidMax > 0 && threads > 0 {
		pidPct = math.Round(threads/pidMax*1000) / 10
	}
	st := threshold(total, l.warn, l.crit)
	st = status.Worst(st, threshold(z, l.zWarn, l.zCrit))
	st = status.Worst(st, threshold(d, l.dWarn, l.dCrit))
	st = status.Worst(st, threshold(pidPct, l.pidWarn, l.pidCrit))
	perf := fmt.Sprintf("procs=%.0f;%s;%s;0 threads=%.0f;;;0 running=%.0f;;;0 zombies=%.0f;%s;%s;0 blocked=%.0f;%s;%s;0 pids_used=%.1f%%;%s;%s;0;100",
		total, posLimit(l.warn), posLimit(l.crit), threads, run, z, posLimit(l.zWarn), posLimit(l.zCrit), d, posLimit(l.dWarn), posLimit(l.dCrit),
		pidPct, posLimit(l.pidWarn), posLimit(l.pidCrit))
	r := res(st, perf, "%.0f processes, %.0f threads (%.1f%% of pid_max), %.0f running, %.0f blocked, %.0f zombie%s",
		total, threads, pidPct, run, d, z, plural(int(z)))
	switch {
	case threshold(pidPct, l.pidWarn, l.pidCrit) != status.OK:
		r.Hint = "The host is running out of process IDs; new processes will fail to start. Find who owns the threads: ps -eLf | awk '{print $1}' | sort | uniq -c | sort -rn | head"
	case threshold(d, l.dWarn, l.dCrit) != status.OK:
		r.Hint = "Many processes are blocked in uninterruptible sleep (D), usually waiting for a slow disk or a hung NFS mount. List them: ps -eo pid,stat,wchan:32,comm | awk '$2 ~ /D/'"
	case threshold(z, l.zWarn, l.zCrit) != status.OK:
		r.Hint = "Zombies are exited processes their parent hasn't reaped. Find the parent: ps -eo ppid,stat,comm | awk '$2 ~ /Z/' and restart it."
	}
	return r
}

// ---------------------------------------------------------------- local filesystems

// Filesystem types that are not local disks: kernel pseudo filesystems,
// memory-backed ones, read-only images (snaps, live CDs), container layers
// and network filesystems (a hung NFS server would hang df).
var nonLocalFS = map[string]bool{
	"proc": true, "sysfs": true, "devtmpfs": true, "devpts": true, "tmpfs": true, "ramfs": true, "securityfs": true,
	"cgroup": true, "cgroup2": true, "pstore": true, "bpf": true, "debugfs": true, "tracefs": true, "configfs": true,
	"fusectl": true, "mqueue": true, "hugetlbfs": true, "autofs": true, "binfmt_misc": true, "rpc_pipefs": true,
	"nsfs": true, "efivarfs": true, "selinuxfs": true, "devfs": true, "overlay": true, "aufs": true, "squashfs": true,
	"iso9660": true, "udf": true, "nfs": true, "nfs4": true, "cifs": true, "smb3": true, "smbfs": true, "sshfs": true,
	"ceph": true, "glusterfs": true, "9p": true, "virtiofs": true, "afs": true, "lustre": true, "nfsd": true,
}

// localMounts returns the mount points of local disk filesystems from
// /proc/mounts, one per device (bind mounts are skipped), minus those
// matching an exclude glob. Mounts under /etc are skipped too: containers
// bind-mount single files there (resolv.conf, hostname, hosts).
func localMounts(mounts string, exclude []string) []string {
	var out []string
	seenDev := map[string]bool{}
	seenMnt := map[string]bool{}
	for _, l := range strings.Split(mounts, "\n") {
		f := strings.Fields(l)
		if len(f) < 3 {
			continue
		}
		dev, mnt, typ := f[0], unescapeMount(f[1]), f[2]
		// In a container the root is an overlay: that is its disk. Overlays
		// elsewhere are other containers' layers, seen from the host.
		rootOverlay := mnt == "/" && (typ == "overlay" || typ == "aufs")
		if (nonLocalFS[typ] && !rootOverlay) || strings.HasPrefix(typ, "fuse") || strings.HasPrefix(typ, "fuse.") {
			continue
		}
		if mnt == "/proc" || strings.HasPrefix(mnt, "/proc/") || strings.HasPrefix(mnt, "/sys/") || strings.HasPrefix(mnt, "/dev/") ||
			strings.HasPrefix(mnt, "/run/") || strings.HasPrefix(mnt, "/snap/") || strings.HasPrefix(mnt, "/etc/") || strings.HasPrefix(mnt, "/var/lib/docker/") ||
			strings.HasPrefix(mnt, "/var/lib/kubelet/") || strings.HasPrefix(mnt, "/var/lib/containers/") {
			continue
		}
		skip := false
		for _, p := range exclude {
			if ok, _ := path.Match(p, mnt); ok {
				skip = true
			}
		}
		if skip || seenMnt[mnt] || (strings.HasPrefix(dev, "/") && seenDev[dev]) {
			continue
		}
		seenDev[dev], seenMnt[mnt] = true, true
		out = append(out, mnt)
	}
	return out
}

// unescapeMount decodes the octal escapes /proc/mounts uses (\040 = space).
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
