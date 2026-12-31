package engine

import (
	"sync"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/status"
)

// Each later reason to stay silent (downtime, dependencies, flapping, time
// periods) adds rows here.
func TestNotifyDecision(t *testing.T) {
	hard := func(from, to status.Status) Event {
		return Event{Type: "state", StateType: "HARD", From: from, To: to}
	}
	cases := []struct {
		name   string
		ev     Event
		st     State
		notify bool
		reason string
	}{
		{"new problem", hard(status.OK, status.Critical), State{}, true, ""},
		{"severity change", hard(status.Warning, status.Critical), State{}, true, ""},
		{"recovery", hard(status.Critical, status.OK), State{Notified: true}, true, ""},
		{"recovery, never notified", hard(status.Critical, status.OK), State{}, false, SuppressNotNotified},
		{"recovery while host down, notified", hard(status.Critical, status.OK), State{HostDown: true, Notified: true}, true, ""},
		{"recovery, held while host down", hard(status.Critical, status.OK), State{Held: SuppressHostDown}, false, SuppressHostDown},
		{"first result OK", hard(status.Pending, status.OK), State{}, false, ""},
		{"first result a problem", hard(status.Pending, status.Critical), State{}, true, ""},
		{"soft change", Event{Type: "state", StateType: "SOFT", From: status.OK, To: status.Critical}, State{}, false, ""},
		{"not a state event", Event{Type: "ack"}, State{Acked: true}, false, ""},
		{"acknowledged", hard(status.Warning, status.Critical), State{Acked: true}, false, SuppressAcked},
		{"host down", hard(status.OK, status.Critical), State{HostDown: true}, false, SuppressHostDown},
		{"acknowledged and host down", hard(status.OK, status.Critical), State{Acked: true, HostDown: true}, false, SuppressAcked},
		{"in downtime", hard(status.OK, status.Critical), State{Downtime: "patch"}, false, SuppressDowntime},
		{"unreachable", hard(status.OK, status.Critical), State{Unreachable: true, HostDown: true}, false, SuppressUnreachable},
		{"dependency down", hard(status.OK, status.Critical), State{DependencyDown: true}, false, SuppressDependency},
		{"flapping", hard(status.OK, status.Critical), State{Flapping: true}, false, SuppressFlapping},
		{"recovery while flapping, notified", hard(status.Critical, status.OK), State{Flapping: true, Notified: true}, false, SuppressFlapping},
		{"downtime before unreachable", hard(status.OK, status.Critical), State{Downtime: "x", Unreachable: true}, false, SuppressDowntime},
		{"recovery while unreachable, notified before", hard(status.Critical, status.OK), State{Unreachable: true, Notified: true}, true, ""},
		{"recovery in downtime, never notified", hard(status.Critical, status.OK), State{Downtime: "patch", Held: SuppressDowntime}, false, SuppressDowntime},
		{"recovery in downtime, notified before", hard(status.Critical, status.OK), State{Downtime: "patch", Notified: true}, true, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			notify, reason := notifyDecision(c.ev, c.st)
			if notify != c.notify || reason != c.reason {
				t.Errorf("notifyDecision = (%v, %q), want (%v, %q)", notify, reason, c.notify, c.reason)
			}
		})
	}
}

type fakeNotifier struct {
	mu     sync.Mutex
	sent   []Event   // state changes
	acks   []Event   // acknowledgements (for states: [ACK])
	groups [][]Event // downtimes starting and ending (for states: [DOWNTIME])
}

func (f *fakeNotifier) NotifyGroup(evs []Event, _ []State, _ *config.Model) {
	f.mu.Lock()
	f.groups = append(f.groups, evs)
	f.mu.Unlock()
}

func (f *fakeNotifier) Notify(ev Event, _ State, _ *config.Model) {
	f.mu.Lock()
	if ev.Type == "ack" {
		f.acks = append(f.acks, ev)
	} else {
		f.sent = append(f.sent, ev)
	}
	f.mu.Unlock()
}
func (f *fakeNotifier) Reload(*config.Model) {}

// testEngine has one host and one service on it, both OK, with max_attempts 1
// so every failure is HARD at once.
func testEngine() (*Engine, *fakeNotifier, *config.Object, *config.Object) {
	e := New("", "", nil)
	n := &fakeNotifier{}
	e.Notifier = n
	host := &config.Object{Key: "web01", Kind: "host", Name: "web01", MaxAttempts: 1, Interval: time.Minute, RetryInterval: time.Minute}
	svc := &config.Object{Key: "web01/disk", Kind: "service", Name: "disk", Host: "web01", MaxAttempts: 1, Interval: time.Minute, RetryInterval: time.Minute}
	for _, o := range []*config.Object{host, svc} {
		e.states[o.Key] = &State{Key: o.Key, Kind: o.Kind, Name: o.Name, Host: o.Host, Status: status.OK, StateType: "HARD", Attempt: 1}
	}
	return e, n, host, svc
}

func lastEvent(e *Engine) Event { return e.events[len(e.events)-1] }

func TestProcessNotifies(t *testing.T) {
	e, n, _, svc := testEngine()
	e.process(svc, status.Result{Status: status.Critical, Output: "disk full"})
	if len(n.sent) != 1 || n.sent[0].To != status.Critical {
		t.Fatalf("sent = %+v", n.sent)
	}
	if ev := lastEvent(e); ev.Suppressed != "" {
		t.Errorf("suppressed = %q", ev.Suppressed)
	}
}

func TestProcessAckSuppressesUntilRecovery(t *testing.T) {
	e, n, _, svc := testEngine()
	e.process(svc, status.Result{Status: status.Warning})
	if err := e.Ack(svc.Key, "alice", "on it", true); err != nil {
		t.Fatal(err)
	}
	e.process(svc, status.Result{Status: status.Critical})
	if ev := lastEvent(e); ev.Suppressed != SuppressAcked || ev.To != status.Critical {
		t.Errorf("event = %+v", ev)
	}
	e.process(svc, status.Result{Status: status.OK})
	if len(n.sent) != 2 || n.sent[1].To != status.OK {
		t.Fatalf("want the WARNING and the recovery, sent = %+v", n.sent)
	}
}

func TestProcessHostDownSuppressesServices(t *testing.T) {
	e, n, host, svc := testEngine()
	e.process(host, status.Result{Status: status.Critical})
	e.process(svc, status.Result{Status: status.Critical})
	if len(n.sent) != 1 || n.sent[0].Key != host.Key {
		t.Fatalf("want only the host alert, sent = %+v", n.sent)
	}
	if ev := lastEvent(e); ev.Key != svc.Key || ev.Suppressed != SuppressHostDown {
		t.Errorf("event = %+v", ev)
	}
}

func TestProcessSoftIsNotSuppression(t *testing.T) {
	e, n, _, svc := testEngine()
	svc.MaxAttempts = 3
	e.process(svc, status.Result{Status: status.Critical})
	if ev := lastEvent(e); ev.StateType != "SOFT" || ev.Suppressed != "" {
		t.Errorf("event = %+v", ev)
	}
	if len(n.sent) != 0 {
		t.Errorf("sent = %+v", n.sent)
	}
}
