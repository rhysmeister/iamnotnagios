package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/status"
)

const depsConfig = `
defaults: { max_attempts: 1 }
hosts:
  - { name: core-sw1, address: 10.0.0.1, check: dummy }
  - { name: web01, address: 10.0.1.11, check: dummy, parents: [core-sw1] }
  - { name: web02, address: 10.0.1.12, check: none, parents: [core-sw1] }
  - { name: db01, address: 10.0.2.21, check: dummy }
services:
  - { name: disk, hosts: [web01, web02], command: dummy }
  - { name: postgres, hosts: [db01], command: dummy }
  - { name: app, hosts: [web01], command: dummy, depends_on: [db01/postgres] }
`

func depsEngine(t *testing.T) (*Engine, *fakeNotifier) {
	t.Helper()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(cfg, []byte(depsConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	e := New(cfg, filepath.Join(dir, "data"), nil)
	n := &fakeNotifier{}
	e.Notifier = n
	if p := e.Reload("test"); p.HasErrors() {
		t.Fatalf("config: %v", p)
	}
	for _, st := range e.states {
		st.Status, st.StateType = status.OK, "HARD"
	}
	return e, n
}

func sentKeys(n *fakeNotifier) string {
	var ks []string
	for _, ev := range n.sent {
		ks = append(ks, ev.Key+"="+ev.To.String())
	}
	return strings.Join(ks, " ")
}

func TestUnreachable(t *testing.T) {
	e, n := depsEngine(t)
	e.result(t, "core-sw1", status.Critical)
	e.result(t, "web01", status.Critical)
	e.result(t, "web01/disk", status.Critical)
	e.result(t, "web02/disk", status.Critical) // web02 has no host check: its parent decides
	if got := sentKeys(n); got != "core-sw1=CRITICAL" {
		t.Fatalf("only the switch should alert, sent: %s", got)
	}
	for _, k := range []string{"web01", "web01/disk", "web02/disk"} {
		st := e.States([]string{k})[0]
		if !st.Unreachable || st.BlockedBy != "core-sw1" || st.Held != SuppressUnreachable {
			t.Errorf("%s: unreachable=%v by=%q held=%q", k, st.Unreachable, st.BlockedBy, st.Held)
		}
	}
	// The switch is back, its children are due at once, and web01 is still down.
	e.result(t, "core-sw1", status.OK)
	if st := e.states["web01"]; st.NextCheck.After(time.Now()) {
		t.Errorf("web01 should be rechecked now, next check %v", st.NextCheck)
	}
	e.ReleaseHeld(time.Now())
	got := sentKeys(n)
	if !strings.Contains(got, "web01=CRITICAL") || !strings.Contains(got, "web02/disk=CRITICAL") {
		t.Fatalf("still-down children should alert once the switch is back, sent: %s", got)
	}
	// web01/disk is on a host that is down: the host's alert covers it.
	if strings.Contains(got, "web01/disk") {
		t.Errorf("web01/disk should stay covered by web01's alert: %s", got)
	}
	if st := e.states["web01/disk"]; st.Held != SuppressHostDown {
		t.Errorf("web01/disk held = %q", st.Held)
	}
	before := len(n.sent)
	e.ReleaseHeld(time.Now())
	if len(n.sent) != before {
		t.Errorf("released twice: %s", sentKeys(n))
	}
}

func TestDependencyDown(t *testing.T) {
	e, n := depsEngine(t)
	e.result(t, "db01/postgres", status.Critical)
	e.result(t, "web01/app", status.Critical)
	if got := sentKeys(n); got != "db01/postgres=CRITICAL" {
		t.Fatalf("sent: %s", got)
	}
	st := e.States([]string{"web01/app"})[0]
	if !st.DependencyDown || st.BlockedBy != "db01/postgres" {
		t.Errorf("app: %+v", st)
	}
	// postgres recovers: app is rechecked, and recovers too: nothing to say about app.
	e.result(t, "db01/postgres", status.OK)
	if e.states["web01/app"].NextCheck.After(time.Now()) {
		t.Error("app should be rechecked now")
	}
	e.result(t, "web01/app", status.OK)
	e.ReleaseHeld(time.Now())
	if got := sentKeys(n); got != "db01/postgres=CRITICAL db01/postgres=OK" {
		t.Errorf("sent: %s", got)
	}
}

// A host recovers but its service is still failing: the service alert that
// the host's alert covered is sent now.
func TestHostDownReleased(t *testing.T) {
	e, n := depsEngine(t)
	e.result(t, "db01", status.Critical)
	e.result(t, "db01/postgres", status.Critical)
	e.result(t, "db01", status.OK)
	e.ReleaseHeld(time.Now())
	if got := sentKeys(n); got != "db01=CRITICAL db01=OK db01/postgres=CRITICAL" {
		t.Errorf("sent: %s", got)
	}
	if !strings.Contains(n.sent[2].Message, "now that its host is up") {
		t.Errorf("message = %q", n.sent[2].Message)
	}
}

// An acknowledged problem stays silent when what held it goes away.
func TestAckedNotReleased(t *testing.T) {
	e, n := depsEngine(t)
	e.result(t, "db01/postgres", status.Critical)
	e.result(t, "web01/app", status.Critical)
	if err := e.Ack("web01/app", "alice", "", true); err != nil {
		t.Fatal(err)
	}
	e.result(t, "db01/postgres", status.OK)
	e.ReleaseHeld(time.Now())
	if strings.Contains(sentKeys(n), "web01/app") {
		t.Errorf("sent: %s", sentKeys(n))
	}
}

func TestRepeatable(t *testing.T) {
	e, _ := depsEngine(t)
	e.result(t, "db01/postgres", status.Critical)
	e.result(t, "web01/app", status.Critical) // held: depends on postgres
	keys := func() string {
		var ks []string
		for _, st := range e.NotifiedProblems() {
			if Repeatable(st) {
				ks = append(ks, st.Key)
			}
		}
		return strings.Join(ks, " ")
	}
	if got := keys(); got != "db01/postgres" {
		t.Fatalf("repeatable = %q", got)
	}
	if e.states["db01/postgres"].NotifiedAt.IsZero() {
		t.Error("NotifiedAt not set")
	}
	if err := e.Ack("db01/postgres", "alice", "", true); err != nil {
		t.Fatal(err)
	}
	if got := keys(); got != "" {
		t.Errorf("acked problem still repeatable: %q", got)
	}
}
