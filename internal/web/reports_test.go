package web

import (
	"encoding/csv"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/history"
	"github.com/iann/iann/internal/status"
)

const reportConfig = `
server: { title: reports }
defaults: { host_check: none }
hosts:
  - { name: web01, address: 127.0.0.1, environment: prod }
  - { name: web02, address: 127.0.0.2, environment: prod }
  - { name: lab01, address: 127.0.0.3, environment: lab }
services:
  - { name: http, hosts: [web01, web02], passive: true }
  - { name: disk, hosts: [lab01], passive: true }
host_groups:
  - { name: web, members: [web01, web02] }
service_groups:
  - { name: websites, members: [web01/http, web02/http] }
environments:
  - { name: prod }
  - { name: lab }
`

func TestAvailabilityReport(t *testing.T) {
	a := newAPIEnvWith(t, reportConfig)
	e := a.s.Engine
	now := time.Now()
	// Ten hours: web01/http CRITICAL for 1h, then 2h in downtime (CRITICAL
	// for the first of them); web02/http OK throughout.
	start := now.Add(-10 * time.Hour)
	e.AddEvent(engine.Event{Time: start.Add(-time.Minute), Type: "system", Message: "history starts"})
	e.AddEvent(engine.Event{Time: start.Add(2 * time.Hour), Type: "state", StateType: "HARD", Key: "web01/http", From: status.OK, To: status.Critical})
	e.AddEvent(engine.Event{Time: start.Add(3 * time.Hour), Type: "state", StateType: "HARD", Key: "web01/http", From: status.Critical, To: status.OK})
	mark := func(at time.Time, in bool) {
		b := `{"time":"` + at.Format(time.RFC3339Nano) + `","key":"web01/http","in":` + map[bool]string{true: "true", false: "false"}[in] + `}`
		if err := e.History.Append(history.Downtime, at, []byte(b)); err != nil {
			t.Fatal(err)
		}
	}
	mark(start.Add(2*time.Hour+30*time.Minute), true)
	mark(start.Add(4*time.Hour+30*time.Minute), false)
	for _, k := range []string{"web01/http", "web02/http", "lab01/disk"} {
		if err := e.Submit(k, status.Result{Status: status.OK, Output: "fine"}); err != nil {
			t.Fatal(err)
		}
	}
	since := "&since=" + start.UTC().Format(time.RFC3339)

	rows := func(tok, q string) map[string]map[string]any {
		c, r := a.call(tok, "GET", "/api/v1/reports/availability?"+q+since, nil)
		if c != 200 {
			t.Fatalf("%s: %d %v", q, c, r)
		}
		out := map[string]map[string]any{}
		for _, x := range r["rows"].([]any) {
			row := x.(map[string]any)
			out[row["name"].(string)] = row
		}
		return out
	}
	near := func(what string, got any, want float64) {
		t.Helper()
		if g, _ := got.(float64); g < want-0.05 || g > want+0.05 {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}
	obj := rows(a.admin, "by=object&kind=service")
	w1 := obj["web01/http"]
	// Counted: 10h - 2h downtime = 8h; CRITICAL 30m of it.
	near("web01 critical %", w1["critical_pct"], 30.0/480*100)
	near("web01 availability", w1["availability"], 450.0/480*100)
	near("web01 downtime s", w1["downtime"], 7200)
	near("web02 availability", obj["web02/http"]["availability"], 100)
	if len(obj) != 3 || w1["kind"] != "service" || w1["environment"] != "prod" {
		t.Errorf("rows: %v", obj)
	}
	grp := rows(a.admin, "by=service_group")
	near("websites", grp["websites"]["availability"], (450.0+600)/(480+600)*100)
	if grp["websites"]["objects"].(float64) != 2 {
		t.Errorf("websites: %v", grp["websites"])
	}
	if hg := rows(a.admin, "by=host_group"); hg["web"]["objects"].(float64) != 2 { // host checks are off: the two http services
		t.Errorf("host group: %v", hg)
	}
	if env := rows(a.admin, "by=environment"); len(env) != 2 || env["lab"]["availability"].(float64) != 100 {
		t.Errorf("environments: %v", env)
	}
	// Environments limit what a user sees.
	a.s.Users.Update("watcher", func(u *auth.User) error { u.Environments = []string{"lab"}; return nil })
	if v := rows(a.viewer, "by=object"); len(v) != 1 || v["lab01/disk"] == nil {
		t.Errorf("viewer in lab: %v", v)
	}
	// CSV.
	req, _ := http.NewRequest("GET", a.ts.URL+"/api/v1/reports/availability?by=object&format=csv"+since, nil)
	req.Header.Set("Authorization", "Bearer "+a.admin)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	recs, err := csv.NewReader(strings.NewReader(string(b))).ReadAll()
	if err != nil || len(recs) != 4 || recs[0][0] != "object" || recs[1][0] != "web01/http" || !strings.Contains(resp.Header.Get("Content-Disposition"), "iann-availability-") {
		t.Errorf("csv: %v %v\n%s", err, resp.Header, b)
	}
	for _, bad := range []string{"by=planet", "kind=router", "since=yesterday"} {
		if c, _ := a.call(a.admin, "GET", "/api/v1/reports/availability?"+bad, nil); c != 400 {
			t.Errorf("%s: %d", bad, c)
		}
	}
}

func TestDocsReportExample(t *testing.T) {
	a := newAPIEnvWith(t, reportConfig)
	b, err := os.ReadFile("static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	sec := string(b)
	sec = sec[strings.Index(sec, "id: 'reports'"):]
	m := regexp.MustCompile(`"https://iann\.example\.com(/api/v1/reports/availability\?[^"]+)"`).FindStringSubmatch(sec)
	if m == nil {
		t.Fatal("report example not found")
	}
	req, _ := http.NewRequest("GET", a.ts.URL+m[1], nil)
	req.Header.Set("Authorization", "Bearer "+a.viewer)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	recs, err := csv.NewReader(resp.Body).ReadAll()
	if err != nil || resp.StatusCode != 200 || len(recs) != 2 || recs[0][0] != "service_group" || recs[1][0] != "websites" {
		t.Errorf("%s: %d %v %v", m[1], resp.StatusCode, recs, err)
	}
}
