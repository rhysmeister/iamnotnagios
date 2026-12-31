package engine

import "github.com/iann/iann/internal/status"

// Reasons a HARD state change is not sent to the notifier. The reason is
// recorded on the state event (Event.Suppressed) so the event log can answer
// "why wasn't I alerted?".
const (
	SuppressAcked    = "acked"     // someone is handling the problem
	SuppressDowntime = "downtime"  // planned maintenance
	SuppressHostDown = "host_down" // the host's own alert covers its services
)

// notifyDecision is the one place that decides whether a state event is
// passed to the notifier. Every reason to stay silent belongs here.
//
// It returns notify=false with an empty reason for events that are never
// notifications (SOFT changes, a new object's first OK), and notify=false
// with a reason for alerts that were held back.
func notifyDecision(ev Event, st State) (notify bool, reason string) {
	if ev.Type != "state" || ev.StateType != "HARD" {
		return false, ""
	}
	if ev.From == status.Pending && ev.To == status.OK {
		return false, "" // first result of a new object: nothing to recover from
	}
	if ev.To == status.OK {
		if st.Downtime != "" && !st.Notified {
			return false, SuppressDowntime // nobody was told about the problem
		}
		return true, "" // recoveries are sent, so incidents opened by the alert close
	}
	if st.Acked {
		return false, SuppressAcked
	}
	if st.Downtime != "" {
		return false, SuppressDowntime
	}
	if st.HostDown {
		return false, SuppressHostDown
	}
	return true, ""
}
