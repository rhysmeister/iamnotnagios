package config

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestPassiveService(t *testing.T) {
	m := load(t, `
hosts:
  - { name: db01, address: 10.0.0.1 }
services:
  - { name: nightly-backup, hosts: [db01], passive: true, freshness: 26h }
  - { name: report, passive: true, max_attempts: 3 }
`)
	if m.Problems.HasErrors() {
		t.Fatal(m.Problems)
	}
	o := m.ObjByKey["db01/nightly-backup"]
	if o == nil || !o.Passive || o.Freshness != 26*time.Hour || o.MaxAttempts != 1 || o.RunOn != PassiveRunOn || o.Cluster != "" {
		t.Fatalf("backup: %+v", o)
	}
	if o := m.ObjByKey["report"]; o == nil || !o.Passive || o.Freshness != 0 || o.MaxAttempts != 3 {
		t.Errorf("report: %+v", o)
	}
	for cfg, want := range map[string]string{
		"{ name: x, hosts: [db01], passive: true, command: c }":    "a passive service runs nothing",
		"{ name: x, hosts: [db01], passive: true, run_on: local }": "a passive service runs nothing",
		"{ name: x, hosts: [db01], passive: true, freshness: 5s }": "too short",
		"{ name: x, hosts: [db01], command: c, freshness: 1h }":    "freshness is for passive services",
		"{ name: x, hosts: [db01] }":                               "or 'passive: true'",
	} {
		m := load(t, "commands: { c: { line: \"true\" } }\nhosts:\n  - { name: db01, address: 10.0.0.1 }\nservices:\n  - "+cfg+"\n")
		if !strings.Contains(fmt.Sprint(m.Problems), want) {
			t.Errorf("%s: want %q in %v", cfg, want, m.Problems)
		}
	}
}
