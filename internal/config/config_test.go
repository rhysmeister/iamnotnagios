package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func load(t *testing.T, yaml string) *Model {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(p, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, files, probs := Load(p)
	m := Resolve(cfg, files)
	m.Problems = append(probs, m.Problems...)
	return m
}

func TestResolveServicesAndMacros(t *testing.T) {
	m := load(t, `
hosts:
  - { name: web01, address: 10.0.0.1, environment: prod, groups: [web], ssh: { user: mon } }
  - { name: web02, address: 10.0.0.2, environment: prod, groups: [web], vars: { port: "8443" } }
commands:
  chk: { line: "check -H $HOSTADDRESS$ -p $ARG1$ -w $WARN$" }
checks:
  c1: { command: chk, args: { warn: "5" } }
services:
  - { name: app, host_groups: [web], command: chk, args: ["$PORT$"] }
  - { name: site, command: http, args: { url: "https://x" }, environment: staging }
`)
	if m.Problems.HasErrors() {
		// web01 has no PORT var -> expected error for web01/app
		found := false
		for _, p := range m.Problems {
			if strings.Contains(p.Message, "$PORT$") && strings.Contains(p.Object, "web01") {
				found = true
			}
		}
		if !found {
			t.Fatalf("unexpected problems: %v", m.Problems)
		}
	}
	o := m.ObjByKey["web02/app"]
	if o == nil || o.Macros["ARG1"] != "8443" || o.RunOn != "local" {
		t.Fatalf("bad web02/app: %+v", o)
	}
	if s := m.ObjByKey["site"]; s == nil || s.Environment != "staging" || s.Host != "" {
		t.Fatalf("bad hostless service: %+v", s)
	}
	if h := m.ObjByKey["web01"]; h == nil || h.Kind != "host" {
		t.Fatal("missing host check")
	}
	if len(m.HostGroups["web"].Members) != 2 {
		t.Fatal("host group membership")
	}
}

func TestErrorsHaveLocationsAndHints(t *testing.T) {
	m := load(t, `
hosts:
  - name: a
    adress: x
services:
  - { name: s, hosts: [b], command: htp }
`)
	var msgs []string
	for _, p := range m.Problems {
		msgs = append(msgs, p.String())
		if p.Severity == "error" && p.Line == 0 {
			t.Errorf("problem without line: %v", p)
		}
	}
	all := strings.Join(msgs, "\n")
	for _, want := range []string{`did you mean "address"`, `unknown host "b"`, `did you mean "http"`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
}

func TestExpand(t *testing.T) {
	out, unk := Expand("a $X$ $$5 $nope$", map[string]string{"X": "1"})
	if out != "a 1 $5 $nope$" || len(unk) != 1 || unk[0] != "NOPE" {
		t.Fatalf("%q %v", out, unk)
	}
}

func TestServiceGroupExtend(t *testing.T) {
	m := load(t, `
hosts:
  - { name: web01 }
  - { name: db01 }
services:
  - { name: http, hosts: [web01], command: dummy }
  - { name: pg, hosts: [db01], command: dummy }
service_groups:
  - { name: stack, extend: true, members: ["db01/*"] }   # before the declaration: order must not matter
  - { name: stack, description: The stack, members: ["web01/*"] }
  - { name: fresh, extend: true, members: ["web01/http"] } # extends nothing: declares it
`)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
	g := m.ServiceGroups["stack"]
	if g == nil || g.Description != "The stack" || strings.Join(g.Members, ",") != "web01/http,db01/pg" {
		t.Fatalf("stack: %+v", g)
	}
	if f := m.ServiceGroups["fresh"]; f == nil || len(f.Members) != 1 {
		t.Fatalf("fresh: %+v", f)
	}

	m = load(t, `
hosts: [{ name: web01 }]
services: [{ name: http, hosts: [web01], command: dummy }]
service_groups:
  - { name: stack, members: ["web01/*"] }
  - { name: stack, members: ["*/http"] }
`)
	found := false
	for _, p := range m.Problems {
		if p.Severity == "error" && strings.Contains(p.Message, "duplicate service group") && strings.Contains(p.Hint, "extend: true") {
			found = true
		}
	}
	if !found {
		t.Fatalf("a duplicate declaration without extend must be an error with a hint: %v", m.Problems)
	}
}
