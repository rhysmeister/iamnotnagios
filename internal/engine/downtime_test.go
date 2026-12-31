package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/downtime"
	"github.com/iann/iann/internal/status"
)

const downtimeConfig = `
hosts:
  - name: web01
    address: 127.0.0.1
  - name: web02
    address: 127.0.0.2
services:
  - name: disk
    hosts: [web01, web02]
    command: dummy
    max_attempts: 1
downtimes:
  - name: patch
    hosts: [web01]
    start: "2030-01-01 10:00"
    end: "2030-01-01 12:00"
    timezone: UTC
    comment: kernel update
`

var (
	inWindow    = time.Date(2030, 1, 1, 11, 0, 0, 0, time.UTC)
	afterWindow = time.Date(2030, 1, 1, 12, 0, 5, 0, time.UTC)
)

// downtimeEngine loads downtimeConfig. Its notifier records what is sent.
func downtimeEngine(t *testing.T) (*Engine, *fakeNotifier) {
	t.Helper()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(cfg, []byte(downtimeConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	e := New(cfg, filepath.Join(dir, "data"), nil)
	n := &fakeNotifier{}
	e.Notifier = n
	if p := e.Reload("test"); p.HasErrors() {
		t.Fatalf("config: %v", p)
	}
	for _, st := range e.states {
		st.Status, st.StateType = status.OK, "HARD"
	}
	return e, n
}

func (e *Engine) result(t *testing.T, key string, s status.Status) {
	t.Helper()
	o := e.Model().ObjByKey[key]
	if o == nil {
		t.Fatalf("no object %s", key)
	}
	e.process(o, status.Result{Status: s, Output: s.String()})
}

func TestDowntimeSuppressesThenNotifiesAtEnd(t *testing.T) {
	e, n := downtimeEngine(t)
	e.RefreshDowntimes(inWindow)
	if st := e.states["web01/disk"]; st.Downtime != "patch" || st.DowntimeComment != "kernel update" {
		t.Fatalf("web01/disk not in downtime: %+v", st)
	}
	if st := e.states["web02/disk"]; st.Downtime != "" {
		t.Fatalf("web02/disk is not covered: %q", st.Downtime)
	}
	e.result(t, "web01/disk", status.Critical)
	if ev := lastEvent(e); ev.Suppressed != SuppressDowntime {
		t.Fatalf("event = %+v", ev)
	}
	e.result(t, "web02/disk", status.Critical)
	if len(n.sent) != 1 || n.sent[0].Key != "web02/disk" {
		t.Fatalf("only web02 should alert: %+v", n.sent)
	}

	e.RefreshDowntimes(afterWindow)
	if len(n.sent) != 2 || n.sent[1].Key != "web01/disk" || !strings.Contains(n.sent[1].Message, "after its downtime ended") {
		t.Fatalf("web01/disk should alert when the downtime ends: %+v", n.sent)
	}
	var started, ended bool
	for _, ev := range e.events {
		started = started || (ev.Type == "downtime" && strings.Contains(ev.Message, "downtime patch started"))
		ended = ended || (ev.Type == "downtime" && ev.Message == "downtime patch ended")
	}
	if !started || !ended {
		t.Errorf("downtime start/end not logged: %+v", e.events)
	}
	// Once notified, it is not notified again.
	e.RefreshDowntimes(afterWindow.Add(time.Minute))
	if len(n.sent) != 2 {
		t.Errorf("notified twice: %+v", n.sent)
	}
}

func TestDowntimeRecovery(t *testing.T) {
	// A problem that started and ended inside the downtime: nobody hears of it.
	e, n := downtimeEngine(t)
	e.RefreshDowntimes(inWindow)
	e.result(t, "web01/disk", status.Critical)
	e.result(t, "web01/disk", status.OK)
	if len(n.sent) != 0 {
		t.Fatalf("sent = %+v", n.sent)
	}
	if ev := lastEvent(e); ev.To != status.OK || ev.Suppressed != SuppressDowntime {
		t.Errorf("event = %+v", ev)
	}
	e.RefreshDowntimes(afterWindow)
	if len(n.sent) != 0 {
		t.Errorf("a recovered problem must not alert at the end: %+v", n.sent)
	}

	// A problem notified before the downtime: its recovery is sent, so the
	// incident it opened is closed.
	e, n = downtimeEngine(t)
	e.result(t, "web01/disk", status.Critical)
	e.RefreshDowntimes(inWindow)
	e.result(t, "web01/disk", status.OK)
	if len(n.sent) != 2 || n.sent[1].To != status.OK {
		t.Fatalf("sent = %+v", n.sent)
	}
	e.RefreshDowntimes(afterWindow)
	if len(n.sent) != 2 {
		t.Errorf("sent = %+v", n.sent)
	}
}

func TestAdhocDowntime(t *testing.T) {
	e, n := downtimeEngine(t)
	now := time.Now()
	en, err := e.AddDowntime(downtime.Entry{Keys: []string{"web02"}, IncludeServices: true, End: now.Add(time.Hour), Author: "alice", Comment: "reboot"})
	if err != nil {
		t.Fatal(err)
	}
	if st := e.states["web02/disk"]; st.Downtime != adhocLabel || st.DowntimeComment != "reboot" {
		t.Fatalf("web02/disk: %+v", st)
	}
	e.result(t, "web02/disk", status.Critical)
	if len(n.sent) != 0 {
		t.Fatalf("sent = %+v", n.sent)
	}
	list := e.ListDowntimes(time.Now())
	var found bool
	for _, d := range list {
		if d.ID == en.ID {
			found = d.Active && d.Objects == 2 && d.Author == "alice"
		}
	}
	if !found {
		t.Errorf("ListDowntimes = %+v", list)
	}
	if _, err := e.RemoveDowntime(en.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	if len(n.sent) != 1 || n.sent[0].Key != "web02/disk" {
		t.Errorf("removing the downtime should alert the open problem: %+v", n.sent)
	}
	if st := e.states["web02/disk"]; st.Downtime != "" {
		t.Errorf("still in downtime: %q", st.Downtime)
	}
}

// A downtime starting and ending is sent to the notifier once each, as one
// group of the objects it covers; nothing is sent while it stays active.
func TestDowntimeStartEndNotifications(t *testing.T) {
	e, n := downtimeEngine(t)
	e.RefreshDowntimes(inWindow)
	e.RefreshDowntimes(inWindow.Add(time.Minute))
	if len(n.groups) != 1 {
		t.Fatalf("want one group for the start, got %d: %+v", len(n.groups), n.groups)
	}
	keys := map[string]bool{}
	for _, ev := range n.groups[0] {
		if ev.Type != EventDowntimeStart || !strings.HasPrefix(ev.Message, "downtime patch started, until ") || !strings.HasSuffix(ev.Message, " · kernel update") {
			t.Errorf("start event: %+v", ev)
		}
		keys[ev.Key] = true
	}
	if !keys["web01"] || !keys["web01/disk"] || len(keys) != 2 {
		t.Errorf("start covers %v, want web01 and web01/disk", keys)
	}
	e.RefreshDowntimes(afterWindow)
	if len(n.groups) != 2 {
		t.Fatalf("want a group for the end: %+v", n.groups)
	}
	for _, ev := range n.groups[1] {
		if ev.Type != EventDowntimeEnd || ev.Message != "downtime patch ended · kernel update" {
			t.Errorf("end event: %+v", ev)
		}
	}
	if len(n.groups[1]) != 2 {
		t.Errorf("end covers %d objects, want 2", len(n.groups[1]))
	}
	for _, ev := range e.events {
		if ev.Type == EventDowntimeStart || ev.Type == EventDowntimeEnd {
			t.Errorf("per-object downtime event in the event log: %+v", ev)
		}
	}
}
