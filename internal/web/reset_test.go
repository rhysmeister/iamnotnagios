package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/audit"
	"github.com/iann/iann/internal/auth"
)

const resetTestConfig = `
server: { title: reset-test, base_url: "https://iann.example.com/" }
notifications:
  smtp: { host: smtp.example.com, from: iann@example.com }
hosts:
  - { name: web01, address: 127.0.0.1, check: none }
`

type sentMail struct{ to, subject, text, html string }

// post sends an unauthenticated request, as the sign-in page does.
func (a *apiEnv) post(path string, body any) (int, map[string]any) {
	a.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", a.ts.URL+path, bytes.NewReader(b))
	req.Header.Set("X-IANN", "1")
	req.Header.Set("X-Forwarded-For", "203.0.113.9") // ignored: no trusted proxies
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	rb, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(rb, &out)
	return resp.StatusCode, out
}

func resetEnv(t *testing.T, cfg string) (*apiEnv, chan sentMail) {
	a := newAPIEnvWith(t, cfg)
	mails := make(chan sentMail, 10)
	a.s.SendMail = func(to, subject, text, html string) error {
		mails <- sentMail{to, subject, text, html}
		return nil
	}
	a.s.Users.Create(auth.User{Username: "alice", Email: "alice@example.com", Role: auth.RoleOperator}, "a-long-password-3")
	return a, mails
}

func nextMail(t *testing.T, mails chan sentMail) sentMail {
	t.Helper()
	select {
	case m := <-mails:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no email sent")
	}
	return sentMail{}
}

func TestPasswordResetByEmail(t *testing.T) {
	a, mails := resetEnv(t, resetTestConfig)
	l, err := audit.Open(a.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	a.s.Audit = l

	if _, m := a.call("", "GET", "/api/auth/methods", nil); m["password_reset"] != true {
		t.Fatalf("auth methods: %v", m)
	}
	// Unknown accounts get the same answer, and no email.
	_, unknown := a.post("/api/password/forgot", map[string]string{"login": "nobody"})
	st, known := a.post("/api/password/forgot", map[string]string{"login": "alice@example.com"})
	if st != http.StatusOK || known["message"] != unknown["message"] || known["message"] != resetSent {
		t.Fatalf("answers differ: %d %v / %v", st, known, unknown)
	}
	m := nextMail(t, mails)
	select {
	case extra := <-mails:
		t.Fatalf("a second email went to %s", extra.to)
	case <-time.After(100 * time.Millisecond):
	}
	if m.to != "alice@example.com" || !strings.Contains(m.subject, "reset-test") {
		t.Fatalf("mail: %+v", m)
	}
	// The link is built from base_url, with the secret in the fragment.
	link := regexp.MustCompile(`https://iann\.example\.com/#/reset/([\w-]+)`).FindStringSubmatch(m.text)
	if link == nil || !strings.Contains(m.html, link[0]) {
		t.Fatalf("no link from base_url in:\n%s", m.text)
	}
	tok := link[1]
	if st, r := a.post("/api/password/reset", map[string]string{"token": tok, "password": "short"}); st != http.StatusBadRequest || !strings.Contains(r["error"].(string), "10 characters") {
		t.Fatalf("short password: %d %v", st, r)
	}
	if st, r := a.post("/api/password/reset", map[string]string{"token": tok, "password": "a-long-password-9"}); st != http.StatusOK || r["username"] != "alice" {
		t.Fatalf("reset: %d %v", st, r)
	}
	if _, err := a.s.Users.Authenticate("alice", "a-long-password-9"); err != nil {
		t.Fatal("new password doesn't work:", err)
	}
	if done := nextMail(t, mails); !strings.Contains(done.subject, "password was changed") {
		t.Fatalf("confirmation: %+v", done)
	}
	if st, _ := a.post("/api/password/reset", map[string]string{"token": tok, "password": "a-long-password-8"}); st != http.StatusBadRequest {
		t.Fatalf("link used twice: %d", st)
	}
	// The audit log tells what the answers don't (newest first).
	ents, _ := l.Read(audit.Query{})
	var got []string
	for _, e := range ents {
		if strings.HasPrefix(e.Action, "password.") {
			got = append(got, e.Action+" "+e.User+" "+e.Detail)
		}
	}
	want := []string{
		"password.reset  invalid or expired link",
		"password.reset alice ",
		"password.reset_request alice reset link emailed",
		"password.reset_request nobody no enabled local account with an email address matches",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("audit:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestPasswordResetRateLimit(t *testing.T) {
	a, _ := resetEnv(t, resetTestConfig)
	for i := 0; i < 10; i++ {
		if st, _ := a.post("/api/password/forgot", map[string]string{"login": "nobody"}); st != http.StatusOK {
			t.Fatalf("request %d: %d", i+1, st)
		}
	}
	if st, _ := a.post("/api/password/forgot", map[string]string{"login": "alice"}); st != http.StatusTooManyRequests {
		t.Fatalf("11th request: %d", st)
	}
	if st, _ := a.post("/api/password/reset", map[string]string{"token": "guess", "password": "a-long-password-9"}); st != http.StatusTooManyRequests {
		t.Fatalf("guessing after the limit: %d", st)
	}
}

func TestPasswordResetOff(t *testing.T) {
	for name, cfg := range map[string]string{
		"no base_url":  strings.Replace(resetTestConfig, `, base_url: "https://iann.example.com/"`, "", 1),
		"no smtp":      strings.Replace(resetTestConfig, "  smtp: { host: smtp.example.com, from: iann@example.com }\n", "  subscriptions: []\n", 1),
		"switched off": resetTestConfig + "auth: { password_reset: false }\n",
	} {
		t.Run(name, func(t *testing.T) {
			a, mails := resetEnv(t, cfg)
			if _, m := a.call("", "GET", "/api/auth/methods", nil); m["password_reset"] != false {
				t.Fatalf("auth methods: %v", m)
			}
			if st, _ := a.post("/api/password/forgot", map[string]string{"login": "alice"}); st != http.StatusNotFound {
				t.Fatalf("forgot: %d", st)
			}
			if st, _ := a.post("/api/password/reset", map[string]string{"token": "x", "password": "a-long-password-9"}); st != http.StatusNotFound {
				t.Fatalf("reset: %d", st)
			}
			select {
			case m := <-mails:
				t.Fatalf("sent %+v", m)
			case <-time.After(50 * time.Millisecond):
			}
		})
	}
}

// An admin sends a reset link from the Users page.
func TestAdminResetLink(t *testing.T) {
	a, mails := resetEnv(t, resetTestConfig)
	a.s.Users.Create(auth.User{Username: "bob", Role: auth.RoleViewer}, "a-long-password-4") // no email
	if st, _ := a.call(a.viewer, "POST", "/api/users/alice/reset-link", nil); st != http.StatusForbidden {
		t.Fatalf("viewer: %d", st)
	}
	st, r := a.call(a.admin, "POST", "/api/users/alice/reset-link", nil)
	if st != http.StatusOK || r["email"] != "alice@example.com" {
		t.Fatalf("send: %d %v", st, r)
	}
	m := nextMail(t, mails) // sent before the answer
	if m.to != "alice@example.com" || !strings.Contains(m.text, "An admin (root) asked") || !strings.Contains(m.text, "https://iann.example.com/#/reset/") {
		t.Fatalf("mail: %+v", m)
	}
	if _, err := a.s.Users.Authenticate("alice", "a-long-password-3"); err != nil {
		t.Fatal("the old password must keep working until the link is used")
	}
	for name, want := range map[string]int{
		"alice":  http.StatusTooManyRequests, // again within a minute
		"bob":    http.StatusBadRequest,      // no email address
		"nobody": http.StatusNotFound,
	} {
		if st, r := a.call(a.admin, "POST", "/api/users/"+name+"/reset-link", nil); st != want {
			t.Errorf("%s: %d %v, want %d", name, st, r, want)
		}
	}
	off, _ := resetEnv(t, resetTestConfig+"auth: { password_reset: false }\n")
	if st, r := off.call(off.admin, "POST", "/api/users/alice/reset-link", nil); st != http.StatusBadRequest || !strings.Contains(r["error"].(string), "base_url") {
		t.Fatalf("switched off: %d %v", st, r)
	}
}
