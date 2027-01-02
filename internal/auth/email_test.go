package auth

import (
	"errors"
	"testing"
)

func TestValidateEmail(t *testing.T) {
	for in, want := range map[string]string{"alice@example.com": "alice@example.com", "  a.b+ops@mail.example.org ": "a.b+ops@mail.example.org"} {
		if got, err := ValidateEmail(in); err != nil || got != want {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
	if _, err := ValidateEmail(" "); !errors.Is(err, ErrEmailRequired) {
		t.Errorf("blank: %v", err)
	}
	for _, in := range []string{"alice", "alice@", "Alice <alice@example.com>", "a@b@c", "alice@example.com, bob@example.com"} {
		if _, err := ValidateEmail(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

// Create needs an email; the admin made on first start does not.
func TestCreateNeedsEmail(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Create(User{Username: "bob", Role: RoleViewer}, "a-long-password-1"); !errors.Is(err, ErrEmailRequired) {
		t.Fatalf("created without email: %v", err)
	}
	if err := s.CreateFirstAdmin(User{Username: "admin", Role: RoleAdmin, Email: "not an email"}, "a-long-password-1"); err == nil {
		t.Fatal("first admin with an invalid email")
	}
	if err := s.CreateFirstAdmin(User{Username: "admin", Role: RoleAdmin}, "a-long-password-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(User{Username: "bob", Email: " bob@example.com", Role: RoleViewer}, "a-long-password-2"); err != nil {
		t.Fatal(err)
	}
	if u, _ := s.Get("bob"); u.Email != "bob@example.com" {
		t.Fatalf("email %q", u.Email)
	}
}
