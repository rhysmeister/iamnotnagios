package engine

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/iann/iann/internal/history"
	"github.com/iann/iann/internal/status"
)

// Segment is a stretch of time an object spent in one HARD state, in or out
// of downtime. PENDING means IANN has no result for that time.
type Segment struct {
	From     time.Time     `json:"from"`
	To       time.Time     `json:"to"`
	Status   status.Status `json:"status"`
	Downtime bool          `json:"downtime,omitempty"`
}

type change struct {
	t    time.Time
	st   *status.Status
	down *bool
}

// Timelines rebuilds the HARD-state timeline of each key over [from, to]
// from the history: one pass over the events and downtime marks since from.
//
// The state at from is the state the first change after it came from (a
// HARD event's From is the previous HARD state); with no change since, it is
// the current HARD state. SOFT states count as the HARD state before them.
func (e *Engine) Timelines(keys []string, from, to time.Time) map[string][]Segment {
	now := time.Now()
	if to.After(now) {
		to = now
	}
	want := map[string]bool{}
	for _, k := range keys {
		want[k] = true
	}
	initial := map[string]status.Status{}
	initialDown := map[string]bool{}
	changes := map[string][]change{}

	// Newest first: the last value written for a key is its earliest.
	_ = e.History.Scan(history.Events, from, time.Time{}, true, func(l []byte) bool {
		var ev Event
		if json.Unmarshal(l, &ev) != nil || ev.Type != "state" || !want[ev.Key] {
			return true
		}
		if ev.Time.Before(from) {
			return true // same day, earlier
		}
		if ev.StateType == "SOFT" {
			if ev.From == status.OK || ev.From == status.Pending {
				initial[ev.Key] = ev.From // a SOFT problem starts from OK (or nothing)
			}
			return true
		}
		initial[ev.Key] = ev.From
		if !ev.Time.After(to) {
			s := ev.To
			changes[ev.Key] = append(changes[ev.Key], change{t: ev.Time, st: &s})
		}
		return true
	})
	_ = e.History.Scan(history.Downtime, from, time.Time{}, true, func(l []byte) bool {
		var m DowntimeMark
		if json.Unmarshal(l, &m) != nil || !want[m.Key] || m.Time.Before(from) {
			return true
		}
		initialDown[m.Key] = !m.In
		if !m.Time.After(to) {
			in := m.In
			changes[m.Key] = append(changes[m.Key], change{t: m.Time, down: &in})
		}
		return true
	})

	// Before the history's first event IANN knows nothing: PENDING.
	start := from
	if days := e.History.Days(history.Events); len(days) > 0 {
		d, _ := time.Parse("2006-01-02", days[0])
		var first time.Time // the earliest in the oldest file: a migration appends out of order
		_ = e.History.Scan(history.Events, d, d, false, func(l []byte) bool {
			var ev Event
			if json.Unmarshal(l, &ev) == nil && (first.IsZero() || ev.Time.Before(first)) {
				first = ev.Time
			}
			return true
		})
		if first.After(from) {
			start = first
		}
	}

	e.mu.RLock()
	out := map[string][]Segment{}
	for _, k := range keys {
		st, ok := initial[k]
		cur := e.states[k]
		if !ok {
			st = status.Pending
			if cur != nil {
				st = cur.Status
				if cur.StateType == "SOFT" {
					st = e.lastHardStatusLocked(k)
				}
			}
		}
		down, ok := initialDown[k]
		if !ok && cur != nil {
			down = cur.Downtime != ""
		}
		cs := changes[k]
		sort.SliceStable(cs, func(i, j int) bool { return cs[i].t.Before(cs[j].t) })
		var segs []Segment
		if start.After(from) {
			end := start
			if to.Before(end) {
				end = to
			}
			segs = append(segs, Segment{From: from, To: end, Status: status.Pending})
			if !to.After(start) {
				out[k] = segs
				continue
			}
		}
		seg := Segment{From: start, Status: st, Downtime: down}
		for _, c := range cs {
			next := seg
			if c.st != nil {
				next.Status = *c.st
			}
			if c.down != nil {
				next.Downtime = *c.down
			}
			if next.Status == seg.Status && next.Downtime == seg.Downtime {
				continue
			}
			if c.t.Before(start) {
				seg.Status, seg.Downtime = next.Status, next.Downtime
				continue
			}
			if c.t.After(seg.From) {
				seg.To = c.t
				segs = append(segs, seg)
			}
			next.From = c.t
			seg = next
		}
		if to.After(seg.From) {
			seg.To = to
			segs = append(segs, seg)
		}
		out[k] = segs
	}
	e.mu.RUnlock()
	return out
}
