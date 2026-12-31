package config

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

const depsConfig = `
hosts:
  - { name: core-sw1, address: 10.0.0.1 }
  - { name: core-sw2, address: 10.0.0.2 }
  - { name: rack-sw, address: 10.0.1.1, parents: [core-sw1, core-sw2] }
  - { name: web01, address: 10.0.1.11, groups: [web] }
  - { name: db01, address: 10.0.1.21, parents: [rack-sw] }
host_groups:
  - { name: web, parents: [rack-sw] }
services:
  - { name: postgres, hosts: [db01], command: dummy }
  - { name: app, hosts: [web01], command: dummy, depends_on: [db01/postgres, web01] }
  - { name: cache, hosts: [web01], command: dummy, depends_on: [app] }
`

func TestDependencies(t *testing.T) {
	m := load(t, depsConfig)
	if m.Problems.HasErrors() {
		t.Fatal(m.Problems)
	}
	if got := m.Parents["rack-sw"]; !reflect.DeepEqual(got, []string{"core-sw1", "core-sw2"}) {
		t.Errorf("rack-sw parents = %v", got)
	}
	if got := m.Parents["web01"]; !reflect.DeepEqual(got, []string{"rack-sw"}) {
		t.Errorf("web01 parents (from its group) = %v", got)
	}
	if got := m.Children["rack-sw"]; len(got) != 2 {
		t.Errorf("rack-sw children = %v", got)
	}
	if got := m.ObjByKey["web01/app"].DependsOn; !reflect.DeepEqual(got, []string{"db01/postgres", "web01"}) {
		t.Errorf("app depends on %v", got)
	}
	if got := m.ObjByKey["web01/cache"].DependsOn; !reflect.DeepEqual(got, []string{"web01/app"}) {
		t.Errorf("cache (same-host name) depends on %v", got)
	}
	if got := m.Dependents["db01/postgres"]; !reflect.DeepEqual(got, []string{"web01/app"}) {
		t.Errorf("postgres dependents = %v", got)
	}
}

func TestDependencyErrors(t *testing.T) {
	cases := map[string]string{
		`unknown parent host "core-sw9"`: `
hosts:
  - { name: core-sw1, address: 10.0.0.1 }
  - { name: web01, address: 10.0.0.2, parents: [core-sw9] }`,
		"can't be its own parent": `
hosts:
  - { name: web01, address: 10.0.0.2, parents: [web01] }`,
		"parent loop: a → b → a": `
hosts:
  - { name: a, address: 10.0.0.1, parents: [b] }
  - { name: b, address: 10.0.0.2, parents: [a] }`,
		`depends_on: "nope" is not a known service`: `
hosts:
  - { name: web01, address: 10.0.0.2 }
services:
  - { name: app, hosts: [web01], command: dummy, depends_on: [nope] }`,
		"dependency loop": `
hosts:
  - { name: web01, address: 10.0.0.2 }
services:
  - { name: a, hosts: [web01], command: dummy, depends_on: [b] }
  - { name: b, hosts: [web01], command: dummy, depends_on: [a] }`,
		"unknown parent host \"gw\"": `
hosts:
  - { name: web01, address: 10.0.0.2, groups: [web] }
host_groups:
  - { name: web, parents: [gw] }`,
	}
	for want, cfg := range cases {
		m := load(t, cfg)
		if !strings.Contains(fmt.Sprint(m.Problems), want) {
			t.Errorf("want %q, got %v", want, m.Problems)
		}
	}
}

func TestFindCycle(t *testing.T) {
	if c := findCycle(map[string][]string{"a": {"b"}, "b": {"c"}, "c": {}}); c != nil {
		t.Errorf("no cycle, got %v", c)
	}
	if c := findCycle(map[string][]string{"a": {"b"}, "b": {"c"}, "c": {"b"}}); strings.Join(c, ",") != "b,c,b" {
		t.Errorf("cycle = %v", c)
	}
}

// The Dependencies example in docs.js must load and mean what it says.
func TestDocsDependenciesExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	start := "${code(`\nhosts:\n  - name: core-sw1"
	i := strings.Index(src, start)
	if i < 0 {
		t.Fatal("dependencies example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	ex := src[:strings.Index(src, "`)}")]
	ex = strings.Replace(ex, "hosts:\n", "hosts:\n  - { name: web01, address: 10.0.1.11 }\n", 1)
	m := load(t, ex)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
	if got := m.Parents["web01"]; !reflect.DeepEqual(got, []string{"rack-sw"}) {
		t.Errorf("web01 parents = %v", got)
	}
	if got := m.Parents["db01"]; !reflect.DeepEqual(got, []string{"core-sw1"}) {
		t.Errorf("db01 parents = %v", got)
	}
	if got := m.ObjByKey["web01/app"].DependsOn; !reflect.DeepEqual(got, []string{"db01/postgres"}) {
		t.Errorf("web01/app depends on %v", got)
	}
}
