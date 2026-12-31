package engine

import (
	"errors"
	"fmt"
	"time"

	"github.com/iann/iann/internal/status"
)

// ErrNotPassive is returned when a result is submitted to a check that IANN
// runs itself.
var ErrNotPassive = errors.New("not a passive service")

// ErrUnknownObject is returned when a result names no known check.
var ErrUnknownObject = errors.New("unknown service")

// Submit applies a result submitted for a passive service (POST
// /api/v1/results, iann submit, a ping URL).
func (e *Engine) Submit(key string, r status.Result) error {
	m := e.Model()
	if m == nil {
		return errors.New("no configuration loaded")
	}
	o := m.ObjByKey[key]
	if o == nil {
		return fmt.Errorf("%w %q", ErrUnknownObject, key)
	}
	if !o.Passive || o.Cluster != "" || o.Internal != "" {
		return fmt.Errorf("%w: IANN runs %s itself (add 'passive: true' to the service to submit its results)", ErrNotPassive, key)
	}
	if r.RanOn == "" {
		r.RanOn = "submitted"
	}
	r.ExitCode = int(r.Status)
	e.process(o, r)
	return nil
}

// checkFreshness gives a passive service with freshness a CRITICAL result
// when nothing was submitted for that long. Its clock starts at the last
// result, or when IANN started, so a restart doesn't make everything
// stale at once. One stale result per freshness period.
func (e *Engine) checkFreshness(now time.Time) {
	m := e.Model()
	if m == nil {
		return
	}
	type stale struct {
		key  string
		last time.Time
	}
	var due []stale
	e.mu.RLock()
	for _, o := range m.Objects {
		if !o.Passive || o.Freshness <= 0 || o.Cluster != "" {
			continue
		}
		st := e.states[o.Key]
		if st == nil {
			continue
		}
		last := st.LastCheck
		if last.Before(e.started) {
			last = e.started
		}
		if now.Sub(last) >= o.Freshness {
			due = append(due, stale{o.Key, st.LastCheck})
		}
	}
	e.mu.RUnlock()
	for _, d := range due {
		o := m.ObjByKey[d.key]
		msg := fmt.Sprintf("no result received for %s (freshness %s)", sinceLast(now, d.last, o.Freshness), o.Freshness)
		e.process(o, status.Result{Status: status.Critical, Output: msg, ExitCode: int(status.Critical), ErrorKind: status.ErrStale, RanOn: "iann (freshness)",
			Hint: "Results stopped arriving: check that the job runs, and that it can reach IANN with its token (POST /api/v1/results, iann submit or its ping URL)."})
	}
}

// sinceLast is how long since last, or "at least" the freshness when there
// was never a result.
func sinceLast(now, last time.Time, freshness time.Duration) string {
	if last.IsZero() {
		return "at least " + freshness.String()
	}
	return now.Sub(last).Round(time.Second).String()
}
