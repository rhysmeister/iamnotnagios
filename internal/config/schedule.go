package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Window is a recurring weekly time range, parsed from text such as
// "daily 01:00-02:00", "mon-fri 08:00-18:00" or "tue,thu 22:00-02:00".
// An end before the start runs past midnight into the next day; the window
// belongs to the day it starts on. "24:00" is the end of the day.
type Window struct {
	Days       [7]bool // indexed by time.Weekday
	Start, End int     // minutes after midnight; End may be 1440
	Text       string
}

var dayNames = map[string]time.Weekday{
	"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
	"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday,
}

func parseDay(s string) (time.Weekday, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) >= 3 {
		if d, ok := dayNames[s[:3]]; ok {
			full := strings.ToLower(d.String())
			if s == s[:3] || s == full || (len(s) >= 3 && strings.HasPrefix(full, s)) {
				return d, true
			}
		}
	}
	return 0, false
}

func parseClock(s string) (int, error) {
	h, m, ok := strings.Cut(strings.TrimSpace(s), ":")
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if !ok || err1 != nil || err2 != nil || hh < 0 || mm < 0 || mm > 59 || hh > 24 || (hh == 24 && mm != 0) {
		return 0, fmt.Errorf("invalid time %q (use HH:MM, 24-hour)", s)
	}
	return hh*60 + mm, nil
}

// ParseWindow parses "DAYS HH:MM-HH:MM". DAYS is "daily" (or "every day"),
// or a comma-separated list of days and ranges: "mon", "mon-fri", "sat,sun".
func ParseWindow(text string) (Window, error) {
	w := Window{Text: strings.TrimSpace(text)}
	f := strings.Fields(w.Text)
	if len(f) < 2 {
		return w, fmt.Errorf("invalid schedule %q: use DAYS HH:MM-HH:MM, e.g. \"tue 22:00-02:00\" or \"daily 01:00-02:00\"", text)
	}
	days, rng := strings.ToLower(strings.Join(f[:len(f)-1], " ")), f[len(f)-1]
	switch days {
	case "daily", "every day", "everyday", "*":
		for i := range w.Days {
			w.Days[i] = true
		}
	default:
		for _, part := range strings.Split(days, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			from, to, isRange := strings.Cut(part, "-")
			a, ok := parseDay(from)
			if !ok {
				return w, fmt.Errorf("invalid day %q in schedule %q (use mon tue wed thu fri sat sun, a range like mon-fri, or daily)", from, text)
			}
			b := a
			if isRange {
				if b, ok = parseDay(to); !ok {
					return w, fmt.Errorf("invalid day %q in schedule %q", to, text)
				}
			}
			for d := a; ; d = (d + 1) % 7 {
				w.Days[d] = true
				if d == b {
					break
				}
			}
		}
	}
	s, e, ok := strings.Cut(rng, "-")
	if !ok {
		return w, fmt.Errorf("invalid time range %q in schedule %q (use HH:MM-HH:MM)", rng, text)
	}
	var err error
	if w.Start, err = parseClock(s); err != nil {
		return w, err
	}
	if w.End, err = parseClock(e); err != nil {
		return w, err
	}
	if w.Start == w.End {
		return w, fmt.Errorf("schedule %q has the same start and end", text)
	}
	if w.Start == 24*60 {
		return w, fmt.Errorf("schedule %q starts at 24:00: use 00:00 on the next day", text)
	}
	return w, nil
}

// occurrence is the window's instance that starts on the day of t.
func (w Window) occurrence(day time.Time) (time.Time, time.Time) {
	y, m, d := day.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, day.Location()).Add(time.Duration(w.Start) * time.Minute)
	endDay := time.Date(y, m, d, 0, 0, 0, 0, day.Location())
	if w.End <= w.Start {
		endDay = endDay.AddDate(0, 0, 1)
	}
	return start, endDay.Add(time.Duration(w.End) * time.Minute)
}

// Active reports whether t (in loc) falls in the window, and that
// occurrence's start and end.
func (w Window) Active(t time.Time, loc *time.Location) (bool, time.Time, time.Time) {
	t = t.In(loc)
	for _, back := range []int{0, -1} { // today's, or yesterday's that runs past midnight
		day := t.AddDate(0, 0, back)
		if !w.Days[day.Weekday()] {
			continue
		}
		s, e := w.occurrence(day)
		if !t.Before(s) && t.Before(e) {
			return true, s, e
		}
	}
	return false, time.Time{}, time.Time{}
}

// Next returns the next occurrence that starts after t.
func (w Window) Next(t time.Time, loc *time.Location) (time.Time, time.Time, bool) {
	t = t.In(loc)
	for i := 0; i <= 7; i++ {
		day := t.AddDate(0, 0, i)
		if !w.Days[day.Weekday()] {
			continue
		}
		if s, e := w.occurrence(day); s.After(t) {
			return s, e, true
		}
	}
	return time.Time{}, time.Time{}, false
}

// ParseLocalTime parses a one-off time: "2006-01-02 15:04" in loc, or RFC 3339.
func ParseLocalTime(s string, loc *time.Location) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, nil
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("invalid time %q (use \"2006-01-02 15:04\" or RFC 3339)", s)
}

// LoadTimezone returns the location for a timezone name; empty is the
// server's local time.
func LoadTimezone(name string) (*time.Location, error) {
	if name == "" || strings.EqualFold(name, "local") {
		return time.Local, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("unknown timezone %q (use an IANA name such as Europe/London or UTC)", name)
	}
	return loc, nil
}
