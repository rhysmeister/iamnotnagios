package checks

import (
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/status"
)

func TestEvalWinCPU(t *testing.T) {
	// 10s of wall time (1e8 × 100ns), 2.5s idle: 75% busy.
	r := evalWinCPU("1000000000 5000000000 1025000000 5100000000 8\n", 70, 90)
	if r.Status != status.Warning || !strings.Contains(r.Output, "75.0% busy (8 logical CPUs)") || !strings.Contains(r.Perfdata, "cpu_busy=75.0%;70;90") {
		t.Fatalf("%+v", r)
	}
	if r := evalWinCPU("garbage", 70, 90); r.Status != status.Unknown {
		t.Fatalf("garbage: %+v", r)
	}
	if r := evalWinCPU("1 5 1 5 4", 70, 90); r.Status != status.Unknown {
		t.Fatalf("no time passed: %+v", r)
	}
}

func TestEvalWinMemory(t *testing.T) {
	// 16 GiB, 2 GiB free: 87.5% used.
	r := evalWinMemory("16777216 2097152 20971520 4194304", 85, 95)
	if r.Status != status.Warning || !strings.Contains(r.Output, "87.5% used") || !strings.Contains(r.Perfdata, "commit_bytes=") {
		t.Fatalf("%+v", r)
	}
}

func TestEvalWinDisk(t *testing.T) {
	out := "C: 100000000000 5000000000\nD: 200000000000 150000000000\n"
	r := evalWinDisk(out, "all", nil, 80, 90)
	if r.Status != status.Critical || !strings.Contains(r.Output, "C: 95.0%") || !strings.Contains(r.Output, "D: 25.0%") {
		t.Fatalf("all: %+v", r)
	}
	if r := evalWinDisk(out, "all", []string{"c"}, 80, 90); r.Status != status.OK || strings.Contains(r.Output, "C:") {
		t.Fatalf("exclude c: %+v", r)
	}
	if r := evalWinDisk(out, "d", nil, 80, 90); r.Status != status.OK || strings.Contains(r.Output, "C:") {
		t.Fatalf("drive d: %+v", r)
	}
	if r := evalWinDisk(out, "E:", nil, 80, 90); r.Status != status.Critical || !strings.Contains(r.Output, "no fixed drive E:") {
		t.Fatalf("missing E: %+v", r)
	}
}

func TestEvalWinUptime(t *testing.T) {
	r := evalWinUptime("120\nMicrosoft Windows Server 2022 Standard 10.0.20348\n", uptimeLimits{warnBelow: 10 * time.Minute})
	if r.Status != status.Warning || !strings.Contains(r.Output, "Windows Server 2022") || !strings.Contains(r.Hint, "Get-WinEvent") {
		t.Fatalf("%+v", r)
	}
	r = evalWinUptime("31536000\nWindows\n", uptimeLimits{warnAbove: 180 * 24 * time.Hour})
	if r.Status != status.Warning || !strings.Contains(r.Hint, "Windows updates") {
		t.Fatalf("long uptime: %+v", r)
	}
	if r := evalWinUptime("nope", uptimeLimits{}); r.Status != status.Unknown {
		t.Fatalf("garbage: %+v", r)
	}
}

func TestEvalWinService(t *testing.T) {
	out := "W3SVC|Running|Automatic|World Wide Web Publishing Service\nMSSQLSERVER|Stopped|Automatic|SQL Server (MSSQLSERVER)\n"
	if r := evalWinService(out, []string{"W3SVC"}, nil); r.Status != status.Critical {
		// Both lines came back, as Get-Service -Name W3SVC,MSSQL* would.
		t.Fatalf("named with a stopped one: %+v", r)
	}
	if r := evalWinService("W3SVC|Running|Automatic|IIS\n", []string{"w3svc"}, nil); r.Status != status.OK || !strings.Contains(r.Output, "running: W3SVC") {
		t.Fatalf("running: %+v", r)
	}
	if r := evalWinService("", []string{"Nope"}, nil); r.Status != status.Critical || !strings.Contains(r.Output, "no service Nope") {
		t.Fatalf("missing: %+v", r)
	}
	// Automatic services: the stopped updater is ignored by default, the other is not.
	auto := "gupdate|Stopped|Automatic|Google Update\nSpooler|Stopped|Automatic|Print Spooler\n"
	r := evalWinService(auto, nil, defaultIgnoredServices)
	if r.Status != status.Warning || !strings.Contains(r.Output, "Spooler") || strings.Contains(r.Output, "gupdate") {
		t.Fatalf("automatic: %+v", r)
	}
	if r := evalWinService(auto, nil, append(defaultIgnoredServices, "spool*")); r.Status != status.OK {
		t.Fatalf("ignored: %+v", r)
	}
}

func TestPSQuote(t *testing.T) {
	if got := psQuote("it's"); got != "'it''s'" {
		t.Fatal(got)
	}
}
