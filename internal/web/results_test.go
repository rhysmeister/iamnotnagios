package web

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestSubmitResults(t *testing.T) {
	a := newAPIEnv(t)
	// A passive service, added through the configuration API.
	if c, r := a.call(a.admin, "PUT", "/api/v1/config/services/backup", map[string]any{"hosts": []string{"web01"}, "passive": true, "freshness": "26h"}); c != 200 {
		t.Fatalf("add service: %d %v", c, r)
	}
	cron, _, err := a.s.Users.CreateScopedToken("root", "cron", 0, []string{"results:write"})
	if err != nil {
		t.Fatal(err)
	}
	get := func() string { return a.s.Engine.States([]string{"web01/backup"})[0].Status.String() }

	c, r := a.call(cron, "POST", "/api/v1/results", map[string]any{"host": "web01", "service": "backup", "status": 2, "output": "backup failed | size=0B\nrsync: connection refused"})
	if c != 200 || r["accepted"] != float64(1) || get() != "CRITICAL" {
		t.Fatalf("single: %d %v %s", c, r, get())
	}
	st := a.s.Engine.States([]string{"web01/backup"})[0]
	if st.Output != "backup failed" || st.Perfdata != "size=0B" || st.LongOutput != "rsync: connection refused" || st.RanOn != "submitted by root (token cron)" {
		t.Errorf("parsed: %q %q %q %q", st.Output, st.Perfdata, st.LongOutput, st.RanOn)
	}
	// By key and state name, in a batch; and a bare list.
	c, r = a.call(cron, "POST", "/api/v1/results", map[string]any{"results": []map[string]any{{"key": "web01/backup", "status": "ok", "output": "done"}, {"key": "web01/nope", "status": 0}}})
	if c != 200 || r["accepted"] != float64(1) || get() != "OK" {
		t.Errorf("batch: %d %v", c, r)
	}
	if c, r := a.call(cron, "POST", "/api/v1/results", []map[string]any{{"key": "web01/backup", "status": "WARNING"}}); c != 200 || get() != "WARNING" {
		t.Errorf("list: %d %v", c, r)
	}
	for _, x := range []struct {
		name string
		body any
		want int
	}{
		{"unknown service", map[string]any{"key": "web01/nope", "status": 0}, 404},
		{"bad status", map[string]any{"key": "web01/backup", "status": 7}, 400},
		{"bad status name", map[string]any{"key": "web01/backup", "status": "FINE"}, 400},
		{"no status", map[string]any{"key": "web01/backup"}, 400},
		{"no key", map[string]any{"status": 0}, 400},
		{"active check", map[string]any{"key": "web01", "status": 0}, 404}, // web01 has check: none
		{"empty batch", map[string]any{"results": []any{}}, 400},
		{"batch with nothing accepted", map[string]any{"results": []map[string]any{{"key": "x", "status": 0}}}, 400},
	} {
		if c, r := a.call(cron, "POST", "/api/v1/results", x.body); c != x.want {
			t.Errorf("%s: %d, want %d (%v)", x.name, c, x.want, r)
		}
	}
	// A viewer can't submit, whatever the token's scopes.
	if c, _ := a.call(a.viewer, "POST", "/api/v1/results", map[string]any{"key": "web01/backup", "status": 0}); c != 403 {
		t.Errorf("viewer: %d", c)
	}
	// The results token reads nothing.
	if c, _ := a.call(cron, "GET", "/api/snapshot", nil); c != 403 {
		t.Errorf("results token read the snapshot: %d", c)
	}
}

// The passive examples in docs.js: the service config loads, and the curl
// body is accepted.
func TestDocsPassiveExample(t *testing.T) {
	b, err := os.ReadFile("static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	sec := src[strings.Index(src, "id: 'passive'"):]
	i := strings.Index(sec, "${code(`\nservices:")
	if i < 0 {
		t.Fatal("passive config example not found")
	}
	cfg := sec[i+len("${code(`\n"):]
	cfg = cfg[:strings.Index(cfg, "`)}")]
	m := regexp.MustCompile(`-d '(\{.*\})'`).FindStringSubmatch(sec)
	if m == nil {
		t.Fatal("curl body not found")
	}

	a := newAPIEnv(t)
	var doc struct {
		Services []map[string]any `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(cfg), &doc); err != nil || len(doc.Services) != 1 {
		t.Fatalf("config: %v %v", err, doc)
	}
	svc := doc.Services[0]
	name := svc["name"].(string)
	delete(svc, "name")
	svc["hosts"] = []string{"web01"} // the test configuration has web01, not db01
	if c, r := a.call(a.admin, "PUT", "/api/v1/config/services/"+name, svc); c != 200 {
		t.Fatalf("add %s: %d %v", name, c, r)
	}
	body := map[string]any{}
	if err := json.Unmarshal([]byte(strings.Replace(m[1], `"db01"`, `"web01"`, 1)), &body); err != nil {
		t.Fatal(err)
	}
	if c, r := a.call(a.admin, "POST", "/api/v1/results", body); c != 200 || r["accepted"] != float64(1) {
		t.Errorf("curl body: %d %v", c, r)
	}
	if st := a.s.Engine.States([]string{"web01/" + name})[0]; st.Status.String() != "OK" || st.Perfdata != "size=12GB" {
		t.Errorf("state: %+v", st)
	}
	if !strings.Contains(sec, "iann submit db01/nightly-backup OK") {
		t.Error("iann submit example missing")
	}
}
