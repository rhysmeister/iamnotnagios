package config

import (
	"path"
	"time"
)

// Downtime is a planned maintenance window: problems on matching hosts and
// services are still checked and shown, but not notified. It is either
// recurring (schedule) or one-off (start and end).
type Downtime struct {
	Name          string     `yaml:"name" json:"name"`
	Hosts         []string   `yaml:"hosts" json:"hosts,omitempty"`                   // globs
	HostGroups    []string   `yaml:"host_groups" json:"host_groups,omitempty"`       // globs
	Services      []string   `yaml:"services" json:"services,omitempty"`             // "service" or "host/service" globs
	ServiceGroups []string   `yaml:"service_groups" json:"service_groups,omitempty"` // globs
	Environments  []string   `yaml:"environments" json:"environments,omitempty"`     // globs
	Schedule      StringList `yaml:"schedule" json:"schedule,omitempty"`             // recurring: "tue 22:00-02:00"
	Start         string     `yaml:"start" json:"start,omitempty"`                   // one-off: "2027-01-05 22:00"
	End           string     `yaml:"end" json:"end,omitempty"`
	Timezone      string     `yaml:"timezone" json:"timezone,omitempty"` // IANA name; default the server's
	Comment       string     `yaml:"comment" json:"comment,omitempty"`
	// IncludeServices: a downtime that matches hosts also covers their
	// services. Default true.
	IncludeServices *bool  `yaml:"include_services" json:"include_services,omitempty"`
	Src             Source `yaml:"-" json:"-"`

	windows    []Window
	loc        *time.Location
	start, end time.Time
}

// Active reports whether the downtime covers t, and the current window.
func (d *Downtime) Active(t time.Time) (bool, time.Time, time.Time) {
	if len(d.windows) == 0 {
		if d.start.IsZero() {
			return false, time.Time{}, time.Time{}
		}
		return !t.Before(d.start) && t.Before(d.end), d.start, d.end
	}
	for _, w := range d.windows {
		if ok, s, e := w.Active(t, d.loc); ok {
			// Windows that touch (mon 22:00-24:00 and tue 00:00-02:00) are one.
			for i := 0; i < 8; i++ {
				ok2, _, e2 := d.activeAt(e)
				if !ok2 || !e2.After(e) {
					break
				}
				e = e2
			}
			return true, s, e
		}
	}
	return false, time.Time{}, time.Time{}
}

func (d *Downtime) activeAt(t time.Time) (bool, time.Time, time.Time) {
	for _, w := range d.windows {
		if ok, s, e := w.Active(t, d.loc); ok {
			return true, s, e
		}
	}
	return false, time.Time{}, time.Time{}
}

// Next returns the next window that starts after t.
func (d *Downtime) Next(t time.Time) (time.Time, time.Time, bool) {
	if len(d.windows) == 0 {
		return d.start, d.end, !d.start.IsZero() && d.start.After(t)
	}
	var bs, be time.Time
	for _, w := range d.windows {
		if s, e, ok := w.Next(t, d.loc); ok && (bs.IsZero() || s.Before(bs)) {
			bs, be = s, e
		}
	}
	return bs, be, !bs.IsZero()
}

// Covers reports whether the downtime applies to an object.
func (d *Downtime) Covers(m *Model, o *Object) bool {
	if len(d.Environments) > 0 && !globAny(d.Environments, o.Environment) {
		return false
	}
	hostCrit := len(d.Hosts) > 0 || len(d.HostGroups) > 0
	svcCrit := len(d.Services) > 0 || len(d.ServiceGroups) > 0
	host := o.Host
	if o.Kind == "host" {
		host = o.Key
		if svcCrit {
			return false
		}
	}
	if hostCrit {
		if host == "" || !d.matchesHost(m, host) {
			return false
		}
		if o.Kind == "service" && !svcCrit && d.IncludeServices != nil && !*d.IncludeServices {
			return false
		}
	}
	if o.Kind == "service" {
		if len(d.Services) > 0 && !globAny(d.Services, o.Name, o.Key) {
			return false
		}
		if len(d.ServiceGroups) > 0 && !inGroups(d.ServiceGroups, m.ServiceGroups, o.Key) {
			return false
		}
	}
	return true
}

func (d *Downtime) matchesHost(m *Model, host string) bool {
	if len(d.Hosts) > 0 && !globAny(d.Hosts, host) {
		return false
	}
	if len(d.HostGroups) > 0 && !inGroups(d.HostGroups, m.HostGroups, host) {
		return false
	}
	return true
}

// inGroups reports whether member belongs to a group whose name matches one of patterns.
func inGroups(patterns []string, groups map[string]*Group, member string) bool {
	for name, g := range groups {
		if !globAny(patterns, name) {
			continue
		}
		for _, x := range g.Members {
			if x == member {
				return true
			}
		}
	}
	return false
}

func globAny(patterns []string, values ...string) bool {
	for _, p := range patterns {
		for _, v := range values {
			if ok, _ := path.Match(p, v); ok || p == v {
				return true
			}
		}
	}
	return false
}

func (r *resolver) downtimes() {
	seen := map[string]Source{}
	for i, d := range r.cfg.Downtimes {
		if d == nil {
			continue
		}
		if d.Name == "" {
			r.errf(d.Src, "downtime", "add 'name: patch-tuesday'", "downtime %d has no name", i+1)
			continue
		}
		obj := "downtime " + d.Name
		if prev, dup := seen[d.Name]; dup {
			r.errf(d.Src, obj, "", "downtime %q is already defined at %s:%d", d.Name, prev.File, prev.Line)
			continue
		}
		seen[d.Name] = d.Src
		if len(d.Hosts)+len(d.HostGroups)+len(d.Services)+len(d.ServiceGroups)+len(d.Environments) == 0 {
			r.errf(d.Src, obj, "add hosts, host_groups, services, service_groups or environments", "downtime does not say what it covers")
		}
		loc, err := LoadTimezone(d.Timezone)
		if err != nil {
			r.errf(d.Src, obj, "", "%v", err)
			loc = time.Local
		}
		d.loc = loc
		oneOff := d.Start != "" || d.End != ""
		switch {
		case len(d.Schedule) > 0 && oneOff:
			r.errf(d.Src, obj, "a downtime is recurring or one-off: make two downtimes", "use either schedule or start/end, not both")
		case len(d.Schedule) > 0:
			for _, s := range d.Schedule {
				w, err := ParseWindow(s)
				if err != nil {
					r.errf(d.Src, obj, "", "%v", err)
					continue
				}
				d.windows = append(d.windows, w)
			}
		case oneOff:
			if d.Start == "" || d.End == "" {
				r.errf(d.Src, obj, "add both 'start:' and 'end:'", "a one-off downtime needs a start and an end")
				break
			}
			s, err1 := ParseLocalTime(d.Start, loc)
			e, err2 := ParseLocalTime(d.End, loc)
			if err1 != nil || err2 != nil {
				for _, err := range []error{err1, err2} {
					if err != nil {
						r.errf(d.Src, obj, "", "%v", err)
					}
				}
				break
			}
			if !e.After(s) {
				r.errf(d.Src, obj, "", "end (%s) is not after start (%s)", d.End, d.Start)
				break
			}
			d.start, d.end = s, e
			if e.Before(time.Now()) {
				r.warnf(d.Src, obj, "delete it when you no longer need it", "downtime ended at %s", d.End)
			}
		default:
			r.errf(d.Src, obj, "add 'schedule: \"tue 22:00-02:00\"' (recurring) or 'start:' and 'end:' (one-off)", "downtime has no schedule and no start/end")
		}
		for _, h := range d.Hosts {
			if !hasGlob(h) && r.m.Hosts[h] == nil {
				r.warnf(d.Src, obj, r.suggest(h, r.m.HostOrder), "host %q does not exist", h)
			}
		}
		for _, g := range d.HostGroups {
			if !hasGlob(g) && r.m.HostGroups[g] == nil {
				r.warnf(d.Src, obj, "", "host group %q does not exist", g)
			}
		}
		for _, g := range d.ServiceGroups {
			if !hasGlob(g) && r.m.ServiceGroups[g] == nil {
				r.warnf(d.Src, obj, "", "service group %q does not exist", g)
			}
		}
		r.m.Downtimes = append(r.m.Downtimes, d)
	}
}

func hasGlob(s string) bool {
	for _, c := range s {
		if c == '*' || c == '?' || c == '[' {
			return true
		}
	}
	return false
}
