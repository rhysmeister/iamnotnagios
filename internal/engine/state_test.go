package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/history"
	"github.com/iann/iann/internal/status"
)

// state.json is versioned (internal/datadir), and an unversioned one from an
// older IANN is still read.
func TestStateSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	withData := func() *Engine {
		e, _, _, _ := testEngine()
		e.DataDir = dir
		h, err := history.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		e.History = h
		t.Cleanup(func() { h.Close() })
		return e
	}
	e := withData()
	key := "web01/disk"
	e.process(&config.Object{Key: key, Kind: "service", Name: "disk", Host: "web01", MaxAttempts: 1, Interval: time.Minute}, status.Result{Status: status.Critical, Output: "disk full"})
	e.Save()
	b, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if strings.Contains(string(b), `"events"`) {
		t.Error("state.json still holds events")
	}

	e2 := withData()
	e2.loadState()
	if st := e2.states[key]; st.Status != status.Critical || st.Output != "disk full" || len(e2.events) != 1 || e2.events[0].ID != 1 {
		t.Fatalf("state = %+v, events = %+v", st, e2.events)
	}

	// An unversioned state.json from an older IANN, with events: New moves
	// them to the history, before the startup events (which keep the ids
	// after them), and a second start does not copy them again.
	legacy := `{"states":{"web01/disk":{"key":"web01/disk","status":"WARNING","state_type":"HARD"}},"events":[{"id":6,"time":"2026-11-02T10:00:00Z","type":"state","key":"web01/disk","from":"OK","to":"WARNING"},{"id":7,"time":"2026-11-02T10:05:00Z","type":"ack","key":"web01/disk"}],"next_id":7}`
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	start := func() *Engine {
		e := New("", dir, nil)
		t.Cleanup(func() { e.History.Close() })
		e.states[key] = &State{Key: key}
		e.AddEvent(Event{Type: "config", Message: "configuration loaded"}) // Reload runs before Start
		e.loadState()
		return e
	}
	e3 := start()
	if st := e3.states[key]; st.Status != status.Warning || len(e3.events) != 3 || e3.events[2].ID != 8 || e3.events[0].ID != 6 {
		t.Fatalf("legacy state = %+v, events %+v", st, e3.events)
	}
	if days := e3.History.Days(history.Events); len(days) != 2 || days[0] != "2026-11-02" {
		t.Errorf("history days: %v", days)
	}
	e3.History.Close()
	e4 := start() // state.json was not saved: still the old one
	if got := e4.QueryEvents(EventQuery{}); len(got) != 4 || got[3].ID != 9 {
		t.Errorf("events after a second start: %+v", got)
	}
}
