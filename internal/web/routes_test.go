package web

import (
	"testing"

	"github.com/iann/iann/internal/notify"
)

const routesConfig = `
version: 1
server: { self_check: false }
environments: [ { name: prod }, { name: dev } ]
hosts:
  - { name: web01, address: 127.0.0.1, environment: prod, check: none }
services:
  - { name: disk, hosts: [web01], check: dummy }
notifications:
  webhooks:
    - { name: ops-slack, type: slack, url: "https://hooks.example.com/x" }
    - { name: env-hook, type: generic, url_env: IANN_TEST_UNSET_ROUTE_HOOK }
  subscriptions:
    - name: prod-oncall
      to: [oncall@example.com, second@example.com]
      environments: [prod]
      states: [CRITICAL, RECOVERY]
      escalate: [ { after: 30m, to: [lead@example.com], webhooks: [ops-slack] } ]
    - { name: everything, to: [all@example.com], webhooks: [env-hook] }
    - { name: dev-team, to: [dev@example.com], environments: [dev] }
    - { name: acks, webhooks: [ops-slack], states: [ACK] }
`

// GET /api/v1/routes answers "who gets notified about this check?" with the
// notifier's own matching.
func TestNotifyRoutes(t *testing.T) {
	a := newAPIEnvWith(t, routesConfig)
	n := notify.New()
	n.Reload(a.s.Engine.Model())
	a.s.Notifier = n

	c, r := a.call(a.admin, "GET", "/api/v1/routes?key=web01/disk", nil)
	if c != 200 {
		t.Fatalf("%d %v", c, r)
	}
	routes := r["routes"].([]any)
	byName := map[string]map[string]any{}
	for _, x := range routes {
		m := x.(map[string]any)
		byName[m["subscription"].(string)] = m
	}
	if len(routes) != 3 || byName["dev-team"] != nil {
		t.Fatalf("want prod-oncall, everything and acks: %v", routes)
	}
	kinds := func(name string) string {
		var out string
		for _, k := range byName[name]["kinds"].([]any) {
			out += k.(string) + " "
		}
		return out
	}
	if got := kinds("prod-oncall"); got != "CRITICAL RECOVERY " {
		t.Errorf("prod-oncall kinds = %q", got)
	}
	// No states: every problem and recovery, but not acks or downtimes.
	if got := kinds("everything"); got != "WARNING CRITICAL UNKNOWN RECOVERY " {
		t.Errorf("everything kinds = %q", got)
	}
	if got := kinds("acks"); got != "ACK " {
		t.Errorf("acks kinds = %q", got)
	}
	if to := byName["prod-oncall"]["to"].([]any); len(to) != 2 {
		t.Errorf("admin should see the addresses: %v", to)
	}
	if esc := byName["prod-oncall"]["escalate"].([]any); len(esc) != 1 || esc[0].(map[string]any)["to"].([]any)[0] != "lead@example.com" {
		t.Errorf("escalate = %v", esc)
	}
	if r["smtp_configured"] != false {
		t.Errorf("smtp_configured = %v", r["smtp_configured"])
	}
	if errs := r["webhook_errors"].(map[string]any); len(errs) != 1 || errs["env-hook"] == nil {
		t.Errorf("webhook_errors = %v", errs)
	}

	// A viewer sees the subscriptions, and counts instead of other people's addresses.
	c, r = a.call(a.viewer, "GET", "/api/v1/routes?key=web01/disk", nil)
	if c != 200 {
		t.Fatalf("viewer: %d %v", c, r)
	}
	for _, x := range r["routes"].([]any) {
		m := x.(map[string]any)
		if to, ok := m["to"].([]any); ok && len(to) > 0 {
			t.Errorf("viewer sees addresses in %s: %v", m["subscription"], to)
		}
		if m["subscription"] == "prod-oncall" {
			if m["hidden"].(float64) != 2 || m["esc_hidden"].([]any)[0].(float64) != 1 {
				t.Errorf("hidden counts: %v", m)
			}
			if esc := m["escalate"].([]any)[0].(map[string]any); esc["webhooks"].([]any)[0] != "ops-slack" {
				t.Errorf("viewer should still see the webhook: %v", esc)
			}
		}
	}
	if r["details"] != false {
		t.Error("details should be false for a viewer")
	}
	if c, _ := a.call(a.admin, "GET", "/api/v1/routes?key=nope", nil); c != 404 {
		t.Errorf("unknown key: %d", c)
	}
}
