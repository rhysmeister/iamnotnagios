package engine

import (
	"context"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/downtime"
	"github.com/iann/iann/internal/history"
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
	id, label, comment, author string
	end                        time.Time
	covers                     func(o *config.Object) bool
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
			out = append(out, activeDowntime{id: en.ID, label: adhocLabel, comment: en.Comment, author: en.Author, end: en.End,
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

// DowntimeMark records an object entering (In) or leaving a downtime, in
// the history, for timelines and availability reports.
type DowntimeMark struct {
	Time time.Time `json:"time"`
	Key  string    `json:"key"`
	In   bool      `json:"in"`
	Name string    `json:"name,omitempty"`
}

// RefreshDowntimes marks the objects in downtime, records downtimes starting
// and ending, and notifies problems that are no longer held back (the end of
// a downtime, a parent or dependency back up). It runs every few seconds.
func (e *Engine) RefreshDowntimes(now time.Time) {
	entries := e.adhocDowntimes()
	e.mu.Lock()
	m := e.model
	if m == nil {
		e.mu.Unlock()
		return
	}
	active := e.activeDowntimes(m, entries, now)
	counts := map[string]int{}
	// Objects entering or leaving a downtime, for subscriptions that list
	// DOWNTIME: one group per downtime and direction, sent as one message.
	type dtGroup struct {
		evs []Event
		sts []State
	}
	groups := map[string]*dtGroup{}
	var order []string
	note := func(group string, ev Event, o *config.Object, st *State) {
		g := groups[group]
		if g == nil {
			g = &dtGroup{}
			groups[group] = g
			order = append(order, group)
		}
		snap := *st
		e.flagsLocked(o, &snap)
		snap.History = nil
		ev.Key, ev.Kind, ev.Host, ev.Name, ev.Env = o.Key, o.Kind, o.Host, o.Name, o.Environment
		ev.From, ev.To, ev.Time, ev.Output = st.Status, st.Status, now, st.Output
		g.evs, g.sts = append(g.evs, ev), append(g.sts, snap)
	}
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
		if (st.Downtime == "") != (label == "") || st.Downtime != label {
			e.appendHistory(history.Downtime, now, DowntimeMark{Time: now, Key: k, In: label != "", Name: label})
		}
		switch {
		case st.Downtime == "" && cur != nil:
			msg := fmt.Sprintf("downtime %s started, until %s", cur.label, cur.end.Local().Format("Mon 2006-01-02 15:04"))
			if cur.comment != "" {
				msg += " · " + cur.comment
			}
			note("start|"+cur.id, Event{Type: EventDowntimeStart, Message: msg, User: cur.author}, o, st)
		case st.Downtime != "" && cur == nil:
			msg := "downtime " + st.Downtime + " ended"
			if st.DowntimeComment != "" {
				msg += " · " + st.DowntimeComment
			}
			note("end|"+st.Downtime+"|"+st.DowntimeComment, Event{Type: EventDowntimeEnd, Message: msg}, o, st)
		}
		st.Downtime, st.DowntimeComment, st.DowntimeEnd = label, comment, end
		e.dirty[k] = true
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
	// Out of downtime (or out of any other hold): HARD problems nobody was
	// told about are notified now.
	e.expireAcksLocked(now)
	send := e.releaseHeldLocked(now)
	n := e.Notifier
	e.mu.Unlock()
	if gn, ok := n.(GroupNotifier); ok {
		for _, k := range order {
			gn.NotifyGroup(groups[k].evs, groups[k].sts, m)
		}
	}
	for _, p := range send {
		n.Notify(p.ev, p.st, m)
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
			e.checkFreshness(now)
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
