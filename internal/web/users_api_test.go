package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/iann/iann/internal/auth"
)

// The users API, as the iann.iann.user Ansible module drives it with a token.
func TestUsersAPIWithToken(t *testing.T) {
	a := newAPIEnv(t)
	if st, _ := a.call(a.viewer, "POST", "/api/users", map[string]any{"username": "x", "password": "a-long-password-9"}); st != http.StatusForbidden {
		t.Fatalf("viewer created a user: %d", st)
	}
	st, body := a.call(a.admin, "POST", "/api/users", map[string]any{
		"username": "alice", "name": "Alice", "email": "alice@example.com", "role": "operator", "environments": []string{"prod"},
		"password": "a-long-password-3", "must_change_password": true})
	if st != http.StatusOK {
		t.Fatalf("create: %d %v", st, body)
	}
	if _, ok := body["password"]; ok {
		t.Fatal("a chosen password was sent back")
	}
	u, _ := a.s.Users.Get("alice")
	if !u.MustChangePW || u.Role != "operator" || len(u.Environments) != 1 {
		t.Fatalf("created %+v", u)
	}
	if _, err := a.s.Users.Authenticate("alice", "a-long-password-3"); err != nil {
		t.Fatal(err)
	}

	// Set a chosen password.
	if st, body := a.call(a.admin, "PUT", "/api/users/alice/password", map[string]any{"password": "short"}); st != http.StatusBadRequest {
		t.Fatalf("short password: %d %v", st, body)
	}
	if st, _ := a.call(a.admin, "PUT", "/api/users/alice/password", map[string]any{}); st != http.StatusBadRequest {
		t.Fatalf("no password: %d", st)
	}
	if st, _ := a.call(a.admin, "PUT", "/api/users/nobody/password", map[string]any{"password": "a-long-password-4"}); st != http.StatusBadRequest {
		t.Fatalf("unknown user: %d", st)
	}
	if st, body := a.call(a.admin, "PUT", "/api/users/alice/password", map[string]any{"password": "a-long-password-4"}); st != http.StatusOK || body["password"] != nil {
		t.Fatalf("set password: %d %v", st, body)
	}
	if _, err := a.s.Users.Authenticate("alice", "a-long-password-4"); err != nil {
		t.Fatal(err)
	}
	if u, _ := a.s.Users.Get("alice"); u.MustChangePW {
		t.Fatal("must_change_password defaults to false when setting a password")
	}
	if st, _ := a.call(a.viewer, "PUT", "/api/users/alice/password", map[string]any{"password": "a-long-password-5"}); st != http.StatusForbidden {
		t.Fatalf("viewer set a password: %d", st)
	}

	// Delete.
	if st, _ := a.call(a.admin, "DELETE", "/api/users/alice", nil); st != http.StatusOK {
		t.Fatalf("delete: %d", st)
	}
	if _, ok := a.s.Users.Get("alice"); ok {
		t.Fatal("not deleted")
	}
}

// Every user saved through the API needs an email address. Accounts that
// have none (the first admin, older accounts) still work, but must get one
// the next time they are saved.
func TestUsersNeedEmail(t *testing.T) {
	a := newAPIEnv(t)
	for _, email := range []string{"", "   ", "alice", "Alice <alice@example.com>", "a@b@c"} {
		st, body := a.call(a.admin, "POST", "/api/users", map[string]any{"username": "alice", "email": email, "password": "a-long-password-3"})
		if st != http.StatusBadRequest {
			t.Errorf("create with email %q: %d %v", email, st, body)
		}
	}
	if _, ok := a.s.Users.Get("alice"); ok {
		t.Fatal("a user without a valid email was created")
	}
	if st, body := a.call(a.admin, "POST", "/api/users", map[string]any{"username": "alice", "email": " alice@example.com ", "password": "a-long-password-3"}); st != http.StatusOK {
		t.Fatalf("create: %d %v", st, body)
	}
	if u, _ := a.s.Users.Get("alice"); u.Email != "alice@example.com" {
		t.Fatalf("email not trimmed: %q", u.Email)
	}

	// An account without an email, like the admin made on first start.
	if err := a.s.Users.CreateFirstAdmin(auth.User{Username: "first", Role: auth.RoleAdmin}, "a-long-password-5"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.s.Users.Authenticate("first", "a-long-password-5"); err != nil {
		t.Fatalf("an account without an email must still sign in: %v", err)
	}
	upd := map[string]any{"role": "operator"}
	if st, body := a.call(a.admin, "PUT", "/api/users/first", upd); st != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["error"]), "email") {
		t.Fatalf("saving a user without an email: %d %v", st, body)
	}
	if u, _ := a.s.Users.Get("first"); u.Role != auth.RoleAdmin {
		t.Fatal("the change was saved without an email")
	}
	upd["email"] = "first@example.com"
	if st, body := a.call(a.admin, "PUT", "/api/users/first", upd); st != http.StatusOK {
		t.Fatalf("saving with an email: %d %v", st, body)
	}

	// The same for your own profile.
	r := httptest.NewRequest("PUT", "/api/me", strings.NewReader(`{"name":"Alice","email":""}`))
	w := httptest.NewRecorder()
	alice, _ := a.s.Users.Get("alice")
	a.s.updateProfile(w, r, &alice)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("profile without email: %d", w.Code)
	}
}
