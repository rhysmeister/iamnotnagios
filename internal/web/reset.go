package web

import (
	"errors"
	"fmt"
	"html"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/iann/iann/internal/audit"
	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/notify"
)

// resetSent is the answer to every reset request, whether or not an account
// matched, so the form can't be used to find out who has an account.
const resetSent = "If that account exists and has an email address, a reset link is on its way. It works for 30 minutes."

// passwordResetOn reports whether "Forgot password?" works now.
func (s *Server) passwordResetOn() (*config.Model, bool) {
	m := s.Engine.Model()
	return m, m != nil && m.Cfg.PasswordResetOn()
}

// forgotPassword emails a reset link to the account a username or email
// address names. It answers the same whatever happened; the audit log has
// the truth.
func (s *Server) forgotPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Login string `json:"login"`
	}
	if err := readJSON(r, &req); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	m, on := s.passwordResetOn()
	if !on {
		httpErr(w, http.StatusNotFound, "password reset by email is not available: ask an admin to reset your password")
		return
	}
	ip := s.clientIP(r)
	login := strings.TrimSpace(req.Login)
	// Every request counts, not only failures: at most 10 per 10 minutes
	// from one address, so nobody can flood an inbox or the SMTP server.
	if !s.limiter.Allow("reset:" + ip) {
		s.audit(audit.Entry{User: login, IP: ip, Action: "password.reset_request", Detail: "refused: too many requests", Status: http.StatusTooManyRequests})
		httpErr(w, http.StatusTooManyRequests, "too many requests, try again in a few minutes")
		return
	}
	s.limiter.Fail("reset:" + ip)
	e := audit.Entry{User: login, IP: ip, Action: "password.reset_request", Detail: "no enabled local account with an email address matches", Status: http.StatusOK}
	if u, ok := s.Users.ResetTarget(login); ok {
		e.User = u.Username
		tok, err := s.Users.NewResetToken(u.Username)
		if err != nil {
			e.Detail = "not sent: " + err.Error() // ErrResetTooSoon
		} else {
			e.Detail, e.OK = "reset link emailed", true
			go s.mailResetLink(m, u, tok, "Someone (from "+ip+")") // in the background: the answer takes as long either way
		}
	}
	s.audit(e)
	writeJSON(w, map[string]any{"ok": true, "message": resetSent})
}

// resetByLink sets a new password with the secret from a reset link.
func (s *Server) resetByLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	m, on := s.passwordResetOn()
	if !on {
		httpErr(w, http.StatusNotFound, "password reset by email is not available: ask an admin to reset your password")
		return
	}
	ip := s.clientIP(r)
	if !s.limiter.Allow("reset:" + ip) {
		s.audit(audit.Entry{IP: ip, Action: "password.reset", Detail: "refused: too many requests", Status: http.StatusTooManyRequests})
		httpErr(w, http.StatusTooManyRequests, "too many requests, try again in a few minutes")
		return
	}
	u, err := s.Users.ResetPassword(req.Token, req.Password)
	if errors.Is(err, auth.ErrResetInvalid) {
		s.limiter.Fail("reset:" + ip) // guessing links costs attempts
		s.audit(audit.Entry{IP: ip, Auth: "reset_link", Action: "password.reset", Detail: "invalid or expired link", Status: http.StatusBadRequest})
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error()) // the password policy; the link still works
		return
	}
	log.Printf("auth: %s reset their password by email from %s", u.Username, ip)
	s.Engine.AddEvent(engine.Event{Type: "system", User: u.Username, Message: "reset their password by email from " + ip})
	s.audit(audit.Entry{User: u.Username, Auth: "reset_link", IP: ip, Action: "password.reset", Status: http.StatusOK, OK: true})
	go s.sendResetDone(m, u, ip)
	writeJSON(w, map[string]any{"ok": true, "username": u.Username})
}

func (s *Server) sendMail(m *config.Model, to, subject, text, htmlBody string) error {
	if s.SendMail != nil {
		return s.SendMail(to, subject, text, htmlBody)
	}
	return notify.Send(m.Cfg.Notifications.SMTP, []string{to}, subject, text, htmlBody)
}

// mailResetLink sends a reset link in the background and reports a failure
// as a system event: the person who asked is never told.
func (s *Server) mailResetLink(m *config.Model, u auth.User, tok, asker string) {
	if err := s.sendResetLink(m, u, tok, asker); err != nil {
		log.Printf("auth: password reset email to %s failed: %v", u.Email, err)
		s.Engine.AddEvent(engine.Event{Type: "system", User: u.Username, Message: "FAILED password reset email: " + err.Error()})
	}
}

// sendResetLink emails a reset link. asker says who asked for it, e.g.
// "Someone (from 192.0.2.7)" or "An admin (root)".
func (s *Server) sendResetLink(m *config.Model, u auth.User, tok, asker string) error {
	// The link is built from base_url, never from the request's Host
	// header, which whoever asks for the reset controls. The secret is in
	// the fragment, so it never reaches a server or proxy log.
	link := strings.TrimRight(m.Cfg.Server.BaseURL, "/") + "/#/reset/" + tok
	title := m.Cfg.Server.Title
	mins := int(auth.ResetTTL / time.Minute)
	text := fmt.Sprintf("%s asked to reset the %s password for %s.\n\nTo choose a new password, open this link within %d minutes:\n\n%s\n\nThe link works once. If you didn't expect this, ignore this email: your password stays the same.\n",
		asker, title, u.Username, mins, link)
	body := fmt.Sprintf(`<div style="font-family:sans-serif;padding:20px;max-width:560px">
<h2>Reset your %s password</h2>
<p>%s asked to reset the password for <b>%s</b>.</p>
<p><a href="%s" style="display:inline-block;padding:10px 18px;background:#2563eb;color:#fff;border-radius:6px;text-decoration:none">Choose a new password</a></p>
<p>The link works once, for %d minutes. If you didn't expect this, ignore this email: your password stays the same.</p>
<p style="color:#666;font-size:12px;word-break:break-all">%s</p></div>`,
		html.EscapeString(title), html.EscapeString(asker), html.EscapeString(u.Username), html.EscapeString(link), mins, html.EscapeString(link))
	return s.sendMail(m, u.Email, "["+title+"] Reset your password", text, body)
}

// adminResetLink emails a user a reset link on an admin's behalf (Users
// page). Unlike the sign-in page it says what went wrong, and sends at
// once so an SMTP failure shows.
func (s *Server) adminResetLink(w http.ResponseWriter, r *http.Request, admin *auth.User) {
	m, on := s.passwordResetOn()
	if !on {
		httpErr(w, http.StatusBadRequest, "password reset by email needs notifications.smtp and server.base_url (and auth.password_reset not false)")
		return
	}
	name := r.PathValue("name")
	u, ok := s.Users.Get(name)
	switch {
	case !ok:
		httpErr(w, http.StatusNotFound, fmt.Sprintf("no such user %q", name))
		return
	case u.Source == auth.SourceOIDC:
		httpErr(w, http.StatusBadRequest, name+" signs in with single sign-on and has no IANN password")
		return
	case u.Disabled:
		httpErr(w, http.StatusBadRequest, name+" is disabled: enable the account first")
		return
	case u.Email == "":
		httpErr(w, http.StatusBadRequest, name+" has no email address: add one, or use Reset password")
		return
	}
	tok, err := s.Users.NewResetToken(name)
	if errors.Is(err, auth.ErrResetTooSoon) {
		httpErr(w, http.StatusTooManyRequests, err.Error()+": try again shortly")
		return
	} else if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.sendResetLink(m, u, tok, "An admin ("+admin.Username+")"); err != nil {
		httpErr(w, http.StatusBadGateway, "the email could not be sent: "+err.Error())
		return
	}
	auditAs(r, "", "", "link sent to "+u.Email)
	s.Engine.AddEvent(engine.Event{Type: "system", User: admin.Username, Message: "sent a password reset link to " + name})
	writeJSON(w, map[string]any{"ok": true, "email": u.Email})
}

func (s *Server) sendResetDone(m *config.Model, u auth.User, ip string) {
	title := m.Cfg.Server.Title
	text := fmt.Sprintf("The %s password for %s was reset by email from %s, and its sessions were signed out.\n\nIf this wasn't you, tell an admin now.\n", title, u.Username, ip)
	body := fmt.Sprintf(`<div style="font-family:sans-serif;padding:20px;max-width:560px"><h2>Your %s password was changed</h2>
<p>The password for <b>%s</b> was reset by email from %s, and its sessions were signed out.</p><p>If this wasn't you, tell an admin now.</p></div>`,
		html.EscapeString(title), html.EscapeString(u.Username), html.EscapeString(ip))
	if err := s.sendMail(m, u.Email, "["+title+"] Your password was changed", text, body); err != nil {
		log.Printf("auth: password changed email to %s failed: %v", u.Email, err)
	}
}
