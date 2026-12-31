package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/sshx"
)

const objectsTestConfig = `
ssh: { user: iann }
hosts:
  - { name: web01, address: 192.0.2.11, check: none }
  - { name: web02, address: 192.0.2.12, check: none }
  - { name: db01, address: 192.0.2.21, check: none }
host_groups:
  - { name: core, members: [db01] }     # declared by the user: read-only in the UI
service_groups:
  - { name: ops, members: ["*/ping"] }
`

func newObjectsServer(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(cfgPath, []byte(objectsTestConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(dir, "data")
	sm, err := sshx.New(data)
	if err != nil {
		t.Fatal(err)
	}
	e := engine.New(cfgPath, data, sm)
	if p := e.Reload("test"); p.HasErrors() {
		t.Fatal(p)
	}
	return &Server{Engine: e, SSH: sm}, cfgPath
}

// objCall sends a request to one of the objects handlers and decodes the reply.
func objCall(t *testing.T, s *Server, method, path string, body any, out any) int {
	t.Helper()
	var r *http.Request
	if body != nil {
		b, _ := json.Marshal(body)
		r = httptest.NewRequest(method, path, bytes.NewReader(b))
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	parts := strings.Split(strings.TrimPrefix(strings.SplitN(path, "?", 2)[0], "/api/objects/"), "/")
	if len(parts) > 0 && parts[0] != "" && path != "/api/objects" {
		r.SetPathValue("kind", parts[0])
	}
	if len(parts) > 1 {
		r.SetPathValue("name", parts[1])
	}
	w := httptest.NewRecorder()
	switch {
	case method == http.MethodGet:
		s.objectsList(w, r, admin)
	case method == http.MethodPost:
		s.objectsPut(w, r, admin)
	case method == http.MethodDelete:
		s.objectsDelete(w, r, admin)
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, w.Body.String())
		}
	}
	return w.Code
}

func TestObjectsAddEditDelete(t *testing.T) {
	s, cfgPath := newObjectsServer(t)
	file := s.Engine.ObjectsFile()
	userCfg, _ := os.ReadFile(cfgPath)

	// The options for the forms.
	var list struct {
		Options struct {
			Hosts      []string
			HostGroups []objectRef `json:"host_groups"`
			Builtins   []builtinInfo
		}
	}
	objCall(t, s, "GET", "/api/objects", nil, &list)
	if strings.Join(list.Options.Hosts, ",") != "db01,web01,web02" {
		t.Errorf("hosts: %v", list.Options.Hosts)
	}
	if len(list.Options.HostGroups) == 0 || list.Options.HostGroups[0].Name != "core" || list.Options.HostGroups[0].UI {
		t.Errorf("host groups: %+v", list.Options.HostGroups)
	}

	// Add a host group.
	code := objCall(t, s, "POST", "/api/objects/hostgroup", map[string]any{"object": map[string]any{"name": "web", "description": "Web servers", "members": []string{"web*", " ", "web*"}}}, nil)
	if code != http.StatusOK {
		t.Fatalf("add host group: %d", code)
	}
	m := s.Engine.Model()
	if g := m.HostGroups["web"]; g == nil || g.Src.File != file || strings.Join(g.Members, ",") != "web01,web02" {
		t.Fatalf("host group web: %+v", g)
	}

	// A name the user's own file declares is refused, naming the file.
	var e struct{ Error string }
	if code := objCall(t, s, "POST", "/api/objects/hostgroup", map[string]any{"object": map[string]any{"name": "core"}}, &e); code != http.StatusConflict || !strings.Contains(e.Error, "iann.yaml") {
		t.Errorf("duplicate of a user group: %d %q", code, e.Error)
	}

	// A service group, and a service on the host group that joins it.
	if code := objCall(t, s, "POST", "/api/objects/servicegroup", map[string]any{"object": map[string]any{"name": "web-stack", "members": []string{"*/https"}}}, nil); code != http.StatusOK {
		t.Fatalf("add service group: %d", code)
	}
	svc := map[string]any{"name": "https", "command": "tcp", "args": map[string]string{"port": "443", " ": "x"}, "host_groups": []string{"web"}, "interval": "30s", "run_on": "auto"}
	if code := objCall(t, s, "POST", "/api/objects/service", map[string]any{"object": svc}, nil); code != http.StatusOK {
		t.Fatalf("add service: %d", code)
	}
	m = s.Engine.Model()
	if o := m.ObjByKey["web02/https"]; o == nil || o.Args.Map["port"] != "443" || o.Src.File != file {
		t.Fatalf("web02/https: %+v", o)
	}
	if g := m.ServiceGroups["web-stack"]; g == nil || len(g.Members) != 2 {
		t.Fatalf("web-stack: %+v", g)
	}

	// An invalid service is refused with the configuration's own problems;
	// nothing is written.
	before, _ := os.ReadFile(file)
	var bad struct {
		Error    string
		Problems []objectProblem
	}
	code = objCall(t, s, "POST", "/api/objects/service", map[string]any{"object": map[string]any{"name": "broken", "command": "no-such-command", "hosts": []string{"web01"}}}, &bad)
	if code != http.StatusUnprocessableEntity || len(bad.Problems) == 0 || !bad.Problems[0].New || bad.Problems[0].File != file {
		t.Fatalf("invalid service: %d %+v", code, bad)
	}
	if after, _ := os.ReadFile(file); !bytes.Equal(before, after) {
		t.Fatal("a refused change must not be written")
	}
	// Checks this package makes itself.
	for _, obj := range []map[string]any{
		{"name": "x"}, // neither check nor command
		{"name": "x", "command": "tcp", "check": "y"}, // both
		{"name": "x", "command": "tcp", "interval": "soon"},
		{"name": "bad name", "command": "tcp"},
	} {
		if code := objCall(t, s, "POST", "/api/objects/service", map[string]any{"object": obj}, &e); code != http.StatusBadRequest {
			t.Errorf("%v: %d %s", obj, code, e.Error)
		}
	}

	// A dry run shows the YAML and writes nothing.
	var dry struct{ YAML string }
	objCall(t, s, "POST", "/api/objects/hostgroup", map[string]any{"object": map[string]any{"name": "db", "members": []string{"db*"}}, "dry_run": true}, &dry)
	if !strings.Contains(dry.YAML, "name: db") {
		t.Errorf("dry run yaml:\n%s", dry.YAML)
	}
	if s.Engine.Model().HostGroups["db"] != nil {
		t.Error("a dry run must not apply anything")
	}

	// Renaming a host group updates the file's own references to it.
	if code := objCall(t, s, "POST", "/api/objects/hostgroup", map[string]any{"original": "web", "object": map[string]any{"name": "frontend", "members": []string{"web*"}}}, nil); code != http.StatusOK {
		t.Fatalf("rename: %d", code)
	}
	m = s.Engine.Model()
	if m.HostGroups["web"] != nil || m.ObjByKey["web01/https"] == nil {
		t.Fatalf("after rename the service must still apply to the group's hosts: %v", m.ObjByKey["web01/https"])
	}
	b, _ := os.ReadFile(file)
	if !strings.Contains(string(b), "- frontend") || strings.Contains(string(b), "- web\n") {
		t.Errorf("rename not followed in the file:\n%s", b)
	}

	// Edit a service (change its interval).
	svc["interval"] = "2m"
	svc["host_groups"] = []string{"frontend"}
	if code := objCall(t, s, "POST", "/api/objects/service", map[string]any{"original": "https", "object": svc}, nil); code != http.StatusOK {
		t.Fatalf("edit service: %d", code)
	}
	if o := s.Engine.Model().ObjByKey["web01/https"]; o == nil || o.Interval.String() != "2m0s" {
		t.Fatalf("edited interval: %+v", o)
	}

	// Delete: the user's own group is refused; the UI's go, with their references.
	if code := objCall(t, s, "DELETE", "/api/objects/hostgroup/core", nil, &e); code != http.StatusBadRequest || !strings.Contains(e.Error, "iann.yaml") {
		t.Errorf("delete user group: %d %q", code, e.Error)
	}
	if code := objCall(t, s, "DELETE", "/api/objects/servicegroup/web-stack", nil, nil); code != http.StatusOK {
		t.Fatalf("delete service group: %d", code)
	}
	if code := objCall(t, s, "DELETE", "/api/objects/service/https", nil, nil); code != http.StatusOK {
		t.Fatalf("delete service: %d", code)
	}
	if code := objCall(t, s, "DELETE", "/api/objects/hostgroup/frontend", nil, nil); code != http.StatusOK {
		t.Fatalf("delete host group: %d", code)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("an empty objects file is removed")
	}
	if got, _ := os.ReadFile(cfgPath); !bytes.Equal(got, userCfg) {
		t.Fatal("the user's own config file must never be written")
	}
}

// With an error already in the user's files, nothing can be applied, and
// the reply says the error is not this change's.
func TestObjectsWithBrokenConfig(t *testing.T) {
	s, cfgPath := newObjectsServer(t)
	f, _ := os.OpenFile(cfgPath, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("services:\n  - { name: oops, hosts: [web01], command: no-such-command }\n")
	f.Close()
	var bad struct {
		Error    string
		Problems []objectProblem
	}
	code := objCall(t, s, "POST", "/api/objects/hostgroup", map[string]any{"object": map[string]any{"name": "web", "members": []string{"web*"}}}, &bad)
	if code != http.StatusUnprocessableEntity || !strings.Contains(bad.Error, "already has errors") || len(bad.Problems) == 0 || bad.Problems[0].New {
		t.Fatalf("%d %+v", code, bad)
	}
}

func TestBuiltinArgs(t *testing.T) {
	for desc, want := range map[string][]string{
		"TCP connect (args: host, port, warn_ms, crit_ms, send, expect)":                                 {"host", "port", "warn_ms", "crit_ms", "send", "expect"},
		"Disk space via df (args: path ('all' = every local filesystem), exclude, warn, crit) - percent": {"path", "exclude", "warn", "crit"},
		"Load average (args: warn, crit as 'l1,l5,l15', per_cpu: true)":                                  {"warn", "crit", "per_cpu"},
		"Clock offset from the IANN server (args: warn, crit in seconds)":                                {"warn", "crit"},
		"SSH login test using IANN's credentials":                                                        {},
	} {
		if got := builtinArgs(desc); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %v\nwant %v", desc, got, want)
		}
	}
}
