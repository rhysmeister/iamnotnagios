package auth

import (
	"errors"
	"testing"
	"time"
)

func resetStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []User{
		{Username: "alice", Email: "Alice@Example.com", Role: RoleAdmin},
		{Username: "bob", Role: RoleViewer},                              // no email
		{Username: "carol", Email: "team@example.com", Role: RoleViewer}, // shared address
		{Username: "dave", Email: "team@example.com", Role: RoleViewer},
		{Username: "erin", Email: "erin@example.com", Role: RoleViewer, Disabled: true},
	} {
		if err := s.Create(u, "a-long-password-1"); err != nil {
			t.Fatal(err)
		}
	}
	s.users["sso"] = &User{Username: "sso", Email: "sso@example.com", Role: RoleViewer, Source: SourceOIDC}
	return s
}

func TestResetTarget(t *testing.T) {
	s := resetStore(t)
	for login, want := range map[string]string{
		"alice":             "alice",
		" alice ":           "alice",
		"alice@example.com": "alice", // email, case ignored
		"bob":               "",      // no email address to send to
		"team@example.com":  "",      // two accounts share it
		"carol":             "carol", // by username it's clear
		"erin":              "",      // disabled
		"sso":               "",      // signs in with SSO: no IANN password
		"sso@example.com":   "",
		"nobody":            "",
		"":                  "",
	} {
		u, ok := s.ResetTarget(login)
		if got := u.Username; got != want || ok != (want != "") {
			t.Errorf("ResetTarget(%q) = %q, %v; want %q", login, got, ok, want)
		}
	}
}

func TestResetPassword(t *testing.T) {
	s := resetStore(t)
	sess := s.NewSession("alice", "192.0.2.1")
	tok, err := s.NewResetToken("alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.NewResetToken("alice"); !errors.Is(err, ErrResetTooSoon) {
		t.Fatalf("second link within a minute: %v", err)
	}
	// A weak password is refused and the link still works.
	if _, err := s.ResetPassword(tok, "short"); err == nil || errors.Is(err, ErrResetInvalid) {
		t.Fatalf("short password: %v", err)
	}
	if _, err := s.ResetPassword("not-a-token", "a-long-password-2"); !errors.Is(err, ErrResetInvalid) {
		t.Fatalf("unknown token: %v", err)
	}
	u, err := s.ResetPassword(tok, "a-long-password-2")
	if err != nil || u.Username != "alice" {
		t.Fatalf("reset: %v %v", u.Username, err)
	}
	if _, err := s.Authenticate("alice", "a-long-password-2"); err != nil {
		t.Fatal("new password doesn't work:", err)
	}
	if _, ok := s.Lookup(sess); ok {
		t.Fatal("the old session survived a reset")
	}
	if _, err := s.ResetPassword(tok, "a-long-password-3"); !errors.Is(err, ErrResetInvalid) {
		t.Fatalf("link used twice: %v", err)
	}
}

func TestResetLinkVoided(t *testing.T) {
	s := resetStore(t)
	// A newer link replaces the older one.
	old, _ := s.NewResetToken("alice")
	s.resets[hashToken(old)].issued = time.Now().Add(-2 * time.Minute)
	if _, err := s.NewResetToken("alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetPassword(old, "a-long-password-2"); !errors.Is(err, ErrResetInvalid) {
		t.Fatalf("replaced link: %v", err)
	}
	// Changing the password another way voids the link.
	s.resets = nil
	tok, _ := s.NewResetToken("alice")
	if err := s.SetPassword("alice", "a-long-password-4", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetPassword(tok, "a-long-password-5"); !errors.Is(err, ErrResetInvalid) {
		t.Fatalf("link after a password change: %v", err)
	}
	// Expired.
	tok, _ = s.NewResetToken("carol")
	s.resets[hashToken(tok)].expires = time.Now().Add(-time.Second)
	if _, err := s.ResetPassword(tok, "a-long-password-6"); !errors.Is(err, ErrResetInvalid) {
		t.Fatalf("expired link: %v", err)
	}
	// Disabled after the link was sent.
	tok, _ = s.NewResetToken("dave")
	s.Update("dave", func(u *User) error { u.Disabled = true; return nil })
	if _, err := s.ResetPassword(tok, "a-long-password-7"); !errors.Is(err, ErrResetInvalid) {
		t.Fatalf("disabled account: %v", err)
	}
}
