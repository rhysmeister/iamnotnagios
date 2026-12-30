package config

import (
	"os"
	"strings"
	"testing"
)

func TestConnectionTypes(t *testing.T) {
	t.Setenv("WIN_PW", "secret")
	m := load(t, `
ssh: { user: iann }
docker: { socket: unix:///run/docker.sock }
kubectl: { context: lab, namespace: shop }
winrm: { user: 'LAB\monitor', password_env: WIN_PW }
kubernetes:
  - { name: prod, context: prod-ctx, kubeconfig: /etc/iann/kube }
hosts:
  - { name: web01, ssh: { port: 2222 } }                     # implied by the block
  - { name: web02, connection: ssh }
  - { name: cache05 }                                        # nothing: local
  - { name: app, connection: docker }                        # container = address
  - { name: db, docker: { container: db-1, user: postgres } }
  - { name: api, connection: kubectl, kubectl: { pod: api-0, container: app } }
  - { name: worker, kubectl: { cluster: prod, namespace: jobs } }
  - { name: win01, address: 10.0.0.9, connection: winrm }
  - { name: win02, winrm: { https: true, insecure: true, user: other, auth: basic } }
  - { name: gateway, connection: local }
`)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
	want := map[string]string{
		"web01": "ssh://iann@web01:2222", "web02": "ssh://iann@web02:22", "app": "docker://app", "db": "docker://postgres@db-1",
		"api": "kubectl://shop/api-0/app", "worker": "kubectl://jobs/worker", "win01": "winrm://LAB\\monitor@10.0.0.9:5985", "win02": "winrms://other@win02:5986",
	}
	for h, s := range want {
		c := m.HostConn[h]
		if c == nil {
			t.Errorf("%s: no connection", h)
			continue
		}
		if c.String() != s {
			t.Errorf("%s: %s, want %s", h, c, s)
		}
	}
	for _, h := range []string{"cache05", "gateway"} {
		if m.HostConn[h] != nil {
			t.Errorf("%s should run locally", h)
		}
	}
	if m.Hosts["gateway"].Connection != "local" || m.Hosts["app"].Connection != "docker" {
		t.Errorf("resolved connection field: %q %q", m.Hosts["gateway"].Connection, m.Hosts["app"].Connection)
	}
	if m.HostSSH["web01"] == nil || m.HostSSH["app"] != nil {
		t.Error("HostSSH should hold the ssh hosts only")
	}
	if d := m.HostConn["app"].Docker; d.Socket != "unix:///run/docker.sock" {
		t.Errorf("docker socket %q", d.Socket)
	}
	if k := m.HostConn["worker"].Kubectl; k.Context != "prod-ctx" || k.Kubeconfig != "/etc/iann/kube" {
		t.Errorf("kubectl cluster: %+v", k)
	}
	if w := m.HostConn["win02"].WinRM; w.Auth != "basic" || !w.Insecure || w.Password() != "secret" {
		t.Errorf("winrm: %+v", w)
	}
	if m.HostConn["win01"].OS() != "windows" || m.HostConn["app"].OS() != "linux" {
		t.Error("OS")
	}
}

func TestConnectionDefaults(t *testing.T) {
	m := load(t, `
defaults: { connection: ssh }
ssh: { user: iann }
hosts:
  - { name: web01 }
  - { name: optout, ssh: { enabled: false } }
  - { name: box, docker: {} }
`)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
	if m.HostConn["web01"] == nil || m.HostConn["web01"].Type != "ssh" {
		t.Error("defaults.connection: ssh not applied")
	}
	if m.HostConn["optout"] != nil {
		t.Error("ssh: { enabled: false } should run locally")
	}
	if m.HostConn["box"].Type != "docker" {
		t.Error("a docker block beats the default")
	}

	// The deprecated switch still works, with a warning.
	m = load(t, `
ssh: { user: iann, enable_for_all_hosts: true }
hosts: [ { name: web01 } ]
`)
	if m.HostConn["web01"] == nil || !hasProblem(m, "warning", "defaults: { connection: ssh }") {
		t.Fatalf("enable_for_all_hosts: %v", m.Problems)
	}
}

func TestConnectionErrors(t *testing.T) {
	m := load(t, `
defaults: { connection: telnet }
kubernetes:
  - { name: direct, server: https://k8s:6443, token_env: T }
hosts:
  - { name: a, connection: docker, ssh: { user: x } }
  - { name: b, ssh: { user: x }, docker: { container: c } }
  - { name: c, connection: rdp }
  - { name: d, connection: winrm }
  - { name: e, winrm: { user: u } }
  - { name: f, kubectl: { cluster: nope } }
  - { name: g, kubectl: { cluster: direct } }
  - { name: h, docker: { socket: "docker.sock" } }
  - { name: i, winrm: { user: u, password_env: UNSET_IANN_PW, auth: kerberos } }
`)
	for _, want := range []string{
		`invalid connection "telnet"`,
		"connection is docker, but the host has a 'ssh:' block",
		"several connection blocks (ssh, docker)",
		`invalid connection "rdp"`,
		"no WinRM user",
		"no WinRM password",
		`kubectl.cluster "nope" is not defined`,
		`kubectl.cluster "direct" has no kubeconfig`,
		`invalid docker socket "docker.sock"`,
		`invalid winrm.auth "kerberos"`,
	} {
		if !hasProblem(m, "error", want) {
			t.Errorf("missing error %q in %v", want, m.Problems)
		}
	}
	m = load(t, `
hosts:
  - { name: w, winrm: { user: u, password_env: UNSET_IANN_PW, auth: basic } }
`)
	if !hasProblem(m, "warning", "UNSET_IANN_PW") || !hasProblem(m, "warning", "basic authentication over HTTP") {
		t.Errorf("winrm warnings: %v", m.Problems)
	}
}

func TestBuiltinsFitTheOS(t *testing.T) {
	t.Setenv("WIN_PW", "x")
	m := load(t, `
winrm: { user: monitor, password_env: WIN_PW }
hosts:
  - { name: win01, connection: winrm, profiles: [windows] }
  - { name: box, connection: docker, profiles: [linux] }
services:
  - { name: bad-disk, hosts: [win01], command: disk }
  - { name: bad-svc, hosts: [box], command: win_service, args: { name: nginx } }
  - { name: ok-ping, hosts: [win01], command: tcp, args: { port: 5985 } }
  - { name: conn, hosts: [win01, box], command: connection }
  - { name: plugin, hosts: [win01], command: { line: "Get-Date" } }
`)
	if !hasProblem(m, "error", "builtin 'disk' is for Linux, but the check runs on host win01 (winrm), which is Windows") {
		t.Errorf("linux builtin on windows: %v", m.Problems)
	}
	if !hasProblem(m, "error", "builtin 'win_service' is for Windows") {
		t.Errorf("windows builtin on linux: %v", m.Problems)
	}
	for _, k := range []string{"win01/cpu", "win01/services", "win01/ok-ping", "win01/conn", "box/conn", "box/cpu"} {
		if m.ObjByKey[k] == nil {
			t.Errorf("missing %s", k)
		}
	}
	if o := m.ObjByKey["win01/cpu"]; o != nil && (o.RunOn != "remote" || o.Command.Builtin != "win_cpu") {
		t.Errorf("win01/cpu: %+v", o)
	}
	g := m.ServiceGroups[WindowsDefaultGroup]
	if g == nil || len(g.Members) != 5 {
		t.Fatalf("windows-default: %+v", g)
	}
	if lg := m.ServiceGroups[LinuxDefaultGroup]; lg == nil || contains(lg.Members, "win01/cpu") {
		t.Errorf("linux-default: %+v", lg)
	}
}

// The Connections example in docs.js must load and mean what it says.
func TestDocsConnectionsExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	start := "${code(`\ndefaults:\n  connection: ssh"
	i := strings.Index(src, start)
	if i < 0 {
		t.Fatal("connections example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	ex := strings.ReplaceAll(src[:strings.Index(src, "`)}")], `\\`, `\`) // a JS template literal
	t.Setenv("IANN_WINRM_PASSWORD", "x")
	m := load(t, ex)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
	want := map[string]string{"web01": "ssh://iann@web01:22", "cache05": "docker://cache05", "api": "kubectl://shop/api-0/app", "win01": `winrm://LAB\monitor@10.0.0.40:5985`}
	for h, s := range want {
		if c := m.HostConn[h]; c == nil || c.String() != s {
			t.Errorf("%s: %v, want %s", h, c, s)
		}
	}
	if m.HostConn["gateway"] != nil {
		t.Error("gateway should be local")
	}
	for _, k := range []string{"web01/cpu", "cache05/disk", "win01/services", "win01/disk"} {
		if m.ObjByKey[k] == nil {
			t.Errorf("missing %s", k)
		}
	}
}
