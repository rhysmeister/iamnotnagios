package web

import (
	"net/http"
	"strings"
	"time"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
)

func (s *Server) myTokens(w http.ResponseWriter, r *http.Request, u *auth.User) {
	writeJSON(w, s.Users.Tokens(u.Username))
}

func (s *Server) allTokens(w http.ResponseWriter, r *http.Request, u *auth.User) {
	writeJSON(w, s.Users.Tokens(""))
}

func (s *Server) createToken(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if _, ok := viaToken(r); ok {
		httpErr(w, http.StatusForbidden, "an API token can't create tokens: sign in to the web UI, or use iann token create")
		return
	}
	var req struct {
		Name    string   `json:"name"`
		Expires string   `json:"expires"`
		Scopes  []string `json:"scopes"` // none: everything you may do
	}
	if err := readJSON(r, &req); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	ttl, err := auth.ParseTTL(req.Expires)
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	secret, t, err := s.Users.CreateScopedToken(u.Username, req.Name, ttl, req.Scopes)
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Engine.AddEvent(engine.Event{Type: "system", User: u.Username, Message: "created API token " + t.Name})
	scopes := "all"
	if len(t.Scopes) > 0 {
		scopes = strings.Join(t.Scopes, ",")
	}
	auditAs(r, "", t.Name, "scopes "+scopes+"; expires "+map[bool]string{true: "never", false: t.Expires.Format(time.RFC3339)}[t.Expires.IsZero()])
	writeJSON(w, map[string]any{"token": secret, "info": t})
}

func (s *Server) revokeMyToken(w http.ResponseWriter, r *http.Request, u *auth.User) {
	s.revoke(w, r, u, u.Username)
}

func (s *Server) revokeAnyToken(w http.ResponseWriter, r *http.Request, u *auth.User) {
	s.revoke(w, r, u, "")
}

func (s *Server) revoke(w http.ResponseWriter, r *http.Request, u *auth.User, owner string) {
	t, err := s.Users.RevokeToken(r.PathValue("id"), owner)
	if err != nil {
		httpErr(w, http.StatusNotFound, err.Error())
		return
	}
	msg := "revoked API token " + t.Name
	if t.Username != u.Username {
		msg += " of " + t.Username
	}
	s.Engine.AddEvent(engine.Event{Type: "system", User: u.Username, Message: msg})
	writeJSON(w, map[string]bool{"ok": true})
}
