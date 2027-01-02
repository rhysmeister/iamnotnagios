package notify

import (
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/status"
)

// RouteKinds are the kinds of notification a check can send, in the words
// subscriptions use for them in states:.
var RouteKinds = []string{"WARNING", "CRITICAL", "UNKNOWN", "RECOVERY", "ACK", "DOWNTIME"}

// Route is a subscription that would be told about a check: for which
// kinds of notification, who it reaches and when.
type Route struct {
	Subscription string               `json:"subscription"`
	User         string               `json:"user,omitempty"` // a user's own subscription (from the UI)
	Kinds        []string             `json:"kinds"`          // of RouteKinds
	To           []string             `json:"to,omitempty"`
	Webhooks     []string             `json:"webhooks,omitempty"`
	Rollup       config.Duration      `json:"rollup"`
	Renotify     config.Duration      `json:"renotify"`
	Period       string               `json:"period,omitempty"`
	PeriodOpen   bool                 `json:"period_open"` // the period allows sending now (true without one)
	CatchUp      bool                 `json:"catch_up,omitempty"`
	Escalate     []*config.Escalation `json:"escalate,omitempty"`
	Src          config.Source        `json:"src"`
}

// routeEvent is a made-up event of one kind, as Matches sees it.
func routeEvent(kind string, st engine.State) engine.Event {
	ev := engine.Event{Type: "state", StateType: "HARD", Key: st.Key, Kind: st.Kind, Host: st.Host, Name: st.Name, Env: st.Environment, From: status.OK}
	switch kind {
	case "WARNING":
		ev.To = status.Warning
	case "CRITICAL":
		ev.To = status.Critical
	case "UNKNOWN":
		ev.To = status.Unknown
	case "RECOVERY":
		ev.From, ev.To = status.Critical, status.OK
	case "ACK":
		ev.Type, ev.From, ev.To = "ack", status.Critical, status.Critical
	case "DOWNTIME":
		ev.Type, ev.To = engine.EventDowntimeStart, st.Status
	}
	return ev
}

// Routes lists the subscriptions that would be told about st, using the
// same matching as a real notification, with whether each time period is
// open at now. userOf names the user a subscription from the UI belongs
// to ("" for the configuration's).
func (n *Notifier) Routes(st engine.State, now time.Time, userOf func(*config.Subscription) string) []Route {
	n.mu.Lock()
	m := n.model
	n.mu.Unlock()
	var out []Route
	for _, s := range n.subs() {
		var kinds []string
		for _, k := range RouteKinds {
			if Matches(s, routeEvent(k, st), st, m) {
				kinds = append(kinds, k)
			}
		}
		if len(kinds) == 0 {
			continue
		}
		r := Route{Subscription: s.Name, Kinds: kinds, To: s.To, Webhooks: s.Webhooks, Rollup: s.Rollup, Renotify: s.Renotify,
			Period: s.Period, PeriodOpen: inPeriod(m, s, now), CatchUp: s.CatchUp, Escalate: s.Escalate, Src: s.Src}
		if userOf != nil {
			r.User = userOf(s)
		}
		out = append(out, r)
	}
	return out
}
