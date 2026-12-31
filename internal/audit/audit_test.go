package audit

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWriteRead(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for i, e := range []Entry{
		{User: "alice", Action: "login", Auth: "password", IP: "192.0.2.1", OK: true},
		{User: "bob", Action: "login", Auth: "password", IP: "192.0.2.2", Detail: "invalid username or password"},
		{User: "alice", Action: "config.put", Target: "services/disk", Detail: "changed: warn", OK: true},
		{User: "alice", Action: "ack", Target: "web01/disk", OK: true},
	} {
		e.Time = t0.Add(time.Duration(i) * time.Minute)
		if err := l.Write(e); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := l.Read(Query{})
	if len(got) != 4 || got[0].Action != "ack" || got[3].Action != "login" {
		t.Fatalf("newest first: %+v", got)
	}
	for q, want := range map[*Query]int{
		{User: "alice"}:                  3,
		{Action: "login"}:                2,
		{Action: "config."}:              1,
		{Action: "config"}:               0,
		{Failed: true}:                   1,
		{Text: "WEB01"}:                  1,
		{Since: t0.Add(2 * time.Minute)}: 2,
		{Until: t0}:                      1,
		{Limit: 1}:                       1,
	} {
		if got, _ := l.Read(*q); len(got) != want {
			t.Errorf("%+v: %d entries, want %d", *q, len(got), want)
		}
	}
	if fi, _ := os.Stat(l.Path()); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
}

func TestRotate(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.MaxSize, l.Keep = 400, 2
	for i := 0; i < 40; i++ {
		if err := l.Write(Entry{Action: "ack", Target: fmt.Sprintf("host%02d", i), OK: true}); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{File, File + ".1", File + ".2"} {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil || fi.Size() > 400 {
			t.Errorf("%s: %v %v", f, fi, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, File+".3")); err == nil {
		t.Error("keep 2: .3 should not exist")
	}
	got, _ := l.Read(Query{Limit: 5000})
	if len(got) < 6 || got[0].Target != "host39" {
		t.Errorf("read across files: %d, newest %+v", len(got), got[0])
	}
	for i := 1; i < len(got); i++ {
		if got[i].Target >= got[i-1].Target {
			t.Fatalf("not newest first at %d: %s then %s", i, got[i-1].Target, got[i].Target)
		}
	}
}

func TestNil(t *testing.T) {
	var l *Log
	if err := l.Write(Entry{Action: "x"}); err != nil {
		t.Error(err)
	}
	if got, err := l.Read(Query{}); got != nil || err != nil {
		t.Error(got, err)
	}
}
