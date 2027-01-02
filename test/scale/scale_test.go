// Package scale runs IANN against a large simulated estate and reports how
// it copes: scheduler lag, check throughput, CPU, memory, the live update
// stream, state saves and API latency.
//
//	IANN_SCALE=1 go test ./test/scale -run Scale -v -timeout 30m
//
// Knobs (environment): IANN_SCALE_HOSTS (2000), IANN_SCALE_SERVICES
// services per host (10), IANN_SCALE_K8S simulated clusters (0),
// IANN_SCALE_DURATION (3m, after one interval of warm-up),
// IANN_SCALE_INTERVAL (1m), IANN_SCALE_DELAY per check (50ms),
// IANN_SCALE_PROBLEMS percent of results that are problems (1),
// IANN_SCALE_WORKERS (server.workers; default IANN's), IANN_SCALE_REPORT
// (also write the report to this file).
package scale

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/notify"
	"github.com/iann/iann/internal/sshx"
	"github.com/iann/iann/internal/web"
)

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func envInt(t *testing.T, name string, def int) int {
	n, err := strconv.Atoi(env(name, strconv.Itoa(def)))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return n
}

func envDur(t *testing.T, name string, def time.Duration) time.Duration {
	d, err := time.ParseDuration(env(name, def.String()))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return d
}

// writeConfig writes a configuration for the simulated estate.
func writeConfig(dir string, hosts, svcs, k8s, workers int, interval, delay time.Duration, problems string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "server: { data_dir: ./data")
	if workers > 0 {
		fmt.Fprintf(&b, ", workers: %d", workers)
	}
	fmt.Fprintf(&b, " }\ndefaults: { interval: %s, retry_interval: 30s, max_attempts: 3 }\n", interval)
	fmt.Fprintf(&b, "checks:\n  sim: { command: dummy, args: { state: random, problem_pct: %q, delay: %s } }\n", problems, delay)
	b.WriteString("environments:\n")
	for i := 0; i < 4; i++ {
		fmt.Fprintf(&b, "  - { name: env%d }\n", i)
	}
	b.WriteString("hosts:\n")
	for i := 0; i < hosts; i++ {
		fmt.Fprintf(&b, "  - { name: h%05d, address: 10.%d.%d.%d, environment: env%d, groups: [g%d], check: sim }\n", i, i>>16&255, i>>8&255, i&255, i%4, i%50)
	}
	if svcs > 0 {
		b.WriteString("services:\n")
		for j := 0; j < svcs; j++ {
			fmt.Fprintf(&b, "  - { name: svc%02d, hosts: [\"*\"], check: sim }\n", j)
		}
	}
	if k8s > 0 {
		b.WriteString("kubernetes:\n")
		for i := 0; i < k8s; i++ {
			fmt.Fprintf(&b, "  - { name: k%03d, simulate: true, environment: env%d }\n", i, i%4)
		}
	}
	p := filepath.Join(dir, "iann.yaml")
	os.WriteFile(p, []byte(b.String()), 0o644)
	return p
}

func cpuSeconds() float64 {
	var ru syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	tv := func(t syscall.Timeval) float64 { return float64(t.Sec) + float64(t.Usec)/1e6 }
	return tv(ru.Utime) + tv(ru.Stime)
}

type sample struct {
	lag                 float64
	overdue, queue      int
	busy                int
	rate, cpu           float64
	heapMB, sysMB       float64
	goroutines          int
	sseKBps, sseEventsS float64
}

func pct(xs []float64, p float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	return s[min(len(s)-1, int(p*float64(len(s))))]
}

func TestScale(t *testing.T) {
	if os.Getenv("IANN_SCALE") == "" {
		t.Skip("set IANN_SCALE=1 to run the scale test")
	}
	hosts, svcs, k8s := envInt(t, "IANN_SCALE_HOSTS", 2000), envInt(t, "IANN_SCALE_SERVICES", 10), envInt(t, "IANN_SCALE_K8S", 0)
	workers := envInt(t, "IANN_SCALE_WORKERS", 0)
	interval, delay, dur := envDur(t, "IANN_SCALE_INTERVAL", time.Minute), envDur(t, "IANN_SCALE_DELAY", 50*time.Millisecond), envDur(t, "IANN_SCALE_DURATION", 3*time.Minute)
	problems := env("IANN_SCALE_PROBLEMS", "1")

	dir := t.TempDir()
	cfg := writeConfig(dir, hosts, svcs, k8s, workers, interval, delay, problems)
	data := filepath.Join(dir, "data")
	ssh, err := sshx.New(data)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	eng := engine.New(cfg, data, ssh)
	notifier := notify.New()
	notifier.OnEvent = eng.AddEvent
	eng.Notifier = notifier
	if p := eng.Reload("scale"); p.HasErrors() {
		t.Fatal(p)
	}
	m := eng.Model()
	loadTime := time.Since(t0)
	objects := len(m.Objects)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng.Start(ctx)

	users, _ := auth.Open(data)
	users.Create(auth.User{Username: "admin", Email: "admin@example.com", Role: auth.RoleAdmin}, "scale-test-password-1")
	sess := users.NewSession("admin", "127.0.0.1")
	srv := httptest.NewServer((&web.Server{Engine: eng, Users: users, SSH: ssh, Notifier: notifier, Version: "scale"}).Handler())
	defer srv.Close()
	get := func(path string) (time.Duration, int) {
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		req.AddCookie(&http.Cookie{Name: "iann_session", Value: sess})
		start := time.Now()
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return time.Since(start), int(n)
	}

	// The live stream, as a browser tab would hold it.
	var sseBytes, sseEvents atomic.Int64
	go func() {
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/stream", nil)
		req.AddCookie(&http.Cookie{Name: "iann_session", Value: sess})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		r := bufio.NewReaderSize(resp.Body, 1<<20)
		for {
			line, err := r.ReadSlice('\n')
			sseBytes.Add(int64(len(line)))
			if strings.HasPrefix(string(line), "event: ") {
				sseEvents.Add(1)
			}
			if err == bufio.ErrBufferFull {
				continue
			}
			if err != nil {
				return
			}
		}
	}()

	fmt.Printf("scale: %d hosts × %d services + %d simulated clusters = %d checks every %s (%.0f/s expected), %s per check, %s%% problems; config loaded in %s\n",
		hosts, svcs, k8s, objects, interval, float64(objects)/interval.Seconds(), delay, problems, loadTime.Round(time.Millisecond))
	fmt.Printf("scale: warming up for %s, then measuring for %s\n", interval, dur)
	time.Sleep(interval)

	var samples []sample
	step := 5 * time.Second
	lastRun, lastCPU, lastBytes, lastEvents, last := eng.ChecksRun(), cpuSeconds(), sseBytes.Load(), sseEvents.Load(), time.Now()
	for end := time.Now().Add(dur); time.Now().Before(end); {
		time.Sleep(step)
		now := time.Now()
		el := now.Sub(last).Seconds()
		h := eng.Health(now)
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		run, c, by, ev := eng.ChecksRun(), cpuSeconds(), sseBytes.Load(), sseEvents.Load()
		samples = append(samples, sample{lag: h.MaxLagSeconds, overdue: h.Overdue, queue: h.QueueDepth, busy: h.WorkersBusy,
			rate: float64(run-lastRun) / el, cpu: (c - lastCPU) / el, heapMB: float64(ms.HeapAlloc) / (1 << 20), sysMB: float64(ms.Sys) / (1 << 20),
			goroutines: runtime.NumGoroutine(), sseKBps: float64(by-lastBytes) / 1024 / el, sseEventsS: float64(ev-lastEvents) / el})
		lastRun, lastCPU, lastBytes, lastEvents, last = run, c, by, ev, now
	}

	saveStart := time.Now()
	eng.Save()
	saveTime := time.Since(saveStart)
	fi, _ := os.Stat(filepath.Join(data, "state.json"))
	snapTime, snapSize := get("/api/snapshot")
	evTime, _ := get("/api/v1/events?limit=500")
	repTime, _ := get("/api/v1/reports/availability?since=1h")
	metTime, _ := get("/metrics")

	col := func(f func(sample) float64) []float64 {
		out := make([]float64, len(samples))
		for i, s := range samples {
			out[i] = f(s)
		}
		return out
	}
	lag, rate, cpu := col(func(s sample) float64 { return s.lag }), col(func(s sample) float64 { return s.rate }), col(func(s sample) float64 { return s.cpu })
	heap, sys := col(func(s sample) float64 { return s.heapMB }), col(func(s sample) float64 { return s.sysMB })
	sseKB, sseEv := col(func(s sample) float64 { return s.sseKBps }), col(func(s sample) float64 { return s.sseEventsS })
	busy, queue, overdue := col(func(s sample) float64 { return float64(s.busy) }), col(func(s sample) float64 { return float64(s.queue) }), col(func(s sample) float64 { return float64(s.overdue) })
	expected := float64(objects) / interval.Seconds()
	h := eng.Health(time.Now())

	var r strings.Builder
	fmt.Fprintf(&r, "## IANN scale run\n\n%d hosts × %d services + %d simulated clusters = **%d checks** every %s; %s per check; %s%% problems; workers %d; %s, %d CPUs, Go %s.\n\n",
		hosts, svcs, k8s, objects, interval, delay, problems, h.Workers, runtime.GOOS+"/"+runtime.GOARCH, runtime.NumCPU(), runtime.Version())
	fmt.Fprintf(&r, "| Measure | p50 | p95 | max |\n|---|---|---|---|\n")
	row := func(name string, xs []float64, f string) {
		fmt.Fprintf(&r, "| %s | "+f+" | "+f+" | "+f+" |\n", name, pct(xs, .5), pct(xs, .95), pct(xs, 1))
	}
	label := fmt.Sprintf("Results per second (expected %.0f)", expected)
	if k8s > 0 {
		label = fmt.Sprintf("Results per second (%.0f expected from hosts and services, plus the clusters' objects)", expected)
	}
	row(label, rate, "%.0f")
	row("Scheduler lag, latest check (s)", lag, "%.1f")
	row("Overdue checks", overdue, "%.0f")
	row("Queue depth", queue, "%.0f")
	row("Workers busy", busy, "%.0f")
	row("CPU (cores)", cpu, "%.2f")
	row("Heap (MiB)", heap, "%.0f")
	row("Memory from the OS (MiB)", sys, "%.0f")
	row("Live stream (KiB/s per browser tab)", sseKB, "%.1f")
	row("Live stream (messages/s)", sseEv, "%.1f")
	fmt.Fprintf(&r, "\n| One-off | Time |\n|---|---|\n")
	fmt.Fprintf(&r, "| Load and resolve the configuration | %s |\n", loadTime.Round(time.Millisecond))
	fmt.Fprintf(&r, "| Checks and objects at the end (including discovered Kubernetes objects) | %d |\n", h.Checks)
	fmt.Fprintf(&r, "| Save state.json (%.1f MiB) | %s |\n", float64(fi.Size())/(1<<20), saveTime.Round(time.Millisecond))
	fmt.Fprintf(&r, "| GET /api/snapshot (%.1f MiB, the UI's first load) | %s |\n", float64(snapSize)/(1<<20), snapTime.Round(time.Millisecond))
	fmt.Fprintf(&r, "| GET /api/v1/events?limit=500 | %s |\n", evTime.Round(time.Millisecond))
	fmt.Fprintf(&r, "| GET /api/v1/reports/availability (1h, every check) | %s |\n", repTime.Round(time.Millisecond))
	fmt.Fprintf(&r, "| GET /metrics | %s |\n", metTime.Round(time.Millisecond))
	fmt.Println(r.String())
	if p := os.Getenv("IANN_SCALE_REPORT"); p != "" {
		os.WriteFile(p, []byte(r.String()), 0o644)
	}

	if pct(overdue, 1) > 0 {
		t.Errorf("checks fell behind: up to %.0f overdue", pct(overdue, 1))
	}
	if med := pct(rate, .5); med < 0.9*expected { // Kubernetes objects only add to it
		t.Errorf("median %.0f checks/s, expected %.0f", med, expected)
	}
	cancel()
	time.Sleep(3 * time.Second) // let the engine finish its last save before the directory goes
}
