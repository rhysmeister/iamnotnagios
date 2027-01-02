package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/iann/iann/internal/audit"
	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
)

// routeActions names the audited action of every route that changes
// something. A test checks that each non-GET route has one.
var routeActions = map[string]string{
	"POST /api/me/password":                        "password.change",
	"PUT /api/me/profile":                          "profile.update",
	"PUT /api/me/subscriptions":                    "subscriptions.update",
	"POST /api/action":                             "action",
	"POST /api/v1/results":                         "results.submit",
	"POST /api/v1/ping-urls":                       "ping_url.create",
	"DELETE /api/v1/ping-urls/{id}":                "ping_url.remove",
	"POST /api/downtimes":                          "downtime.add",
	"DELETE /api/downtimes/{id}":                   "downtime.remove",
	"POST /api/test":                               "check.run",
	"POST /api/config/reload":                      "config.reload",
	"POST /api/ssh/approve":                        "ssh.approve",
	"POST /api/ssh/reject":                         "ssh.reject",
	"POST /api/ssh/forget":                         "ssh.forget",
	"POST /api/ssh/install":                        "ssh.install_key",
	"POST /api/ssh/diagnose":                       "connection.diagnose",
	"POST /api/conn/diagnose":                      "connection.diagnose",
	"POST /api/users":                              "user.create",
	"PUT /api/users/{name}":                        "user.update",
	"DELETE /api/users/{name}":                     "user.delete",
	"POST /api/users/{name}/reset":                 "user.reset_password",
	"POST /api/users/{name}/reset-link":            "user.send_reset_link",
	"PUT /api/users/{name}/password":               "user.set_password",
	"POST /api/notifications/test":                 "notifications.test",
	"POST /api/notifications/webhooks/{name}/test": "notifications.test",
	"POST /api/k8s/test":                           "k8s.test",
	"POST /api/k8s/clusters":                       "k8s.add",
	"DELETE /api/k8s/clusters/{name}":              "k8s.remove",
	"POST /api/hosts/discover":                     "hosts.discover",
	"POST /api/hosts/register":                     "hosts.register",
	"DELETE /api/hosts/registered/{name}":          "hosts.remove",
	"POST /api/me/tokens":                          "token.create",
	"DELETE /api/me/tokens/{id}":                   "token.revoke",
	"DELETE /api/tokens/{id}":                      "token.revoke",
	"PUT /api/v1/config/settings/{section}":        "config.put",
	"DELETE /api/v1/config/settings/{section}":     "config.delete",
	"PUT /api/v1/config/{kind}/{name}":             "config.put",
	"DELETE /api/v1/config/{kind}/{name}":          "config.delete",
	"POST /api/objects/{kind}":                     "config.put",
	"DELETE /api/objects/{kind}/{name}":            "config.delete",
}

// auditNote is filled in while a request runs: authed sets who, a handler
// may set a better action, target and detail.
type auditNote struct {
	user, auth             string
	action, target, detail string
}

type auditKey struct{}

func noteOf(r *http.Request) *auditNote {
	n, _ := r.Context().Value(auditKey{}).(*auditNote)
	return n
}

// auditAs sets the action (when not empty), target and detail of the
// request's audit entry. It does nothing for requests that aren't audited.
func auditAs(r *http.Request, action, target, detail string) {
	if n := noteOf(r); n != nil {
		if action != "" {
			n.action = action
		}
		if target != "" {
			n.target = target
		}
		if detail != "" {
			n.detail = detail
		}
	}
}

// auditRecorder keeps the status and, for errors, the start of the body.
type auditRecorder struct {
	http.ResponseWriter
	code int
	body bytes.Buffer
}

func (a *auditRecorder) WriteHeader(code int) {
	a.code = code
	a.ResponseWriter.WriteHeader(code)
}

func (a *auditRecorder) Write(b []byte) (int, error) {
	if a.code >= 400 && a.body.Len() < 512 {
		a.body.Write(b[:min(len(b), 512-a.body.Len())])
	}
	return a.ResponseWriter.Write(b)
}

// audited records a request that changes something, whatever its outcome.
func (s *Server) audited(pattern string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := &auditNote{}
		r = r.WithContext(context.WithValue(r.Context(), auditKey{}, n))
		rec := &auditRecorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		e := audit.Entry{User: n.user, Auth: n.auth, IP: s.clientIP(r), Action: n.action, Target: n.target, Detail: n.detail, Status: rec.code, OK: rec.code < 400}
		if e.Action == "" {
			e.Action = routeActions[pattern]
		}
		if e.Action == "" {
			e.Action = pattern
		}
		if e.Target == "" {
			e.Target = pathTarget(r)
		}
		if !e.OK {
			var er struct{ Error string }
			if json.Unmarshal(rec.body.Bytes(), &er) == nil && er.Error != "" {
				e.Detail = strings.TrimSpace(strings.TrimPrefix(e.Detail+"; "+er.Error, "; "))
			}
		}
		s.audit(e)
	})
}

func (s *Server) audit(e audit.Entry) {
	if err := s.Audit.Write(e); err != nil {
		s.Engine.AddEvent(engine.Event{Type: "system", Message: "audit log: " + err.Error()})
	}
}

// pathTarget is the request's path values: kind/name, a section, a name or an id.
func pathTarget(r *http.Request) string {
	var parts []string
	for _, k := range []string{"kind", "section", "name", "id"} {
		if v := r.PathValue(k); v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, "/")
}

// keyList is up to 5 keys and how many more.
func keyList(keys []string) string {
	if len(keys) <= 5 {
		return strings.Join(keys, ", ")
	}
	return fmt.Sprintf("%s (+%d more)", strings.Join(keys[:5], ", "), len(keys)-5)
}

// changedFields compares two objects' top-level fields.
func changedFields(before, after map[string]any) string {
	if before == nil {
		return "created"
	}
	var ch []string
	for k, v := range after {
		if b, ok := before[k]; !ok || fmt.Sprint(b) != fmt.Sprint(v) {
			ch = append(ch, k)
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			ch = append(ch, k)
		}
	}
	if len(ch) == 0 {
		return "unchanged"
	}
	sort.Strings(ch)
	return "changed: " + strings.Join(ch, ", ")
}

// auditLog serves GET /api/v1/audit (admins).
func (s *Server) auditLog(w http.ResponseWriter, r *http.Request, u *auth.User) {
	q := r.URL.Query()
	aq := audit.Query{User: q.Get("user"), Action: q.Get("action"), Text: q.Get("q"), Failed: q.Get("failed") == "1" || q.Get("failed") == "true"}
	for name, dst := range map[string]*time.Time{"since": &aq.Since, "until": &aq.Until} {
		if v := q.Get(name); v != "" {
			t, err := parseWhen(v, time.Now())
			if err != nil {
				httpErr(w, http.StatusBadRequest, name+": "+err.Error())
				return
			}
			*dst = t
		}
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			httpErr(w, http.StatusBadRequest, "limit must be a positive number")
			return
		}
		aq.Limit = n
	}
	out, err := s.Audit.Read(aq)
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if out == nil {
		out = []audit.Entry{}
	}
	writeJSON(w, out)
}

// parseWhen reads an RFC 3339 time or a duration back from now (24h, 7d).
func parseWhen(v string, now time.Time) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	if strings.HasSuffix(v, "d") {
		if n, err := strconv.Atoi(strings.TrimSuffix(v, "d")); err == nil && n >= 0 {
			return now.Add(-time.Duration(n) * 24 * time.Hour), nil
		}
	}
	if d, err := time.ParseDuration(v); err == nil && d >= 0 {
		return now.Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("give an RFC 3339 time or a duration such as 24h or 7d")
}

// asMap is v as a map of fields, or nil.
func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// orEmpty is m, or an empty map: a section that had no settings is
// "changed", not "created".
func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func dryRunNote(r *http.Request) string {
	if dryRun(r) {
		return " (dry run)"
	}
	return ""
}

// routeScope is the token scope a route needs.
func routeScope(pattern string) string {
	method, path, _ := strings.Cut(pattern, " ")
	switch {
	case method == "GET":
		return auth.ScopeRead
	case path == "/api/v1/results":
		return auth.ScopeResults
	case strings.HasPrefix(path, "/api/v1/config/"), strings.HasPrefix(path, "/api/objects"), path == "/api/config/reload",
		strings.HasPrefix(path, "/api/hosts/"), strings.HasPrefix(path, "/api/k8s/"):
		return auth.ScopeConfig
	case path == "/api/action", strings.HasPrefix(path, "/api/downtimes"), path == "/api/test", strings.HasPrefix(path, "/api/v1/ping-urls"):
		return auth.ScopeActions
	}
	return auth.ScopeAdmin
}
