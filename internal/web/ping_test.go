package web

import (
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/iann/iann/internal/ping"
)

func TestPingURLs(t *testing.T) {
	a := newAPIEnv(t)
	a.s.Pings = ping.Open(a.dataDir)
	if c, r := a.call(a.admin, "PUT", "/api/v1/config/services/backup", map[string]any{"hosts": []string{"web01"}, "passive": true}); c != 200 {
		t.Fatalf("add service: %d %v", c, r)
	}
	state := func() string {
		st := a.s.Engine.States([]string{"web01/backup"})[0]
		return st.Status.String() + " " + st.Output
	}
	c, r := a.call(a.admin, "POST", "/api/v1/ping-urls", map[string]any{"key": "web01/backup"})
	if c != 200 {
		t.Fatalf("create: %d %v", c, r)
	}
	path := r["path"].(string)
	if !strings.HasPrefix(path, "/api/v1/ping/") || !strings.HasSuffix(r["url"].(string), path) {
		t.Fatalf("url: %v", r)
	}
	// No token, no CSRF header: the secret is enough.
	if c, r := a.call("", "GET", path, nil); c != 200 || r["status"] != "OK" || state() != "OK ping received" {
		t.Errorf("ping: %d %v %s", c, r, state())
	}
	req, _ := http.NewRequest("POST", a.ts.URL+path+"/fail", strings.NewReader("disk full | free=0B\nrsync error 23"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	st := a.s.Engine.States([]string{"web01/backup"})[0]
	if resp.StatusCode != 200 || st.Status.String() != "CRITICAL" || st.Output != "disk full" || st.Perfdata != "free=0B" || !strings.HasPrefix(st.RanOn, "ping URL ") {
		t.Errorf("fail: %d %s %+v", resp.StatusCode, b, st)
	}
	if c, _ := a.call("", "GET", path+"/1", nil); c != 200 || !strings.HasPrefix(state(), "WARNING") {
		t.Errorf("/1: %d %s", c, state())
	}
	if c, _ := a.call("", "GET", path+"/bogus", nil); c != 400 {
		t.Errorf("bad status: %d", c)
	}
	if c, _ := a.call("", "GET", "/api/v1/ping/not-a-secret", nil); c != 404 {
		t.Errorf("unknown: %d", c)
	}
	// Listed without the secret; rotating replaces it.
	_, r = a.call(a.admin, "GET", "/api/v1/ping-urls?key=web01/backup", nil)
	list := r["list"].([]any)
	if len(list) != 1 || strings.Contains(mustJSON(r), strings.TrimPrefix(path, "/api/v1/ping/")) {
		t.Errorf("list: %v", r)
	}
	_, r = a.call(a.admin, "POST", "/api/v1/ping-urls", map[string]any{"key": "web01/backup"})
	if c, _ := a.call("", "GET", path, nil); c != 404 {
		t.Errorf("old URL after rotation: %d", c)
	}
	newPath := r["path"].(string)
	id := r["info"].(map[string]any)["id"].(string)
	if c, _ := a.call(a.admin, "DELETE", "/api/v1/ping-urls/"+id, nil); c != 200 {
		t.Errorf("remove: %d", c)
	}
	if c, _ := a.call("", "GET", newPath, nil); c != 404 {
		t.Errorf("removed URL: %d", c)
	}
	// Only passive services, and not for a viewer.
	if c, _ := a.call(a.admin, "POST", "/api/v1/ping-urls", map[string]any{"key": "web01/nope"}); c != 404 {
		t.Errorf("unknown key: %d", c)
	}
	if c, _ := a.call(a.viewer, "POST", "/api/v1/ping-urls", map[string]any{"key": "web01/backup"}); c != 403 {
		t.Errorf("viewer: %d", c)
	}
}

// Every /api/v1/ping/SECRET... form in docs.js works with a real secret.
func TestDocsPingExample(t *testing.T) {
	b, err := os.ReadFile("static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	sec := string(b)
	sec = sec[strings.Index(sec, "<h3>Ping URLs</h3>"):]
	sec = sec[:strings.Index(sec, "` },")]
	forms := map[string]bool{}
	for _, m := range regexp.MustCompile(`/api/v1/ping/SECRET(/[a-z0-9]+)?`).FindAllStringSubmatch(sec, -1) {
		forms[m[1]] = true
	}
	if !forms[""] || !forms["/fail"] || !forms["/0"] || !forms["/3"] || !forms["/warning"] {
		t.Fatalf("forms: %v", forms)
	}
	a := newAPIEnv(t)
	a.s.Pings = ping.Open(a.dataDir)
	if c, r := a.call(a.admin, "PUT", "/api/v1/config/services/backup", map[string]any{"hosts": []string{"web01"}, "passive": true}); c != 200 {
		t.Fatalf("add service: %d %v", c, r)
	}
	_, r := a.call(a.admin, "POST", "/api/v1/ping-urls", map[string]any{"key": "web01/backup"})
	path := r["path"].(string)
	want := map[string]string{"": "OK", "/fail": "CRITICAL", "/0": "OK", "/3": "UNKNOWN", "/warning": "WARNING"}
	for f := range forms {
		if c, r := a.call("", "GET", path+f, nil); c != 200 || r["status"] != want[f] {
			t.Errorf("%s: %d %v", f, c, r)
		}
	}
}
