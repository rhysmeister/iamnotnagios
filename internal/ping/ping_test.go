package ping

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStore(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	secret, u, err := s.Create("db01/backup", "alice")
	if err != nil || len(secret) < 30 || u.Hash != "" || u.Key != "db01/backup" {
		t.Fatalf("%v %q %+v", err, secret, u)
	}
	if got, ok := s.Lookup(secret); !ok || got.ID != u.ID || got.LastUsed.IsZero() {
		t.Errorf("lookup: %v %+v", ok, got)
	}
	if _, ok := s.Lookup("nope"); ok {
		t.Error("bad secret found")
	}
	b, _ := os.ReadFile(filepath.Join(dir, "pings.json"))
	if strings.Contains(string(b), secret) {
		t.Error("the secret is stored")
	}
	// Reopen, then rotate: the old secret stops working.
	s = Open(dir)
	if _, ok := s.Lookup(secret); !ok {
		t.Fatal("lost on reopen")
	}
	secret2, u2, _ := s.Create("db01/backup", "bob")
	if _, ok := s.Lookup(secret); ok {
		t.Error("rotated secret still works")
	}
	if got := s.For("db01/backup"); len(got) != 1 || got[0].ID != u2.ID || got[0].CreatedBy != "bob" {
		t.Errorf("for: %+v", got)
	}
	s.Create("web01/job", "bob")
	if len(s.For("")) != 2 {
		t.Error("all")
	}
	if _, err := s.Remove(u2.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Lookup(secret2); ok {
		t.Error("removed secret still works")
	}
	if _, err := s.Remove("x"); err != ErrNotFound {
		t.Errorf("remove unknown: %v", err)
	}
}
