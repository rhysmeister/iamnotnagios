package datadir

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, s string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

// compact removes the indentation of pretty files.
func compact(b []byte) string {
	var buf bytes.Buffer
	if json.Compact(&buf, b) != nil {
		return string(b)
	}
	return buf.String()
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWriteThenRead(t *testing.T) {
	dir := t.TempDir()
	if err := Write(dir, Users, []map[string]string{{"username": "admin"}}); err != nil {
		t.Fatal(err)
	}
	var env struct {
		Version int               `json:"version"`
		Data    []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(read(t, dir, "users.json")), &env); err != nil || env.Version != 1 || len(env.Data) != 1 {
		t.Fatalf("users.json = %s (%v)", read(t, dir, "users.json"), err)
	}
	b, err := Read(dir, Users)
	if err != nil || compact(b) != `[{"username":"admin"}]` {
		t.Fatalf("Read = %s, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "users.json.v0.bak")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a current file must not be backed up")
	}
}

// Files from before versioning (a bare array, map or object) are upgraded in
// place, and the original is kept.
func TestReadUpgradesUnversioned(t *testing.T) {
	for _, c := range []struct {
		f    *File
		body string
	}{
		{Users, `[{"username":"admin","role":"admin"}]`},
		{Tokens, `[]`},
		{Sessions, `{"ab12":{"username":"admin"}}`},
		{State, `{"states":{},"events":[],"next_id":7}`},
	} {
		t.Run(c.f.Name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, c.f.Name, c.body)
			b, err := Read(dir, c.f)
			if err != nil || string(b) != c.body {
				t.Fatalf("Read = %s, %v", b, err)
			}
			if got := read(t, dir, c.f.Name+".v0.bak"); got != c.body {
				t.Errorf("backup = %s", got)
			}
			if v, data, _ := decode([]byte(read(t, dir, c.f.Name))); v != 1 || compact(data) != c.body {
				t.Errorf("not upgraded on disk: %s", read(t, dir, c.f.Name))
			}
		})
	}
}

func TestReadRefusesNewer(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "state.json", `{"version":9,"data":{}}`)
	_, err := Read(dir, State)
	var ne *NewerError
	if !errors.As(err, &ne) || ne.Version != 9 || ne.Newest != 1 || !strings.Contains(err.Error(), "upgrade IANN") {
		t.Fatalf("err = %v", err)
	}
	if got := read(t, dir, "state.json"); got != `{"version":9,"data":{}}` {
		t.Errorf("a newer file must be left alone: %s", got)
	}
	if err := Migrate(dir); !errors.As(err, &ne) {
		t.Errorf("Migrate = %v", err)
	}
}

func TestUpgradeSteps(t *testing.T) {
	dir := t.TempDir()
	f := &File{Name: "x.json", Upgrades: []func(json.RawMessage) (json.RawMessage, error){
		func(b json.RawMessage) (json.RawMessage, error) { return json.RawMessage(`{"step":2}`), nil },
		func(b json.RawMessage) (json.RawMessage, error) {
			if string(b) != `{"step":2}` {
				return nil, errors.New("steps out of order")
			}
			return json.RawMessage(`{"step":3}`), nil
		},
	}}
	if f.Version() != 3 {
		t.Fatalf("version = %d", f.Version())
	}
	write(t, dir, "x.json", `{"old":true}`) // version 0: wrapped, then both upgrades
	b, err := Read(dir, f)
	if err != nil || string(b) != `{"step":3}` {
		t.Fatalf("Read = %s, %v", b, err)
	}
	write(t, dir, "x.json", `{"version":2,"data":{"step":2}}`) // only the last upgrade
	if b, err = Read(dir, f); err != nil || string(b) != `{"step":3}` {
		t.Fatalf("Read = %s, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "x.json.v2.bak")); err != nil {
		t.Errorf("backup: %v", err)
	}

	f.Upgrades[1] = func(json.RawMessage) (json.RawMessage, error) { return nil, errors.New("boom") }
	write(t, dir, "x.json", `{"version":2,"data":{"step":2}}`)
	if _, err := Read(dir, f); err == nil || !strings.Contains(err.Error(), "from format version 2 to 3") {
		t.Errorf("err = %v", err)
	}
	if got := read(t, dir, "x.json"); got != `{"version":2,"data":{"step":2}}` {
		t.Errorf("a failed upgrade must not change the file: %s", got)
	}
}

func TestMissingAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	if _, err := Read(dir, Users); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	write(t, dir, "sessions.json", `{nope`)
	if _, err := Read(dir, Sessions); !errors.Is(err, ErrCorrupt) {
		t.Errorf("corrupt: %v", err)
	}
	if err := Migrate(dir); err != nil {
		t.Errorf("Migrate must leave missing and corrupt files to their readers: %v", err)
	}
}
