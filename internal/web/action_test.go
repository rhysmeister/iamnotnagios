package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
)

const actionConfig = `
environments: [{ name: prod }, { name: test }]
hosts:
  - { name: web01, address: 192.0.2.11, check: dummy, environment: prod, groups: [web] }
  - { name: web02, address: 192.0.2.12, check: dummy, environment: test, groups: [web] }
  - { name: db01, address: 192.0.2.21, check: dummy, environment: prod }
services:
  - { name: disk, hosts: [web01, db01], command: dummy }
`

func actionServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(p, []byte(actionConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	e := engine.New(p, filepath.Join(dir, "data"), nil)
	if pr := e.Reload("test"); pr.HasErrors() {
		t.Fatal(pr)
	}
	return &Server{Engine: e}
}

func actionCall(t *testing.T, s *Server, u *auth.User, body map[string]any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	s.action(w, httptest.NewRequest(http.MethodPost, "/api/action", bytes.NewReader(b)), u)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestCommentAction(t *testing.T) {
	s := actionServer(t)
	if c, out := actionCall(t, s, admin, map[string]any{"action": "comment", "keys": []string{"web01"}, "comment": "new PSU fitted"}); c != http.StatusOK || out["ok"] != true {
		t.Fatalf("comment: %d %v", c, out)
	}
	st := s.Engine.States([]string{"web01"})[0]
	if len(st.Comments) != 1 || st.Comments[0].User != "admin" {
		t.Fatalf("comments = %+v", st.Comments)
	}
	viewer := &auth.User{Username: "v", Role: auth.RoleViewer}
	if c, _ := actionCall(t, s, viewer, map[string]any{"action": "comment", "keys": []string{"web01"}, "comment": "x"}); c != http.StatusForbidden {
		t.Errorf("viewer comment: %d", c)
	}
	if c, out := actionCall(t, s, admin, map[string]any{"action": "delete_comment", "keys": []string{"web01"}, "id": st.Comments[0].ID}); c != http.StatusOK || out["ok"] != true {
		t.Fatalf("delete: %d %v", c, out)
	}
	if len(s.Engine.States([]string{"web01"})[0].Comments) != 0 {
		t.Error("comment not deleted")
	}
}

func TestAckActionOptions(t *testing.T) {
	s := actionServer(t)
	if c, _ := actionCall(t, s, admin, map[string]any{"action": "ack", "keys": []string{"web01"}, "expires": "soon"}); c != http.StatusBadRequest {
		t.Errorf("bad expires: %d", c)
	}
	// A valid expiry gets to the engine, which refuses a check that isn't failing.
	_, out := actionCall(t, s, admin, map[string]any{"action": "ack", "keys": []string{"web01"}, "expires": "4h", "sticky": false})
	if errs, _ := out["errors"].([]any); len(errs) != 1 || !strings.Contains(errs[0].(string), "not in a problem state") {
		t.Errorf("out = %v", out)
	}
}

func TestActionFilter(t *testing.T) {
	s := actionServer(t)
	comment := func(u *auth.User, f map[string]any) (int, map[string]any) {
		return actionCall(t, s, u, map[string]any{"action": "comment", "filter": f, "comment": "patched"})
	}
	commented := func() string {
		var ks []string
		for _, k := range []string{"web01", "web02", "db01", "web01/disk", "db01/disk"} {
			if len(s.Engine.States([]string{k})[0].Comments) > 0 {
				ks = append(ks, k)
			}
		}
		return strings.Join(ks, " ")
	}
	if c, out := comment(admin, map[string]any{"host_groups": []string{"web"}, "environments": []string{"prod"}}); c != http.StatusOK || out["matched"] != float64(2) {
		t.Fatalf("filter: %d %v", c, out)
	}
	if got := commented(); got != "web01 web01/disk" {
		t.Errorf("commented: %s", got)
	}
	if _, out := comment(admin, map[string]any{"services": []string{"disk"}}); out["matched"] != float64(2) {
		t.Errorf("services filter: %v", out)
	}
	if c, _ := comment(admin, map[string]any{}); c != http.StatusBadRequest {
		t.Errorf("empty filter: %d", c)
	}
	if c, _ := actionCall(t, s, admin, map[string]any{"action": "comment", "keys": []string{"web01"}, "filter": map[string]any{"hosts": []string{"*"}}, "comment": "x"}); c != http.StatusBadRequest {
		t.Errorf("keys and filter: %d", c)
	}
	// Users only reach what their environments allow.
	limited := &auth.User{Username: "op", Role: auth.RoleOperator, Environments: []string{"test"}}
	if _, out := comment(limited, map[string]any{"hosts": []string{"*"}}); out["matched"] != float64(1) {
		t.Errorf("limited user matched %v", out["matched"])
	}
	// Nothing is a problem yet: unhandled matches nothing.
	if c, _ := comment(admin, map[string]any{"unhandled": true}); c != http.StatusNotFound {
		t.Errorf("unhandled with no problems: %d", c)
	}
}

// The /api/action curl example in docs.js must be accepted as written.
func TestDocsActionExample(t *testing.T) {
	b, err := os.ReadFile("static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "https://iann.example.com/api/action")
	if i < 0 {
		t.Fatal("action example not found")
	}
	src = src[i:]
	start := strings.Index(src, "-d '") + len("-d '")
	body := src[start : start+strings.Index(src[start:], "'")]
	var req map[string]any
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("example body is not JSON: %v\n%s", err, body)
	}
	s := actionServer(t)
	// No problems yet, so nothing matches: but the request itself is valid.
	if c, _ := actionCall(t, s, admin, req); c != http.StatusNotFound {
		t.Errorf("example request: %d", c)
	}
	req["filter"].(map[string]any)["unhandled"] = false
	req["filter"].(map[string]any)["states"] = []string{"PENDING"}
	if c, out := actionCall(t, s, admin, req); c != http.StatusOK || out["matched"] != float64(3) { // web01, web02 and web01/disk
		t.Errorf("example with pending: %d %v", c, out)
	}
}

// A host in no group is sent with "groups": [], not null: the UI maps over it.
func TestSnapshotHostWithoutGroups(t *testing.T) {
	s := actionServer(t)
	w := httptest.NewRecorder()
	s.snapshot(w, httptest.NewRequest(http.MethodGet, "/api/snapshot", nil), admin)
	var doc struct {
		Hosts []struct {
			Name   string    `json:"name"`
			Groups *[]string `json:"groups"`
		} `json:"hosts"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	for _, h := range doc.Hosts {
		if h.Groups == nil {
			t.Errorf("%s: groups is null", h.Name)
		}
	}
}

func TestHealthEndpoint(t *testing.T) {
	s := actionServer(t) // not started: the scheduler has not run
	get := func(q string) (int, map[string]any) {
		w := httptest.NewRecorder()
		s.health(w, httptest.NewRequest(http.MethodGet, "/api/health"+q, nil))
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	c, out := get("")
	if c != http.StatusServiceUnavailable || out["ok"] != false || !strings.Contains(fmt.Sprint(out["reasons"]), "scheduler has stopped") {
		t.Errorf("health: %d %v", c, out)
	}
	if c, out := get("?verbose=1"); c != http.StatusServiceUnavailable || out["checks"] == nil {
		t.Errorf("verbose: %d %v", c, out)
	}
	if c, _ := get("?live=1"); c != http.StatusServiceUnavailable {
		t.Errorf("live: %d", c)
	}
}
