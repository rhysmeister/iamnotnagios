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
