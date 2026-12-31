package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/downtime"
	"github.com/iann/iann/internal/engine"
)

func dtCall(t *testing.T, s *Server, u *auth.User, method, path string, body any, out any) int {
	t.Helper()
	var r *http.Request
	if body != nil {
		b, _ := json.Marshal(body)
		r = httptest.NewRequest(method, path, bytes.NewReader(b))
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	w := httptest.NewRecorder()
	switch method {
	case http.MethodGet:
		s.listDowntimes(w, r, u)
	case http.MethodPost:
		s.addDowntime(w, r, u)
	case http.MethodDelete:
		r.SetPathValue("id", path[len("/api/downtimes/"):])
		s.removeDowntime(w, r, u)
	}
	if out != nil && w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, w.Body.String())
		}
	}
	return w.Code
}

func TestDowntimeAPI(t *testing.T) {
	s, _ := newObjectsServer(t)
	var en downtime.Entry
	if c := dtCall(t, s, admin, http.MethodPost, "/api/downtimes", map[string]any{"keys": []string{"web01"}, "duration": "2h", "comment": "reboot"}, &en); c != http.StatusOK {
		t.Fatalf("add: %d", c)
	}
	if en.ID == "" || en.Author != admin.Username || !en.IncludeServices || en.End.Sub(en.Start).Hours() != 2 {
		t.Fatalf("entry = %+v", en)
	}
	var list []engine.DowntimeInfo
	dtCall(t, s, admin, http.MethodGet, "/api/downtimes", nil, &list)
	if len(list) != 1 || list[0].ID != en.ID || !list[0].Active {
		t.Fatalf("list = %+v", list)
	}

	for _, bad := range []map[string]any{
		{"keys": []string{"nope"}, "duration": "1h"},
		{"keys": []string{"web01"}},
		{"keys": []string{"web01"}, "duration": "soon"},
		{"keys": []string{"web01"}, "duration": "1h", "end": "2030-01-01 00:00"},
		{"keys": []string{"web01"}, "end": "2001-01-01 00:00"},
	} {
		if c := dtCall(t, s, admin, http.MethodPost, "/api/downtimes", bad, nil); c == http.StatusOK {
			t.Errorf("%v accepted", bad)
		}
	}

	if c := dtCall(t, s, admin, http.MethodDelete, "/api/downtimes/config:x", nil, nil); c != http.StatusBadRequest {
		t.Errorf("deleting a config downtime: %d", c)
	}
	if c := dtCall(t, s, admin, http.MethodDelete, "/api/downtimes/"+en.ID, nil, nil); c != http.StatusOK {
		t.Fatalf("remove: %d", c)
	}
	list = nil
	dtCall(t, s, admin, http.MethodGet, "/api/downtimes", nil, &list)
	if len(list) != 0 {
		t.Errorf("list after remove = %+v", list)
	}
}

// Users limited to some environments only see and change downtimes there.
func TestDowntimeAPIEnvironments(t *testing.T) {
	s, _ := newObjectsServer(t)
	dtCall(t, s, admin, http.MethodPost, "/api/downtimes", map[string]any{"keys": []string{"web01"}, "duration": "1h"}, nil)
	limited := &auth.User{Username: "bob", Role: auth.RoleOperator, Environments: []string{"elsewhere"}}
	var list []engine.DowntimeInfo
	dtCall(t, s, limited, http.MethodGet, "/api/downtimes", nil, &list)
	if len(list) != 0 {
		t.Errorf("bob sees %+v", list)
	}
	if c := dtCall(t, s, limited, http.MethodPost, "/api/downtimes", map[string]any{"keys": []string{"web02"}, "duration": "1h"}, nil); c != http.StatusNotFound {
		t.Errorf("bob scheduled a downtime on a host he can't see: %d", c)
	}
}
