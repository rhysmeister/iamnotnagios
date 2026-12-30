//go:build !windows

package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/register"
	"github.com/iann/iann/internal/sshx"
)

// newConnWizardServer has a fake kubectl: "get pod" prints a pod IP (or
// fails like kubectl for a pod called missing) and "exec" runs the command
// with the local sh, so discovery and the connection test run for real.
func newConnWizardServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "kubectl")
	script := `#!/bin/sh
for a in "$@"; do last="$a"; done
case " $* " in
  *" missing "*) echo 'Error from server (NotFound): pods "missing" not found' >&2; exit 1 ;;
  *" get pod "*) printf 127.0.0.1 ;;
  *" exec "*) exec /bin/sh -c "$last" ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "ssh: { user: iann }\nkubectl: { binary: " + bin + ", namespace: apps }\nwinrm: { user: monitor }\n"
	cfgPath := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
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
	return &Server{Engine: e, SSH: sm}
}

func TestHostWizardKubectl(t *testing.T) {
	s := newConnWizardServer(t)

	var meta map[string]any
	call(t, s.hostsWizard, "GET", "/api/hosts/wizard", nil, &meta)
	oses := map[string]string{}
	for _, p := range meta["profiles"].([]any) {
		pm := p.(map[string]any)
		os, _ := pm["os"].(string)
		oses[pm["name"].(string)] = os
	}
	if oses["linux"] != "linux" || oses["windows"] != "windows" {
		t.Errorf("profile OS: %v", oses)
	}
	if k := meta["connections"].(map[string]any)["kubectl"].(map[string]any); k["namespace"] != "apps" || k["found"] != true {
		t.Errorf("kubectl defaults: %v", k)
	}

	var disc struct{ Results []discoverResult }
	q := discoverReq{Addresses: []string{"web-0", "other/db-0", "missing"}, Conn: &register.Conn{Type: "kubectl", Kubectl: &register.KubectlEntry{Container: "app"}}}
	call(t, s.hostsDiscover, "POST", "/api/hosts/discover", q, &disc)
	if len(disc.Results) != 3 {
		t.Fatalf("results: %+v", disc.Results)
	}
	web, db, missing := disc.Results[0], disc.Results[1], disc.Results[2]
	if !web.OK || web.Address != "127.0.0.1" || web.Conn == nil || web.Conn.Kubectl.Pod != "web-0" || web.Conn.Kubectl.Container != "app" || web.OS != "linux" || web.Target != "web-0" {
		t.Fatalf("web-0: %+v (conn %+v)", web, web.Conn)
	}
	if !db.OK || db.Conn.Kubectl.Namespace != "other" || db.Conn.Kubectl.Pod != "db-0" {
		t.Fatalf("other/db-0: %+v", db)
	}
	if missing.OK || missing.ErrorKind != "conn_connect" || !strings.Contains(missing.Hint, "pod name") {
		t.Fatalf("a missing pod must fail with a hint: %+v", missing)
	}

	reg := registerReq{Profiles: []string{"linux"}}
	reg.Hosts = []registerHost{{Name: "web-0", Address: web.Address, Conn: web.Conn,
		Services: []register.PortService{{Name: "http", Kind: register.KindHTTP, Port: 8080}}}}
	reg.DryRun = true
	var dry struct{ YAML string }
	call(t, s.hostsRegister, "POST", "/api/hosts/register", reg, &dry)
	for _, want := range []string{"kubectl:", "pod: web-0", "container: app"} {
		if !strings.Contains(dry.YAML, want) {
			t.Errorf("hosts.yaml lacks %q:\n%s", want, dry.YAML)
		}
	}
	if strings.Contains(dry.YAML, "ssh:") {
		t.Errorf("a kubectl host must not get an ssh block:\n%s", dry.YAML)
	}

	reg.DryRun = false
	var res struct {
		OK      bool
		Results []registerResult
	}
	call(t, s.hostsRegister, "POST", "/api/hosts/register", reg, &res)
	if !res.OK || !res.Results[0].Connected || res.Results[0].KeyInstalled {
		t.Fatalf("register: %+v", res)
	}
	m := s.Engine.Model()
	c := m.HostConn["web-0"]
	if c == nil || c.Type != "kubectl" || c.Kubectl.Namespace != "apps" || c.Kubectl.Pod != "web-0" {
		t.Fatalf("registered connection: %+v", c)
	}
	if m.ObjByKey["web-0/cpu"] == nil || m.ObjByKey["web-0/http"] == nil {
		t.Error("profile and port checks missing")
	}
}

func TestHostWizardWinRMErrors(t *testing.T) {
	s := newConnWizardServer(t)
	var disc struct{ Results []discoverResult }
	q := discoverReq{Addresses: []string{"127.0.0.1:1"}, Conn: &register.Conn{Type: "winrm", WinRM: &register.WinRMEntry{User: "monitor", PasswordEnv: "s3cret!"}}}
	call(t, s.hostsDiscover, "POST", "/api/hosts/discover", q, &disc)
	if r := disc.Results[0]; r.OK || !strings.Contains(r.Error, "not an environment variable name") {
		t.Fatalf("a password instead of a variable name must be refused: %+v", r)
	}
	q.Conn.WinRM.PasswordEnv = "IANN_TEST_UNSET_WINRM_PASSWORD"
	call(t, s.hostsDiscover, "POST", "/api/hosts/discover", q, &disc)
	if r := disc.Results[0]; r.OK || r.OS != "windows" || r.Conn == nil || r.Conn.WinRM.Port != 1 || !strings.Contains(r.Error+r.Hint, "IANN_TEST_UNSET_WINRM_PASSWORD") {
		t.Fatalf("an unset password variable must be named: %+v", r)
	}

	// A process check can't be registered for a Windows host.
	reg := registerReq{DryRun: true}
	reg.Hosts = []registerHost{{Name: "win01", Address: "10.0.0.5", Conn: &register.Conn{Type: "winrm", WinRM: &register.WinRMEntry{User: "monitor", PasswordEnv: "P"}},
		Services: []register.PortService{{Name: "app", Kind: register.KindProcs, Port: 8080, Process: "app"}}}}
	if code := call(t, s.hostsRegister, "POST", "/api/hosts/register", reg, nil); code != 400 {
		t.Fatalf("procs on Windows: status %d", code)
	}
}
