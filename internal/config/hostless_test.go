package config

import (
	"os"
	"strings"
	"testing"
)

// The "Hostless checks" example in the docs loads and means what the docs
// say about it.
func TestDocsHostlessExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	const start = "${code(`\n# Hostless checks"
	i := strings.Index(src, start)
	if i < 0 {
		t.Fatal("hostless example not found in docs.js")
	}
	ex := src[i+len("${code(`\n"):]
	ex = ex[:strings.Index(ex, "`)}")]
	m := load(t, "version: 1\nserver: { self_check: false }\nhosts:\n  - { name: web01, address: 10.0.0.1, check: none }\n"+ex)
	if len(m.Problems) > 0 {
		t.Fatalf("docs example has problems: %v", m.Problems)
	}
	for _, k := range []string{"shop.example.com", "payments-api", "estate-report", "nightly-etl"} {
		o := m.ObjByKey[k]
		if o == nil || o.Host != "" || o.Kind != "service" {
			t.Fatalf("%s: %+v", k, o)
		}
		if k != "nightly-etl" && o.RunOn != "local" {
			t.Errorf("%s runs %s, want local (the IANN server)", k, o.RunOn)
		}
	}
	if o := m.ObjByKey["shop.example.com"]; o.Environment != "prod" {
		t.Errorf("environment %q", o.Environment)
	}
	if o := m.ObjByKey["nightly-etl"]; !o.Passive || o.Freshness.Hours() != 26 {
		t.Errorf("nightly-etl: %+v", o)
	}
	if d := m.ObjByKey["estate-report"].DependsOn; len(d) != 1 || d[0] != "payments-api" {
		t.Errorf("estate-report depends on %v", d)
	}
	if g := m.ServiceGroups["websites"]; g == nil || len(g.Members) != 2 {
		t.Errorf("websites: %+v", g)
	}
}

func TestHostless(t *testing.T) {
	m := load(t, `
hosts:
  - { name: web01, address: 10.0.0.1, check: none }
  - { name: shop, address: 10.0.0.2, check: none }
services:
  - { name: shop, command: dummy }
  - { name: diskless, command: disk }
  - { name: disk-here, command: disk, run_on: local }
  - { name: site, command: dummy }
  - { name: remote, command: my-script, run_on: remote }
  - { name: addr, command: tcp, args: { host: "$HOSTADDRESS$", port: 80 } }
  - { name: on-web, hosts: [web01], command: dummy, depends_on: [site] }
commands:
  my-script: { line: /usr/local/bin/check_things }
service_groups:
  - { name: named, members: ["si*"] }
  - { name: slashed, members: ["*/si*"] }
`)
	want := map[string]string{
		"shop":     "has the name of host shop",
		"diskless": "measures the IANN server itself",
		"remote":   "run_on: remote but service is not attached to a host",
		"addr":     "undefined macro $HOSTADDRESS$",
	}
	for svc, msg := range want {
		found := false
		for _, p := range m.Problems {
			if strings.Contains(p.Object, svc) && strings.Contains(p.Message, msg) {
				found = true
			}
		}
		if !found {
			t.Errorf("no problem %q for %s in %v", msg, svc, m.Problems)
		}
	}
	for _, p := range m.Problems {
		if strings.Contains(p.Object, "disk-here") {
			t.Errorf("run_on: local should silence the warning: %v", p)
		}
	}
	if o := m.ObjByKey["web01/on-web"]; o == nil || len(o.DependsOn) != 1 || o.DependsOn[0] != "site" {
		t.Errorf("a service on a host depends on a hostless check by name: %+v", o)
	}
	if g := m.ServiceGroups["named"]; g == nil || len(g.Members) != 1 || g.Members[0] != "site" {
		t.Errorf("named: %+v", g)
	}
	if g := m.ServiceGroups["slashed"]; g != nil && len(g.Members) != 0 {
		t.Errorf("*/ patterns must not match hostless checks: %v", g.Members)
	}
}
