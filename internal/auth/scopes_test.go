package auth

import (
	"strings"
	"testing"
)

func TestParseScopes(t *testing.T) {
	got, err := ParseScopes([]string{"config:write, READ", "read", ""})
	if err != nil || strings.Join(got, ",") != "read,config:write" {
		t.Errorf("got %v %v", got, err)
	}
	if got, err := ParseScopes([]string{""}); err != nil || got != nil {
		t.Errorf("empty: %v %v", got, err)
	}
	if _, err := ParseScopes([]string{"write"}); err == nil || !strings.Contains(err.Error(), "unknown scope") {
		t.Errorf("bad: %v", err)
	}
}

func TestAllows(t *testing.T) {
	for _, c := range []struct {
		scopes []string
		yes    []string
		no     []string
	}{
		{nil, Scopes, nil},
		{[]string{ScopeAdmin}, Scopes, nil},
		{[]string{ScopeRead}, []string{ScopeRead}, []string{ScopeResults, ScopeActions, ScopeConfig, ScopeAdmin}},
		{[]string{ScopeResults}, []string{ScopeResults}, []string{ScopeRead, ScopeActions, ScopeConfig, ScopeAdmin}},
		{[]string{ScopeConfig}, []string{ScopeRead, ScopeConfig}, []string{ScopeResults, ScopeActions, ScopeAdmin}},
		{[]string{ScopeActions}, []string{ScopeRead, ScopeActions}, []string{ScopeResults, ScopeConfig, ScopeAdmin}},
	} {
		tok := Token{Scopes: c.scopes}
		for _, s := range c.yes {
			if !tok.Allows(s) {
				t.Errorf("%v should allow %s", c.scopes, s)
			}
		}
		for _, s := range c.no {
			if tok.Allows(s) {
				t.Errorf("%v should not allow %s", c.scopes, s)
			}
		}
	}
}

func TestScopedTokenStored(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Create(User{Username: "cron", Email: "cron@example.com", Role: RoleOperator}, "scope-test-pw-1"); err != nil {
		t.Fatal(err)
	}
	secret, tok, err := s.CreateScopedToken("cron", "backup", 0, []string{"results:write"})
	if err != nil || strings.Join(tok.Scopes, ",") != "results:write" {
		t.Fatalf("%v %+v", err, tok)
	}
	if _, got, ok := s.LookupToken(secret); !ok || strings.Join(got.Scopes, ",") != "results:write" {
		t.Errorf("lookup: %v %+v", ok, got)
	}
	if _, _, err := s.CreateScopedToken("cron", "x", 0, []string{"nope"}); err == nil {
		t.Error("bad scope accepted")
	}
}
