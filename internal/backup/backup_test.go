package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, p, s string, mode os.FileMode) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte(s), mode); err != nil {
		t.Fatal(err)
	}
}

func TestBackupRestore(t *testing.T) {
	src := t.TempDir()
	write(t, filepath.Join(src, "iann.yaml"), "server: { data_dir: ./data }\n", 0o644)
	write(t, filepath.Join(src, "conf.d/web.yaml"), "hosts: []\n", 0o644)
	write(t, filepath.Join(src, "theme.css"), "/* theme */", 0o644)
	outside := filepath.Join(t.TempDir(), "id_ed25519")
	write(t, outside, "key", 0o600)
	data := filepath.Join(src, "data")
	write(t, filepath.Join(data, "users.json"), `{"version":1,"data":[]}`, 0o600)
	write(t, filepath.Join(data, "state.json"), `{"version":1,"data":{"version":2}}`, 0o600)
	write(t, filepath.Join(data, "sessions.json"), `{"version":1,"data":{}}`, 0o600)
	write(t, filepath.Join(data, "users.json.v0.bak"), `[]`, 0o600)
	write(t, filepath.Join(data, "history/events-2026-12-31.jsonl"), `{"id":1}`+"\n", 0o600)
	write(t, filepath.Join(data, "ssh/id_ed25519"), "iann key", 0o600)
	write(t, filepath.Join(data, "objects.yaml"), "services: []\n", 0o644)

	var buf bytes.Buffer
	m, err := Create(&buf, Options{ConfigPath: filepath.Join(src, "iann.yaml"),
		ConfigFiles: []string{filepath.Join(src, "iann.yaml"), filepath.Join(src, "conf.d/web.yaml"), filepath.Join(data, "objects.yaml")},
		Referenced:  []string{"theme.css", outside}, DataDir: data, DataDirConf: "./data", History: true, Version: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(m.Config, ",") != "conf.d/web.yaml,iann.yaml,theme.css" {
		t.Errorf("config: %v", m.Config)
	}
	if strings.Join(m.Data, ",") != "history/events-2026-12-31.jsonl,objects.yaml,ssh/id_ed25519,state.json,users.json" {
		t.Errorf("data: %v", m.Data)
	}
	if len(m.Outside) != 1 || m.Outside[0] != outside || m.Formats["state.json"] != 1 || m.MainConfig != "iann.yaml" {
		t.Errorf("manifest: %+v", m)
	}
	archive := buf.Bytes()

	// Restore to a new place: the data directory follows server.data_dir.
	dst := t.TempDir()
	if _, err := Restore(bytes.NewReader(archive), RestoreOptions{ConfigDir: dst}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{"iann.yaml": "server: { data_dir: ./data }\n", "conf.d/web.yaml": "hosts: []\n", "data/ssh/id_ed25519": "iann key", "data/history/events-2026-12-31.jsonl": `{"id":1}` + "\n"} {
		if b, err := os.ReadFile(filepath.Join(dst, p)); err != nil || string(b) != want {
			t.Errorf("%s = %q, %v", p, b, err)
		}
	}
	if fi, _ := os.Stat(filepath.Join(dst, "data/ssh/id_ed25519")); fi.Mode().Perm() != 0o600 {
		t.Errorf("key mode %v", fi.Mode())
	}
	if _, err := os.Stat(filepath.Join(dst, "data/sessions.json")); err == nil {
		t.Error("sessions restored")
	}
	// Again: refused without force, done with it.
	if _, err := Restore(bytes.NewReader(archive), RestoreOptions{ConfigDir: dst}); err == nil || !strings.Contains(err.Error(), "exist already") {
		t.Errorf("second restore: %v", err)
	}
	os.WriteFile(filepath.Join(dst, "iann.yaml"), []byte("changed"), 0o644)
	if _, err := Restore(bytes.NewReader(archive), RestoreOptions{ConfigDir: dst, Force: true}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "iann.yaml")); string(b) == "changed" {
		t.Error("force did not overwrite")
	}
	// Without history; another data directory.
	buf.Reset()
	m, _ = Create(&buf, Options{ConfigPath: src, ConfigFiles: []string{filepath.Join(src, "iann.yaml")}, DataDir: data, DataDirConf: "./data"})
	if m.History || strings.Contains(strings.Join(m.Data, ","), "history/") || m.MainConfig != "" {
		t.Errorf("no history: %+v", m)
	}
	other := t.TempDir()
	if _, err := Restore(bytes.NewReader(buf.Bytes()), RestoreOptions{ConfigDir: t.TempDir(), DataDir: other}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(other, "users.json")); err != nil {
		t.Error(err)
	}
}

func TestRestoreRefuses(t *testing.T) {
	mk := func(manifest string, extra map[string]string) []byte {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		add := func(n, s string) {
			tw.WriteHeader(&tar.Header{Name: n, Mode: 0o600, Size: int64(len(s)), Typeflag: tar.TypeReg})
			tw.Write([]byte(s))
		}
		add("manifest.json", manifest)
		for n, s := range extra {
			add(n, s)
		}
		tw.Close()
		gz.Close()
		return buf.Bytes()
	}
	cases := map[string][]byte{
		"newer IANN":   mk(`{"format":1,"iann_version":"9.0.0","data_formats":{"state.json":99}}`, nil),
		"newer layout": mk(`{"format":7}`, nil),
		"unsafe path":  mk(`{"format":1,"data_files":["../../escape"]}`, map[string]string{"data/../../escape": "x"}),
		"not a backup": []byte("hello"),
		"no manifest":  mk(`{}`, nil)[:20],
	}
	for name, b := range cases {
		dir := t.TempDir()
		if _, err := Restore(bytes.NewReader(b), RestoreOptions{ConfigDir: dir, DataDir: filepath.Join(dir, "data")}); err == nil {
			t.Errorf("%s: restored", name)
		}
		if ents, _ := os.ReadDir(dir); len(ents) != 0 {
			t.Errorf("%s: wrote %v", name, ents)
		}
	}
	if _, err := os.Stat(filepath.Join(t.TempDir(), "..", "escape")); err == nil {
		t.Error("escaped")
	}
}
