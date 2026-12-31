package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/iann/iann/internal/status"
)

// state.json is versioned (internal/datadir), and an unversioned one from an
// older IANN is still read.
func TestStateSaveAndLoad(t *testing.T) {
	e, _, _, svc := testEngine()
	e.DataDir = t.TempDir()
	e.process(svc, status.Result{Status: status.Critical, Output: "disk full"})
	e.Save()

	e2, _, _, _ := testEngine()
	e2.DataDir = e.DataDir
	e2.loadState()
	if st := e2.states[svc.Key]; st.Status != status.Critical || st.Output != "disk full" || len(e2.events) != 1 {
		t.Fatalf("state = %+v, events = %d", st, len(e2.events))
	}

	legacy := `{"states":{"web01/disk":{"key":"web01/disk","status":"WARNING","state_type":"HARD"}},"events":[],"next_id":3}`
	if err := os.WriteFile(filepath.Join(e.DataDir, "state.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	e3, _, _, _ := testEngine()
	e3.DataDir = e.DataDir
	e3.loadState()
	if st := e3.states[svc.Key]; st.Status != status.Warning || e3.nextEventID != 3 {
		t.Fatalf("legacy state = %+v, next id %d", st, e3.nextEventID)
	}
}
