package engine

import (
	"strings"
	"testing"

	"github.com/iann/iann/internal/status"
)

func TestFlapPercent(t *testing.T) {
	pts := func(s string) []Point {
		var out []Point
		for _, c := range s {
			st := status.OK
			if c == 'C' {
				st = status.Critical
			}
			out = append(out, Point{S: st})
		}
		return out
	}
	cases := map[string]struct{ min, max float64 }{
		"OOOOOOOOOOOOOOOOOOOOO":                   {0, 0},
		"COCOCOCOCOCOCOCOCOCOC":                   {99.9, 100.1},
		"OOOOOOOOOOOOOOOOOOOOC":                   {5.9, 6.1}, // one change, the newest: weight 1.2 of 20
		"COOOOOOOOOOOOOOOOOOOO":                   {3.9, 4.1}, // one change, the oldest: weight 0.8 of 20
		"COCOC":                                   {0, 0},     // too few results
		"OOOOOOOOOOOOOOOOOOOOOOOOOOOOOOCOCOCOCOC": {40, 60},   // only the last 21 count
	}
	for in, want := range cases {
		if got := flapPercent(pts(in)); got < want.min || got > want.max {
			t.Errorf("flapPercent(%s) = %.2f, want %.1f-%.1f", in, got, want.min, want.max)
		}
	}
}

func TestFlapping(t *testing.T) {
	e, n := depsEngine(t)
	key := "db01/postgres"
	for i := 1; i <= 12; i++ { // C O C O ...
		s := status.OK
		if i%2 == 1 {
			s = status.Critical
		}
		e.result(t, key, s)
	}
	st := e.states[key]
	if !st.Flapping {
		t.Fatalf("not flapping after 12 alternating results: %.0f%%", st.FlapPercent)
	}
	sent := len(n.sent)
	if sent == 0 || sent >= 12 || !strings.Contains(n.sent[sent-1].Message, "started flapping") {
		t.Fatalf("want the changes up to the start of flapping, the last saying so; sent %d: %+v", sent, n.sent)
	}
	var startEv bool
	for _, ev := range e.events {
		startEv = startEv || (ev.Type == "flapping" && strings.Contains(ev.Message, "started flapping"))
	}
	if !startEv {
		t.Error("no 'started flapping' event")
	}
	if ev := lastEvent(e); ev.Suppressed != SuppressFlapping {
		t.Errorf("changes while flapping should be held: %+v", ev)
	}
	// It settles on CRITICAL: flapping stops and the problem is notified once.
	for i := 0; i < 25 && e.states[key].Flapping; i++ {
		e.result(t, key, status.Critical)
	}
	if e.states[key].Flapping {
		t.Fatal("still flapping after 25 CRITICAL results")
	}
	last := n.sent[len(n.sent)-1]
	if len(n.sent) != sent+1 || last.To != status.Critical || !strings.Contains(last.Message, "stopped flapping") {
		t.Fatalf("want one CRITICAL after flapping stops, got %+v", n.sent[sent:])
	}
}

// A recovery held while flapping is sent when flapping stops, if its problem was notified.
func TestFlappingRecoveryAtEnd(t *testing.T) {
	e, n := depsEngine(t)
	key := "db01/postgres"
	for i := 1; i <= 12; i++ {
		s := status.OK
		if i%2 == 1 {
			s = status.Critical
		}
		e.result(t, key, s)
	}
	e.result(t, key, status.Critical) // while flapping: held
	st := e.states[key]
	if !st.Flapping {
		t.Fatal("not flapping")
	}
	st.Notified = true // as if the CRITICAL had been sent before flapping started
	for i := 0; i < 25 && e.states[key].Flapping; i++ {
		e.result(t, key, status.OK)
	}
	last := n.sent[len(n.sent)-1]
	if last.To != status.OK || last.Message != "stopped flapping" {
		t.Fatalf("want a recovery when flapping stops, got %+v", last)
	}
	if e.states[key].Notified {
		t.Error("Notified should be cleared by the recovery")
	}
}

func TestFlapDetectionOff(t *testing.T) {
	e, _ := depsEngine(t)
	o := e.Model().ObjByKey["db01/postgres"]
	o.FlapDetection = false
	for i := 1; i <= 20; i++ {
		s := status.OK
		if i%2 == 1 {
			s = status.Critical
		}
		e.result(t, "db01/postgres", s)
	}
	if e.states["db01/postgres"].Flapping {
		t.Error("flap_detection: false")
	}
}
