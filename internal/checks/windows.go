package checks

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
	"github.com/iann/iann/internal/winrm"
)

// Windows host health: the win_* builtins run PowerShell on the host (a
// winrm connection, or the IANN server itself when it runs on Windows). The
// scripts print plain values; the eval functions turn them into results, so
// they can be tested without Windows. They use CIM classes, not performance
// counter names, which are translated on non-English Windows.

// ps runs a PowerShell script where the check runs.
func ps(ctx context.Context, e *Env, script string) (string, *status.Result) {
	if e.Target == "local" {
		script = "powershell.exe -NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand " + winrm.EncodePowerShell(script)
	}
	out, r := remote(ctx, e, script)
	return strings.ReplaceAll(out, "\r", ""), r
}

// psQuote quotes a string for PowerShell.
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func winOnly(builtin, out string) status.Result {
	r := unknown(status.ErrBadOutput, out, "unexpected output from PowerShell")
	r.Hint = fmt.Sprintf("The %s builtin needs Windows PowerShell 5.1 or later with CIM (Get-CimInstance).", builtin)
	return r
}

// ---------------------------------------------------------------- win_cpu

func checkWinCPU(ctx context.Context, e *Env) status.Result {
	warn, crit, rr := thresholds(e, "", 90, 98)
	if rr != nil {
		return *rr
	}
	out, r := ps(ctx, e, fmt.Sprintf(`$f = "Name='_Total'"
$a = Get-CimInstance Win32_PerfRawData_PerfOS_Processor -Filter $f
Start-Sleep -Seconds %d
$b = Get-CimInstance Win32_PerfRawData_PerfOS_Processor -Filter $f
"$($a.PercentProcessorTime) $($a.Timestamp_Sys100NS) $($b.PercentProcessorTime) $($b.Timestamp_Sys100NS) $((Get-CimInstance Win32_ComputerSystem).NumberOfLogicalProcessors)"`, sample(e)))
	if r != nil {
		return *r
	}
	return evalWinCPU(out, warn, crit)
}

// evalWinCPU: PercentProcessorTime is an inverse 100ns timer (idle time), so
// busy = 1 - Δidle / Δtime.
func evalWinCPU(out string, warn, crit float64) status.Result {
	f := strings.Fields(out)
	if len(f) < 5 {
		return winOnly("win_cpu", out)
	}
	var v [5]float64
	for i := range v {
		n, err := strconv.ParseFloat(f[i], 64)
		if err != nil {
			return winOnly("win_cpu", out)
		}
		v[i] = n
	}
	dt := v[3] - v[1]
	if dt <= 0 {
		return unknown(status.ErrBadOutput, out, "CPU counters did not change during the sample")
	}
	busy := math.Round(math.Min(100, math.Max(0, 100*(1-(v[2]-v[0])/dt)))*10) / 10
	return res(threshold(busy, warn, crit), fmt.Sprintf("cpu_busy=%.1f%%;%s;%s;0;100", busy, posLimit(warn), posLimit(crit)),
		"CPU %.1f%% busy (%d logical CPUs)", busy, int(v[4]))
}

// ---------------------------------------------------------------- win_memory

func checkWinMemory(ctx context.Context, e *Env) status.Result {
	warn, crit, rr := thresholds(e, "", 85, 95)
	if rr != nil {
		return *rr
	}
	out, r := ps(ctx, e, `$o = Get-CimInstance Win32_OperatingSystem
"$($o.TotalVisibleMemorySize) $($o.FreePhysicalMemory) $($o.TotalVirtualMemorySize) $($o.FreeVirtualMemory)"`)
	if r != nil {
		return *r
	}
	return evalWinMemory(out, warn, crit)
}

// evalWinMemory reads KiB: physical total and free, commit limit and free.
func evalWinMemory(out string, warn, crit float64) status.Result {
	f := strings.Fields(out)
	if len(f) < 4 {
		return winOnly("win_memory", out)
	}
	var v [4]float64
	for i := range v {
		n, err := strconv.ParseFloat(f[i], 64)
		if err != nil {
			return winOnly("win_memory", out)
		}
		v[i] = n * 1024
	}
	total, free := v[0], v[1]
	if total <= 0 {
		return winOnly("win_memory", out)
	}
	used := total - free
	pct := math.Round(used/total*1000) / 10
	commit := v[2] - v[3]
	perf := fmt.Sprintf("mem_used=%.1f%%;%g;%g;0;100 mem_used_bytes=%.0fB;;;0;%.0f commit_bytes=%.0fB;;;0;%.0f", pct, warn, crit, used, total, commit, v[2])
	return res(threshold(pct, warn, crit), perf, "memory %.1f%% used (%s of %s, %s free; committed %s of %s)", pct, human(used), human(total), human(free), human(commit), human(v[2]))
}

// ---------------------------------------------------------------- win_disk

func checkWinDisk(ctx context.Context, e *Env) status.Result {
	warn, crit, rr := thresholds(e, "", 80, 90)
	if rr != nil {
		return *rr
	}
	out, r := ps(ctx, e, `Get-CimInstance Win32_LogicalDisk -Filter "DriveType=3" | ForEach-Object { "$($_.DeviceID) $($_.Size) $($_.FreeSpace)" }`)
	if r != nil {
		return *r
	}
	return evalWinDisk(out, e.Arg("drive", 0, "all"), splitList(e.Arg("exclude", 0, "")), warn, crit)
}

func driveName(s string) string {
	return strings.ToUpper(strings.TrimSuffix(strings.TrimSpace(s), `\`))
}

func evalWinDisk(out, drives string, exclude []string, warn, crit float64) status.Result {
	want := map[string]bool{}
	all := drives == "" || drives == "all" || drives == "*"
	if !all {
		for _, d := range splitList(drives) {
			d = driveName(d)
			if !strings.HasSuffix(d, ":") {
				d += ":"
			}
			want[d] = true
		}
	}
	skip := map[string]bool{}
	for _, d := range exclude {
		d = driveName(d)
		if !strings.HasSuffix(d, ":") {
			d += ":"
		}
		skip[d] = true
	}
	worst := status.OK
	var parts, perfs []string
	seen := map[string]bool{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) < 3 {
			continue
		}
		d := driveName(f[0])
		size, err1 := strconv.ParseFloat(f[1], 64)
		free, err2 := strconv.ParseFloat(f[2], 64)
		if err1 != nil || err2 != nil || size <= 0 || skip[d] || (!all && !want[d]) {
			continue
		}
		seen[d] = true
		pct := math.Round((size-free)/size*1000) / 10
		st := threshold(pct, warn, crit)
		worst = status.Worst(worst, st)
		parts = append(parts, fmt.Sprintf("%s %.1f%% (%s free)", d, pct, human(free)))
		perfs = append(perfs, fmt.Sprintf("'%s'=%.1f%%;%g;%g;0;100", d, pct, warn, crit))
	}
	var missing []string
	for d := range want {
		if !seen[d] {
			missing = append(missing, d)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		found := ""
		if len(parts) > 0 {
			found = "; " + strings.Join(parts, ", ")
		}
		r := res(status.Critical, strings.Join(perfs, " "), "no fixed drive %s%s", strings.Join(missing, ", "), found)
		r.Hint = "win_disk checks fixed drives (DriveType 3). Check the drive letters in 'drive'."
		return r
	}
	if len(parts) == 0 {
		return unknown(status.ErrBadOutput, out, "no fixed drives found")
	}
	return res(worst, strings.Join(perfs, " "), "%s", strings.Join(parts, ", "))
}

// ---------------------------------------------------------------- win_uptime

func checkWinUptime(ctx context.Context, e *Env) status.Result {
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
	out, r := ps(ctx, e, `$o = Get-CimInstance Win32_OperatingSystem
[int64]((Get-Date) - $o.LastBootUpTime).TotalSeconds
"$($o.Caption) $($o.Version)"`)
	if r != nil {
		return *r
	}
	return evalWinUptime(out, l)
}

func evalWinUptime(out string, l uptimeLimits) status.Result {
	if f := strings.Fields(out); len(f) == 0 {
		return winOnly("win_uptime", out)
	} else if _, err := strconv.ParseFloat(f[0], 64); err != nil {
		return winOnly("win_uptime", out)
	}
	r := evalUptime(out, l)
	if strings.Contains(r.Hint, "last -x") {
		r.Hint = "The host rebooted recently. This clears by itself once it has been up for " + l.warnBelow.String() +
			". Find out why in the System event log: Get-WinEvent -FilterHashtable @{LogName='System'; Id=1074,6008} -MaxEvents 5"
	} else if strings.Contains(r.Hint, "kernel updates") {
		r.Hint = "The host has not rebooted in a long time, so Windows updates that need a restart are probably pending."
	}
	return r
}

// ---------------------------------------------------------------- win_service

// defaultIgnoredServices are automatic services that Windows stops by
// design (trigger or delayed start, updaters).
var defaultIgnoredServices = []string{"gupdate", "gupdatem", "GoogleUpdater*", "edgeupdate", "edgeupdatem", "MicrosoftEdgeElevationService",
	"sppsvc", "RemoteRegistry", "MapsBroker", "CDPSvc", "WbioSrvc", "tiledatamodelsvc", "ShellHWDetection", "stisvc", "TrustedInstaller",
	"BITS", "wuauserv", "UsoSvc", "WaaSMedicSvc", "DoSvc", "sedsvc", "InstallService", "ClickToRunSvc", "OneSyncSvc*", "CDPUserSvc*", "WpnUserService*"}

func checkWinService(ctx context.Context, e *Env) status.Result {
	names := splitList(e.Arg("name", 1, ""))
	var script string
	if len(names) > 0 {
		var q []string
		for _, n := range names {
			q = append(q, psQuote(n))
		}
		script = `Get-Service -Name ` + strings.Join(q, ",") + ` -ErrorAction SilentlyContinue | ForEach-Object { "$($_.Name)|$($_.Status)|$($_.StartType)|$($_.DisplayName)" }`
	} else {
		script = `Get-Service | Where-Object { $_.StartType -eq 'Automatic' -and $_.Status -ne 'Running' } | ForEach-Object { "$($_.Name)|$($_.Status)|$($_.StartType)|$($_.DisplayName)" }`
	}
	out, r := ps(ctx, e, script)
	if r != nil {
		return *r
	}
	ignore := append(append([]string{}, defaultIgnoredServices...), splitList(e.Arg("ignore", 0, ""))...)
	return evalWinService(out, names, ignore)
}

type winSvc struct{ name, state, start, display string }

func parseWinServices(out string) []winSvc {
	var svcs []winSvc
	for _, l := range strings.Split(out, "\n") {
		f := strings.SplitN(strings.TrimSpace(l), "|", 4)
		if len(f) == 4 {
			svcs = append(svcs, winSvc{f[0], f[1], f[2], f[3]})
		}
	}
	return svcs
}

func globMatch(pattern, name string) bool {
	ok, _ := path.Match(strings.ToLower(pattern), strings.ToLower(name))
	return ok
}

func evalWinService(out string, names, ignore []string) status.Result {
	svcs := parseWinServices(out)
	if len(names) > 0 {
		var down, up []string
		for _, s := range svcs {
			if s.state == "Running" {
				up = append(up, s.name)
			} else {
				down = append(down, fmt.Sprintf("%s (%s, %s)", s.name, strings.ToLower(s.state), strings.ToLower(s.start)))
			}
		}
		var missing []string
		for _, n := range names {
			found := false
			for _, s := range svcs {
				if globMatch(n, s.name) || strings.EqualFold(n, s.display) {
					found = true
				}
			}
			if !found {
				missing = append(missing, n)
			}
		}
		perf := fmt.Sprintf("running=%d;;;0 stopped=%d;;;0", len(up), len(down))
		switch {
		case len(missing) > 0:
			r := res(status.Critical, perf, "no service %s", strings.Join(missing, ", "))
			r.Hint = "Check the service name (Get-Service): use its short Name, e.g. W3SVC for IIS."
			return r
		case len(down) > 0:
			r := res(status.Critical, perf, "not running: %s", strings.Join(down, ", "))
			r.Hint = "Start it with Start-Service, and look in the System and Application event logs for why it stopped."
			return r
		}
		return res(status.OK, perf, "running: %s", strings.Join(up, ", "))
	}
	var stopped []string
	for _, s := range svcs {
		ignored := false
		for _, p := range ignore {
			if globMatch(p, s.name) {
				ignored = true
			}
		}
		if !ignored {
			stopped = append(stopped, fmt.Sprintf("%s (%s)", s.name, s.display))
		}
	}
	perf := fmt.Sprintf("stopped_automatic=%d;1;;0", len(stopped))
	if len(stopped) > 0 {
		r := res(status.Warning, perf, "%d automatic service%s not running: %s", len(stopped), plural(len(stopped)), strings.Join(stopped, ", "))
		r.Hint = "Start them, or add them to 'ignore' if they are meant to be stopped (trigger-start services often are)."
		return r
	}
	return res(status.OK, perf, "all automatic services are running")
}
