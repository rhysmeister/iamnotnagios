package notify

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/status"
)

// A downtime starting goes, as one message, only to subscriptions that list
// DOWNTIME, with only the objects each one matches.
func TestDowntimeNotification(t *testing.T) {
	var mu sync.Mutex
	var msgs []string
	n := New()
	m := &config.Model{Cfg: &config.Config{Server: config.Server{Title: "IANN"}}}
	n.Reload(m)
	n.OnEvent = func(ev engine.Event) { mu.Lock(); msgs = append(msgs, ev.Message); mu.Unlock() }
	n.UserSubs = func() []*config.Subscription {
		return []*config.Subscription{
			{Name: "all", To: config.StringList{"all@example.com"}},                                                                             // no states: no downtimes
			{Name: "prod", To: config.StringList{"prod@example.com"}, States: []string{"CRITICAL", "DOWNTIME"}, Environments: []string{"prod"}}, // asked, prod only
			{Name: "acks", To: config.StringList{"acks@example.com"}, States: []string{"ACK"}},                                                  // asked for something else
		}
	}
	msg := "downtime patch started, until Tue 2030-01-01 12:00 · kernel update"
	var evs []engine.Event
	var sts []engine.State
	for _, o := range []struct{ key, env string }{{"web01", "prod"}, {"web01/disk", "prod"}, {"dev01", "dev"}} {
		evs = append(evs, engine.Event{Type: engine.EventDowntimeStart, Key: o.key, Env: o.env, From: status.OK, To: status.OK, Message: msg})
		sts = append(sts, engine.State{Key: o.key, Environment: o.env, Status: status.OK, Output: "fine"})
	}
	n.NotifyGroup(evs, sts, m)
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	got := strings.Join(msgs, "\n")
	mu.Unlock()
	if strings.Contains(got, "all@example.com") || strings.Contains(got, "acks@example.com") {
		t.Errorf("sent to a subscription that did not list DOWNTIME:\n%s", got)
	}
	if strings.Count(got, "prod@example.com") != 1 || !strings.Contains(got, "[IANN] Downtime patch started, until Tue 2030-01-01 12:00: 2 objects (prod)") {
		t.Errorf("want one message to prod about 2 objects, got:\n%s", got)
	}

	wm := buildMessage(m, &config.Subscription{Name: "prod"}, []item{{Ev: evs[0], St: sts[0]}}, nil)
	if a := wm.Alerts[0]; a.State != "DOWNTIME STARTED" || a.Comment != msg || wm.Worst != "DOWNTIME STARTED" {
		t.Errorf("webhook alert = %+v, worst %s", a, wm.Worst)
	}
	end := engine.Event{Type: engine.EventDowntimeEnd, Key: "web01", Env: "prod", Message: "downtime patch ended"}
	if s := buildSubject(m, []item{{Ev: end}}); s != "[IANN] Downtime patch ended: web01 (prod)" {
		t.Errorf("end subject = %q", s)
	}
}
