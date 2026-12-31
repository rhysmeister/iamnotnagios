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
	n.Repeatable = func() []engine.State { return problems }
	n.OnEvent = func(ev engine.Event) { mu.Lock(); msgs = append(msgs, ev.Message); mu.Unlock() }
	subs := []*config.Subscription{
		{Name: "oncall", To: config.StringList{"oncall@example.com"}, Renotify: config.Duration(30 * time.Minute)},
		{Name: "team", To: config.StringList{"team@example.com"}}, // no renotify
		{Name: "db", To: config.StringList{"db@example.com"}, Hosts: []string{"db*"}, Renotify: config.Duration(time.Minute)},
	}
	n.UserSubs = func() []*config.Subscription { return subs }

	n.renotify(start.Add(5 * time.Second)) // first seen: notification #1 was the original
	n.renotify(start.Add(29 * time.Minute))
	if len(msgs) != 0 {
		t.Fatalf("too early: %v", msgs)
	}
	n.renotify(start.Add(30 * time.Minute))
	n.renotify(start.Add(31 * time.Minute))
	n.renotify(start.Add(61 * time.Minute))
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
	n.renotify(start.Add(91 * time.Minute))
	if len(msgs) != 2 || len(n.sent) != 0 {
		t.Errorf("after the problem went away: %v, sent=%v", msgs, n.sent)
	}

	// Seen for the first time long after it was notified (a restart): wait for the next repeat.
	problems = []engine.State{st}
	n.renotify(start.Add(100 * time.Minute)) // would be #4
	if len(msgs) != 2 {
		t.Fatalf("caught up after a restart: %v", msgs)
	}
	n.renotify(start.Add(120 * time.Minute))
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
