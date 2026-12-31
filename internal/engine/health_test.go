package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/status"
)

func TestHealth(t *testing.T) {
	e, _ := depsEngine(t)
	now := time.Now()
	h := e.Health(now)
	if h.OK || h.Live || !strings.Contains(strings.Join(h.Reasons, ";"), "scheduler has stopped") {
		t.Fatalf("not started: %+v", h)
	}
	e.lastTick.Store(now.UnixNano())
	for _, st := range e.states {
		st.NextCheck = now.Add(time.Second)
	}
	if h := e.Health(now); !h.OK || !h.Live || h.Checks == 0 {
		t.Fatalf("healthy: %+v", h)
	}
	if r := e.selfResult(); r.Status != status.OK || !strings.HasPrefix(r.Output, "IANN OK - ") || !strings.Contains(r.Perfdata, "overdue=0") {
		t.Errorf("self OK: %+v", r)
	}

	// A check far behind its schedule.
	e.states["db01"].NextCheck = now.Add(-10 * time.Minute)
	h = e.Health(now)
	if h.OK || h.Overdue != 1 || h.MaxLagSeconds < 590 {
		t.Errorf("overdue: %+v", h)
	}
	if r := e.selfResult(); r.Status != status.Critical || !strings.Contains(r.Output, "1 check(s) overdue") {
		t.Errorf("self overdue: %+v", r)
	}
	e.states["db01"].NextCheck = now

	// Notifications failing.
	e.NotifyHealth = func() (int, string) { return 3, "email: connection refused" }
	if h := e.Health(now); h.OK || !strings.Contains(strings.Join(h.Reasons, ";"), "last 3 notification attempts failed: email: connection refused") {
		t.Errorf("notify failures: %+v", h)
	}
	e.NotifyHealth = func() (int, string) { return 2, "x" } // not yet
	if h := e.Health(now); !h.OK {
		t.Errorf("2 failures should not count yet: %+v", h)
	}

	// State not saved.
	e.saveErr = "disk full"
	if r := e.selfResult(); r.Status != status.Critical || !strings.Contains(r.Output, "state not saved: disk full") {
		t.Errorf("self save: %+v", r)
	}
}

func TestSelfCheckService(t *testing.T) {
	e, _ := depsEngine(t)
	o := e.Model().ObjByKey[config.SelfCheckKey]
	if o == nil || o.Internal != "self" {
		t.Fatalf("iann-health missing: %+v", o)
	}
	r, _, err := e.RunOnce(context.Background(), config.SelfCheckKey)
	if err != nil || r.Command != "iann health" {
		t.Errorf("run once: %v %+v", err, r)
	}
}

func TestPing(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/bad" {
			http.Error(w, "no", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := &http.Client{Timeout: time.Second}
	if err := ping(context.Background(), c, srv.URL+"/ok"); err != nil || hits != 1 {
		t.Errorf("ping: %v (%d hits)", err, hits)
	}
	if err := ping(context.Background(), c, srv.URL+"/bad"); err == nil || err.Error() != "HTTP 404" {
		t.Errorf("bad: %v", err)
	}
	// Errors don't repeat the URL: it often holds a secret.
	if err := ping(context.Background(), c, "http://127.0.0.1:1/s3cret-token"); err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("unreachable: %v", err)
	}
}
