package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/iann/iann/internal/status"
)

// Checks started together (IANN starting) spread over their interval from
// the second round, instead of staying in step.
func TestSecondRoundSpreads(t *testing.T) {
	e, _, _, svc := testEngine()
	svc.Interval = time.Minute
	var offsets []time.Duration
	for i := 0; i < 200; i++ {
		st := e.states[svc.Key]
		st.spreadNext = true
		e.process(svc, status.Result{Status: status.OK})
		offsets = append(offsets, time.Until(e.states[svc.Key].NextCheck))
		if e.states[svc.Key].spreadNext {
			t.Fatal("spreadNext not cleared")
		}
	}
	lo, hi := time.Hour, time.Duration(0)
	for _, d := range offsets {
		lo, hi = min(lo, d), max(hi, d)
	}
	if lo < 5*time.Second || hi > time.Minute+time.Second || hi-lo < 30*time.Second {
		t.Errorf("second round between %v and %v: not spread over the interval", lo, hi)
	}
	// Afterwards: the interval plus a little jitter.
	e.process(svc, status.Result{Status: status.OK})
	if d := time.Until(e.states[svc.Key].NextCheck); d < 59*time.Second || d > 64*time.Second {
		t.Errorf("third round in %v", d)
	}
}

// state.json keeps only the last savedHistory results of each check.
func TestSavedHistoryTrimmed(t *testing.T) {
	e, _, _, svc := testEngine()
	e.DataDir = t.TempDir()
	for i := 0; i < maxHistory+10; i++ {
		e.process(svc, status.Result{Status: status.OK})
	}
	if n := len(e.states[svc.Key].History); n != maxHistory {
		t.Fatalf("in memory: %d", n)
	}
	e.Save()
	b, _ := os.ReadFile(filepath.Join(e.DataDir, "state.json"))
	var env struct {
		Data persisted `json:"data"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		t.Fatal(err)
	}
	if n := len(env.Data.States[svc.Key].History); n != savedHistory {
		t.Errorf("saved %d results", n)
	}
	if n := len(e.states[svc.Key].History); n != maxHistory {
		t.Errorf("saving trimmed the live history to %d", n)
	}
}
