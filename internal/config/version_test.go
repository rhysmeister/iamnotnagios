package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigVersion(t *testing.T) {
	for _, c := range []struct{ yaml, want string }{
		{"hosts: []\n", ""},
		{"version: 1\n", ""},
		{"version: 2\n", "configuration version 2 is newer than this IANN understands"},
		{"version: 0\n", "unknown configuration version 0"},
	} {
		m := load(t, c.yaml)
		got := ""
		for _, p := range m.Problems {
			if p.Severity == "error" && strings.Contains(p.Message, "version") {
				got = p.Message
			}
		}
		if got != c.want {
			t.Errorf("%q: error %q, want %q", c.yaml, got, c.want)
		}
	}

	// In an included file it is ignored, with a warning.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "iann.yaml"), []byte("version: 1\ninclude: [more.yaml]\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "more.yaml"), []byte("version: 7\n"), 0o600)
	_, _, probs := Load(filepath.Join(dir, "iann.yaml"))
	warned := false
	for _, p := range probs {
		if p.Severity == "error" {
			t.Errorf("error: %v", p)
		}
		if strings.HasSuffix(p.File, "more.yaml") && strings.Contains(p.Message, "version is ignored in an included file") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("no warning for version in an included file: %v", probs)
	}
}
