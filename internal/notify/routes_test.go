package notify

import (
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
)

// Routes includes users' own subscriptions and says whether a time period
// is open now.
func TestRoutes(t *testing.T) {
	m := periodModel(t, `
time_periods:
  - { name: never, dates: ["2001-01-01"] }
notifications:
  subscriptions:
    - { name: day, to: [day@example.com], period: never, catch_up: true }
hosts:
  - { name: web01, address: 10.0.0.1 }
`)
	n := New()
	n.Reload(m)
	n.UserSubs = func() []*config.Subscription {
		return []*config.Subscription{{Name: "alice: mine", To: config.StringList{"alice@example.com"}, Hosts: []string{"web*"}},
			{Name: "bob: db", To: config.StringList{"bob@example.com"}, Hosts: []string{"db*"}}}
	}
	st := engine.State{Key: "web01", Kind: "host", Name: "web01", Host: "web01", Environment: m.Cfg.Defaults.Environment}
	userOf := func(s *config.Subscription) string {
		if s.Src.File != "" {
			return ""
		}
		u, _, _ := strings.Cut(s.Name, ": ")
		return u
	}
	rs := n.Routes(st, time.Now(), userOf)
	if len(rs) != 2 {
		t.Fatalf("want day and alice's, got %+v", rs)
	}
	if rs[0].Subscription != "day" || rs[0].PeriodOpen || !rs[0].CatchUp || rs[0].User != "" {
		t.Errorf("day = %+v", rs[0])
	}
	if rs[1].User != "alice" || !rs[1].PeriodOpen || strings.Join(rs[1].Kinds, " ") != "WARNING CRITICAL UNKNOWN RECOVERY" {
		t.Errorf("alice = %+v", rs[1])
	}
}
