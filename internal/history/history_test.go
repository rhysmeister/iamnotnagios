package history

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAppendScanPrune(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	// Today first, so its file is open when older days are written.
	if err := s.Append(Events, now, []byte(`{"first":true}`)); err != nil {
		t.Fatal(err)
	}
	days := []time.Time{now.AddDate(0, 0, -500), now.AddDate(0, 0, -2), now.AddDate(0, 0, -1), now}
	for i, d := range days {
		for j := 0; j < 3; j++ {
			if err := s.Append(Events, d, []byte(fmt.Sprintf(`{"n":%d}`, i*10+j))); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.Append(Events, now, []byte("a\nb")); err == nil {
		t.Error("a newline was accepted")
	}
	if got := len(s.Days(Events)); got != 4 {
		t.Fatalf("%d days", got)
	}
	var lines []string
	s.Scan(Events, time.Time{}, time.Time{}, true, func(l []byte) bool { lines = append(lines, string(l)); return len(lines) < 4 })
	if fmt.Sprint(lines) != `[{"n":32} {"n":31} {"n":30} {"first":true}]` {
		t.Errorf("newest first: %v", lines)
	}
	lines = nil
	s.Scan(Events, now.AddDate(0, 0, -2), now.AddDate(0, 0, -1), false, func(l []byte) bool { lines = append(lines, string(l)); return true })
	if len(lines) != 6 || lines[0] != `{"n":10}` {
		t.Errorf("range: %v", lines)
	}
	if n := s.Prune(400*24*time.Hour, now); n != 1 || len(s.Days(Events)) != 3 {
		t.Errorf("pruned %d, %d days left", n, len(s.Days(Events)))
	}
	if fi, _ := os.Stat(filepath.Join(dir, Dir, "events-"+day(now)+".jsonl")); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	var nilStore *Store
	if nilStore.Append(Events, now, []byte("x")) != nil || nilStore.Prune(time.Hour, now) != 0 {
		t.Error("nil store")
	}
}
