package config

import (
	"sort"
	"strings"
	"testing"
)

func servicesOf(m *Model, host string) []string {
	var n []string
	for _, o := range m.Objects {
		if o.Kind == "service" && o.Host == host {
			n = append(n, o.Name)
		}
	}
	sort.Strings(n)
	return n
}

func hasProblem(m *Model, sev, substr string) bool {
	for _, p := range m.Problems {
		if p.Severity == sev && strings.Contains(p.Message+" "+p.Hint, substr) {
			return true
		}
	}
	return false
}

func TestLinuxProfileOneLine(t *testing.T) {
	m := load(t, `
hosts:
  - { name: web01, ssh: { user: iann }, profiles: [linux] }
`)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
	want := "clock cpu disk disk-io inodes load memory processes swap systemd uptime"
	if got := strings.Join(servicesOf(m, "web01"), " "); got != want {
		t.Fatalf("services: %s", got)
	}
	d := m.ObjByKey["web01/disk"]
	if d.RunOn != "remote" || d.Profile != "linux" || d.Args.Map["path"] != "all" || d.CommandName != "disk" || d.Src.String() != "built-in" {
		t.Fatalf("disk: %+v", d)
	}
	if !contains(d.Groups, "system") || !contains(m.ServiceGroups["capacity"].Members, "web01/disk") {
		t.Fatalf("groups: %v", d.Groups)
	}
}

func TestProfileViaHostGroupOverridesAndCustomProfiles(t *testing.T) {
	m := load(t, `
ssh: { user: iann, enable_for_all_hosts: true }
checks:
  linux-disk:                      # tune the built-in check for every host
    command: disk
    args: { path: all, warn: 85, crit: 95 }
profiles:
  db:
    include: [linux]
    exclude: [systemd, clock]
    services:
      - { name: postgres, command: procs, args: { name: postgres } }
      - { name: swap, command: swap, args: { warn: 20 } }     # replaces linux's swap
hosts:
  - { name: db01, groups: [databases] }
  - { name: db02, groups: [databases] }
host_groups:
  - { name: databases, profiles: [db] }
services:
  - name: disk                     # explicit service wins on db02
    hosts: [db02]
    command: disk
    args: { path: /data, warn: 70 }
`)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
	got := strings.Join(servicesOf(m, "db01"), " ")
	if got != "cpu disk disk-io inodes load memory postgres processes swap uptime" {
		t.Fatalf("db01 services: %s", got)
	}
	if o := m.ObjByKey["db01/disk"]; o.Args.Map["warn"] != "85" || o.Profile != "db" {
		t.Fatalf("user check should replace built-in: %+v", o.Args)
	}
	if o := m.ObjByKey["db01/swap"]; o.Args.Map["warn"] != "20" {
		t.Fatalf("profile service should replace included one: %+v", o.Args)
	}
	if o := m.ObjByKey["db02/disk"]; o.Args.Map["path"] != "/data" || o.Profile != "" {
		t.Fatalf("explicit service should win: %+v %q", o.Args, o.Profile)
	}
}

func TestProfileErrors(t *testing.T) {
	m := load(t, `
profiles:
  a: { include: [b] }
  b: { include: [a] }
  bad:
    services:
      - { name: x, hosts: [web01], command: cpu }
      - { name: y, check: no-such-check }
hosts:
  - { name: web01, address: 10.0.0.5, profiles: [linx] }
`)
	for _, want := range []struct{ sev, msg string }{
		{"error", `unknown profile "linx"`},
		{"error", `did you mean "linux"?`},
		{"error", "include cycle"},
		{"error", "cannot list hosts"},
		{"error", `unknown check or command "no-such-check"`},
	} {
		if !hasProblem(m, want.sev, want.msg) {
			t.Errorf("missing %s %q in %v", want.sev, want.msg, m.Problems)
		}
	}
}

func TestProfileWithoutSSHWarns(t *testing.T) {
	m := load(t, `
hosts:
  - { name: web01, address: 10.0.0.5, profiles: [linux] }
  - { name: localhost, address: 127.0.0.1, profiles: [linux] }
  - { name: gateway, address: 10.0.0.1, connection: local, profiles: [linux] }
`)
	if !hasProblem(m, "warning", "IANN server") {
		t.Fatalf("expected a no-connection warning: %v", m.Problems)
	}
	n := 0
	for _, p := range m.Problems {
		if strings.Contains(p.Message, "no connection") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("only web01 should warn (not localhost, nor gateway with connection: local); got %d warnings", n)
	}
}

func TestLinuxDefaultServiceGroup(t *testing.T) {
	m := load(t, `
ssh: { user: iann }
profiles:
  db:
    include: [linux]
    exclude: [systemd]
    services:
      - { name: postgres, command: tcp, args: { port: 5432 } }
  other:
    services:
      - { name: cpu, command: tcp, args: { port: 1 } }   # named like a basic, not from linux
hosts:
  - { name: web01, profiles: [linux] }
  - { name: db01, profiles: [db] }
  - { name: misc, address: 192.0.2.9, profiles: [other] }
services:
  - { name: memory, hosts: [misc], command: tcp, args: { port: 2 } }
`)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
	g := m.ServiceGroups[LinuxDefaultGroup]
	if g == nil {
		t.Fatal("no linux-default group")
	}
	members := strings.Join(g.Members, " ")
	for _, want := range []string{"web01/cpu", "web01/systemd", "web01/disk", "db01/memory", "db01/clock"} {
		if !contains(g.Members, want) {
			t.Errorf("%s missing from %s", want, members)
		}
	}
	for _, not := range []string{"db01/systemd", "db01/postgres", "misc/cpu", "misc/memory"} {
		if contains(g.Members, not) {
			t.Errorf("%s must not be in linux-default", not)
		}
	}
	if !contains(m.ObjByKey["web01/load"].Groups, LinuxDefaultGroup) {
		t.Error("checks list the group too")
	}
	if g.Description == "" {
		t.Error("built-in group has a description")
	}

	// Nothing with the linux profile: no group.
	if m := load(t, "hosts:\n  - { name: a, address: 192.0.2.1 }\n"); m.ServiceGroups[LinuxDefaultGroup] != nil {
		t.Error("linux-default without any linux host")
	}

	// Your own linux-default replaces the built-in one; extend adds to it.
	own := load(t, `
hosts:
  - { name: web01, ssh: { user: iann }, profiles: [linux] }
service_groups:
  - { name: linux-default, members: ["*/cpu"] }
`)
	if got := strings.Join(own.ServiceGroups[LinuxDefaultGroup].Members, " "); got != "web01/cpu" || own.Problems.HasErrors() {
		t.Errorf("own group: %q %v", got, own.Problems)
	}
	ext := load(t, `
hosts:
  - { name: web01, ssh: { user: iann }, profiles: [linux] }
  - { name: x, address: 192.0.2.1 }
services:
  - { name: ping-x, hosts: [x], command: ping }
service_groups:
  - { name: linux-default, extend: true, members: [ping-x] }
`)
	if g := ext.ServiceGroups[LinuxDefaultGroup]; g == nil || !contains(g.Members, "x/ping-x") || !contains(g.Members, "web01/cpu") || ext.Problems.HasErrors() {
		t.Errorf("extend: %+v %v", g, ext.Problems)
	}
}
