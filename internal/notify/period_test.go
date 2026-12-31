package notify

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/status"
)

func periodModel(t *testing.T, yaml string) *config.Model {
	t.Helper()
	p := filepath.Join(t.TempDir(), "iann.yaml")
	if err := os.WriteFile(p, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, files, probs := config.Load(p)
	m := config.Resolve(cfg, files)
	if probs.HasErrors() || m.Problems.HasErrors() {
		t.Fatalf("config: %v %v", probs, m.Problems)
	}
	return m
}

func TestTimePeriodAndCatchUp(t *testing.T) {
	now := time.Now().UTC()
	// A period that is open for the next minute only, then closed.
	m := periodModel(t, `
time_periods:
  - name: never
    dates: ["2001-01-01"]
  - name: always
    schedule: ["daily 00:00-24:00"]
notifications:
  subscriptions:
    - { name: day, to: [day@example.com], period: never, catch_up: true }
    - { name: any, to: [any@example.com], period: always }
hosts:
  - { name: web01, address: 10.0.0.1 }
`)
	var mu sync.Mutex
	var msgs []string
	got := func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(msgs, "\n") }
	n := New()
	n.Reload(m)
	n.OnEvent = func(ev engine.Event) { mu.Lock(); msgs = append(msgs, ev.Message); mu.Unlock() }
	st := engine.State{Key: "web01", Kind: "host", Name: "web01", Host: "web01", Environment: "default",
		Status: status.Critical, StateType: "HARD", Notified: true, NotifiedAt: now}
	n.Notify(engine.Event{Key: "web01", Env: "default", From: status.OK, To: status.Critical}, st, m)
	time.Sleep(100 * time.Millisecond)
	g := got()
	if !strings.Contains(g, "not sent to day (outside time period never)") || !strings.Contains(g, "to any@example.com: [IANN] CRITICAL: web01") {
		t.Fatalf("got:\n%s", g)
	}
	if strings.Contains(g, "to day@example.com") {
		t.Fatalf("sent outside the period:\n%s", g)
	}

	// The period opens: the problem still open is sent once (catch_up).
	n.Problems = func() []engine.State { return []engine.State{st} }
	n.followUp(now.Add(time.Minute)) // closed
	never := m.TimePeriods["never"]
	*never = *m.TimePeriods["always"] // now it is open
	n.followUp(now.Add(2 * time.Minute))
	n.followUp(now.Add(3 * time.Minute))
	if c := strings.Count(got(), "to day@example.com: [IANN] CRITICAL: web01"); c != 1 {
		t.Errorf("want one catch-up message, got %d:\n%s", c, got())
	}
}
