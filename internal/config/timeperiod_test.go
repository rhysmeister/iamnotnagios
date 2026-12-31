package config

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTimePeriods(t *testing.T) {
	m := load(t, `
time_periods:
  - name: business-hours
    schedule: ["mon-fri 08:00-18:00"]
    timezone: Europe/London
    exclude: [holidays, lunch]
  - name: holidays
    dates: ["2027-01-01"]
  - name: lunch
    schedule: ["daily 12:00-13:00"]
    timezone: Europe/London
hosts:
  - { name: h, address: 10.0.0.1 }
`)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
	london, _ := time.LoadLocation("Europe/London")
	bh := m.TimePeriods["business-hours"]
	for at, want := range map[string]bool{
		"2027-01-04 09:00": true,  // Monday
		"2027-01-04 07:59": false, // before
		"2027-01-04 12:30": false, // lunch is excluded
		"2027-01-01 09:00": false, // Friday, but a holiday
		"2027-01-02 09:00": false, // Saturday
		"2027-01-05 17:59": true,
	} {
		tm, _ := time.ParseInLocation("2006-01-02 15:04", at, london)
		if got := bh.Active(tm); got != want {
			t.Errorf("business-hours at %s = %v, want %v", at, got, want)
		}
	}
	// Dates are whole days in the period's time zone.
	utc := m.TimePeriods["holidays"]
	utc.loc = time.UTC
	if !utc.Active(time.Date(2027, 1, 1, 23, 59, 0, 0, time.UTC)) || utc.Active(time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)) {
		t.Error("dates should cover the whole day")
	}
}

func TestTimePeriodErrors(t *testing.T) {
	for cfg, want := range map[string]string{
		"  - { name: a }":                                     "time period has no schedule or dates",
		"  - { name: a, dates: [2027-13-01] }":                `invalid date "2027-13-01"`,
		"  - { name: a, schedule: [\"funday 08:00-09:00\"] }": "funday",
		"  - { name: a, dates: [2027-01-01], exclude: [b] }\n  - { name: b, dates: [2027-01-02], exclude: [a] }": "exclude loop",
		"  - { name: a, dates: [2027-01-01], exclude: [nope] }":                                                  `exclude: unknown time period "nope"`,
		"  - { name: a, dates: [2027-01-01], timezone: Mars/Olympus }":                                           "Mars/Olympus",
	} {
		m := load(t, "time_periods:\n"+cfg+"\nhosts:\n  - { name: h, address: 10.0.0.1 }\n")
		if !strings.Contains(fmt.Sprint(m.Problems), want) {
			t.Errorf("%s:\nwant %q in %v", cfg, want, m.Problems)
		}
	}
	m := load(t, "notifications:\n  subscriptions:\n    - { name: s, to: [a@example.com], period: buisness }\ntime_periods:\n  - { name: business, dates: [2027-01-01] }\nhosts:\n  - { name: h, address: 10.0.0.1 }\n")
	if !strings.Contains(fmt.Sprint(m.Problems), `unknown time period "buisness"`) {
		t.Errorf("want unknown period: %v", m.Problems)
	}
}

// The Time periods example in docs.js must load.
func TestDocsTimePeriodExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "${code(`\ntime_periods:")
	if i < 0 {
		t.Fatal("time periods example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	ex := src[:strings.Index(src, "`)}")]
	ex += "hosts:\n  - { name: h, address: 10.0.0.1 }\n"
	m := load(t, ex)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
	if len(m.TimePeriods) < 2 || m.Cfg.Notifications.Subscriptions[0].Period == "" {
		t.Errorf("periods %v, subscription %+v", m.TimePeriods, m.Cfg.Notifications.Subscriptions[0])
	}
}
