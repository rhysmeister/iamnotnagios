package config

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseWindow(t *testing.T) {
	cases := []struct {
		in         string
		days       string // days as 7 chars, Sunday first
		start, end int
		err        string
	}{
		{"daily 01:00-02:00", "SMTWTFS", 60, 120, ""},
		{"mon-fri 08:00-18:00", ".MTWTF.", 480, 1080, ""},
		{"sat,sun 00:00-24:00", "S.....S", 0, 1440, ""},
		{"Tuesday 22:00-02:00", "..T....", 1320, 120, ""},
		{"fri-mon 22:00-06:00", "SM...FS", 1320, 360, ""},
		{"tue,thu 9:30-10:00", "..T.T..", 570, 600, ""},
		{"funday 01:00-02:00", "", 0, 0, "invalid day"},
		{"mon 25:00-26:00", "", 0, 0, "invalid time"},
		{"mon 01:00-01:00", "", 0, 0, "same start and end"},
		{"01:00-02:00", "", 0, 0, "use DAYS"},
		{"mon 01:00", "", 0, 0, "invalid time range"},
	}
	for _, c := range cases {
		w, err := ParseWindow(c.in)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q: err = %v, want %q", c.in, err, c.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		var days strings.Builder
		for i, on := range w.Days {
			if on {
				days.WriteByte("SMTWTFS"[i])
			} else {
				days.WriteByte('.')
			}
		}
		if days.String() != c.days || w.Start != c.start || w.End != c.end {
			t.Errorf("%q = %s %d-%d, want %s %d-%d", c.in, days.String(), w.Start, w.End, c.days, c.start, c.end)
		}
	}
}

func TestWindowActive(t *testing.T) {
	w, _ := ParseWindow("tue 22:00-02:00")
	at := func(s string) time.Time { tm, _ := time.ParseInLocation("2006-01-02 15:04", s, time.UTC); return tm }
	// 2027-01-05 is a Tuesday.
	for s, want := range map[string]bool{
		"2027-01-05 21:59": false, "2027-01-05 22:00": true, "2027-01-06 01:59": true,
		"2027-01-06 02:00": false, "2027-01-06 23:00": false, "2027-01-04 23:00": false,
	} {
		if got, _, _ := w.Active(at(s), time.UTC); got != want {
			t.Errorf("Active(%s) = %v, want %v", s, got, want)
		}
	}
	if _, _, end := w.Active(at("2027-01-06 01:00"), time.UTC); !end.Equal(at("2027-01-06 02:00")) {
		t.Errorf("end = %v", end)
	}
	s, e, ok := w.Next(at("2027-01-06 01:00"), time.UTC)
	if !ok || !s.Equal(at("2027-01-12 22:00")) || !e.Equal(at("2027-01-13 02:00")) {
		t.Errorf("Next = %v %v %v", s, e, ok)
	}
	// Timezones: 22:00 in New York is 03:00 UTC the next day (in winter).
	ny, err := LoadTimezone("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	if got, _, _ := w.Active(at("2027-01-06 03:30"), ny); !got {
		t.Errorf("22:30 in New York should be in the window")
	}
}

// Windows that touch are one downtime window.
func TestDowntimeTouchingWindows(t *testing.T) {
	d := &Downtime{Name: "x", Schedule: StringList{"mon 22:00-24:00", "tue 00:00-02:00"}, Hosts: []string{"*"}}
	r := &resolver{m: &Model{Hosts: map[string]*Host{}, HostGroups: map[string]*Group{}, ServiceGroups: map[string]*Group{}}, cfg: &Config{Downtimes: []*Downtime{d}}}
	r.downtimes()
	if len(r.m.Problems) > 0 {
		t.Fatal(r.m.Problems)
	}
	mon := time.Date(2027, 1, 4, 23, 0, 0, 0, time.Local) // a Monday
	ok, _, end := d.Active(mon)
	if !ok || !end.Equal(time.Date(2027, 1, 5, 2, 0, 0, 0, time.Local)) {
		t.Errorf("Active = %v until %v", ok, end)
	}
}

func TestDowntimeValidation(t *testing.T) {
	cases := map[string]*Downtime{
		"has no name":                      {Hosts: []string{"a"}, Schedule: StringList{"daily 01:00-02:00"}},
		"does not say what it covers":      {Name: "a", Schedule: StringList{"daily 01:00-02:00"}},
		"either schedule or start/end":     {Name: "a", Hosts: []string{"*"}, Schedule: StringList{"daily 01:00-02:00"}, Start: "2027-01-01 00:00", End: "2027-01-02 00:00"},
		"needs a start and an end":         {Name: "a", Hosts: []string{"*"}, Start: "2027-01-01 00:00"},
		"is not after start":               {Name: "a", Hosts: []string{"*"}, Start: "2027-01-02 00:00", End: "2027-01-01 00:00"},
		"unknown timezone":                 {Name: "a", Hosts: []string{"*"}, Schedule: StringList{"daily 01:00-02:00"}, Timezone: "Mars/Olympus"},
		"has no schedule and no start/end": {Name: "a", Hosts: []string{"*"}},
		"invalid day":                      {Name: "a", Hosts: []string{"*"}, Schedule: StringList{"someday 01:00-02:00"}},
		"invalid time \"tomorrow\"":        {Name: "a", Hosts: []string{"*"}, Start: "tomorrow", End: "2027-01-01 00:00"},
	}
	for want, d := range cases {
		r := &resolver{m: &Model{Hosts: map[string]*Host{}, HostGroups: map[string]*Group{}, ServiceGroups: map[string]*Group{}}, cfg: &Config{Downtimes: []*Downtime{d}}}
		r.downtimes()
		if !strings.Contains(fmt.Sprint(r.m.Problems), want) {
			t.Errorf("want %q, got %v", want, r.m.Problems)
		}
	}
}

func TestDowntimeCovers(t *testing.T) {
	no := false
	m := &Model{
		HostGroups:    map[string]*Group{"web": {Name: "web", Members: []string{"web01"}}},
		ServiceGroups: map[string]*Group{"shop": {Name: "shop", Members: []string{"web01/http", "db01/pg"}}},
	}
	host := &Object{Key: "web01", Kind: "host", Name: "web01", Environment: "prod"}
	http := &Object{Key: "web01/http", Kind: "service", Name: "http", Host: "web01", Environment: "prod"}
	pg := &Object{Key: "db01/pg", Kind: "service", Name: "pg", Host: "db01", Environment: "prod"}
	site := &Object{Key: "shop.example.com", Kind: "service", Name: "shop.example.com", Environment: "prod"}
	cases := []struct {
		name string
		d    Downtime
		want map[*Object]bool
	}{
		{"host glob covers its services", Downtime{Hosts: []string{"web*"}}, map[*Object]bool{host: true, http: true, pg: false, site: false}},
		{"host only", Downtime{Hosts: []string{"web01"}, IncludeServices: &no}, map[*Object]bool{host: true, http: false}},
		{"host group", Downtime{HostGroups: []string{"web"}}, map[*Object]bool{host: true, http: true, pg: false}},
		{"service name", Downtime{Services: []string{"pg"}}, map[*Object]bool{host: false, http: false, pg: true}},
		{"host/service key glob", Downtime{Services: []string{"*/http"}}, map[*Object]bool{http: true, pg: false}},
		{"service group", Downtime{ServiceGroups: []string{"shop"}}, map[*Object]bool{http: true, pg: true, site: false, host: false}},
		{"service on a host", Downtime{Hosts: []string{"db*"}, Services: []string{"pg"}}, map[*Object]bool{pg: true, http: false, host: false}},
		{"environment", Downtime{Environments: []string{"prod"}}, map[*Object]bool{host: true, site: true}},
		{"other environment", Downtime{Environments: []string{"dev"}}, map[*Object]bool{host: false, site: false}},
	}
	for _, c := range cases {
		for o, want := range c.want {
			if got := c.d.Covers(m, o); got != want {
				t.Errorf("%s: Covers(%s) = %v, want %v", c.name, o.Key, got, want)
			}
		}
	}
}

// The Downtime example in docs.js must load and mean what it says.
func TestDocsDowntimeExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	start := "${code(`\ndowntimes:\n  - name: patch-tuesday"
	i := strings.Index(src, start)
	if i < 0 {
		t.Fatal("downtime example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	ex := src[:strings.Index(src, "`)}")]
	ex = `
environments: [{ name: staging }]
hosts:
  - { name: web01, address: 10.0.0.1, groups: [web] }
  - { name: db01, address: 10.0.0.2, environment: staging }
host_groups:
  - { name: web }
services:
  - { name: postgres, hosts: [db01], command: dummy }
` + ex
	m := load(t, ex)
	if m.Problems.HasErrors() || len(m.Downtimes) != 3 {
		t.Fatalf("problems: %v, downtimes %d", m.Problems, len(m.Downtimes))
	}
	byName := map[string]*Downtime{}
	for _, d := range m.Downtimes {
		byName[d.Name] = d
	}
	london, _ := time.LoadLocation("Europe/London")
	tue := time.Date(2027, 1, 5, 23, 0, 0, 0, london) // a Tuesday night
	if ok, _, end := byName["patch-tuesday"].Active(tue); !ok || end.Hour() != 2 {
		t.Errorf("patch-tuesday at %v: %v until %v", tue, ok, end)
	}
	if !byName["patch-tuesday"].Covers(m, m.ObjByKey["web01"]) || byName["patch-tuesday"].Covers(m, m.ObjByKey["db01"]) {
		t.Error("patch-tuesday should cover web01, not db01")
	}
	if !byName["backups"].Covers(m, m.ObjByKey["db01/postgres"]) {
		t.Error("backups should cover db01/postgres")
	}
	if !byName["datacentre-move"].Covers(m, m.ObjByKey["db01/postgres"]) || byName["datacentre-move"].Covers(m, m.ObjByKey["web01"]) {
		t.Error("datacentre-move covers staging only")
	}
}

func TestSubscriptionDowntimeState(t *testing.T) {
	m := load(t, "notifications:\n  subscriptions:\n    - { name: ops, to: [a@example.com], states: [CRITICAL, downtime] }\n")
	for _, p := range m.Problems {
		if p.Severity == "error" {
			t.Errorf("DOWNTIME refused: %v", p)
		}
	}
}
