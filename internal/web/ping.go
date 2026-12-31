package web

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/iann/iann/internal/audit"
	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/ping"
	"github.com/iann/iann/internal/status"
)

// pingResult is GET or POST /api/v1/ping/{secret}[/{status}]: OK, or
// "fail" (CRITICAL), or 0-3 or a state name. A POST body (up to 10 KiB)
// is the output. No login: the secret is the credential.
func (s *Server) pingResult(w http.ResponseWriter, r *http.Request) {
	st := status.OK
	if v := r.PathValue("status"); v != "" {
		var err error
		if strings.EqualFold(v, "fail") {
			st = status.Critical
		} else if st, err = statusName(v); err != nil {
			httpErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	e := audit.Entry{Auth: "ping", IP: s.clientIP(r), Action: "results.ping", Status: http.StatusOK}
	if s.Pings == nil {
		httpErr(w, http.StatusNotFound, "unknown ping URL")
		return
	}
	u, ok := s.Pings.Lookup(r.PathValue("secret"))
	if !ok {
		e.Status, e.Detail = http.StatusNotFound, "unknown ping URL"
		s.audit(e)
		httpErr(w, http.StatusNotFound, "unknown ping URL")
		return
	}
	e.Target = u.Key
	out := "ping received"
	if r.Method == http.MethodPost {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 10<<10))
		if t := strings.TrimSpace(string(b)); t != "" {
			out = t
		}
	}
	short, long, perf := status.ParsePluginOutput(out)
	if err := s.Engine.Submit(u.Key, status.Result{Status: st, Output: short, LongOutput: long, Perfdata: perf, RanOn: "ping URL " + u.ID}); err != nil {
		e.Status, e.Detail = http.StatusConflict, err.Error()
		s.audit(e)
		httpErr(w, http.StatusConflict, err.Error())
		return
	}
	e.OK, e.Detail = true, st.String()
	s.audit(e)
	writeJSON(w, map[string]any{"ok": true, "key": u.Key, "status": st.String()})
}

// pingURLs lists the ping URLs of ?key= (or all), without their secrets.
func (s *Server) pingURLs(w http.ResponseWriter, r *http.Request, u *auth.User) {
	key := r.URL.Query().Get("key")
	if key != "" && !s.visibleKey(u, key) {
		httpErr(w, http.StatusNotFound, "unknown service")
		return
	}
	out := []ping.URL{}
	if s.Pings != nil {
		for _, p := range s.Pings.For(key) {
			if s.visibleKey(u, p.Key) {
				out = append(out, p)
			}
		}
	}
	writeJSON(w, out)
}

// createPingURL makes (or replaces) the ping URL of a passive service and
// returns it once.
func (s *Server) createPingURL(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var req struct {
		Key string `json:"key"`
	}
	if err := readJSON(r, &req); err != nil || req.Key == "" {
		httpErr(w, http.StatusBadRequest, "give the key of a passive service")
		return
	}
	m := s.Engine.Model()
	if !s.visibleKey(u, req.Key) {
		httpErr(w, http.StatusNotFound, "unknown service "+req.Key)
		return
	}
	if o := m.ObjByKey[req.Key]; !o.Passive || o.Cluster != "" {
		httpErr(w, http.StatusConflict, fmt.Sprintf("%s is not passive: IANN runs it itself, so it takes no results", req.Key))
		return
	}
	if s.Pings == nil {
		httpErr(w, http.StatusInternalServerError, "ping URLs are not available")
		return
	}
	secret, p, err := s.Pings.Create(req.Key, u.Username)
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	auditAs(r, "", req.Key, "ping URL "+p.ID)
	path := "/api/v1/ping/" + secret
	writeJSON(w, map[string]any{"url": s.baseURL(r) + path, "path": path, "info": p})
}

func (s *Server) removePingURL(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id := r.PathValue("id")
	var key string
	if s.Pings != nil {
		for _, p := range s.Pings.For("") {
			if p.ID == id && s.visibleKey(u, p.Key) {
				key = p.Key
			}
		}
	}
	if key == "" {
		httpErr(w, http.StatusNotFound, ping.ErrNotFound.Error())
		return
	}
	if _, err := s.Pings.Remove(id); err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, ping.ErrNotFound) {
			code = http.StatusNotFound
		}
		httpErr(w, code, err.Error())
		return
	}
	auditAs(r, "", key, "ping URL "+id)
	writeJSON(w, map[string]bool{"ok": true})
}

// baseURL is server.base_url, or the address the request came to.
func (s *Server) baseURL(r *http.Request) string {
	if m := s.Engine.Model(); m != nil && m.Cfg.Server.BaseURL != "" {
		return strings.TrimRight(m.Cfg.Server.BaseURL, "/")
	}
	scheme := "http"
	if r.TLS != nil || s.Secure {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
