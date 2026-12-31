package engine

import (
	"fmt"
	"testing"
	"time"

	"github.com/iann/iann/internal/history"
	"github.com/iann/iann/internal/status"
)

func TestTimelines(t *testing.T) {
	e, _, _, _ := testEngine()
	h, err := history.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	e.History = h
	now := time.Now().Truncate(time.Second)
	at := func(m int) time.Time { return now.Add(time.Duration(m-600) * time.Minute) } // minute m of the last 10 hours
	ev := func(m int, typ string, from, to status.Status) {
		e.AddEvent(Event{Time: at(m), Type: "state", StateType: typ, Key: "web01/disk", From: from, To: to})
	}
	ev(-30, "HARD", status.OK, status.Warning) // before the range: ignored
	ev(-20, "HARD", status.Warning, status.OK)
	ev(100, "SOFT", status.OK, status.Critical) // SOFT: still OK
	ev(103, "HARD", status.OK, status.Critical)
	ev(200, "HARD", status.Critical, status.OK)
	ev(300, "SOFT", status.OK, status.Warning)
	ev(301, "HARD", status.Warning, status.OK) // a SOFT problem recovered: no change
	ev(400, "HARD", status.OK, status.Critical)
	e.appendHistory(history.Downtime, at(380), DowntimeMark{Time: at(380), Key: "web01/disk", In: true})
	e.appendHistory(history.Downtime, at(450), DowntimeMark{Time: at(450), Key: "web01/disk", In: false})
	e.states["web01/disk"].Status = status.Critical

	got := e.Timelines([]string{"web01/disk", "web01"}, at(0), at(600))
	want := []string{
		"0-103 OK", "103-200 CRITICAL", "200-380 OK", "380-400 OK downtime", "400-450 CRITICAL downtime", "450-600 CRITICAL",
	}
	var segs []string
	for _, s := range got["web01/disk"] {
		d := ""
		if s.Downtime {
			d = " downtime"
		}
		segs = append(segs, fmt.Sprintf("%d-%d %s%s", int(s.From.Sub(at(0)).Minutes()), int(s.To.Sub(at(0)).Minutes()), s.Status, d))
	}
	if fmt.Sprint(segs) != fmt.Sprint(want) {
		t.Errorf("timeline\n got %v\nwant %v", segs, want)
	}
	// No events: the current state throughout.
	if h := got["web01"]; len(h) != 1 || h[0].Status != status.OK || !h[0].From.Equal(at(0)) {
		t.Errorf("host timeline: %+v", h)
	}
	// Before the first event in the history: no data.
	early := e.Timelines([]string{"web01/disk"}, at(-100), at(0))["web01/disk"]
	if len(early) != 3 || early[0].Status != status.Pending || !early[0].To.Equal(at(-30)) || early[1].Status != status.Warning || early[2].Status != status.OK {
		t.Errorf("before the history: %+v", early)
	}
	// A range in the past starts from the state the next change came from.
	past := e.Timelines([]string{"web01/disk"}, at(150), at(250))["web01/disk"]
	if len(past) != 2 || past[0].Status != status.Critical || past[1].Status != status.OK {
		t.Errorf("past range: %+v", past)
	}
}
