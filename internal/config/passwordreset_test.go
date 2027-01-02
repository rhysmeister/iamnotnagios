package config

import (
	"strings"
	"testing"
)

func TestPasswordResetSetting(t *testing.T) {
	const smtp = "notifications: { smtp: { host: smtp.example.com, from: iann@example.com } }\n"
	const base = "server: { base_url: https://iann.example.com }\n"
	warned := func(m *Model, text string) bool {
		for _, p := range m.Problems {
			if p.Severity == "warning" && strings.Contains(p.Message, text) {
				return true
			}
		}
		return false
	}
	for _, c := range []struct {
		name, yaml string
		on         bool
		warn       string
	}{
		{"default with email and base_url", smtp + base, true, ""},
		{"default without base_url: quietly off", smtp, false, ""},
		{"switched off", smtp + base + "auth: { password_reset: false }\n", false, ""},
		{"asked for, no smtp", base + "auth: { password_reset: true }\n", false, "no SMTP server"},
		{"asked for, no base_url", smtp + "auth: { password_reset: true }\n", false, "base_url is not set"},
	} {
		m := load(t, c.yaml)
		if got := m.Cfg.PasswordResetOn(); got != c.on {
			t.Errorf("%s: on = %v", c.name, got)
		}
		if c.warn != "" && !warned(m, c.warn) {
			t.Errorf("%s: no warning %q in %v", c.name, c.warn, m.Problems)
		}
		if c.warn == "" && warned(m, "password_reset") {
			t.Errorf("%s: unexpected warning %v", c.name, m.Problems)
		}
	}
}
