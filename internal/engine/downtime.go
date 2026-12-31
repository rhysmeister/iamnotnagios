package engine

import (
	"context"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/downtime"
	"github.com/iann/iann/internal/status"
)

// DowntimeInfo is a downtime as the UI and API list it: from the
// configuration (recurring or one-off) or scheduled at runtime (ad hoc).
type DowntimeInfo struct {
	ID       string          `json:"id"`     // ad hoc: its ID; config: "config:NAME"
	Source   string          `json:"source"` // config | adhoc
	Name     string          `json:"name"`
	Comment  string          `json:"comment,omitempty"`
	Author   string          `json:"author,omitempty"`
	Schedule []string        `json:"schedule,omitempty"`
	Active   bool            `json:"active"`
	Start    time.Time       `json:"start,omitzero"` // current window, or the next one
	End      time.Time       `json:"end,omitzero"`
	Keys     []string        `json:"keys"` // objects it covers now (config) or names (ad hoc)
	Objects  int             `json:"objects"`
	Src      config.Source   `json:"src,omitzero"`
	Entry    *downtime.Entry `json:"-"`
}

const adhocLabel = "ad hoc"

type activeDowntime struct {
	id, label, comment string
	end                time.Time
	covers             func(o *config.Object) bool
}

// activeDowntimes are the downtimes in effect at now.
func (e *Engine) activeDowntimes(m *config.Model, entries []downtime.Entry, now time.Time) []activeDowntime {
	var out []activeDowntime
	for _, d := range m.Downtimes {
		if ok, _, end := d.Active(now); ok {
			d := d
			out = append(out, activeDowntime{id: "config:" + d.Name, label: d.Name, comment: d.Comment, end: end,
				covers: func(o *config.Object) bool { return d.Covers(m, o) }})
		}
	}
	for i := range entries {
		en := &entries[i]
		if en.Active(now) {
			out = append(out, activeDowntime{id: en.ID, label: adhocLabel, comment: en.Comment, end: en.End,
				covers: func(o *config.Object) bool { return en.Covers(o.Key, o.Host) }})
		}
	}
	return out
}

func (e *Engine) adhocDowntimes() []downtime.Entry {
	if e.Downtimes == nil {
		return nil
	}
	entries, err := e.Downtimes.List()
	if err != nil {
		log.Printf("downtime: %v", err)
	}
	return entries
}

// RefreshDowntimes marks the objects in downtime, records downtimes starting
// and ending, and notifies problems still there when their downtime ends.
func (e *Engine) RefreshDowntimes(now time.Time) {
	entries := e.adhocDowntimes()
	type pending struct {
		ev Event
		st State
	}
	var send []pending
	e.mu.Lock()
	m := e.model
	if m == nil {
		e.mu.Unlock()
		return
	}
	active := e.activeDowntimes(m, entries, now)
	counts := map[string]int{}
	for k, st := range e.states {
		o := m.ObjByKey[k]
		if o == nil {
			continue
		}
		var cur *activeDowntime
		for i := range active {
			if active[i].covers(o) {
				cur = &active[i]
				break
			}
		}
		label, comment, end := "", "", time.Time{}
		if cur != nil {
			label, comment, end = cur.label, cur.comment, cur.end
			counts[cur.id]++
		}
		if st.Downtime == label && st.DowntimeComment == comment && st.DowntimeEnd.Equal(end) {
			continue
		}
		was := st.Downtime
		st.Downtime, st.DowntimeComment, st.DowntimeEnd = label, comment, end
		e.dirty[k] = true
		if was == "" || label != "" {
			continue
		}
		// Out of downtime: a HARD problem nobody was told about is notified now.
		if st.StateType != "HARD" || st.Status == status.OK || st.Status == status.Pending || st.Notified {
			continue
		}
		ev := Event{Type: "state", StateType: "HARD", Key: k, Kind: o.Kind, Host: o.Host, Name: o.Name, Env: o.Environment,
			From: st.Status, To: st.Status, Output: st.Output, Time: now,
			Message: fmt.Sprintf("still %s after downtime %s", st.Status, was)}
		snap := *st
		snap.HostDown = e.hostDownLocked(o)
		notify, reason := notifyDecision(ev, snap)
		ev.Suppressed = reason
		e.addEventLocked(ev)
		if notify && e.Notifier != nil {
			st.Notified = true
			send = append(send, pending{e.events[len(e.events)-1], snap})
		}
	}
	// Downtimes starting and ending.
	if e.activeDT == nil {
		e.activeDT = map[string]string{}
	}
	now2 := map[string]string{}
	for _, a := range active {
		now2[a.id] = a.label
		if _, ok := e.activeDT[a.id]; !ok {
			msg := fmt.Sprintf("downtime %s started, until %s: %d object(s)", a.label, a.end.Format("2006-01-02 15:04"), counts[a.id])
			if a.comment != "" {
				msg += " · " + a.comment
			}
			e.addEventLocked(Event{Type: "downtime", Time: now, Message: msg})
		}
	}
	for id, label := range e.activeDT {
		if _, ok := now2[id]; !ok {
			e.addEventLocked(Event{Type: "downtime", Time: now, Message: fmt.Sprintf("downtime %s ended", label)})
		}
	}
	e.activeDT = now2
	e.mu.Unlock()
	for _, p := range send {
		e.Notifier.Notify(p.ev, p.st, m)
	}
}

func (e *Engine) downtimer(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			e.RefreshDowntimes(now)
		}
	}
}

// ListDowntimes returns every downtime that is active or still to come.
func (e *Engine) ListDowntimes(now time.Time) []DowntimeInfo {
	entries := e.adhocDowntimes()
	e.mu.RLock()
	m := e.model
	e.mu.RUnlock()
	var out []DowntimeInfo
	if m != nil {
		for _, d := range m.Downtimes {
			di := DowntimeInfo{ID: "config:" + d.Name, Source: "config", Name: d.Name, Comment: d.Comment, Schedule: d.Schedule, Src: d.Src}
			if ok, s, end := d.Active(now); ok {
				di.Active, di.Start, di.End = true, s, end
			} else if s, end, ok := d.Next(now); ok {
				di.Start, di.End = s, end
			} else {
				continue // over
			}
			for _, o := range m.Objects {
				if d.Covers(m, o) {
					di.Keys = append(di.Keys, o.Key)
				}
			}
			di.Objects = len(di.Keys)
			out = append(out, di)
		}
	}
	for i := range entries {
		en := entries[i]
		di := DowntimeInfo{ID: en.ID, Source: "adhoc", Name: adhocLabel, Comment: en.Comment, Author: en.Author,
			Active: en.Active(now), Start: en.Start, End: en.End, Keys: en.Keys, Entry: &en}
		if m != nil {
			for _, o := range m.Objects {
				if en.Covers(o.Key, o.Host) {
					di.Objects++
				}
			}
		}
		out = append(out, di)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Active != out[j].Active {
			return out[i].Active
		}
		return out[i].Start.Before(out[j].Start)
	})
	return out
}

// AddDowntime schedules an ad-hoc downtime and applies it at once.
func (e *Engine) AddDowntime(en downtime.Entry) (downtime.Entry, error) {
	if e.Downtimes == nil {
		return en, fmt.Errorf("downtimes are not available")
	}
	en, err := e.Downtimes.Add(en)
	if err != nil {
		return en, err
	}
	msg := fmt.Sprintf("scheduled downtime %s for %d object(s), %s to %s", en.ID, len(en.Keys), en.Start.Format("2006-01-02 15:04"), en.End.Format("2006-01-02 15:04"))
	if en.Comment != "" {
		msg += ": " + en.Comment
	}
	e.AddEvent(Event{Type: "downtime", User: en.Author, Message: msg})
	e.RefreshDowntimes(time.Now())
	return en, nil
}

// RemoveDowntime ends an ad-hoc downtime now.
func (e *Engine) RemoveDowntime(id, user string) (downtime.Entry, error) {
	if e.Downtimes == nil {
		return downtime.Entry{}, fmt.Errorf("downtimes are not available")
	}
	en, err := e.Downtimes.Remove(id)
	if err != nil {
		return en, err
	}
	e.AddEvent(Event{Type: "downtime", User: user, Message: fmt.Sprintf("removed downtime %s", id)})
	e.RefreshDowntimes(time.Now())
	return en, nil
}
