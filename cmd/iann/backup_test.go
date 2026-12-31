package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/iann/iann/internal/scaffold"
)

// The starter configuration backs up and restores into a configuration
// that validates, with its data.
func TestBackupRestoreCLI(t *testing.T) {
	src := t.TempDir()
	if _, err := scaffold.Write(src); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(src, "iann.yaml")
	os.MkdirAll(filepath.Join(src, "data", "history"), 0o700)
	os.WriteFile(filepath.Join(src, "data", "users.json"), []byte(`{"version":1,"data":[]}`), 0o600)
	os.WriteFile(filepath.Join(src, "data", "history", "events-2026-12-31.jsonl"), []byte(`{"id":1}`+"\n"), 0o600)
	out := filepath.Join(t.TempDir(), "b.tar.gz")
	if err := cmdBackup([]string{"-c", cfg, "-o", out}); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(out); fi.Mode().Perm() != 0o600 {
		t.Errorf("backup mode %v", fi.Mode())
	}
	if err := cmdBackup([]string{"-c", cfg, "-o", out}); err == nil {
		t.Error("an existing backup was overwritten")
	}
	dst := t.TempDir()
	if err := cmdRestore([]string{"-to", dst, out}); err != nil {
		t.Fatal(err)
	}
	if err := cmdValidate([]string{"-c", filepath.Join(dst, "iann.yaml")}); err != nil {
		t.Errorf("restored configuration: %v", err)
	}
	for _, f := range []string{"conf.d", "data/users.json", "data/history/events-2026-12-31.jsonl"} {
		if _, err := os.Stat(filepath.Join(dst, f)); err != nil {
			t.Error(err)
		}
	}
	if err := cmdRestore([]string{"-to", dst, out}); err == nil {
		t.Error("restored over existing files without -force")
	}
	if err := cmdRestore([]string{"-to", dst, "-force", out}); err != nil {
		t.Error(err)
	}
}

// Every iann backup / iann restore line in the docs uses flags that exist.
func TestDocsBackupCommands(t *testing.T) {
	b, err := os.ReadFile("../../internal/web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	sec := string(b)
	sec = sec[strings.Index(sec, "id: 'backup'"):]
	sec = sec[:strings.Index(sec, "id: 'cli'")]
	known := map[string]map[string]bool{
		"backup":  {"-c": true, "-o": true, "-no-history": true},
		"restore": {"-to": true, "-data": true, "-force": true, "-list": true},
	}
	n := 0
	for _, m := range regexp.MustCompile(`iann (backup|restore)((?: [^\s<&|#]+)*)`).FindAllStringSubmatch(sec, -1) {
		for _, w := range strings.Fields(m[2]) {
			if strings.HasPrefix(w, "-") && !known[m[1]][w] {
				t.Errorf("iann %s: unknown flag %s in %q", m[1], w, m[0])
			}
		}
		n++
	}
	if n < 6 {
		t.Errorf("only %d commands found", n)
	}
}
