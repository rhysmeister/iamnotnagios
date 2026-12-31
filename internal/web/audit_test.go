package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/iann/iann/internal/audit"
)

func TestAuditRoutesNamed(t *testing.T) {
	a := newAPIEnv(t)
	for _, p := range a.s.routes {
		if !strings.HasPrefix(p, "GET ") && routeActions[p] == "" {
			t.Errorf("%s has no audit action in routeActions", p)
		}
	}
	for p := range routeActions {
		if !strings.Contains(strings.Join(a.s.routes, "\n")+"\n", p+"\n") {
			t.Errorf("routeActions names %s, which is not a route", p)
		}
	}
}

func TestAuditLog(t *testing.T) {
	a := newAPIEnv(t)
	l, err := audit.Open(a.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	a.s.Audit = l
	login := func(user, pw string) int {
		b, _ := json.Marshal(map[string]string{"username": user, "password": pw})
		req, _ := http.NewRequest("POST", a.ts.URL+"/api/login", bytes.NewReader(b))
		req.Header.Set("X-IANN", "1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := login("root", "wrong-password"); c != 401 {
		t.Fatalf("bad login: %d", c)
	}
	if c := login("root", "a-long-password-1"); c != 200 {
		t.Fatalf("login: %d", c)
	}
	// A config change through the API with the "ansible" token, then the same again.
	host := map[string]any{"address": "127.0.0.2", "check": "none"}
	if c, r := a.call(a.admin, "PUT", "/api/v1/config/hosts/web02", host); c != 200 {
		t.Fatalf("put: %d %v", c, r)
	}
	host["address"] = "127.0.0.3"
	a.call(a.admin, "PUT", "/api/v1/config/hosts/web02", host)
	a.call(a.admin, "PUT", "/api/v1/config/settings/notifications", map[string]any{"default_renotify": "1h"})
	// An ack, and a viewer refused.
	a.call(a.admin, "POST", "/api/action", map[string]any{"action": "ack", "keys": []string{"web01"}, "comment": "on it", "expires": "1h"})
	a.call(a.viewer, "DELETE", "/api/v1/config/hosts/web02", nil)
	// GETs aren't audited.
	a.call(a.admin, "GET", "/api/v1/config/hosts", nil)

	got, _ := l.Read(audit.Query{})
	type row struct {
		user, auth, action, target, detail string
		ok                                 bool
	}
	want := []row{ // newest first
		{"watcher", "token:dash", "config.delete", "hosts/web02", "", false},
		{"root", "token:ansible", "ack", "web01", "on it; for 1h; no matching objects", false}, // web01 has no host check
		{"root", "token:ansible", "config.put", "settings/notifications", "changed: default_renotify", true},
		{"root", "token:ansible", "config.put", "hosts/web02", "changed: address", true},
		{"root", "token:ansible", "config.put", "hosts/web02", "created", true},
		{"root", "password", "login", "", "", true},
		{"root", "password", "login", "", "", false},
	}
	if len(got) != len(want) {
		for _, e := range got {
			t.Logf("%+v", e)
		}
		t.Fatalf("%d entries, want %d", len(got), len(want))
	}
	for i, w := range want {
		e := got[i]
		if e.User != w.user || e.Auth != w.auth || e.Action != w.action || e.Target != w.target || e.OK != w.ok || (w.detail != "" && e.Detail != w.detail) || e.IP != "127.0.0.1" {
			t.Errorf("entry %d = %+v, want %+v", i, e, w)
		}
	}
	if !strings.Contains(got[0].Detail, "role (viewer) does not allow") || got[0].Status != 403 {
		t.Errorf("refusal: %+v", got[0])
	}
	if got[6].Detail == "" || got[6].Status != 401 {
		t.Errorf("failed login: %+v", got[6])
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "a-long-password") || strings.Contains(string(b), "wrong-password") {
		t.Error("a password reached the audit log")
	}

	// The API: admins only, with filters.
	if c, _ := a.call(a.viewer, "GET", "/api/v1/audit", nil); c != 403 {
		t.Errorf("viewer: %d", c)
	}
	c, r := a.call(a.admin, "GET", "/api/v1/audit?action=config.&failed=0&since=1h", nil)
	if c != 200 || len(r["list"].([]any)) != 4 {
		t.Errorf("config.: %d %v", c, r)
	}
	_, r = a.call(a.admin, "GET", "/api/v1/audit?failed=1", nil)
	if len(r["list"].([]any)) != 3 {
		t.Errorf("failed: %v", r)
	}
	_, r = a.call(a.admin, "GET", "/api/v1/audit?user=nobody", nil)
	if len(r["list"].([]any)) != 0 {
		t.Errorf("nobody: %v", r)
	}
	if c, _ := a.call(a.admin, "GET", "/api/v1/audit?since=yesterday", nil); c != 400 {
		t.Errorf("bad since: %d", c)
	}

	// The curl example in docs.js.
	b, err = os.ReadFile("static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`"https://iann\.example\.com(/api/v1/audit\?[^"]+)"`).FindSubmatch(b)
	if m == nil {
		t.Fatal("audit example not found in docs.js")
	}
	c, r = a.call(a.admin, "GET", string(m[1]), nil)
	if c != 200 || len(r["list"].([]any)) != 4 {
		t.Errorf("docs example %s: %d %v", m[1], c, r)
	}
}
