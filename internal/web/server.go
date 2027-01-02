// Package web serves IANN's REST API, live event stream and embedded UI.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iann/iann/internal/audit"
	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/downtime"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/notify"
	"github.com/iann/iann/internal/ping"
	"github.com/iann/iann/internal/sshx"
	"github.com/iann/iann/internal/status"
	"github.com/iann/iann/internal/themes"
)

//go:embed static
var staticFS embed.FS

const cookieName = "iann_session"

// Server is the HTTP front end.
type Server struct {
	Engine   *engine.Engine
	Users    *auth.Store
	SSH      *sshx.Manager
	Notifier *notify.Notifier
	Secure   bool
	Version  string
	Audit    *audit.Log // nil: nothing is audited
	Pings    *ping.Store
	routes   []string // patterns of authenticated routes (tests)
	// OIDCClient talks to the identity provider (tests replace it).
	OIDCClient *http.Client

	limiter   *auth.RateLimiter
	oidcOnce  sync.Once
	oidcState *oidcAuth
	hostsMu   sync.Mutex // serialises changes to data/hosts.yaml
	objectsMu sync.Mutex // serialises changes to data/objects.yaml
}

type ctxKey struct{}

// Handler builds the HTTP handler.
func (s *Server) Handler() http.Handler {
	s.limiter = auth.NewRateLimiter()
	mux := http.NewServeMux()
	sub, _ := fs.Sub(staticFS, "static")
	files := http.FileServer(http.FS(sub))
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	}))

	mux.HandleFunc("GET /themes.css", func(w http.ResponseWriter, r *http.Request) { serveCSS(w, themes.CSS) })
	mux.HandleFunc("GET /theme.css", func(w http.ResponseWriter, r *http.Request) { serveCSS(w, s.customThemeCSS()) })
	mux.HandleFunc("GET /api/themes", s.themes)
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("GET /api/auth/methods", s.authMethods)
	mux.HandleFunc("GET /api/oidc/login", s.oidcLogin)
	mux.HandleFunc("GET "+config.OIDCCallbackPath, s.oidcCallback)
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /metrics", s.metrics)
	for _, p := range []string{"GET /api/v1/ping/{secret}", "POST /api/v1/ping/{secret}", "GET /api/v1/ping/{secret}/{status}", "POST /api/v1/ping/{secret}/{status}"} {
		mux.HandleFunc(p, s.pingResult) // the secret in the URL is the credential
	}

	h := func(pattern string, act auth.Action, fn func(http.ResponseWriter, *http.Request, *auth.User)) {
		s.routes = append(s.routes, pattern)
		var hd http.Handler = s.authedScope(act, routeScope(pattern), fn)
		if !strings.HasPrefix(pattern, "GET ") {
			hd = s.audited(pattern, hd) // everything that changes something
		}
		mux.Handle(pattern, hd)
	}
	h("GET /api/me", auth.ActView, s.me)
	h("GET /api/v1/audit", auth.ActManageUsers, s.auditLog)
	h("POST /api/me/password", "", s.changePassword)
	h("PUT /api/me/profile", auth.ActView, s.updateProfile)
	h("GET /api/me/subscriptions", auth.ActView, s.getSubs)
	h("PUT /api/me/subscriptions", auth.ActView, s.putSubs)
	h("GET /api/snapshot", auth.ActView, s.snapshot)
	h("GET /api/stream", auth.ActView, s.stream)
	h("GET /api/state", auth.ActView, s.oneState)
	h("GET /api/events", auth.ActView, s.events)
	h("GET /api/timeline", auth.ActView, s.timeline)
	h("GET /api/v1/events", auth.ActView, s.events) // the stable names (Compatibility)
	h("GET /api/v1/timeline", auth.ActView, s.timeline)
	h("GET /api/v1/reports/availability", auth.ActView, s.availability)
	h("POST /api/action", auth.ActView, s.action)
	h("POST /api/v1/results", auth.ActRecheck, s.submitResults)
	h("GET /api/v1/ping-urls", auth.ActView, s.pingURLs)
	h("POST /api/v1/ping-urls", auth.ActRecheck, s.createPingURL)
	h("DELETE /api/v1/ping-urls/{id}", auth.ActRecheck, s.removePingURL)
	h("GET /api/downtimes", auth.ActView, s.listDowntimes)
	h("POST /api/downtimes", auth.ActDowntime, s.addDowntime)
	h("DELETE /api/downtimes/{id}", auth.ActDowntime, s.removeDowntime)
	h("POST /api/test", auth.ActRecheck, s.testCheck)
	h("GET /api/config", auth.ActViewConfig, s.configStatus)
	h("GET /api/config/file", auth.ActViewConfig, s.configFile)
	h("POST /api/config/reload", auth.ActReload, s.reload)
	h("GET /api/ssh", auth.ActTestSSH, s.sshInfo)
	h("POST /api/ssh/approve", auth.ActManageSSH, s.sshApprove)
	h("POST /api/ssh/reject", auth.ActManageSSH, s.sshReject)
	h("POST /api/ssh/forget", auth.ActManageSSH, s.sshForget)
	h("POST /api/ssh/install", auth.ActManageSSH, s.sshInstall)
	h("POST /api/ssh/diagnose", auth.ActTestSSH, s.sshDiagnose) // any connection type; kept for older clients
	h("POST /api/conn/diagnose", auth.ActTestSSH, s.sshDiagnose)
	h("GET /api/users", auth.ActManageUsers, s.listUsers)
	h("POST /api/users", auth.ActManageUsers, s.createUser)
	h("PUT /api/users/{name}", auth.ActManageUsers, s.updateUser)
	h("DELETE /api/users/{name}", auth.ActManageUsers, s.deleteUser)
	h("POST /api/users/{name}/reset", auth.ActManageUsers, s.resetPassword)
	h("PUT /api/users/{name}/password", auth.ActManageUsers, s.setUserPassword)
	h("GET /api/notifications", auth.ActViewConfig, s.notifications)
	h("POST /api/notifications/test", auth.ActTestEmail, s.testEmail)
	h("POST /api/notifications/webhooks/{name}/test", auth.ActTestEmail, s.testWebhook)
	h("GET /api/k8s", auth.ActView, s.k8sList)
	h("GET /api/k8s/clusters/{name}", auth.ActView, s.k8sCluster)
	h("GET /api/k8s/contexts", auth.ActManageK8s, s.k8sContexts)
	h("POST /api/k8s/test", auth.ActManageK8s, s.k8sTest)
	h("POST /api/k8s/clusters", auth.ActManageK8s, s.k8sAdd)
	h("DELETE /api/k8s/clusters/{name}", auth.ActManageK8s, s.k8sRemove)
	h("GET /api/k8s/rbac", auth.ActView, s.k8sRBAC)
	h("GET /api/hosts/wizard", auth.ActManageHosts, s.hostsWizard)
	h("POST /api/hosts/discover", auth.ActManageHosts, s.hostsDiscover)
	h("POST /api/hosts/register", auth.ActManageHosts, s.hostsRegister)
	h("DELETE /api/hosts/registered/{name}", auth.ActManageHosts, s.hostsRemove)
	h("GET /api/me/tokens", auth.ActView, s.myTokens)
	h("POST /api/me/tokens", auth.ActView, s.createToken)
	h("DELETE /api/me/tokens/{id}", auth.ActView, s.revokeMyToken)
	h("GET /api/tokens", auth.ActManageUsers, s.allTokens)
	h("DELETE /api/tokens/{id}", auth.ActManageUsers, s.revokeAnyToken)
	s.configAPI(h)
	h("GET /api/objects", auth.ActEditConfig, s.objectsList)
	h("POST /api/objects/{kind}", auth.ActEditConfig, s.objectsPut)
	h("DELETE /api/objects/{kind}/{name}", auth.ActEditConfig, s.objectsDelete)

	return s.secure(mux)
}

func serveCSS(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(b)
}

// customThemeCSS reads server.theme_css on every request, so edits show up on
// the next page load. It is empty when no file is configured or readable.
func (s *Server) customThemeCSS() []byte {
	m := s.Engine.Model()
	if m == nil || m.Cfg.Server.ThemeCSS == "" {
		return nil
	}
	b, err := os.ReadFile(m.Cfg.Server.ThemeCSS)
	if err != nil {
		return nil
	}
	return b
}

// themes lists the available themes and the default. It needs no login, so
// the sign-in page is themed too.
func (s *Server) themes(w http.ResponseWriter, r *http.Request) {
	def := themes.System
	if m := s.Engine.Model(); m != nil && m.Cfg.Server.Theme != "" {
		def = m.Cfg.Server.Theme
	}
	writeJSON(w, map[string]any{"default": def, "themes": themes.Merge(themes.Parse(s.customThemeCSS()))})
}

// secure adds security headers and CSRF protection.
func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("Referrer-Policy", "same-origin")
		hd.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if s.Secure {
			hd.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			// Custom header cannot be sent cross-origin without a CORS preflight, which we never grant.
			// API clients authenticate with a bearer token instead of a cookie: a
			// browser never sends one on its own, so there is nothing to forge.
			// Ping URLs carry their own secret and use no cookie: nothing to forge.
			if r.Header.Get("X-IANN") != "1" && bearer(r) == "" && !strings.HasPrefix(r.URL.Path, "/api/v1/ping/") {
				httpErr(w, http.StatusForbidden, "missing X-IANN header (CSRF protection)")
				return
			}
			if o := r.Header.Get("Origin"); o != "" {
				if u, err := url.Parse(o); err != nil || u.Host != r.Host {
					httpErr(w, http.StatusForbidden, "cross-origin request refused")
					return
				}
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authed(act auth.Action, fn func(http.ResponseWriter, *http.Request, *auth.User)) http.Handler {
	return s.authedScope(act, auth.ScopeRead, fn)
}

// authedScope is authed for a route that needs an API token to have scope.
func (s *Server) authedScope(act auth.Action, scope string, fn func(http.ResponseWriter, *http.Request, *auth.User)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var u auth.User
		if b := bearer(r); b != "" {
			var tok auth.Token
			var ok bool
			if u, tok, ok = s.Users.LookupToken(b); !ok {
				httpErr(w, http.StatusUnauthorized, "invalid, expired or revoked API token")
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), tokenKey{}, tok))
			if n := noteOf(r); n != nil {
				n.user, n.auth = u.Username, "token:"+tok.Name
			}
			if !tok.Allows(scope) {
				httpErr(w, http.StatusForbidden, fmt.Sprintf("token %q has scopes %s; this needs %s", tok.Name, strings.Join(tok.Scopes, ", "), scope))
				return
			}
		} else {
			c, err := r.Cookie(cookieName)
			if err != nil {
				httpErr(w, http.StatusUnauthorized, "not logged in")
				return
			}
			var ok bool
			if u, ok = s.Users.Lookup(c.Value); !ok {
				httpErr(w, http.StatusUnauthorized, "session expired")
				return
			}
			if n := noteOf(r); n != nil {
				n.user, n.auth = u.Username, "session"
			}
		}
		if u.MustChangePW && act != "" && r.URL.Path != "/api/me" {
			httpErr(w, http.StatusForbidden, "password change required")
			return
		}
		if act != "" && !u.Can(act) {
			httpErr(w, http.StatusForbidden, fmt.Sprintf("your role (%s) does not allow this", u.Role))
			return
		}
		fn(w, r, &u)
	})
}

type tokenKey struct{}

// bearer returns the API token in the Authorization header, if any.
func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// viaToken returns the API token a request was made with, if any.
func viaToken(r *http.Request) (auth.Token, bool) {
	t, ok := r.Context().Value(tokenKey{}).(auth.Token)
	return t, ok
}

// health is IANN's own health, for load balancers, probes and monitors: 200
// when it checks on time, saves its state, delivers notifications and loads
// its configuration, else 503 with the reasons. ?live=1 fails only when the
// scheduler has stopped (for liveness probes: a restart fixes that, not a
// configuration error). ?verbose=1 adds the numbers. No login is needed,
// so it says nothing about hosts or services.
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	h := s.Engine.Health(time.Now())
	ok := h.OK
	if r.URL.Query().Get("live") == "1" {
		ok = h.Live
	}
	var out any = map[string]any{"ok": ok, "reasons": h.Reasons}
	if r.URL.Query().Get("verbose") == "1" {
		h.OK = ok
		out = h
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if !ok {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(out)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func httpErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	return dec.Decode(v)
}

// clientIP is the address of the client: the TCP peer, or, when the peer
// is one of server.trusted_proxies, the address the proxies recorded in
// X-Forwarded-For. That header is read right to left, skipping trusted
// proxies, so a client cannot forge its address by sending one itself.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	m := s.Engine.Model()
	if m == nil || len(m.Cfg.Server.TrustedNets) == 0 {
		return host
	}
	nets := m.Cfg.Server.TrustedNets
	trusted := func(a string) bool {
		ip, err := netip.ParseAddr(a)
		if err != nil {
			return false
		}
		ip = ip.Unmap()
		for _, n := range nets {
			if n.Contains(ip) {
				return true
			}
		}
		return false
	}
	if !trusted(host) {
		return host
	}
	var hops []string
	for _, h := range r.Header.Values("X-Forwarded-For") {
		for _, a := range strings.Split(h, ",") {
			if a = strings.TrimSpace(a); a != "" {
				hops = append(hops, a)
			}
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		if _, err := netip.ParseAddr(hops[i]); err != nil {
			return host // a garbled header: keep the last trusted address
		}
		if !trusted(hops[i]) {
			return hops[i]
		}
		host = hops[i]
	}
	return host
}

// ------------------------------------------------------------------ auth

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct{ Username, Password string }
	if err := readJSON(r, &req); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	ip := s.clientIP(r)
	if !s.limiter.Allow(ip) || !s.limiter.Allow("u:"+req.Username) {
		s.audit(audit.Entry{User: req.Username, Auth: "password", IP: ip, Action: "login", Detail: "refused: too many failed attempts", Status: http.StatusTooManyRequests})
		httpErr(w, http.StatusTooManyRequests, "too many failed attempts, try again in a few minutes")
		return
	}
	u, err := s.Users.Authenticate(req.Username, req.Password)
	if err != nil {
		s.limiter.Fail(ip)
		s.limiter.Fail("u:" + req.Username)
		log.Printf("auth: failed login for %q from %s", req.Username, ip)
		s.audit(audit.Entry{User: req.Username, Auth: "password", IP: ip, Action: "login", Detail: err.Error(), Status: http.StatusUnauthorized})
		time.Sleep(300 * time.Millisecond)
		httpErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	s.limiter.Reset(ip)
	s.limiter.Reset("u:" + req.Username)
	tok := s.Users.NewSession(u.Username, ip)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", HttpOnly: true, Secure: s.Secure,
		SameSite: http.SameSiteStrictMode, MaxAge: int(s.Users.TTL.Seconds())})
	s.Engine.AddEvent(engine.Event{Type: "system", User: u.Username, Message: "logged in from " + ip})
	s.audit(audit.Entry{User: u.Username, Auth: "password", IP: ip, Action: "login", Status: http.StatusOK, OK: true})
	writeJSON(w, s.meDoc(&u))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		if u, ok := s.Users.Lookup(c.Value); ok {
			s.audit(audit.Entry{User: u.Username, Auth: "session", IP: s.clientIP(r), Action: "logout", Status: http.StatusOK, OK: true})
		}
		s.Users.EndSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteStrictMode})
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) meDoc(u *auth.User) map[string]any {
	var perms []auth.Action
	for _, a := range []auth.Action{auth.ActView, auth.ActAck, auth.ActRecheck, auth.ActTestSSH, auth.ActManageSSH, auth.ActManageUsers, auth.ActReload, auth.ActViewConfig, auth.ActTestEmail, auth.ActManageK8s, auth.ActManageHosts, auth.ActEditConfig, auth.ActDowntime} {
		if u.Can(a) {
			perms = append(perms, a)
		}
	}
	title := "IANN"
	if m := s.Engine.Model(); m != nil {
		title = m.Cfg.Server.Title
	}
	return map[string]any{"user": u.Public(), "permissions": perms, "title": title, "version": s.Version, "environments": sortedEnvNames(s.Engine.Model())}
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, u *auth.User) { writeJSON(w, s.meDoc(u)) }

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var req struct{ Current, New string }
	if err := readJSON(r, &req); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	if _, err := s.Users.Authenticate(u.Username, req.Current); err != nil {
		httpErr(w, http.StatusBadRequest, "current password is incorrect")
		return
	}
	if err := s.Users.SetPassword(u.Username, req.New, false); err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// SetPassword ends all sessions; issue a fresh one for this browser.
	tok := s.Users.NewSession(u.Username, s.clientIP(r))
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteStrictMode, MaxAge: int(s.Users.TTL.Seconds())})
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) updateProfile(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var req struct{ Name, Email string }
	if err := readJSON(r, &req); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	if req.Email != "" && !strings.Contains(req.Email, "@") {
		httpErr(w, http.StatusBadRequest, "invalid email address")
		return
	}
	err := s.Users.Update(u.Username, func(x *auth.User) error { x.Name, x.Email = req.Name, req.Email; return nil })
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) getSubs(w http.ResponseWriter, r *http.Request, u *auth.User) {
	subs := u.Subscriptions
	if subs == nil {
		subs = []*config.Subscription{}
	}
	writeJSON(w, subs)
}

func (s *Server) putSubs(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var subs []*config.Subscription
	if err := readJSON(r, &subs); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request: "+err.Error())
		return
	}
	for i, sub := range subs {
		if strings.TrimSpace(sub.Name) == "" {
			sub.Name = fmt.Sprintf("subscription %d", i+1)
		}
		for _, e := range sub.Environments {
			if !u.CanSeeEnv(e) {
				httpErr(w, http.StatusForbidden, "you cannot subscribe to environment "+e)
				return
			}
		}
		for _, st := range sub.States {
			switch strings.ToUpper(st) {
			case "WARNING", "CRITICAL", "UNKNOWN", "RECOVERY", "ACK", "DOWNTIME":
			default:
				httpErr(w, http.StatusBadRequest, "invalid state "+st)
				return
			}
		}
		if sub.Renotify < 0 || (sub.Renotify > 0 && sub.Renotify.D() < time.Minute) {
			httpErr(w, http.StatusBadRequest, "renotify must be at least 1m, or 0s for no repeats")
			return
		}
		if sub.Period != "" {
			if m := s.Engine.Model(); m == nil || m.TimePeriods[sub.Period] == nil {
				httpErr(w, http.StatusBadRequest, "unknown time period "+sub.Period)
				return
			}
		}
		sub.To = nil
		sub.Webhooks = nil // webhooks are routed in the configuration only
		sub.Escalate = nil // and so is escalation
	}
	if err := s.Users.Update(u.Username, func(x *auth.User) error { x.Subscriptions = subs; return nil }); err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "email_set": u.Email != ""})
}

// ------------------------------------------------------------------ data

type hostDoc struct {
	Name        string             `json:"name"`
	Address     string             `json:"address"`
	Description string             `json:"description,omitempty"`
	Environment string             `json:"environment"`
	Groups      []string           `json:"groups"`
	Tags        []string           `json:"tags,omitempty"`
	SSH         *config.SSHTarget  `json:"ssh,omitempty"`
	Connection  string             `json:"connection"`     // ssh, docker, kubectl, winrm or local
	Conn        *config.ConnTarget `json:"conn,omitempty"` // nil for local
	HasCheck    bool               `json:"has_check"`
	Notes       string             `json:"notes,omitempty"`
	NotesURL    string             `json:"notes_url,omitempty"`
	Src         config.Source      `json:"src"`
	Kube        string             `json:"kube,omitempty"`
	Registered  bool               `json:"registered,omitempty"` // added with the host wizard (data/hosts.yaml)
	Parents     []string           `json:"parents,omitempty"`    // reached through these hosts
	Children    []string           `json:"children,omitempty"`   // hosts reached through this one
}

func (s *Server) snapshot(w http.ResponseWriter, r *http.Request, u *auth.User) {
	snap := s.Engine.Snapshot(300)
	m := snap.Model
	cs := s.Engine.ConfigStatus()
	doc := map[string]any{"time": time.Now(), "config": map[string]any{"errors": cs.Errors, "warnings": cs.Warnings, "stale": cs.Stale, "loaded_at": cs.LoadedAt}}
	if u.Can(auth.ActEditConfig) {
		doc["objects_file"] = s.Engine.ObjectsFile() // objects defined there can be edited in the UI
	}
	if m == nil {
		doc["envs"], doc["hosts"], doc["states"], doc["host_groups"], doc["service_groups"], doc["events"] = []any{}, []any{}, []any{}, []any{}, []any{}, []any{}
		writeJSON(w, doc)
		return
	}
	var envs []*config.Environment
	for _, e := range m.Envs {
		if u.CanSeeEnv(e.Name) {
			envs = append(envs, e)
		}
	}
	hostGroups := map[string][]string{}
	for gn, g := range m.HostGroups {
		for _, h := range g.Members {
			hostGroups[h] = append(hostGroups[h], gn)
		}
	}
	var hosts []hostDoc
	visibleHost := map[string]bool{}
	for _, hn := range m.HostOrder {
		h := m.Hosts[hn]
		if !u.CanSeeEnv(h.Environment) {
			continue
		}
		visibleHost[hn] = true
		g := hostGroups[hn]
		if g == nil {
			g = []string{} // the UI lists them: never null
		}
		sort.Strings(g)
		hosts = append(hosts, hostDoc{Name: hn, Address: h.Address, Description: h.Description, Environment: h.Environment,
			Groups: g, Tags: h.Tags, SSH: m.HostSSH[hn], Connection: h.Connection, Conn: m.HostConn[hn], HasCheck: m.ObjByKey[hn] != nil, Notes: h.Notes, NotesURL: h.NotesURL, Src: h.Src, Kube: h.Kube, Registered: s.isRegistered(h), Parents: m.Parents[hn], Children: m.Children[hn]})
	}
	states := make([]engine.State, 0, len(snap.States))
	for _, o := range m.Objects {
		if st, ok := snap.States[o.Key]; ok && u.CanSeeEnv(st.Environment) {
			st.History = nil // the object page loads it (GET /api/state): 20,000 checks × 120 results is too much for every page load
			states = append(states, st)
		}
	}
	groupDocs := func(gs map[string]*config.Group, visible func(string) bool) []config.Group {
		var out []config.Group
		for _, g := range gs {
			c := config.Group{Name: g.Name, Description: g.Description, Src: g.Src, Members: []string{}} // [] not null: the UI filters it
			for _, mem := range g.Members {
				if visible(mem) {
					c.Members = append(c.Members, mem)
				}
			}
			if len(c.Members) > 0 || u.Role == auth.RoleAdmin {
				out = append(out, c)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		return out
	}
	doc["envs"] = envs
	doc["hosts"] = hosts
	periods := []string{}
	for name := range m.TimePeriods {
		periods = append(periods, name)
	}
	sort.Strings(periods)
	doc["time_periods"] = periods // for quiet hours on users' own subscriptions
	doc["states"] = states
	doc["host_groups"] = groupDocs(m.HostGroups, func(h string) bool { return visibleHost[h] })
	doc["service_groups"] = groupDocs(m.ServiceGroups, func(k string) bool {
		st, ok := snap.States[k]
		return ok && u.CanSeeEnv(st.Environment)
	})
	doc["events"] = filterEvents(snap.Events, u)
	if u.Can(auth.ActTestSSH) && s.SSH != nil {
		doc["ssh_pending"] = len(s.SSH.Pending())
	}
	writeJSON(w, doc)
}

// oneState is GET /api/state?key=: one object's state with its recent
// results (history), which the snapshot and the stream leave out.
func (s *Server) oneState(w http.ResponseWriter, r *http.Request, u *auth.User) {
	key := r.URL.Query().Get("key")
	sts := s.Engine.States([]string{key})
	if len(sts) == 0 || !u.CanSeeEnv(sts[0].Environment) {
		httpErr(w, http.StatusNotFound, "no such object")
		return
	}
	writeJSON(w, sts[0])
}

func filterEvents(evs []engine.Event, u *auth.User) []engine.Event {
	out := make([]engine.Event, 0, len(evs))
	for _, e := range evs {
		if eventVisible(e, u) {
			out = append(out, scopeEvent(e, u))
		}
	}
	return out
}

// scopeEvent leaves out of a notification the objects u may not see. A
// roll-up can cover several environments; eventVisible has already made
// sure u sees at least one of them.
func scopeEvent(e engine.Event, u *auth.User) engine.Event {
	if len(e.Notified) == 0 {
		return e
	}
	var keep []engine.Notified
	for _, n := range e.Notified {
		if u.CanSeeEnv(n.Env) {
			keep = append(keep, n)
		}
	}
	if len(keep) < len(e.Notified) {
		// The subject names other environments' objects: say what is left.
		e.Message = fmt.Sprintf("%s %s (%s): %d of the %d objects in it are yours", outcomeVerb(e.Outcome), strings.Join(e.Recipients, ", "), e.Subscription, len(keep), len(e.Notified))
	}
	e.Notified = keep
	return e
}

func outcomeVerb(o string) string {
	switch o {
	case engine.OutcomeFailed:
		return "failed to notify"
	case engine.OutcomeNotSent:
		return "not sent to"
	case engine.OutcomeOutsidePeriod:
		return "held (outside time period) for"
	}
	return "notified"
}

// eventVisible reports whether u may see an event.
func eventVisible(e engine.Event, u *auth.User) bool {
	if len(e.Notified) > 0 && e.Env == "" {
		// A roll-up across environments: u must see one of its objects.
		for _, n := range e.Notified {
			if u.CanSeeEnv(n.Env) {
				return true
			}
		}
		return false
	}
	switch {
	case e.Env != "" && !u.CanSeeEnv(e.Env):
		return false
	case e.Type == "system" && u.Role != auth.RoleAdmin:
		return false
	case e.Type == "config" && !u.Can(auth.ActViewConfig):
		return false
	}
	return true
}

// streamPing is how often the update stream sends a keep-alive and checks
// that its session or token is still valid.
var streamPing = 20 * time.Second

func (s *Server) stream(w http.ResponseWriter, r *http.Request, u *auth.User) {
	fl, ok := w.(http.Flusher)
	if !ok {
		httpErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	ch := s.Engine.Subscribe()
	defer s.Engine.Unsubscribe(ch)
	fmt.Fprint(w, "retry: 3000\n: connected\n\n")
	fl.Flush()
	ping := time.NewTicker(streamPing)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			// Re-validate the session or API token, so signed-out or disabled
			// users and revoked tokens are cut off.
			valid := false
			if b := bearer(r); b != "" {
				_, _, valid = s.Users.LookupToken(b)
			} else if c, err := r.Cookie(cookieName); err == nil {
				_, valid = s.Users.Lookup(c.Value)
			}
			if !valid {
				fmt.Fprint(w, "event: logout\ndata: {}\n\n")
				fl.Flush()
				return
			}
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		case up := <-ch:
			if up.Reload {
				fmt.Fprint(w, "event: reload\ndata: {}\n\n")
			}
			if len(up.Keys) > 0 {
				var vis []liveState // only what changes; the UI merges it (and adds each new result to the history it shows)
				for _, st := range s.Engine.States(up.Keys) {
					if u.CanSeeEnv(st.Environment) {
						vis = append(vis, toLive(st))
					}
				}
				if len(vis) > 0 {
					b, _ := json.Marshal(vis)
					fmt.Fprintf(w, "event: states\ndata: %s\n\n", b)
				}
			}
			if evs := filterEvents(up.Events, u); len(evs) > 0 {
				b, _ := json.Marshal(evs)
				fmt.Fprintf(w, "event: events\ndata: %s\n\n", b)
			}
			fl.Flush()
		}
	}
}

// events is GET /api/events: the event log from the history, oldest first,
// filtered on the server. For the next page, pass before= the smallest id
// you have; fewer than limit events means there are no more.
func (s *Server) events(w http.ResponseWriter, r *http.Request, u *auth.User) {
	v := r.URL.Query()
	q := engine.EventQuery{Limit: 500, Key: v.Get("key"), Type: v.Get("type"), Text: v.Get("q"),
		Problems: v.Get("problems") == "1", Suppressed: v.Get("suppressed") == "1",
		Visible: func(e engine.Event) bool { return eventVisible(e, u) }}
	if n, err := strconv.Atoi(v.Get("limit")); err == nil && n > 0 {
		q.Limit = min(n, 5000)
	}
	if b, err := strconv.ParseInt(v.Get("before"), 10, 64); err == nil {
		q.Before = b
	}
	for name, dst := range map[string]*time.Time{"since": &q.Since, "until": &q.Until} {
		if x := v.Get(name); x != "" {
			t, err := parseWhen(x, time.Now())
			if err != nil {
				httpErr(w, http.StatusBadRequest, name+": "+err.Error())
				return
			}
			*dst = t
		}
	}
	out := s.Engine.QueryEvents(q)
	if out == nil {
		out = []engine.Event{}
	}
	for i := range out {
		out[i] = scopeEvent(out[i], u)
	}
	writeJSON(w, out)
}

func (s *Server) visibleKey(u *auth.User, key string) bool {
	m := s.Engine.Model()
	if m == nil {
		return false
	}
	o := m.ObjByKey[key]
	return o != nil && u.CanSeeEnv(o.Environment)
}

func (s *Server) action(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var req struct {
		Action  string   `json:"action"`
		Keys    []string `json:"keys"`
		Comment string   `json:"comment"`
		Expires string   `json:"expires"` // ack: "4h", "1d" or an RFC 3339 time; empty: until it recovers
		Sticky  *bool    `json:"sticky"`  // ack: keep it when the severity changes; default true
		ID      string   `json:"id"`      // delete_comment
		// Filter selects the objects instead of keys.
		Filter *actionFilter `json:"filter"`
	}
	if err := readJSON(r, &req); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	if req.Filter != nil {
		if len(req.Keys) > 0 {
			httpErr(w, http.StatusBadRequest, "give keys or a filter, not both")
			return
		}
		if req.Filter.empty() {
			httpErr(w, http.StatusBadRequest, "the filter matches everything: give at least one of hosts, services, host_groups, service_groups, environments, states or unhandled")
			return
		}
		req.Keys = s.filterKeys(u, req.Filter)
	}
	var keys []string
	for _, k := range req.Keys {
		if s.visibleKey(u, k) {
			keys = append(keys, k)
		}
	}
	detail := req.Comment
	if req.Expires != "" {
		detail = strings.TrimPrefix(detail+"; for "+req.Expires, "; ")
	}
	if req.Action == "delete_comment" {
		detail = "comment " + req.ID
	}
	if req.Filter != nil {
		detail = strings.TrimPrefix(detail+fmt.Sprintf("; by filter, %d matched", len(keys)), "; ")
	}
	if req.Action != "" {
		target := keys
		if len(target) == 0 {
			target = req.Keys // what was asked for, though none matched
		}
		auditAs(r, req.Action, keyList(target), detail)
	}
	if len(keys) == 0 {
		httpErr(w, http.StatusNotFound, "no matching objects")
		return
	}
	switch req.Action {
	case "recheck":
		if !u.Can(auth.ActRecheck) {
			httpErr(w, http.StatusForbidden, "not allowed")
			return
		}
		writeJSON(w, map[string]int{"scheduled": s.Engine.Recheck(keys...)})
	case "ack", "unack":
		if !u.Can(auth.ActAck) {
			httpErr(w, http.StatusForbidden, "not allowed")
			return
		}
		opt := engine.AckOptions{Comment: req.Comment, Sticky: req.Sticky == nil || *req.Sticky}
		if req.Action == "ack" && req.Expires != "" {
			if d, err := downtime.ParseFor(req.Expires); err == nil {
				opt.Expires = time.Now().Add(d)
			} else if t, err := time.Parse(time.RFC3339, req.Expires); err == nil {
				opt.Expires = t
			} else {
				httpErr(w, http.StatusBadRequest, "expires: use a duration such as 4h or 1d, or an RFC 3339 time")
				return
			}
		}
		var errs []string
		for _, k := range keys {
			var err error
			if req.Action == "ack" {
				err = s.Engine.AckWith(k, u.Username, opt)
			} else {
				err = s.Engine.Unack(k, u.Username)
			}
			if err != nil {
				errs = append(errs, err.Error())
			}
		}
		writeJSON(w, map[string]any{"ok": len(errs) == 0, "errors": errs, "matched": len(keys)})
	case "comment", "delete_comment":
		if !u.Can(auth.ActAck) {
			httpErr(w, http.StatusForbidden, "not allowed")
			return
		}
		var errs []string
		for _, k := range keys {
			var err error
			if req.Action == "comment" {
				_, err = s.Engine.AddComment(k, u.Username, req.Comment)
			} else {
				err = s.Engine.DeleteComment(k, req.ID, u.Username)
			}
			if err != nil {
				errs = append(errs, err.Error())
			}
		}
		writeJSON(w, map[string]any{"ok": len(errs) == 0, "errors": errs, "matched": len(keys)})
	default:
		httpErr(w, http.StatusBadRequest, "unknown action")
	}
}

// actionFilter selects hosts and services for /api/action. Every criterion
// given must match; values are globs, as in subscriptions.
type actionFilter struct {
	Hosts         []string `json:"hosts"`
	Services      []string `json:"services"` // "disk" or "web01/disk"
	HostGroups    []string `json:"host_groups"`
	ServiceGroups []string `json:"service_groups"`
	Environments  []string `json:"environments"`
	States        []string `json:"states"`    // CRITICAL, WARNING, UNKNOWN, OK, PENDING
	Unhandled     bool     `json:"unhandled"` // HARD problems not acked, in downtime or explained by another problem
}

func (f *actionFilter) empty() bool {
	return len(f.Hosts)+len(f.Services)+len(f.HostGroups)+len(f.ServiceGroups)+len(f.Environments)+len(f.States) == 0 && !f.Unhandled
}

// filterKeys returns the keys of the objects the user can see that match f.
func (s *Server) filterKeys(u *auth.User, f *actionFilter) []string {
	snap := s.Engine.Snapshot(0)
	m := snap.Model
	if m == nil {
		return nil
	}
	var keys []string
	for k, st := range snap.States {
		o := m.ObjByKey[k]
		if o == nil || !u.CanSeeEnv(o.Environment) {
			continue
		}
		if len(f.Environments) > 0 && !config.GlobAny(f.Environments, o.Environment) {
			continue
		}
		if len(f.Hosts) > 0 && (o.Host == "" || !config.GlobAny(f.Hosts, o.Host)) {
			continue
		}
		if len(f.Services) > 0 && (o.Kind != "service" || !config.GlobAny(f.Services, o.Name, k)) {
			continue
		}
		if len(f.HostGroups) > 0 {
			var groups []string
			for name, g := range m.HostGroups {
				if slices.Contains(g.Members, o.Host) {
					groups = append(groups, name)
				}
			}
			if !config.GlobAny(f.HostGroups, groups...) {
				continue
			}
		}
		if len(f.ServiceGroups) > 0 && (o.Kind != "service" || !config.GlobAny(f.ServiceGroups, st.Groups...)) {
			continue
		}
		if len(f.States) > 0 && !slices.ContainsFunc(f.States, func(x string) bool { return strings.EqualFold(x, st.Status.String()) }) {
			continue
		}
		if f.Unhandled && (st.StateType != "HARD" || st.Status == status.OK || st.Status == status.Pending || st.Acked || st.Downtime != "" || st.HostDown || st.Unreachable || st.DependencyDown) {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (s *Server) testCheck(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var req struct{ Key string }
	if err := readJSON(r, &req); err != nil || !s.visibleKey(u, req.Key) {
		httpErr(w, http.StatusNotFound, "unknown object")
		return
	}
	res, _, err := s.Engine.RunOnce(r.Context(), req.Key)
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, map[string]any{"result": res, "perf": status.ParsePerfdata(res.Perfdata), "duration_ms": float64(res.Duration.Microseconds()) / 1000})
}

// ------------------------------------------------------------------ config

func (s *Server) configStatus(w http.ResponseWriter, r *http.Request, u *auth.User) {
	cs := s.Engine.ConfigStatus()
	m := s.Engine.Model()
	doc := map[string]any{"status": cs}
	if m != nil {
		var cmds []map[string]any
		for name, c := range m.Cfg.Commands {
			cmds = append(cmds, map[string]any{"name": name, "line": c.Line, "builtin": c.Builtin, "run_on": c.RunOn, "description": c.Description, "src": c.Src})
		}
		sort.Slice(cmds, func(i, j int) bool { return cmds[i]["name"].(string) < cmds[j]["name"].(string) })
		var chks []map[string]any
		for name, c := range m.Cfg.Checks {
			chks = append(chks, map[string]any{"name": name, "command": c.Command, "description": c.Description, "interval": c.Interval, "src": c.Src})
		}
		sort.Slice(chks, func(i, j int) bool { return chks[i]["name"].(string) < chks[j]["name"].(string) })
		doc["commands"], doc["checks"], doc["builtins"] = cmds, chks, config.Builtins
	}
	writeJSON(w, doc)
}

func (s *Server) configFile(w http.ResponseWriter, r *http.Request, u *auth.User) {
	want := r.URL.Query().Get("path")
	m := s.Engine.Model()
	allowed := map[string]bool{}
	if m != nil {
		for _, f := range m.Files {
			allowed[f] = true
		}
	}
	for _, p := range s.Engine.ConfigStatus().Problems {
		if p.File != "" {
			abs, _ := filepath.Abs(p.File)
			allowed[abs] = true
		}
	}
	abs, _ := filepath.Abs(want)
	if !allowed[abs] {
		httpErr(w, http.StatusForbidden, "not a configuration file")
		return
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		httpErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, map[string]string{"path": abs, "content": redact(string(b))})
}

// redact hides inline secrets when showing config in the browser.
func redact(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		for _, k := range []string{"password:", "token:", "client_secret:"} {
			if strings.HasPrefix(t, k) {
				idx := strings.Index(l, k)
				lines[i] = l[:idx] + k + " \"********\""
			}
		}
	}
	return strings.Join(lines, "\n")
}

func (s *Server) reload(w http.ResponseWriter, r *http.Request, u *auth.User) {
	probs := s.Engine.Reload(u.Username)
	writeJSON(w, map[string]any{"ok": !probs.HasErrors(), "problems": probs})
}

// ------------------------------------------------------------------ ssh

func (s *Server) sshInfo(w http.ResponseWriter, r *http.Request, u *auth.User) {
	m := s.Engine.Model()
	var targets []*config.SSHTarget
	policy := ""
	if m != nil {
		policy = m.Cfg.SSH.HostKeyPolicy
		for _, hn := range m.HostOrder {
			if t := m.HostSSH[hn]; t != nil && u.CanSeeEnv(m.Hosts[hn].Environment) {
				targets = append(targets, t)
			}
		}
	}
	writeJSON(w, map[string]any{"public_key": s.SSH.PublicKey(), "fingerprint": s.SSH.Fingerprint(), "known": s.SSH.Known(),
		"pending": s.SSH.Pending(), "targets": targets, "policy": policy})
}

func (s *Server) sshApprove(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var req struct {
		HostPort    string `json:"host_port"`
		Fingerprint string `json:"fingerprint"`
	}
	if err := readJSON(r, &req); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	if err := s.SSH.Approve(req.HostPort, req.Fingerprint, u.Username); err != nil {
		httpErr(w, http.StatusConflict, err.Error())
		return
	}
	s.Engine.AddEvent(engine.Event{Type: "ssh", User: u.Username, Message: fmt.Sprintf("approved SSH host key %s for %s", req.Fingerprint, req.HostPort)})
	auditAs(r, "", req.HostPort, req.Fingerprint)
	s.Engine.RecheckHostPort(req.HostPort)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) sshReject(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var req struct {
		HostPort string `json:"host_port"`
	}
	_ = readJSON(r, &req)
	s.SSH.Reject(req.HostPort)
	s.Engine.AddEvent(engine.Event{Type: "ssh", User: u.Username, Message: "rejected SSH host key for " + req.HostPort})
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) sshForget(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var req struct {
		HostPort string `json:"host_port"`
	}
	_ = readJSON(r, &req)
	s.SSH.Forget(req.HostPort)
	s.Engine.AddEvent(engine.Event{Type: "ssh", User: u.Username, Message: "forgot SSH host key for " + req.HostPort})
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) target(u *auth.User, host string) (*config.SSHTarget, error) {
	m := s.Engine.Model()
	if m == nil {
		return nil, errors.New("no configuration")
	}
	h, ok := m.Hosts[host]
	if !ok || !u.CanSeeEnv(h.Environment) {
		return nil, fmt.Errorf("unknown host %q", host)
	}
	t := m.HostSSH[host]
	if t == nil {
		return nil, fmt.Errorf("host %s does not connect over SSH (its connection is %s)", host, h.Connection)
	}
	return t, nil
}

// connTarget is a host's connection, of any type.
func (s *Server) connTarget(u *auth.User, host string) (*config.ConnTarget, error) {
	m := s.Engine.Model()
	if m == nil {
		return nil, errors.New("no configuration")
	}
	h, ok := m.Hosts[host]
	if !ok || !u.CanSeeEnv(h.Environment) {
		return nil, fmt.Errorf("unknown host %q", host)
	}
	t := m.HostConn[host]
	if t == nil {
		return nil, fmt.Errorf("host %s has no connection: its checks run on the IANN server (give it e.g. an 'ssh:' block)", host)
	}
	return t, nil
}

func (s *Server) sshInstall(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var req struct {
		Host     string `json:"host"`
		User     string `json:"user"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	t, err := s.target(u, req.Host)
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	tc := *t
	if req.User != "" {
		tc.User = req.User
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := s.SSH.Install(ctx, &tc, req.Password); err != nil {
		resp := map[string]string{"error": err.Error()}
		var se *sshx.Error
		if errors.As(err, &se) {
			resp["hint"] = se.Hint
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(resp)
		return
	}
	s.Engine.AddEvent(engine.Event{Type: "ssh", User: u.Username, Host: req.Host, Message: fmt.Sprintf("installed IANN SSH key for %s@%s", tc.User, req.Host)})
	s.Engine.RecheckHostPort(t.HostPort())
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) sshDiagnose(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var req struct {
		Host string `json:"host"`
	}
	_ = readJSON(r, &req)
	t, err := s.connTarget(u, req.Host)
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	writeJSON(w, map[string]any{"steps": s.Engine.Conns.Diagnose(ctx, t), "target": t, "type": t.Type, "label": t.String()})
}

// ------------------------------------------------------------------ users

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request, u *auth.User) {
	writeJSON(w, s.Users.List())
}

type userReq struct {
	Username     string    `json:"username"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	Role         auth.Role `json:"role"`
	Environments []string  `json:"environments"`
	Password     string    `json:"password"`
	Disabled     bool      `json:"disabled"`
	// MustChangePW, when true, makes the user choose a new password at their
	// next sign-in. A generated password always has to be changed.
	MustChangePW bool `json:"must_change_password"`
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var req userReq
	if err := readJSON(r, &req); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	pw, generated := req.Password, false
	if pw == "" {
		pw, generated = auth.RandomPassword(), true
	}
	err := s.Users.Create(auth.User{Username: req.Username, Name: req.Name, Email: req.Email, Role: req.Role,
		Environments: req.Environments, MustChangePW: generated || req.MustChangePW}, pw)
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Engine.AddEvent(engine.Event{Type: "system", User: u.Username, Message: fmt.Sprintf("created user %s (%s)", req.Username, req.Role)})
	auditAs(r, "", req.Username, fmt.Sprintf("role %s", req.Role))
	resp := map[string]any{"ok": true}
	if generated {
		resp["password"] = pw
	}
	writeJSON(w, resp)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request, u *auth.User) {
	name := r.PathValue("name")
	var req userReq
	if err := readJSON(r, &req); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	var changes []string
	err := s.Users.Update(name, func(x *auth.User) error {
		if x.Role != req.Role {
			changes = append(changes, fmt.Sprintf("role %s → %s", x.Role, req.Role))
		}
		if strings.Join(x.Environments, ",") != strings.Join(req.Environments, ",") {
			changes = append(changes, fmt.Sprintf("environments [%s] → [%s]", strings.Join(x.Environments, ", "), strings.Join(req.Environments, ", ")))
		}
		if x.Disabled != req.Disabled {
			changes = append(changes, map[bool]string{true: "disabled", false: "enabled"}[req.Disabled])
		}
		if x.Name != req.Name || x.Email != req.Email {
			changes = append(changes, "name or email")
		}
		x.Name, x.Email, x.Role, x.Environments, x.Disabled = req.Name, req.Email, req.Role, req.Environments, req.Disabled
		return nil
	})
	auditAs(r, "", "", strings.Join(changes, "; "))
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Engine.AddEvent(engine.Event{Type: "system", User: u.Username, Message: "updated user " + name})
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request, u *auth.User) {
	name := r.PathValue("name")
	if name == u.Username {
		httpErr(w, http.StatusBadRequest, "you cannot delete yourself")
		return
	}
	if err := s.Users.Delete(name); err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Engine.AddEvent(engine.Event{Type: "system", User: u.Username, Message: "deleted user " + name})
	writeJSON(w, map[string]bool{"ok": true})
}

// setUserPassword sets the password an admin (or Ansible) chose. Unlike
// resetPassword it never returns one.
func (s *Server) setUserPassword(w http.ResponseWriter, r *http.Request, u *auth.User) {
	name := r.PathValue("name")
	var req struct {
		Password     string `json:"password"`
		MustChangePW bool   `json:"must_change_password"`
	}
	if err := readJSON(r, &req); err != nil || req.Password == "" {
		httpErr(w, http.StatusBadRequest, "send {\"password\": \"...\"}")
		return
	}
	if err := s.Users.SetPassword(name, req.Password, req.MustChangePW); err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Engine.AddEvent(engine.Event{Type: "system", User: u.Username, Message: "set password for " + name})
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request, u *auth.User) {
	name := r.PathValue("name")
	pw := auth.RandomPassword()
	if err := s.Users.SetPassword(name, pw, true); err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Engine.AddEvent(engine.Event{Type: "system", User: u.Username, Message: "reset password for " + name})
	writeJSON(w, map[string]string{"password": pw})
}

// ------------------------------------------------------------------ notifications

func (s *Server) notifications(w http.ResponseWriter, r *http.Request, u *auth.User) {
	m := s.Engine.Model()
	doc := map[string]any{"pending": s.Notifier.Pending()}
	if m != nil {
		smtp := m.Cfg.Notifications.SMTP
		doc["smtp"] = map[string]any{"host": smtp.Host, "port": smtp.Port, "from": smtp.From, "tls": smtp.TLS, "configured": smtp.Host != ""}
		hooks := []map[string]any{}
		for _, wh := range m.Cfg.Notifications.Webhooks {
			// Only the host is shown: webhook URLs usually carry a secret token.
			h := map[string]any{"name": wh.Name, "type": wh.Type, "url_env": wh.URLEnv}
			if target, err := wh.TargetURL(); err != nil {
				h["error"] = err.Error()
			} else if pu, err := url.Parse(target); err == nil {
				h["host"] = pu.Host
			}
			var subs []string
			for _, sub := range m.Cfg.Notifications.Subscriptions {
				if slices.Contains(sub.Webhooks, wh.Name) {
					subs = append(subs, sub.Name)
				}
			}
			h["subscriptions"] = subs
			hooks = append(hooks, h)
		}
		doc["webhooks"] = hooks
		doc["subscriptions"] = m.Cfg.Notifications.Subscriptions
		doc["default_rollup"] = m.Cfg.Notifications.DefaultRollup
		doc["default_renotify"] = m.Cfg.Notifications.DefaultRenotify
	}
	if u.Can(auth.ActManageUsers) {
		doc["user_subscriptions"] = s.Users.AllSubscriptions()
	}
	writeJSON(w, doc)
}

func (s *Server) testWebhook(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if err := s.Notifier.SendTestWebhook(r.PathValue("name")); err != nil {
		httpErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) testEmail(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var req struct{ To string }
	_ = readJSON(r, &req)
	if req.To == "" {
		req.To = u.Email
	}
	if req.To == "" {
		httpErr(w, http.StatusBadRequest, "no recipient (set your email in your profile)")
		return
	}
	if err := s.Notifier.SendTest(req.To); err != nil {
		httpErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
