package config

import (
	"strings"
	"testing"
)

func problemsFor(m *Model, prefix string) []string {
	var out []string
	for _, p := range m.Problems {
		if strings.HasPrefix(p.Object, prefix) || p.Object == "notifications" {
			out = append(out, p.Severity+": "+p.Message+" ("+p.Hint+")")
		}
	}
	return out
}

func TestWebhookOnlySubscription(t *testing.T) {
	m := load(t, `
notifications:
  webhooks:
    - { name: ops, type: Slack, url: "https://hooks.slack.com/services/T/B/X" }
    - { name: chat, type: msteams, url: "https://example.com/hook" }
  subscriptions:
    - { name: oncall, webhooks: [ops, chat] }
`)
	if p := problemsFor(m, "webhook"); len(p) != 0 {
		t.Fatal(p)
	}
	if p := problemsFor(m, "subscription"); len(p) != 0 {
		t.Fatalf("a webhook-only subscription needs no SMTP or recipients: %v", p)
	}
	w := m.Cfg.Notifications.Webhooks
	if w[0].Type != "slack" || w[1].Type != "teams" || w[0].Timeout.D().String() != "10s" {
		t.Errorf("normalised = %+v %+v", w[0], w[1])
	}
}

func TestWebhookErrors(t *testing.T) {
	cases := []struct{ yaml, want string }{
		{`{ name: a, type: slak, url: "https://x/y" }`, `unknown webhook type "slak" (did you mean "slack"?)`},
		{`{ name: a, type: slack }`, "webhook has no url"},
		{`{ name: a, url: "https://x/y", url_env: X }`, "set url or url_env, not both"},
		{`{ name: a, url: "hooks.slack.com/x" }`, "invalid webhook url"},
		{`{ name: a, type: slack, url: "https://x/y", body: "{}" }`, "slack webhook cannot set body"},
		{`{ name: a, url: "https://x/y", body: "{{ .Title " }`, "invalid body template"},
		{`{ name: a, url: "https://x/y", method: GET }`, `invalid method "GET"`},
		{`{ url: "https://x/y" }`, "webhook 1 needs a name"},
		{`{ name: a, url_env: IANN_TEST_SURELY_UNSET }`, "IANN_TEST_SURELY_UNSET (url_env) is not set"},
		{`{ name: a, url: "https://x/y", headers: { Authorization: "Bearer ${IANN_TEST_SURELY_UNSET}" } }`, "header Authorization uses unset environment variable(s) IANN_TEST_SURELY_UNSET"},
	}
	for _, c := range cases {
		m := load(t, "notifications:\n  webhooks:\n    - "+c.yaml+"\n")
		p := strings.Join(problemsFor(m, "webhook"), "\n")
		if !strings.Contains(p, c.want) {
			t.Errorf("%s:\n  got  %q\n  want %q", c.yaml, p, c.want)
		}
	}
}

func TestWebhookUnknownInSubscription(t *testing.T) {
	m := load(t, `
notifications:
  webhooks:
    - { name: ops-slack, type: slack, url: "https://x/y" }
  subscriptions:
    - { name: s, webhooks: [ops-slak] }
    - { name: empty }
`)
	p := strings.Join(problemsFor(m, "subscription"), "\n")
	if !strings.Contains(p, `unknown webhook "ops-slak"`) || !strings.Contains(p, `did you mean "ops-slack"?`) {
		t.Errorf("got %q", p)
	}
	if !strings.Contains(p, "subscription has no recipients") || !strings.Contains(p, "webhooks: [NAME]") {
		t.Errorf("got %q", p)
	}
}

func TestExpandEnvRefs(t *testing.T) {
	t.Setenv("IANN_T1", "abc")
	out, missing := ExpandEnvRefs("Bearer ${IANN_T1} $NOT ${IANN_TEST_SURELY_UNSET}")
	if out != "Bearer abc $NOT " || len(missing) != 1 || missing[0] != "IANN_TEST_SURELY_UNSET" {
		t.Errorf("got %q %v", out, missing)
	}
}

// rollup: 0s means "send immediately", not "use default_rollup".
func TestRollupZeroIsImmediate(t *testing.T) {
	m := load(t, `
notifications:
  default_rollup: 5m
  webhooks:
    - { name: h, url: "https://x/y" }
  subscriptions:
    - { name: now, webhooks: [h], rollup: 0s }
    - { name: default, webhooks: [h] }
    - name: block-style
      webhooks: [h]
      rollup: 0
`)
	got := map[string]string{}
	for _, s := range m.Cfg.Notifications.Subscriptions {
		got[s.Name] = s.Rollup.D().String()
	}
	if got["now"] != "0s" || got["block-style"] != "0s" || got["default"] != "5m0s" {
		t.Fatalf("rollups = %v", got)
	}
}
