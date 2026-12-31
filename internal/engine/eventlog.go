package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/iann/iann/internal/history"
	"github.com/iann/iann/internal/status"
)

// EventQuery selects events from the history. Zero fields match everything.
type EventQuery struct {
	Limit      int       // default 500, at most 5000
	Before     int64     // only events with a smaller ID (the next page)
	Key        string    // the object, or every object on a host
	Type       string    // state, notification, ack, comment, downtime, flapping, config, ssh, system
	Problems   bool      // state changes to a problem
	Suppressed bool      // HARD state changes that were not notified
	Text       string    // anywhere in the event, case ignored
	Since      time.Time //
	Until      time.Time //
	Visible    func(Event) bool
}

func (q EventQuery) match(ev Event, raw []byte) bool {
	switch {
	case q.Before > 0 && ev.ID >= q.Before:
		return false
	case q.Key != "" && ev.Key != q.Key && ev.Host != q.Key:
		return false
	case q.Type != "" && ev.Type != q.Type:
		return false
	case q.Problems && (ev.Type != "state" || ev.To == status.OK):
		return false
	case q.Suppressed && ev.Suppressed == "":
		return false
	case !q.Since.IsZero() && ev.Time.Before(q.Since):
		return false
	case !q.Until.IsZero() && ev.Time.After(q.Until):
		return false
	case q.Text != "" && !strings.Contains(strings.ToLower(string(raw)), strings.ToLower(q.Text)):
		return false
	case q.Visible != nil && !q.Visible(ev):
		return false
	}
	return true
}

// QueryEvents reads events from the history, newest first, and returns
// them oldest first. With no history, it reads the in-memory log.
func (e *Engine) QueryEvents(q EventQuery) []Event {
	if q.Limit <= 0 {
		q.Limit = 500
	}
	q.Limit = min(q.Limit, 5000)
	var out []Event
	if e.History == nil {
		e.mu.RLock()
		for i := len(e.events) - 1; i >= 0 && len(out) < q.Limit; i-- {
			b, _ := json.Marshal(e.events[i])
			if q.match(e.events[i], b) {
				out = append(out, e.events[i])
			}
		}
		e.mu.RUnlock()
	} else {
		_ = e.History.Scan(history.Events, q.Since, q.Until, true, func(l []byte) bool {
			var ev Event
			if json.Unmarshal(l, &ev) == nil && q.match(ev, l) {
				out = append(out, ev)
			}
			return len(out) < q.Limit
		})
	}
	slices.SortStableFunc(out, func(a, b Event) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// pruner deletes history older than server.history_retention, at start
// and every six hours.
func (e *Engine) pruner(ctx context.Context) {
	prune := func() {
		m := e.Model()
		if m == nil || e.History == nil {
			return
		}
		if n := e.History.Prune(m.Cfg.Server.HistoryRetention.D(), time.Now()); n > 0 {
			e.AddEvent(Event{Type: "system", Message: fmt.Sprintf("history: deleted %d file(s) older than %s", n, m.Cfg.Server.HistoryRetention.D())})
		}
	}
	prune()
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			prune()
		}
	}
}
