package config

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The docs' Compatibility section lists every deprecated field, and
// iann validate warns about each in the same terms.
func TestDeprecationsDocumented(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	sec := string(b)
	sec = sec[strings.Index(sec, "id: 'compatibility'"):]
	sec = sec[strings.Index(sec, "['Deprecated', 'Since'"):]
	sec = sec[:strings.Index(sec, "])}")]
	rows := regexp.MustCompile(`\['<code>([^<]+)</code>', '([^']+)', '([^']+)', '<code>([^<]+)</code>'\]`).FindAllStringSubmatch(sec, -1)
	if len(rows) != len(Deprecations) {
		t.Fatalf("docs list %d deprecations, Deprecations has %d", len(rows), len(Deprecations))
	}
	for i, d := range Deprecations {
		r := rows[i]
		if r[1] != d.Field || r[2] != d.Since || r[3] != d.Remove || r[4] != d.Use {
			t.Errorf("docs row %v, want %+v", r[1:], d)
		}
	}
	m := load(t, "ssh: { enable_for_all_hosts: true }\nhosts:\n  - { name: h, address: 10.0.0.1 }\n")
	found := false
	for _, p := range m.Problems {
		if strings.Contains(p.Message, "ssh.enable_for_all_hosts is deprecated since 1.0 and will be removed in 2.0") && strings.Contains(p.Hint, "defaults: { connection: ssh }") {
			found = true
		}
	}
	if !found {
		t.Errorf("no deprecation warning: %v", m.Problems)
	}
}

// The 1.0 renames: the old names still work, with a warning; the new names
// are used; both names with different values is an error.
func TestRenamedFields(t *testing.T) {
	m := load(t, `server: { tls_cert: a.crt, tls_key: a.key }
notifications:
  smtp: { host: mail, username: bob, password: pw, insecure_skip_verify: true }
`)
	s, sm := m.Cfg.Server, m.Cfg.Notifications.SMTP
	if s.TLSCertFile != "a.crt" || s.TLSKeyFile != "a.key" || sm.User != "bob" || !sm.Insecure || sm.Password != "pw" {
		t.Fatalf("old names not carried over: %+v %+v", s, sm)
	}
	if s.TLSCert != "" || sm.Username != "" || sm.InsecureSkipVerify {
		t.Errorf("old fields still set after resolving: %+v %+v", s, sm)
	}
	want := []string{"server.tls_cert ", "server.tls_key ", "notifications.smtp.username ", "notifications.smtp.password ", "notifications.smtp.insecure_skip_verify "}
	for _, w := range want {
		found := false
		for _, p := range m.Problems {
			if strings.HasPrefix(p.Message, w+"is deprecated") && p.Severity == "warning" {
				found = true
			}
		}
		if !found {
			t.Errorf("no deprecation warning for %s: %v", w, m.Problems)
		}
	}

	m = load(t, "server: { tls_cert_file: a.crt }\nnotifications:\n  smtp: { host: mail, user: bob, password_env: P, insecure: true }\n")
	for _, p := range m.Problems {
		if strings.Contains(p.Message, "deprecated") {
			t.Errorf("new names warned: %v", p)
		}
	}
	if m.Cfg.Server.TLSCertFile != "a.crt" || m.Cfg.Notifications.SMTP.User != "bob" {
		t.Error("new names not read")
	}

	m = load(t, "notifications:\n  smtp: { host: mail, user: bob, username: alice }\n")
	if !hasError(m, "notifications.smtp.username and notifications.smtp.user are both set") {
		t.Errorf("conflict not reported: %v", m.Problems)
	}
	m = load(t, "notifications:\n  smtp: { host: mail, user: bob, username: bob }\n")
	if hasError(m, "both set") {
		t.Errorf("same value reported as a conflict: %v", m.Problems)
	}
}

func hasError(m *Model, sub string) bool {
	for _, p := range m.Problems {
		if p.Severity == "error" && strings.Contains(p.Message, sub) {
			return true
		}
	}
	return false
}
