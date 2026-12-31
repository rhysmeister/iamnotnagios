package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/status"
)

func TestAckExpiry(t *testing.T) {
	e, n := depsEngine(t)
	e.result(t, "db01", status.Critical) // notified
	if err := e.AckWith("db01", "alice", AckOptions{Comment: "on it", Expires: time.Now().Add(time.Hour), Sticky: true}); err != nil {
		t.Fatal(err)
	}
	if len(n.acks) != 1 || n.acks[0].User != "alice" || !strings.Contains(n.acks[0].Message, "on it (until") {
		t.Fatalf("ack not passed to the notifier: %+v", n.acks)
	}
	e.RefreshDowntimes(time.Now().Add(30 * time.Minute))
	if !e.states["db01"].Acked {
		t.Fatal("expired too early")
	}
	e.RefreshDowntimes(time.Now().Add(61 * time.Minute))
	if e.states["db01"].Acked {
		t.Fatal("ack did not expire")
	}
	if ev := lastEvent(e); ev.Type != "ack" || ev.Message != "acknowledgement expired" {
		t.Errorf("last event = %+v", ev)
	}
	// It was notified before the ack: nothing new is sent now (repeats resume).
	if got := sentKeys(n); got != "db01=CRITICAL" {
		t.Errorf("sent: %s", got)
	}
	if err := e.AckWith("db01", "alice", AckOptions{Expires: time.Now().Add(-time.Minute)}); err == nil {
		t.Error("an ack that has already expired should be refused")
	}
}

// A problem acknowledged before anyone was told is notified when the ack expires.
func TestAckExpiryReleases(t *testing.T) {
	e, n := depsEngine(t)
	e.states["db01/postgres"].Acked = true // acked while SOFT
	e.states["db01/postgres"].AckExpires = time.Now().Add(time.Hour)
	e.result(t, "db01/postgres", status.Critical)
	if got := sentKeys(n); got != "" {
		t.Fatalf("acked problem notified: %s", got)
	}
	e.RefreshDowntimes(time.Now().Add(2 * time.Hour))
	if got := sentKeys(n); got != "db01/postgres=CRITICAL" {
		t.Fatalf("sent: %s", got)
	}
	if !strings.Contains(n.sent[0].Message, "after its acknowledgement expired") {
		t.Errorf("message = %q", n.sent[0].Message)
	}
}

func TestAckSticky(t *testing.T) {
	e, n := depsEngine(t)
	e.result(t, "db01/postgres", status.Warning)
	if err := e.AckWith("db01/postgres", "bob", AckOptions{Sticky: true}); err != nil {
		t.Fatal(err)
	}
	e.result(t, "db01/postgres", status.Critical)
	if !e.states["db01/postgres"].Acked || sentKeys(n) != "db01/postgres=WARNING" {
		t.Fatalf("sticky ack: acked=%v sent=%s", e.states["db01/postgres"].Acked, sentKeys(n))
	}

	// Not sticky: WARNING → CRITICAL removes the ack and notifies.
	e.result(t, "db01/postgres", status.Warning)
	if err := e.AckWith("db01/postgres", "bob", AckOptions{Sticky: false}); err != nil {
		t.Fatal(err)
	}
	e.result(t, "db01/postgres", status.Critical)
	if e.states["db01/postgres"].Acked {
		t.Fatal("non-sticky ack kept after a change of severity")
	}
	if got := sentKeys(n); !strings.HasSuffix(got, "db01/postgres=CRITICAL") {
		t.Errorf("the new severity should be notified: %s", got)
	}
}

func TestComments(t *testing.T) {
	e, _ := depsEngine(t)
	c, err := e.AddComment("web01", "alice", "  replaced the PSU  ")
	if err != nil {
		t.Fatal(err)
	}
	if c.Text != "replaced the PSU" || c.ID == "" {
		t.Errorf("comment = %+v", c)
	}
	if ev := lastEvent(e); ev.Type != "comment" || ev.User != "alice" {
		t.Errorf("event = %+v", ev)
	}
	if _, err := e.AddComment("web01", "alice", " "); err == nil {
		t.Error("empty comment accepted")
	}
	for i := 0; i < maxComments+5; i++ {
		_, _ = e.AddComment("web01", "bob", "note")
	}
	if got := len(e.states["web01"].Comments); got != maxComments {
		t.Errorf("kept %d comments", got)
	}
	last := e.states["web01"].Comments[maxComments-1]
	if err := e.DeleteComment("web01", last.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteComment("web01", last.ID, "bob"); err == nil {
		t.Error("deleted twice")
	}
	// Comments survive a recovery, unlike acks.
	e.result(t, "web01", status.Critical)
	e.result(t, "web01", status.OK)
	if len(e.states["web01"].Comments) != maxComments-1 {
		t.Error("comments lost on recovery")
	}
}
