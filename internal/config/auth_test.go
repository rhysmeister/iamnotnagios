package config

import (
	"os"
	"strings"
	"testing"
)

// The single sign-on example in docs.js must load and mean what it says.
func TestDocsOIDCExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "${code(`\nserver:\n  base_url: https://iann.example.com")
	if i < 0 {
		t.Fatal("OIDC example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	ex := src[:strings.Index(src, "`)}")]
	t.Setenv("IANN_OIDC_SECRET", "from-env")
	m := load(t, ex+"hosts:\n  - { name: a, address: 192.0.2.1 }\n")
	if m.Problems.HasErrors() || len(m.Problems) != 0 {
		t.Fatalf("problems: %v", m.Problems)
	}
	o := m.Cfg.Auth.OIDC
	if o.Secret != "from-env" || o.DefaultRedirect != "https://iann.example.com/api/oidc/callback" || !o.SyncRole || o.UsernameClaim != "preferred_username" || o.GroupsClaim != "groups" {
		t.Fatalf("resolved: %+v", o)
	}
	if strings.Join(o.Scopes, " ") != "openid profile email" {
		t.Errorf("scopes: %v", o.Scopes)
	}
	for groups, want := range map[string]string{"staff,sre": "operator", "iann-admins,staff": "admin", "staff": "viewer", "other": ""} {
		if got := o.RoleFor(strings.Split(groups, ",")); got != want {
			t.Errorf("RoleFor(%s) = %q, want %q", groups, got, want)
		}
	}
}

func TestOIDCValidation(t *testing.T) {
	cases := map[string]string{
		"issuer: http://sso.example.com\n    client_id: x\n    default_role: viewer":                                              "not an https URL",
		"issuer: https://sso.example.com\n    default_role: viewer":                                                               "needs a client_id",
		"issuer: https://sso.example.com\n    client_id: x\n    roles: { boss: [a] }":                                             `unknown role "boss"`,
		"issuer: https://sso.example.com\n    client_id: x\n    default_role: root":                                               "unknown default_role",
		"issuer: https://sso.example.com\n    client_id: x\n    client_secret: a\n    client_secret_env: B":                       "not both",
		"issuer: https://sso.example.com\n    client_id: x\n    redirect_url: https://i.example.com/cb\n    default_role: viewer": "must end in /api/oidc/callback",
	}
	for body, want := range cases {
		m := load(t, "auth:\n  oidc:\n    "+body+"\n")
		if !hasProblem(m, "error", want) {
			t.Errorf("%q: want error %q, got %v", body, want, m.Problems)
		}
	}
	m := load(t, "auth:\n  oidc:\n    issuer: http://localhost:8081/realms/x\n    client_id: x\n")
	if m.Problems.HasErrors() || !hasProblem(m, "warning", "nobody can sign in") || !hasProblem(m, "warning", "no redirect_url") {
		t.Errorf("localhost issuer / warnings: %v", m.Problems)
	}
	if load(t, "hosts: []\n").Cfg.Auth.OIDC != nil {
		t.Error("OIDC is off by default")
	}
}
