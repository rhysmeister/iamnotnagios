package web

import (
	"net/http"
	"testing"
)

// The users API, as the iann.iann.user Ansible module drives it with a token.
func TestUsersAPIWithToken(t *testing.T) {
	a := newAPIEnv(t)
	if st, _ := a.call(a.viewer, "POST", "/api/users", map[string]any{"username": "x", "password": "a-long-password-9"}); st != http.StatusForbidden {
		t.Fatalf("viewer created a user: %d", st)
	}
	st, body := a.call(a.admin, "POST", "/api/users", map[string]any{
		"username": "alice", "name": "Alice", "role": "operator", "environments": []string{"prod"},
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
