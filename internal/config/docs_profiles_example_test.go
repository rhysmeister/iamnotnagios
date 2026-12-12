package config

import (
	"strings"
	"testing"
)

// Keeps the examples in the "Host profiles" section of
// internal/web/static/docs.js working. Update both together.
func TestDocsProfileExamples(t *testing.T) {
	m := load(t, `
ssh: { user: iann }
hosts:
  - name: web01
    address: 10.0.1.11
    ssh: { user: iann }        # profile checks run on the host over SSH
    profiles: [linux]          # that's all
  - { name: db01, ssh: { user: iann } }
  - { name: db02, ssh: { user: iann } }

host_groups:
  - name: databases
    members: ["db*"]
    profiles: [linux]          # every member gets the checks
  - { name: pg, members: ["db02"], profiles: [postgres-server] }

checks:
  linux-disk:                  # same name as the built-in: replaces it everywhere
    command: disk
    args: { path: all, warn: 85, crit: 95, exclude: "/mnt/*" }

services:
  - name: disk                 # same name as the profile service: wins on db01 only
    hosts: [db01]
    command: disk
    args: { path: /var/lib/postgresql, warn: 70, crit: 85 }

profiles:
  postgres-server:
    description: Linux basics plus PostgreSQL
    include: [linux]           # start from another profile
    exclude: [systemd]         # drop services by name (globs allowed)
    services:                  # same fields as services[], without hosts
      - { name: postgres, command: procs, args: { name: postgres } }
      - { name: swap, command: swap, args: { warn: 20 } }   # replaces linux's swap
`)
	if len(m.Problems) > 0 {
		t.Fatalf("problems: %v", m.Problems)
	}
	if n := len(servicesOf(m, "web01")); n != 11 {
		t.Fatalf("web01 has %d services, docs say 11", n)
	}
	if o := m.ObjByKey["db01/disk"]; o.Profile != "" || o.Args.Map["path"] != "/var/lib/postgresql" {
		t.Fatalf("db01/disk: %+v", o)
	}
	if o := m.ObjByKey["web01/disk"]; o.Args.Map["warn"] != "85" {
		t.Fatalf("web01/disk: %+v", o.Args)
	}
	// db02 gets linux (from databases) first, so its swap is linux's; postgres comes from pg.
	if got := strings.Join(servicesOf(m, "db02"), " "); !strings.Contains(got, "postgres") || !strings.Contains(got, "systemd") {
		t.Fatalf("db02: %s", got)
	}
}
