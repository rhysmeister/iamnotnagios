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

func TestRenotify(t *testing.T) {
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	st := engine.State{Key: "web01/disk", Kind: "service", Name: "disk", Host: "web01", Environment: "prod",
		Status: status.Critical, StateType: "HARD", Output: "DISK CRITICAL", Notified: true, NotifiedAt: start}
	problems := []engine.State{st}
	var mu sync.Mutex
	var msgs []string
	n := New()
	n.Reload(&config.Model{Cfg: &config.Config{Server: config.Server{Title: "IANN"}}})
	n.Problems = func() []engine.State { return problems }
	n.OnEvent = func(ev engine.Event) { mu.Lock(); msgs = append(msgs, ev.Message); mu.Unlock() }
	subs := []*config.Subscription{
		{Name: "oncall", To: config.StringList{"oncall@example.com"}, Renotify: config.Duration(30 * time.Minute)},
		{Name: "team", To: config.StringList{"team@example.com"}}, // no renotify
		{Name: "db", To: config.StringList{"db@example.com"}, Hosts: []string{"db*"}, Renotify: config.Duration(time.Minute)},
	}
	n.UserSubs = func() []*config.Subscription { return subs }

	n.followUp(start.Add(5 * time.Second)) // first seen: notification #1 was the original
	n.followUp(start.Add(29 * time.Minute))
	if len(msgs) != 0 {
		t.Fatalf("too early: %v", msgs)
	}
	n.followUp(start.Add(30 * time.Minute))
	n.followUp(start.Add(31 * time.Minute))
	n.followUp(start.Add(61 * time.Minute))
	want := []string{"(no SMTP configured) to oncall@example.com: [IANN] CRITICAL: web01/disk (prod) #2", "(no SMTP configured) to oncall@example.com: [IANN] CRITICAL: web01/disk (prod) #3"}
	if len(msgs) != len(want) {
		t.Fatalf("got %d messages: %v", len(msgs), msgs)
	}
	for i, w := range want {
		if !strings.Contains(msgs[i], w) {
			t.Errorf("message %d = %q, want %q", i, msgs[i], w)
		}
	}

	// Acked or recovered: no longer repeatable, and forgotten.
	problems = nil
	n.followUp(start.Add(91 * time.Minute))
	if len(msgs) != 2 || len(n.sent) != 0 {
		t.Errorf("after the problem went away: %v, sent=%v", msgs, n.sent)
	}

	// Seen for the first time long after it was notified (a restart): wait for the next repeat.
	problems = []engine.State{st}
	n.followUp(start.Add(100 * time.Minute)) // would be #4
	if len(msgs) != 2 {
		t.Fatalf("caught up after a restart: %v", msgs)
	}
	n.followUp(start.Add(120 * time.Minute))
	if len(msgs) != 3 || !strings.Contains(msgs[2], "#5") {
		t.Errorf("want #5 at 120m: %v", msgs)
	}
}

func TestRenotifyWebhookField(t *testing.T) {
	m := &config.Model{Cfg: &config.Config{Server: config.Server{Title: "IANN"}}}
	it := sampleItems()[0]
	it.N = 3
	msg := buildMessage(m, &config.Subscription{Name: "x"}, []item{it}, map[string]int{})
	if msg.Alerts[0].Notification != 3 || !strings.HasSuffix(msg.Title, " #3") {
		t.Errorf("notification = %d, title %q", msg.Alerts[0].Notification, msg.Title)
	}
	if msg := buildMessage(m, &config.Subscription{Name: "x"}, sampleItems()[:1], map[string]int{}); msg.Alerts[0].Notification != 1 {
		t.Errorf("first notification = %d", msg.Alerts[0].Notification)
	}
}

func TestEscalation(t *testing.T) {
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	st := engine.State{Key: "web01/disk", Kind: "service", Name: "disk", Host: "web01", Environment: "prod",
		Status: status.Critical, StateType: "HARD", Output: "DISK CRITICAL", Notified: true, NotifiedAt: start}
	problems := []engine.State{st}
	var mu sync.Mutex
	var msgs []string
	got := func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(msgs, "\n") }
	n := New()
	n.Reload(&config.Model{Cfg: &config.Config{Server: config.Server{Title: "IANN"}}})
	n.Problems = func() []engine.State { return problems }
	n.OnEvent = func(ev engine.Event) { mu.Lock(); msgs = append(msgs, ev.Message); mu.Unlock() }
	sub := &config.Subscription{Name: "oncall", To: config.StringList{"oncall@example.com"}, Escalate: []*config.Escalation{
		{After: config.Duration(30 * time.Minute), To: config.StringList{"lead@example.com"}},
		{After: config.Duration(2 * time.Hour), To: config.StringList{"boss@example.com"}},
	}}
	n.UserSubs = func() []*config.Subscription { return []*config.Subscription{sub} }

	n.followUp(start.Add(5 * time.Second))
	n.followUp(start.Add(29 * time.Minute))
	if got() != "" {
		t.Fatalf("escalated too early: %s", got())
	}
	n.followUp(start.Add(30 * time.Minute))
	n.followUp(start.Add(31 * time.Minute))
	if g := got(); strings.Count(g, "\n") != 0 || !strings.Contains(g, "to lead@example.com: [IANN] CRITICAL: web01/disk (prod) · unacknowledged for 30m") {
		t.Fatalf("want one escalation to the lead, got:\n%s", g)
	}

	// Acknowledged: no more tiers, but the recovery still reaches the lead.
	problems[0].Acked = true
	n.followUp(start.Add(3 * time.Hour))
	if strings.Contains(got(), "boss@") {
		t.Fatalf("escalated an acknowledged problem: %s", got())
	}
	rec := st
	rec.Status = status.OK
	n.Notify(engine.Event{Key: st.Key, Env: "prod", From: status.Critical, To: status.OK}, rec, nil)
	time.Sleep(100 * time.Millisecond) // Notify delivers in the background
	g := got()
	if !strings.Contains(g, "to lead@example.com: [IANN] RECOVERY: web01/disk (prod)") || !strings.Contains(g, "to oncall@example.com: [IANN] RECOVERY") {
		t.Errorf("recovery should reach the subscription and the lead:\n%s", g)
	}
	if strings.Contains(g, "boss@") {
		t.Errorf("recovery went to a tier that was never reached:\n%s", g)
	}
}

func TestEscalationWithRepeats(t *testing.T) {
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	st := engine.State{Key: "db01", Kind: "host", Name: "db01", Host: "db01", Environment: "prod",
		Status: status.Critical, StateType: "HARD", Notified: true, NotifiedAt: start}
	var msgs []string
	var mu sync.Mutex
	n := New()
	n.Reload(&config.Model{Cfg: &config.Config{Server: config.Server{Title: "IANN"}}})
	n.Problems = func() []engine.State { return []engine.State{st} }
	n.OnEvent = func(ev engine.Event) { mu.Lock(); msgs = append(msgs, ev.Message); mu.Unlock() }
	sub := &config.Subscription{Name: "oncall", To: config.StringList{"oncall@example.com"}, Renotify: config.Duration(time.Hour),
		Escalate: []*config.Escalation{{After: config.Duration(30 * time.Minute), To: config.StringList{"lead@example.com"}}}}
	n.UserSubs = func() []*config.Subscription { return []*config.Subscription{sub} }
	n.followUp(start.Add(time.Second))
	n.followUp(start.Add(30 * time.Minute)) // escalation
	n.followUp(start.Add(60 * time.Minute)) // repeat #2 to both
	g := strings.Join(msgs, "\n")
	for _, w := range []string{"to lead@example.com: [IANN] CRITICAL: db01 (prod) · unacknowledged for 30m", "to oncall@example.com: [IANN] CRITICAL: db01 (prod) #2", "to lead@example.com: [IANN] CRITICAL: db01 (prod) #2 · unacknowledged for 30m"} {
		if !strings.Contains(g, w) {
			t.Errorf("missing %q in:\n%s", w, g)
		}
	}
	if len(msgs) != 3 {
		t.Errorf("want 3 messages, got:\n%s", g)
	}
}

func TestDeliveryFailures(t *testing.T) {
	n := New()
	m := &config.Model{Cfg: &config.Config{Server: config.Server{Title: "IANN"}}}
	m.Cfg.Notifications.SMTP = config.SMTP{Host: "127.0.0.1", Port: 1} // nothing listens there
	n.Reload(m)
	s := &config.Subscription{Name: "x", To: config.StringList{"a@example.com"}}
	it := item{Ev: engine.Event{Key: "db01", To: status.Critical}, St: engine.State{Key: "db01"}}
	for i := 0; i < 3; i++ {
		n.deliver(s, []item{it})
	}
	if c, last := n.Failures(); c != 3 || !strings.HasPrefix(last, "email: ") {
		t.Errorf("failures = %d %q", c, last)
	}
	n.delivered(nil, "email")
	if c, _ := n.Failures(); c != 0 {
		t.Errorf("a success should reset the count: %d", c)
	}
}
