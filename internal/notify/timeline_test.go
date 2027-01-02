package notify

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/status"
)

// recorder collects the notification events a notifier logs.
func recorder(n *Notifier) func() []engine.Event {
	var mu sync.Mutex
	var evs []engine.Event
	n.OnEvent = func(ev engine.Event) { mu.Lock(); evs = append(evs, ev); mu.Unlock() }
	return func() []engine.Event { mu.Lock(); defer mu.Unlock(); return append([]engine.Event{}, evs...) }
}

func waitFor(t *testing.T, got func() []engine.Event, n int) []engine.Event {
	t.Helper()
	for range 100 {
		if evs := got(); len(evs) >= n {
			return evs
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("want %d notification events, got %+v", n, got())
	return nil
}

// A notification about one check carries its key (so it shows on the check's
// problem timeline), who it went to and how it went.
func TestNotificationEventSingle(t *testing.T) {
	m := model()
	n := New()
	n.Reload(m)
	got := recorder(n)
	n.UserSubs = func() []*config.Subscription {
		return []*config.Subscription{{Name: "oncall", To: config.StringList{"a@example.com", "b@example.com"}}}
	}
	st := engine.State{Key: "web01/disk", Kind: "service", Name: "disk", Host: "web01", Environment: "prod", Status: status.Critical, StateType: "HARD"}
	n.Notify(engine.Event{Type: "state", Key: st.Key, Kind: "service", Name: "disk", Host: "web01", Env: "prod", From: status.OK, To: status.Critical}, st, m)
	ev := waitFor(t, got, 1)[0]
	if ev.Type != "notification" || ev.Key != "web01/disk" || ev.Host != "web01" || ev.Env != "prod" || ev.To != status.Critical {
		t.Fatalf("event = %+v", ev)
	}
	// No SMTP server: recorded as not sent, to both recipients.
	if ev.Channel != "email" || ev.Outcome != engine.OutcomeNotSent || ev.Subscription != "oncall" ||
		strings.Join(ev.Recipients, ",") != "a@example.com,b@example.com" {
		t.Fatalf("delivery = %+v", ev)
	}
	if len(ev.Notified) != 1 || ev.Notified[0].Key != "web01/disk" || ev.Notified[0].What != "CRITICAL" {
		t.Fatalf("notified = %+v", ev.Notified)
	}
	if !ev.About("web01/disk") || !ev.About("web01") || ev.About("db01") {
		t.Error("About")
	}
}

// A roll-up covers several checks: it names each one and what it said
// about it, has no single key, and has an environment only when all its
// checks share one. Webhook deliveries are recorded too.
func TestNotificationEventRollup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m Message
		_ = json.NewDecoder(r.Body).Decode(&m)
	}))
	defer srv.Close()
	m := model(&config.Webhook{Name: "ops", Type: "generic", URL: srv.URL})
	sub := &config.Subscription{Name: "ops", Webhooks: []string{"ops"}, Rollup: config.Duration(time.Hour)}
	m.Cfg.Notifications.Subscriptions = []*config.Subscription{sub}
	n := New()
	n.Reload(m)
	got := recorder(n)
	items := sampleItems()
	items[1].Ev.Env = "dev"
	for _, it := range items {
		n.Notify(it.Ev, it.St, m)
	}
	n.flush(true)
	ev := waitFor(t, got, 1)[0]
	if ev.Key != "" || ev.Env != "" || ev.Channel != "webhook" || ev.Outcome != engine.OutcomeSent || strings.Join(ev.Recipients, ",") != "ops" {
		t.Fatalf("event = %+v", ev)
	}
	if len(ev.Notified) != 2 || ev.Notified[0].What != "CRITICAL" || ev.Notified[1].What != "RECOVERY" {
		t.Fatalf("notified = %+v", ev.Notified)
	}
	if !ev.About("db01") || !ev.About("web01/disk") {
		t.Error("a roll-up should be about each of its checks")
	}
}

// Escalations say which tier they reached.
func TestNotificationEventEscalation(t *testing.T) {
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	st := engine.State{Key: "db01", Kind: "host", Name: "db01", Host: "db01", Environment: "prod",
		Status: status.Critical, StateType: "HARD", Notified: true, NotifiedAt: start}
	n := New()
	n.Reload(model())
	got := recorder(n)
	n.Problems = func() []engine.State { return []engine.State{st} }
	n.UserSubs = func() []*config.Subscription {
		return []*config.Subscription{{Name: "oncall", To: config.StringList{"oncall@example.com"},
			Escalate: []*config.Escalation{{After: config.Duration(30 * time.Minute), To: config.StringList{"lead@example.com"}}}}}
	}
	n.followUp(start.Add(5 * time.Second))
	n.followUp(start.Add(31 * time.Minute))
	ev := waitFor(t, got, 1)[0]
	if ev.Key != "db01" || len(ev.Notified) != 1 || ev.Notified[0].What != "CRITICAL · unacknowledged for 30m · escalation tier 1" ||
		strings.Join(ev.Recipients, ",") != "lead@example.com" {
		t.Fatalf("event = %+v", ev)
	}
}

// Outside the time period: recorded as held, with the check.
func TestNotificationEventHeld(t *testing.T) {
	m := periodModel(t, `
time_periods:
  - { name: never, dates: ["2001-01-01"] }
hosts:
  - { name: web01, address: 10.0.0.1 }
`)
	n := New()
	n.Reload(m)
	got := recorder(n)
	n.UserSubs = func() []*config.Subscription {
		return []*config.Subscription{{Name: "day", To: config.StringList{"day@example.com"}, Period: "never"}}
	}
	st := engine.State{Key: "web01", Kind: "host", Name: "web01", Host: "web01", Environment: "prod", Status: status.Critical, StateType: "HARD"}
	n.Notify(engine.Event{Key: "web01", Host: "web01", Env: "prod", From: status.OK, To: status.Critical}, st, m)
	ev := waitFor(t, got, 1)[0]
	if ev.Outcome != engine.OutcomeOutsidePeriod || ev.Key != "web01" || ev.Subscription != "day" {
		t.Fatalf("event = %+v", ev)
	}
}
