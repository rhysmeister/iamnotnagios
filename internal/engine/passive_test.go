package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/status"
)

const passiveConfig = `
defaults: { host_check: none }
commands: { ok: { line: "true", run_on: local } }
hosts:
  - { name: db01, address: 127.0.0.1 }
services:
  - { name: backup, hosts: [db01], passive: true, freshness: 1h }
  - { name: disk, hosts: [db01], command: ok }
`

func passiveEngine(t *testing.T) (*Engine, *fakeNotifier) {
	t.Helper()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(cfg, []byte(passiveConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	e := New(cfg, filepath.Join(dir, "data"), nil)
	n := &fakeNotifier{}
	e.Notifier = n
	if p := e.Reload("test"); p.HasErrors() {
		t.Fatalf("config: %v", p)
	}
	return e, n
}

func TestSubmit(t *testing.T) {
	e, n := passiveEngine(t)
	if !e.states["db01/backup"].Passive {
		t.Fatal("state not passive")
	}
	if err := e.Submit("db01/backup", status.Result{Status: status.Critical, Output: "backup failed"}); err != nil {
		t.Fatal(err)
	}
	st := e.States([]string{"db01/backup"})[0]
	if st.Status != status.Critical || st.StateType != "HARD" || st.Output != "backup failed" || st.RanOn != "submitted" {
		t.Errorf("state: %+v", st)
	}
	if sentKeys(n) != "db01/backup=CRITICAL" {
		t.Errorf("sent: %s", sentKeys(n))
	}
	if err := e.Submit("db01/disk", status.Result{Status: status.OK}); !errors.Is(err, ErrNotPassive) {
		t.Errorf("active check: %v", err)
	}
	if err := e.Submit("db01/nope", status.Result{}); !errors.Is(err, ErrUnknownObject) {
		t.Errorf("unknown: %v", err)
	}
	if _, _, err := e.RunOnce(context.Background(), "db01/backup"); err == nil || !strings.Contains(err.Error(), "passive") {
		t.Errorf("run once: %v", err)
	}
	if e.Recheck("db01/backup") != 0 {
		t.Error("recheck should skip a passive service")
	}
}

func TestFreshness(t *testing.T) {
	e, _ := passiveEngine(t)
	get := func() State { return e.States([]string{"db01/backup"})[0] }
	now := time.Now()
	e.started = now.Add(-59 * time.Minute)
	e.checkFreshness(now)
	if st := get(); st.Status != status.Pending {
		t.Fatalf("too early: %v", st.Status)
	}
	// Never a result: stale an hour after IANN started.
	e.started = now.Add(-61 * time.Minute)
	e.checkFreshness(now)
	st := get()
	if st.Status != status.Critical || st.ErrorKind != status.ErrStale || !strings.Contains(st.Output, "no result received for at least 1h0m0s") {
		t.Fatalf("stale: %+v", st)
	}
	// One stale result per period, not one per tick.
	n := len(st.History)
	e.checkFreshness(time.Now().Add(time.Minute))
	if got := len(get().History); got != n {
		t.Errorf("history grew %d → %d within the period", n, got)
	}
	// A result restarts the clock.
	if err := e.Submit("db01/backup", status.Result{Status: status.OK, Output: "done"}); err != nil {
		t.Fatal(err)
	}
	e.checkFreshness(time.Now().Add(30 * time.Minute))
	if st := get(); st.Status != status.OK {
		t.Errorf("fresh: %v", st.Status)
	}
	e.mu.Lock()
	e.states["db01/backup"].LastCheck = time.Now().Add(-70 * time.Minute)
	e.mu.Unlock()
	e.checkFreshness(time.Now())
	if st := get(); st.Status != status.Critical || !strings.Contains(st.Output, "no result received for 1h10m0s") {
		t.Errorf("stale again: %+v", st)
	}
}
