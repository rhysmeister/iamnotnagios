package config

import (
	"strings"
	"time"
)

// TimePeriod is a named set of times, such as business hours: weekly
// windows and whole dates, minus the times of the periods it excludes.
// Subscriptions send only inside their period.
type TimePeriod struct {
	Name        string     `yaml:"name" json:"name"`
	Schedule    StringList `yaml:"schedule" json:"schedule,omitempty"` // "mon-fri 08:00-18:00", as in downtimes
	Dates       StringList `yaml:"dates" json:"dates,omitempty"`       // whole days: "2026-12-25"
	Timezone    string     `yaml:"timezone" json:"timezone,omitempty"` // IANA name; default the server's
	Exclude     []string   `yaml:"exclude" json:"exclude,omitempty"`   // other time periods
	Description string     `yaml:"description" json:"description,omitempty"`
	Src         Source     `yaml:"-" json:"-"`

	windows  []Window
	dates    map[string]bool // "2006-01-02" in loc
	loc      *time.Location
	excludes []*TimePeriod
}

// Active reports whether t is in the period.
func (p *TimePeriod) Active(t time.Time) bool {
	return p.active(t, 0)
}

func (p *TimePeriod) active(t time.Time, depth int) bool {
	if depth > 16 { // loops are configuration errors; never recurse forever
		return false
	}
	in := p.dates[t.In(p.loc).Format("2006-01-02")]
	for _, w := range p.windows {
		if in {
			break
		}
		in, _, _ = w.Active(t, p.loc)
	}
	if !in {
		return false
	}
	for _, x := range p.excludes {
		if x.active(t, depth+1) {
			return false
		}
	}
	return true
}

func (r *resolver) timePeriods() {
	r.m.TimePeriods = map[string]*TimePeriod{}
	var names []string
	for i, p := range r.cfg.TimePeriods {
		if p == nil {
			continue
		}
		if p.Name == "" {
			r.errf(p.Src, "time period", "add 'name: business-hours'", "time period %d has no name", i+1)
			continue
		}
		obj := "time period " + p.Name
		if prev, dup := r.m.TimePeriods[p.Name]; dup {
			r.errf(p.Src, obj, "", "time period %q is already defined at %s:%d", p.Name, prev.Src.File, prev.Src.Line)
			continue
		}
		r.m.TimePeriods[p.Name] = p
		names = append(names, p.Name)
		loc, err := LoadTimezone(p.Timezone)
		if err != nil {
			r.errf(p.Src, obj, "", "%v", err)
			loc = time.Local
		}
		p.loc = loc
		if len(p.Schedule) == 0 && len(p.Dates) == 0 {
			r.errf(p.Src, obj, "add 'schedule: [\"mon-fri 08:00-18:00\"]' or 'dates: [\"2026-12-25\"]'", "time period has no schedule or dates")
		}
		for _, s := range p.Schedule {
			w, err := ParseWindow(s)
			if err != nil {
				r.errf(p.Src, obj, "", "%v", err)
				continue
			}
			p.windows = append(p.windows, w)
		}
		p.dates = map[string]bool{}
		for _, d := range p.Dates {
			if _, err := time.Parse("2006-01-02", strings.TrimSpace(d)); err != nil {
				r.errf(p.Src, obj, "use YYYY-MM-DD, e.g. 2026-12-25", "invalid date %q", d)
				continue
			}
			p.dates[strings.TrimSpace(d)] = true
		}
	}
	for _, p := range r.cfg.TimePeriods {
		if p == nil || r.m.TimePeriods[p.Name] != p {
			continue
		}
		for _, x := range p.Exclude {
			xp := r.m.TimePeriods[x]
			switch {
			case xp == nil:
				r.errf(p.Src, "time period "+p.Name, r.suggest(x, names), "exclude: unknown time period %q", x)
			case xp == p:
				r.errf(p.Src, "time period "+p.Name, "", "a time period cannot exclude itself")
			default:
				p.excludes = append(p.excludes, xp)
			}
		}
	}
	edges := map[string][]string{}
	for _, p := range r.m.TimePeriods {
		for _, x := range p.excludes {
			edges[p.Name] = append(edges[p.Name], x.Name)
		}
	}
	if c := findCycle(edges); len(c) > 0 {
		p := r.m.TimePeriods[c[0]]
		r.errf(p.Src, "time period "+p.Name, "", "exclude loop: %s", strings.Join(c, " → "))
	}
}

func (r *resolver) timePeriodNames() []string {
	var out []string
	for n := range r.m.TimePeriods {
		out = append(out, n)
	}
	return out
}
