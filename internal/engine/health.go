package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	neturl "net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/iann/iann/internal/status"
)

// Health is IANN's own state: whether it is checking on time, can save
// its state and can deliver notifications.
type Health struct {
	OK      bool     `json:"ok"`
	Live    bool     `json:"live"`              // the scheduler is running (for liveness probes)
	Reasons []string `json:"reasons,omitempty"` // why it is not OK

	Checks         int     `json:"checks"`
	Overdue        int     `json:"overdue"`          // checks later than 3× their interval
	MaxLagSeconds  float64 `json:"max_lag_seconds"`  // how late the latest check is
	QueueDepth     int     `json:"queue_depth"`      // checks waiting for a worker
	QueueCapacity  int     `json:"queue_capacity"`   //
	WorkersBusy    int     `json:"workers_busy"`     //
	Workers        int     `json:"workers"`          //
	SchedulerAgeMs int64   `json:"scheduler_age_ms"` // since the scheduler last ran
	SaveError      string  `json:"save_error,omitempty"`
	NotifyFailures int     `json:"notify_failures"` // deliveries that failed in a row
	NotifyError    string  `json:"notify_error,omitempty"`
	ConfigErrors   int     `json:"config_errors"` // the configuration on disk doesn't load; the last good one runs
}

// notifyFailureLimit is how many failed deliveries in a row make IANN unhealthy.
const notifyFailureLimit = 3

// Health reports IANN's own health.
func (e *Engine) Health(now time.Time) Health {
	h := Health{Workers: int(e.workers.Load()), WorkersBusy: int(e.busy.Load()), Reasons: []string{}}
	if t := e.lastTick.Load(); t > 0 {
		h.SchedulerAgeMs = now.Sub(time.Unix(0, t)).Milliseconds()
	}
	if e.work != nil {
		h.QueueDepth, h.QueueCapacity = len(e.work), cap(e.work)
	}
	e.mu.RLock()
	for k, st := range e.states {
		if e.model == nil {
			break
		}
		o := e.model.ObjByKey[k]
		if o == nil || st.Passive && o.Internal == "" {
			continue // Kubernetes results arrive with their cluster's collection
		}
		h.Checks++
		if st.NextCheck.IsZero() {
			continue
		}
		lag := now.Sub(st.NextCheck)
		if lag.Seconds() > h.MaxLagSeconds {
			h.MaxLagSeconds = lag.Seconds()
		}
		if lag > 3*o.Interval && lag > 30*time.Second {
			h.Overdue++
		}
	}
	h.SaveError = e.saveErr
	e.mu.RUnlock()
	if e.NotifyHealth != nil {
		h.NotifyFailures, h.NotifyError = e.NotifyHealth()
	}
	cs := e.ConfigStatus()
	if cs.Stale {
		h.ConfigErrors = cs.Errors
	}

	h.Live = e.lastTick.Load() > 0 && h.SchedulerAgeMs < 10_000
	if !h.Live {
		h.Reasons = append(h.Reasons, "the scheduler has stopped")
	}
	if h.Overdue > 0 {
		h.Reasons = append(h.Reasons, fmt.Sprintf("%d check(s) more than 3× their interval late; the latest by %s", h.Overdue, time.Duration(h.MaxLagSeconds*float64(time.Second)).Round(time.Second)))
	}
	if h.QueueCapacity > 0 && h.QueueDepth >= h.QueueCapacity && h.Overdue > 0 {
		h.Reasons = append(h.Reasons, fmt.Sprintf("the work queue is full (%d) and all %d workers are busy: raise server.workers", h.QueueCapacity, h.Workers))
	}
	if h.NotifyFailures >= notifyFailureLimit {
		h.Reasons = append(h.Reasons, fmt.Sprintf("the last %d notification attempts failed: %s", h.NotifyFailures, h.NotifyError))
	}
	if h.SaveError != "" {
		h.Reasons = append(h.Reasons, "saving the state failed: "+h.SaveError)
	}
	if h.ConfigErrors > 0 {
		h.Reasons = append(h.Reasons, fmt.Sprintf("the configuration has %d error(s); IANN runs the last good one", h.ConfigErrors))
	}
	h.OK = len(h.Reasons) == 0
	return h
}

// selfResult is the result of the built-in iann-health service.
func (e *Engine) selfResult() status.Result {
	start := time.Now()
	h := e.Health(start)
	r := status.Result{Status: status.OK, RanOn: "iann (internal)", Command: "iann health"}
	var crit, warn []string
	if h.Overdue > 0 || !h.Live {
		crit = append(crit, fmt.Sprintf("%d check(s) overdue", h.Overdue))
	}
	if h.NotifyFailures >= notifyFailureLimit {
		crit = append(crit, fmt.Sprintf("%d notification(s) failed in a row: %s", h.NotifyFailures, h.NotifyError))
	}
	if h.SaveError != "" {
		crit = append(crit, "state not saved: "+h.SaveError)
	}
	if h.ConfigErrors > 0 {
		warn = append(warn, fmt.Sprintf("configuration has %d error(s)", h.ConfigErrors))
	}
	if h.QueueCapacity > 0 && h.QueueDepth*10 >= h.QueueCapacity*9 {
		warn = append(warn, fmt.Sprintf("work queue %d/%d", h.QueueDepth, h.QueueCapacity))
	}
	summary := fmt.Sprintf("%d checks, %d overdue, queue %d/%d, %d/%d workers busy, notifications failing in a row: %d", h.Checks, h.Overdue, h.QueueDepth, h.QueueCapacity, h.WorkersBusy, h.Workers, h.NotifyFailures)
	switch {
	case len(crit) > 0:
		r.Status, r.Output = status.Critical, "IANN CRITICAL - "+strings.Join(append(crit, warn...), "; ")
		r.Hint = "See Documentation → Monitoring IANN itself"
	case len(warn) > 0:
		r.Status, r.Output = status.Warning, "IANN WARNING - "+strings.Join(warn, "; ")
	default:
		r.Output = "IANN OK - " + summary
	}
	r.ExitCode = int(r.Status)
	r.Perfdata = fmt.Sprintf("checks=%d overdue=%d;;1 lag=%.1fs queue=%d;;;0;%d busy=%d;;;0;%d notify_failures=%d;;%d", h.Checks, h.Overdue, h.MaxLagSeconds, h.QueueDepth, h.QueueCapacity, h.WorkersBusy, h.Workers, h.NotifyFailures, notifyFailureLimit)
	r.Duration = time.Since(start)
	return r
}

// counter is an int the scheduler and workers update without the lock.
type counter = atomic.Int64

// heartbeat pings server.heartbeat while IANN is healthy. It logs when
// pinging starts failing, and when it works again, not every attempt.
func (e *Engine) heartbeat(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	client := &http.Client{Timeout: 10 * time.Second}
	var last time.Time
	failing, held := false, false
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		m := e.Model()
		if m == nil || m.Cfg.Server.Heartbeat == nil {
			continue
		}
		hb := m.Cfg.Server.Heartbeat
		url := hb.URL
		if hb.URLEnv != "" {
			url = os.Getenv(hb.URLEnv)
		}
		now := time.Now()
		// Half a tick of slack, so "every: 10s" on a 5s ticker means 10s, not 15s.
		if url == "" || now.Sub(last) < hb.Every.D()-2500*time.Millisecond {
			continue
		}
		last = now
		if h := e.Health(now); !h.OK {
			if !held {
				e.AddEvent(Event{Type: "system", Message: "heartbeat held back while IANN is unhealthy: " + strings.Join(h.Reasons, "; ")})
				held = true
			}
			continue
		}
		if held {
			e.AddEvent(Event{Type: "system", Message: "heartbeat resumed: IANN is healthy again"})
			held = false
		}
		err := ping(ctx, client, url)
		switch {
		case err != nil && !failing:
			e.AddEvent(Event{Type: "system", Message: "heartbeat failed: " + err.Error()})
			failing = true
		case err == nil && failing:
			e.AddEvent(Event{Type: "system", Message: "heartbeat works again"})
			failing = false
		}
	}
}

func ping(ctx context.Context, c *http.Client, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("bad url")
	}
	resp, err := c.Do(req)
	if err != nil {
		// The URL often holds a secret: don't log it.
		var ue *neturl.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

// Reloads reports how many configuration loads worked and failed since start.
func (e *Engine) Reloads() (ok, failed int64) { return e.reloadsOK.Load(), e.reloadsFailed.Load() }
