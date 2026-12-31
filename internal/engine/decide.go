package engine

import "github.com/iann/iann/internal/status"

// Reasons a HARD state change is not sent to the notifier. The reason is
// recorded on the state event (Event.Suppressed) so the event log can answer
// "why wasn't I alerted?".
const (
	SuppressAcked       = "acked"       // someone is handling the problem
	SuppressDowntime    = "downtime"    // planned maintenance
	SuppressFlapping    = "flapping"    // its results keep changing state
	SuppressUnreachable = "unreachable" // every parent is down: their alert covers it
	SuppressDependency  = "dependency"  // something it depends on is down
	SuppressHostDown    = "host_down"   // the host's own alert covers its services
	// SuppressNotNotified: a recovery of a problem nobody was told about
	// (when no more specific reason was recorded).
	SuppressNotNotified = "not_notified"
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
		if !st.Notified { // nobody was told about the problem: nothing to recover from
			if st.Held != "" {
				return false, st.Held
			}
			return false, SuppressNotNotified
		}
		if st.Flapping {
			return false, SuppressFlapping // sent when it stops flapping
		}
		return true, "" // recoveries of notified problems are sent, so incidents opened by the alert close
	}
	if st.Acked {
		return false, SuppressAcked
	}
	if st.Downtime != "" {
		return false, SuppressDowntime
	}
	if st.Flapping {
		return false, SuppressFlapping
	}
	if st.Unreachable {
		return false, SuppressUnreachable
	}
	if st.DependencyDown {
		return false, SuppressDependency
	}
	if st.HostDown {
		return false, SuppressHostDown
	}
	return true, ""
}
