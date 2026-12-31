package config

import (
	"os"
	"strings"
	"time"
)

// PassiveCommand is the command name of a passive service, and
// PassiveRunOn its run_on: results are submitted, nothing runs.
const (
	PassiveCommand = "passive"
	PassiveRunOn   = "passive"
)

// SelfCheckKey is the key of the built-in service that checks IANN itself.
const SelfCheckKey = "iann-health"

// selfCheck adds the iann-health service, unless server.self_check is false.
func (r *resolver) selfCheck() {
	s := &r.cfg.Server
	if hb := s.Heartbeat; hb != nil {
		switch {
		case hb.URL == "" && hb.URLEnv == "":
			r.errf(s.Src, "server.heartbeat", "add 'url_env: IANN_HEARTBEAT_URL' (or url:)", "heartbeat has no url")
		case hb.URL != "" && hb.URLEnv != "":
			r.errf(s.Src, "server.heartbeat", "", "use url or url_env, not both")
		case hb.URLEnv != "" && os.Getenv(hb.URLEnv) == "":
			r.warnf(s.Src, "server.heartbeat", "set it in IANN's environment", "environment variable %s is not set: no heartbeat is sent", hb.URLEnv)
		case hb.URL != "" && !strings.HasPrefix(hb.URL, "http://") && !strings.HasPrefix(hb.URL, "https://"):
			r.errf(s.Src, "server.heartbeat", "", "heartbeat url must start with http:// or https://")
		}
		if hb.Every == 0 {
			hb.Every = Duration(time.Minute)
		}
		if hb.Every.D() < 10*time.Second {
			r.errf(s.Src, "server.heartbeat", "", "heartbeat every %s is too often (at least 10s)", hb.Every.D())
		}
	}
	if s.HistoryRetention == 0 {
		s.HistoryRetention = Duration(400 * 24 * time.Hour)
	}
	if s.HistoryRetention.D() < 24*time.Hour {
		r.errf(s.Src, "server.history_retention", "e.g. 90d or 400d", "history_retention %s is too short (at least 1d)", s.HistoryRetention.D())
	}
	if s.SelfCheck != nil && !*s.SelfCheck {
		return
	}
	if prev, dup := r.m.ObjByKey[SelfCheckKey]; dup {
		r.warnf(prev.Src, "server.self_check", "rename yours, or set server.self_check: false", "%q is the name of IANN's own health check: yours replaces it", SelfCheckKey)
		return
	}
	cmd := &Command{Name: "iann", Builtin: "iann", Description: "IANN's own health"}
	o := &Object{Key: SelfCheckKey, Kind: "service", Name: SelfCheckKey, Environment: r.cfg.Defaults.Environment,
		Description: "IANN's own health: checks on time, work queue, notification delivery and state saving",
		CheckName:   "iann", CommandName: "iann", Command: cmd, Interval: 30 * time.Second, RetryInterval: 30 * time.Second,
		Timeout: 10 * time.Second, MaxAttempts: 2, RunOn: "iann (internal)", Internal: "self",
		Src: s.Src, Macros: map[string]string{}}
	r.m.ObjByKey[o.Key] = o
	r.m.Objects = append(r.m.Objects, o)
}
