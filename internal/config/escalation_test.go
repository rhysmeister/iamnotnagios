package config

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestEscalationErrors(t *testing.T) {
	base := "notifications:\n  webhooks: [{ name: teams, type: teams, url: https://example.com/hook }]\n  subscriptions:\n    - name: s\n      to: [a@example.com]\n      escalate:\n%s\nhosts:\n  - { name: h, address: 10.0.0.1 }\n"
	for tiers, want := range map[string]string{
		"        - { to: [b@example.com] }": "escalate[0] needs 'after'",
		"        - { after: 1h, to: [b@example.com] }\n        - { after: 30m, to: [c@example.com] }": "escalate[1]: after 30m0s is not later than the tier before (1h0m0s)",
		"        - { after: 1h }":                    "escalate[0] has no recipients",
		"        - { after: 1h, webhooks: [temas] }": `escalate[0]: unknown webhook "temas"`,
		"        - { after: 1h, to: [nobody] }":      `escalate[0]: invalid email address "nobody"`,
	} {
		m := load(t, fmt.Sprintf(base, tiers))
		if !strings.Contains(fmt.Sprint(m.Problems), want) {
			t.Errorf("%s:\nwant %q in %v", tiers, want, m.Problems)
		}
	}
	m := load(t, fmt.Sprintf(base, "        - { after: 30m, to: [lead@example.com] }\n        - { after: 2h, webhooks: [teams] }"))
	if m.Problems.HasErrors() {
		t.Fatalf("valid tiers: %v", m.Problems)
	}
	if e := m.Cfg.Notifications.Subscriptions[0].Escalate; len(e) != 2 || e[1].After.D() != 2*time.Hour {
		t.Errorf("escalate = %+v", e)
	}
}

// The escalation example in docs.js must load.
func TestDocsEscalationExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "${code(`\nnotifications:\n  subscriptions:\n    - name: oncall\n      webhooks: [pagerduty]")
	if i < 0 {
		t.Fatal("escalation example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	ex := src[:strings.Index(src, "`)}")]
	ex = strings.Replace(ex, "notifications:\n", "notifications:\n  webhooks:\n    - { name: pagerduty, type: generic, url: https://events.example.com }\n    - { name: ops-managers-teams, type: teams, url: https://example.com/hook }\n", 1)
	ex += "hosts:\n  - { name: h, address: 10.0.0.1 }\n"
	m := load(t, ex)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
	if e := m.Cfg.Notifications.Subscriptions[0].Escalate; len(e) != 2 {
		t.Errorf("escalate = %+v", e)
	}
}
