package web

import (
	"strings"
	"testing"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
)

// A roll-up across environments is shown to a user who may see one of its
// checks, with only those checks, and never to one who may see none.
func TestNotificationEventScope(t *testing.T) {
	ev := engine.Event{Type: "notification", Channel: "email", Recipients: []string{"ops@example.com"}, Subscription: "all",
		Outcome: engine.OutcomeSent, Message: "emailed ops@example.com (all): [IANN] 2 CRITICAL (prod, dev)",
		Notified: []engine.Notified{{Key: "web01/disk", Env: "prod", What: "CRITICAL"}, {Key: "dev01/disk", Env: "dev", What: "CRITICAL"}}}
	admin := &auth.User{Role: auth.RoleAdmin}
	dev := &auth.User{Role: auth.RoleViewer, Environments: []string{"dev"}}
	qa := &auth.User{Role: auth.RoleViewer, Environments: []string{"qa"}}

	if got := filterEvents([]engine.Event{ev}, admin); len(got) != 1 || len(got[0].Notified) != 2 || got[0].Message != ev.Message {
		t.Fatalf("admin sees %+v", got)
	}
	got := filterEvents([]engine.Event{ev}, dev)
	if len(got) != 1 || len(got[0].Notified) != 1 || got[0].Notified[0].Key != "dev01/disk" {
		t.Fatalf("dev sees %+v", got)
	}
	if strings.Contains(got[0].Message, "prod") || !strings.Contains(got[0].Message, "1 of the 2") {
		t.Errorf("dev's message names another environment: %q", got[0].Message)
	}
	if got := filterEvents([]engine.Event{ev}, qa); len(got) != 0 {
		t.Fatalf("qa sees %+v", got)
	}
	// The original is untouched (the engine shares it).
	if len(ev.Notified) != 2 {
		t.Fatal("scopeEvent changed the shared event")
	}
}
