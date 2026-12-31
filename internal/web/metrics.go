package web

import (
	"bufio"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/status"
)

// metrics serves GET /metrics in the Prometheus text format. It needs an
// API token (or a session) with the view permission, and shows only the
// environments its user may see, unless server.metrics.public is set.
func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	m := s.Engine.Model()
	if m != nil && !m.Cfg.Server.Metrics.On() {
		http.NotFound(w, r)
		return
	}
	if m != nil && m.Cfg.Server.Metrics.Public && bearer(r) == "" {
		s.writeMetrics(w, nil)
		return
	}
	s.authed(auth.ActView, func(w http.ResponseWriter, r *http.Request, u *auth.User) {
		s.writeMetrics(w, u)
	}).ServeHTTP(w, r)
}

// metricWriter writes one family at a time: HELP and TYPE, then samples.
type metricWriter struct {
	b    *bufio.Writer
	seen map[string]bool
}

func (mw *metricWriter) family(name, typ, help string) {
	if mw.seen[name] {
		return
	}
	mw.seen[name] = true
	fmt.Fprintf(mw.b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, typ)
}

func (mw *metricWriter) sample(name string, v float64, labels ...string) {
	mw.b.WriteString(name)
	if len(labels) > 0 {
		mw.b.WriteByte('{')
		for i := 0; i+1 < len(labels); i += 2 {
			if i > 0 {
				mw.b.WriteByte(',')
			}
			mw.b.WriteString(labels[i])
			mw.b.WriteString(`="`)
			mw.b.WriteString(escapeLabel(labels[i+1]))
			mw.b.WriteByte('"')
		}
		mw.b.WriteByte('}')
	}
	mw.b.WriteByte(' ')
	mw.b.WriteString(formatFloat(v))
	mw.b.WriteByte('\n')
}

func escapeLabel(s string) string {
	if !strings.ContainsAny(s, "\\\"\n") {
		return s
	}
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s)
}

func formatFloat(v float64) string {
	switch {
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	case math.IsNaN(v):
		return "NaN"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// threshold is a perfdata warn or crit given as a plain number ("80"), or
// as "80:" or "~:80"; ranges with two ends are left out.
func threshold(s string) (float64, bool) {
	s = strings.TrimPrefix(strings.TrimSuffix(s, ":"), "~:")
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

func (s *Server) writeMetrics(w http.ResponseWriter, u *auth.User) {
	now := time.Now()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	mw := &metricWriter{b: bufio.NewWriter(w), seen: map[string]bool{}}
	defer mw.b.Flush()

	// IANN itself.
	h := s.Engine.Health(now)
	cs := s.Engine.ConfigStatus()
	mw.family("iann_build_info", "gauge", "IANN's version.")
	mw.sample("iann_build_info", 1, "version", s.Version)
	mw.family("iann_start_time_seconds", "gauge", "When IANN started (Unix time).")
	mw.sample("iann_start_time_seconds", float64(cs.Started.Unix()))
	mw.family("iann_healthy", "gauge", "1 when IANN is healthy (as GET /api/health), else 0.")
	mw.sample("iann_healthy", b2f(h.OK))
	mw.family("iann_checks", "gauge", "Active checks scheduled by IANN.")
	mw.sample("iann_checks", float64(h.Checks))
	mw.family("iann_checks_overdue", "gauge", "Checks more than 3x their interval late.")
	mw.sample("iann_checks_overdue", float64(h.Overdue))
	mw.family("iann_scheduler_lag_seconds", "gauge", "How late the latest check is.")
	mw.sample("iann_scheduler_lag_seconds", h.MaxLagSeconds)
	mw.family("iann_queue_depth", "gauge", "Checks waiting for a worker.")
	mw.sample("iann_queue_depth", float64(h.QueueDepth))
	mw.family("iann_queue_capacity", "gauge", "Size of the work queue.")
	mw.sample("iann_queue_capacity", float64(h.QueueCapacity))
	mw.family("iann_workers", "gauge", "Workers (server.workers).")
	mw.sample("iann_workers", float64(h.Workers))
	mw.family("iann_workers_busy", "gauge", "Workers running a check now.")
	mw.sample("iann_workers_busy", float64(h.WorkersBusy))
	mw.family("iann_notifications_total", "counter", "Notification deliveries by channel (email, webhook NAME) and result (sent, failed).")
	if s.Notifier != nil {
		d := s.Notifier.Deliveries()
		chans := make([]string, 0, len(d))
		for c := range d {
			chans = append(chans, c)
		}
		sort.Strings(chans)
		for _, c := range chans {
			mw.sample("iann_notifications_total", float64(d[c][0]), "channel", c, "result", "sent")
			mw.sample("iann_notifications_total", float64(d[c][1]), "channel", c, "result", "failed")
		}
	}
	ok, failed := s.Engine.Reloads()
	mw.family("iann_checks_run_total", "counter", "Check results processed since IANN started (active and passive).")
	mw.sample("iann_checks_run_total", float64(s.Engine.ChecksRun()))
	mw.family("iann_config_reloads_total", "counter", "Configuration loads by result (ok, failed).")
	mw.sample("iann_config_reloads_total", float64(ok), "result", "ok")
	mw.sample("iann_config_reloads_total", float64(failed), "result", "failed")
	mw.family("iann_config_errors", "gauge", "Errors in the configuration on disk (IANN runs the last good one).")
	mw.sample("iann_config_errors", float64(cs.Errors))
	mw.family("iann_ssh_connections", "gauge", "Open (pooled) SSH connections.")
	conns := 0
	if s.SSH != nil {
		conns = s.SSH.Connections()
	}
	mw.sample("iann_ssh_connections", float64(conns))

	// Checks, sorted so the output is stable.
	snap := s.Engine.Snapshot(0)
	keys := make([]string, 0, len(snap.States))
	for k, st := range snap.States {
		if u == nil || u.CanSeeEnv(st.Environment) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	type family struct{ name, typ, help string }
	fams := []family{
		{"iann_check_state", "gauge", "Check state: 0 OK, 1 WARNING, 2 CRITICAL, 3 UNKNOWN (pending checks are left out)."},
		{"iann_check_hard", "gauge", "1 when the state is HARD, 0 while SOFT."},
		{"iann_check_acknowledged", "gauge", "1 when the problem is acknowledged."},
		{"iann_check_in_downtime", "gauge", "1 during a downtime."},
		{"iann_check_flapping", "gauge", "1 while flapping."},
		{"iann_check_unreachable", "gauge", "1 when unreachable (parents down) or a dependency is down."},
		{"iann_check_duration_seconds", "gauge", "How long the last run took."},
		{"iann_check_last_run_timestamp_seconds", "gauge", "When the check last ran (Unix time)."},
	}
	labels := func(st engine.State) []string {
		host, svc := st.Host, st.Name
		if st.Kind == "host" {
			host, svc = st.Name, ""
		}
		return []string{"key", st.Key, "host", host, "service", svc, "env", st.Environment, "kind", st.Kind}
	}
	for _, f := range fams {
		mw.family(f.name, f.typ, f.help)
		for _, k := range keys {
			st := snap.States[k]
			if st.Status == status.Pending {
				continue
			}
			var v float64
			switch f.name {
			case "iann_check_state":
				v = float64(st.Status)
			case "iann_check_hard":
				v = b2f(st.StateType == "HARD")
			case "iann_check_acknowledged":
				v = b2f(st.Acked)
			case "iann_check_in_downtime":
				v = b2f(st.Downtime != "")
			case "iann_check_flapping":
				v = b2f(st.Flapping)
			case "iann_check_unreachable":
				v = b2f(st.Unreachable || st.DependencyDown)
			case "iann_check_duration_seconds":
				v = st.DurationMs / 1000
			case "iann_check_last_run_timestamp_seconds":
				if st.LastCheck.IsZero() {
					continue
				}
				v = float64(st.LastCheck.UnixMilli()) / 1000
			}
			mw.sample(f.name, v, labels(st)...)
		}
	}

	// Perfdata: one series per value, with its thresholds and bounds as
	// series of their own.
	perf := []family{
		{"iann_perfdata", "gauge", "Performance data reported by a check, in its own unit (uom)."},
		{"iann_perfdata_warn", "gauge", "The value's warning threshold, when it is a single number."},
		{"iann_perfdata_crit", "gauge", "The value's critical threshold, when it is a single number."},
		{"iann_perfdata_min", "gauge", "The value's minimum."},
		{"iann_perfdata_max", "gauge", "The value's maximum."},
	}
	for _, f := range perf {
		mw.family(f.name, f.typ, f.help)
		for _, k := range keys {
			st := snap.States[k]
			l := slices.Clip(labels(st)[:8]) // key, host, service, env
			seen := map[string]bool{}
			for _, p := range st.Perf {
				if seen[p.Label] {
					continue // the first value of a repeated label
				}
				seen[p.Label] = true
				var v float64
				var have bool
				switch f.name {
				case "iann_perfdata":
					v, have = p.Value, true
				case "iann_perfdata_warn":
					v, have = threshold(p.Warn)
				case "iann_perfdata_crit":
					v, have = threshold(p.Crit)
				case "iann_perfdata_min":
					if p.Min != nil {
						v, have = *p.Min, true
					}
				case "iann_perfdata_max":
					if p.Max != nil {
						v, have = *p.Max, true
					}
				}
				if have {
					mw.sample(f.name, v, append(l, "label", p.Label, "uom", p.UOM)...)
				}
			}
		}
	}
}
