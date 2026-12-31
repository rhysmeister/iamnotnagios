package web

import (
	"time"

	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/status"
)

// liveState is what the update stream sends for a state that changed: only
// the fields a check result, an ack, a comment or a downtime can change.
// The rest come from the configuration and change only on a reload, which
// the stream announces so the UI loads a new snapshot. The UI keeps the
// static fields of the state it has and takes every other field from the
// liveState: a field left out (empty) is empty, so a cleared ack is cleared.
// The state and the numbers the UI prints are always sent.
type liveState struct {
	Key  string `json:"key"`
	Live bool   `json:"live"` // always true: keep the static fields, replace the rest

	Status          status.Status `json:"status"`
	StateType       string        `json:"state_type"`
	Attempt         int           `json:"attempt"`
	LastCheck       *time.Time    `json:"last_check,omitempty"`
	NextCheck       *time.Time    `json:"next_check,omitempty"`
	LastStateChange *time.Time    `json:"last_state_change,omitempty"`
	LastHardChange  *time.Time    `json:"last_hard_change,omitempty"`
	Output          string        `json:"output"`
	LongOutput      string        `json:"long_output,omitempty"`
	Perfdata        string        `json:"perfdata,omitempty"`
	Perf            []status.Perf `json:"perf,omitempty"`
	Stderr          string        `json:"stderr,omitempty"`
	ExitCode        int           `json:"exit_code"`
	DurationMs      float64       `json:"duration_ms"`
	ErrorKind       string        `json:"error_kind,omitempty"`
	Hint            string        `json:"hint,omitempty"`
	RanOn           string        `json:"ran_on,omitempty"`
	Command         string        `json:"command_line,omitempty"`

	Acked        bool             `json:"acked,omitempty"`
	AckBy        string           `json:"ack_by,omitempty"`
	AckComment   string           `json:"ack_comment,omitempty"`
	AckTime      *time.Time       `json:"ack_time,omitempty"`
	AckExpires   *time.Time       `json:"ack_expires,omitempty"`
	AckNotSticky bool             `json:"ack_not_sticky,omitempty"`
	Comments     []engine.Comment `json:"comments,omitempty"`

	Running         bool       `json:"running,omitempty"`
	HostDown        bool       `json:"host_down,omitempty"`
	Downtime        string     `json:"downtime,omitempty"`
	DowntimeComment string     `json:"downtime_comment,omitempty"`
	DowntimeEnd     *time.Time `json:"downtime_end,omitempty"`
	Notified        bool       `json:"notified,omitempty"`
	NotifiedAt      *time.Time `json:"notified_at,omitempty"`
	Held            string     `json:"held,omitempty"`
	Flapping        bool       `json:"flapping,omitempty"`
	FlapPercent     float64    `json:"flap_percent"`
	FlapNotified    bool       `json:"flap_notified,omitempty"`
	Unreachable     bool       `json:"unreachable,omitempty"`
	DependencyDown  bool       `json:"dependency_down,omitempty"`
	BlockedBy       string     `json:"blocked_by,omitempty"`
}

// staticStateFields are the State fields the stream leaves out: they come
// from the configuration (or are the history, loaded per object). The UI
// has the same list (STATIC_STATE_FIELDS in app.js; a test checks).
var staticStateFields = []string{"kind", "name", "host", "environment", "groups", "description", "notes", "notes_url",
	"check", "command", "run_on", "interval", "src", "profile", "max_attempts", "history", "cluster", "namespace",
	"k8s_kind", "passive", "freshness", "depends_on"}

func tp(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	t = t.Round(time.Millisecond) // enough for the UI, and shorter
	return &t
}

func toLive(s engine.State) liveState {
	return liveState{Key: s.Key, Live: true,
		Status: s.Status, StateType: s.StateType, Attempt: s.Attempt,
		LastCheck: tp(s.LastCheck), NextCheck: tp(s.NextCheck), LastStateChange: tp(s.LastStateChange), LastHardChange: tp(s.LastHardChange),
		Output: s.Output, LongOutput: s.LongOutput, Perfdata: s.Perfdata, Perf: s.Perf, Stderr: s.Stderr, ExitCode: s.ExitCode,
		DurationMs: s.DurationMs, ErrorKind: s.ErrorKind, Hint: s.Hint, RanOn: s.RanOn, Command: s.Command,
		Acked: s.Acked, AckBy: s.AckBy, AckComment: s.AckComment, AckTime: tp(s.AckTime), AckExpires: tp(s.AckExpires),
		AckNotSticky: s.AckNotSticky, Comments: s.Comments,
		Running: s.Running, HostDown: s.HostDown, Downtime: s.Downtime, DowntimeComment: s.DowntimeComment, DowntimeEnd: tp(s.DowntimeEnd),
		Notified: s.Notified, NotifiedAt: tp(s.NotifiedAt), Held: s.Held, Flapping: s.Flapping, FlapPercent: s.FlapPercent,
		FlapNotified: s.FlapNotified, Unreachable: s.Unreachable, DependencyDown: s.DependencyDown, BlockedBy: s.BlockedBy}
}
