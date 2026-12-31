package web

import (
	"os"
	"regexp"
	"testing"

	"github.com/iann/iann/internal/auth"
)

func TestTokenScopes(t *testing.T) {
	a := newAPIEnv(t)
	tok := func(name string, scopes ...string) string {
		s, _, err := a.s.Users.CreateScopedToken("root", name, 0, scopes)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	read, cfg, results, actions := tok("ro", "read"), tok("cfg", "config:write"), tok("cron", "results:write"), tok("ops", "actions:write")
	host := map[string]any{"address": "127.0.0.9", "check": "none"}
	for _, c := range []struct {
		name, token, method, path string
		body                      any
		want                      int
	}{
		{"read reads", read, "GET", "/api/v1/config/hosts", nil, 200},
		{"read can't write", read, "PUT", "/api/v1/config/hosts/web09", host, 403},
		{"read can't act", read, "POST", "/api/action", map[string]any{"action": "recheck", "keys": []string{"web01"}}, 403},
		{"config reads", cfg, "GET", "/api/v1/config/hosts", nil, 200},
		{"config writes", cfg, "PUT", "/api/v1/config/hosts/web09", host, 200},
		{"config can't act", cfg, "POST", "/api/action", map[string]any{"action": "recheck", "keys": []string{"web01"}}, 403},
		{"config lists users (a GET: read)", cfg, "GET", "/api/users", nil, 200},
		{"config can't create users", cfg, "POST", "/api/users", map[string]any{"username": "x", "role": "viewer"}, 403},
		{"results can't read", results, "GET", "/api/snapshot", nil, 403},
		{"results can't read metrics", results, "GET", "/metrics", nil, 403},
		{"actions act", actions, "POST", "/api/action", map[string]any{"action": "recheck", "keys": []string{"web01"}}, 404}, // past the scope check: web01 has no check
		{"actions can't write config", actions, "DELETE", "/api/v1/config/hosts/web09", nil, 403},
		{"unscoped still works", a.admin, "DELETE", "/api/v1/config/hosts/web09", nil, 200},
	} {
		if code, r := a.call(c.token, c.method, c.path, c.body); code != c.want {
			t.Errorf("%s: %d, want %d (%v)", c.name, code, c.want, r)
		}
	}
}

func TestRouteScopes(t *testing.T) {
	a := newAPIEnv(t)
	want := map[string]string{
		"GET /api/snapshot":                auth.ScopeRead,
		"PUT /api/v1/config/{kind}/{name}": auth.ScopeConfig,
		"POST /api/objects/{kind}":         auth.ScopeConfig,
		"POST /api/config/reload":          auth.ScopeConfig,
		"POST /api/hosts/register":         auth.ScopeConfig,
		"POST /api/action":                 auth.ScopeActions,
		"POST /api/downtimes":              auth.ScopeActions,
		"DELETE /api/downtimes/{id}":       auth.ScopeActions,
		"POST /api/users":                  auth.ScopeAdmin,
		"POST /api/ssh/approve":            auth.ScopeAdmin,
		"PUT /api/me/subscriptions":        auth.ScopeAdmin,
	}
	for p, s := range want {
		if got := routeScope(p); got != s {
			t.Errorf("%s: %s, want %s", p, got, s)
		}
	}
	for _, p := range a.s.routes {
		if routeScope(p) == "" {
			t.Errorf("%s has no scope", p)
		}
	}
}

// The iann token create lines in docs.js must use valid scopes.
func TestDocsScopesExample(t *testing.T) {
	b, err := os.ReadFile("static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	ms := regexp.MustCompile(`iann token create \S+ -name \S+ -scopes ([a-z:,]+)`).FindAllSubmatch(b, -1)
	if len(ms) < 3 {
		t.Fatalf("found %d examples", len(ms))
	}
	for _, m := range ms {
		if sc, err := auth.ParseScopes([]string{string(m[1])}); err != nil || len(sc) == 0 {
			t.Errorf("%s: %v", m[0], err)
		}
	}
}
