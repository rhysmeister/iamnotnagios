package engine

import (
	"fmt"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/status"
)

func isProblem(s status.Status) bool { return s != status.OK && s != status.Pending }

func hardProblem(st *State) bool { return st != nil && st.StateType == "HARD" && isProblem(st.Status) }

// hostIsDownLocked: the host's own check is HARD CRITICAL.
func (e *Engine) hostIsDownLocked(host string) bool {
	st := e.states[host]
	return st != nil && st.Status == status.Critical && st.StateType == "HARD"
}

// cutOffLocked returns the root cause when every parent of host is down
// (so host can't be reached), or "" when host has no parents or one is up.
func (e *Engine) cutOffLocked(m *config.Model, host string, seen map[string]bool) string {
	ps := m.Parents[host]
	if len(ps) == 0 || seen[host] {
		return ""
	}
	seen[host] = true
	for _, p := range ps {
		if !e.hostIsDownLocked(p) {
			return ""
		}
	}
	// The root cause is the highest down ancestor that is not itself cut off.
	p := ps[0]
	if up := e.cutOffLocked(m, p, seen); up != "" {
		return up
	}
	return p
}

// flagsLocked sets the computed flags of a state (a copy, or the live
// state while e.mu is held): host down, unreachable, a dependency down.
func (e *Engine) flagsLocked(o *config.Object, st *State) {
	st.HostDown = e.hostDownLocked(o)
	st.Unreachable, st.DependencyDown, st.BlockedBy = false, false, ""
	m := e.model
	if m == nil || o == nil {
		return
	}
	switch o.Kind {
	case "host":
		if isProblem(st.Status) {
			if by := e.cutOffLocked(m, o.Key, map[string]bool{}); by != "" {
				st.Unreachable, st.BlockedBy = true, by
			}
		}
	case "service":
		if o.Host != "" {
			hs := e.states[o.Host]
			// A host without a check of its own is cut off when its parents are down.
			if hs == nil || (hs.Status == status.Critical && hs.StateType == "HARD") {
				if by := e.cutOffLocked(m, o.Host, map[string]bool{}); by != "" {
					st.Unreachable, st.BlockedBy = true, by
					return
				}
			}
		}
		for _, d := range o.DependsOn {
			if hardProblem(e.states[d]) {
				st.DependencyDown, st.BlockedBy = true, d
				return
			}
		}
	}
}

var releaseMessages = map[string]string{
	SuppressDowntime:    "still %s after its downtime ended",
	SuppressUnreachable: "still %s now that it can be reached",
	SuppressDependency:  "still %s now that what it depends on has recovered",
	SuppressHostDown:    "still %s now that its host is up",
	SuppressFlapping:    "still %s now that it has stopped flapping",
	SuppressAcked:       "still %s after its acknowledgement expired",
}

type pendingNotification struct {
	ev Event
	st State
}

// releaseHeldLocked notifies HARD problems that were held back (downtime,
// unreachable, a dependency or the host down) once nothing holds them any
// more and nobody has been told. Acknowledged problems stay silent.
func (e *Engine) releaseHeldLocked(now time.Time) []pendingNotification {
	m := e.model
	if m == nil {
		return nil
	}
	var out []pendingNotification
	for k, st := range e.states {
		if st.Held == "" {
			continue
		}
		if !hardProblem(st) || st.Notified {
			st.Held = ""
			continue
		}
		o := m.ObjByKey[k]
		if o == nil {
			continue
		}
		snap := *st
		e.flagsLocked(o, &snap)
		ev := Event{Type: "state", StateType: "HARD", Key: k, Kind: o.Kind, Host: o.Host, Name: o.Name, Env: o.Environment,
			From: st.Status, To: st.Status, Output: st.Output, Time: now}
		notify, reason := notifyDecision(ev, snap)
		if !notify {
			if reason != SuppressAcked {
				st.Held = reason
			} else {
				st.Held = ""
			}
			continue
		}
		msg := releaseMessages[st.Held]
		if msg == "" {
			msg = "still %s"
		}
		ev.Message = fmt.Sprintf(msg, st.Status)
		e.addEventLocked(ev)
		markNotified(st, now)
		e.dirty[k] = true
		if e.Notifier != nil {
			out = append(out, pendingNotification{e.events[len(e.events)-1], snap})
		}
	}
	return out
}

// ReleaseHeld runs releaseHeldLocked and sends what it finds.
func (e *Engine) ReleaseHeld(now time.Time) {
	e.mu.Lock()
	send := e.releaseHeldLocked(now)
	m := e.model
	e.mu.Unlock()
	for _, p := range send {
		e.Notifier.Notify(p.ev, p.st, m)
	}
}

// recheckAfterRecoveryLocked checks the children and dependents of an
// object that just recovered, so they don't wait for their next interval.
func (e *Engine) recheckAfterRecoveryLocked(key string, now time.Time) {
	m := e.model
	if m == nil {
		return
	}
	var keys []string
	for _, h := range m.Children[key] {
		keys = append(keys, h)
		for _, o := range m.Objects {
			if o.Host == h {
				keys = append(keys, o.Key)
			}
		}
	}
	keys = append(keys, m.Dependents[key]...)
	for _, k := range keys {
		if st := e.states[k]; st != nil && !st.Passive && !st.Running {
			st.NextCheck = now
			e.dirty[k] = true
		}
	}
}
