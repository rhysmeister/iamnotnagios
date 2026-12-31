package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
)

func actionServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(p, []byte("hosts:\n  - { name: web01, address: 192.0.2.11, check: dummy }\n"), 0o644); err != nil {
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
