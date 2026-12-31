package web

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/downtime"
	"github.com/iann/iann/internal/engine"
)

// listDowntimes returns the downtimes in effect and to come, limited to the
// objects the user may see.
func (s *Server) listDowntimes(w http.ResponseWriter, r *http.Request, u *auth.User) {
	out := []engine.DowntimeInfo{}
	for _, d := range s.Engine.ListDowntimes(time.Now()) {
		var keys []string
		for _, k := range d.Keys {
			if s.visibleTarget(u, k) {
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 && len(d.Keys) > 0 {
			continue
		}
		if d.Source == "config" {
			d.Objects = len(keys)
		}
		d.Keys = keys
		out = append(out, d)
	}
	writeJSON(w, out)
}

// visibleTarget reports whether the user may see a downtime's target: a
// host or service, or a host without a host check of its own.
func (s *Server) visibleTarget(u *auth.User, key string) bool {
	if s.visibleKey(u, key) {
		return true
	}
	m := s.Engine.Model()
	if m == nil {
		return false
	}
	h := m.Hosts[key]
	return h != nil && u.CanSeeEnv(h.Environment)
}

func (s *Server) addDowntime(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var req struct {
		Keys            []string `json:"keys"`
		Start           string   `json:"start"`    // default now
		End             string   `json:"end"`      // or duration
		Duration        string   `json:"duration"` // "2h"
		Comment         string   `json:"comment"`
		IncludeServices *bool    `json:"include_services"` // default true
	}
	if err := readJSON(r, &req); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	for _, k := range req.Keys {
		if !s.visibleTarget(u, k) {
			httpErr(w, http.StatusNotFound, "unknown host or service "+strconv.Quote(k))
			return
		}
	}
	en := downtime.Entry{Keys: req.Keys, Comment: req.Comment, Author: u.Username, IncludeServices: req.IncludeServices == nil || *req.IncludeServices}
	var err error
	if req.Start != "" {
		if en.Start, err = config.ParseLocalTime(req.Start, time.Local); err != nil {
			httpErr(w, http.StatusBadRequest, "start: "+err.Error())
			return
		}
	} else {
		en.Start = time.Now()
	}
	switch {
	case req.End != "" && req.Duration != "":
		httpErr(w, http.StatusBadRequest, "give end or duration, not both")
		return
	case req.End != "":
		if en.End, err = config.ParseLocalTime(req.End, time.Local); err != nil {
			httpErr(w, http.StatusBadRequest, "end: "+err.Error())
			return
		}
	case req.Duration != "":
		d, err := downtime.ParseFor(req.Duration)
		if err != nil {
			httpErr(w, http.StatusBadRequest, err.Error())
			return
		}
		en.End = en.Start.Add(d)
	default:
		httpErr(w, http.StatusBadRequest, "give an end or a duration")
		return
	}
	en, err = s.Engine.AddDowntime(en)
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	auditAs(r, "", keyList(en.Keys), fmt.Sprintf("%s → %s %s", en.Start.Format(time.RFC3339), en.End.Format(time.RFC3339), en.Comment))
	writeJSON(w, en)
}

func (s *Server) removeDowntime(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id := r.PathValue("id")
	if strings.HasPrefix(id, "config:") {
		httpErr(w, http.StatusBadRequest, "this downtime is in the configuration: delete it there (or with the configuration API)")
		return
	}
	for _, d := range s.Engine.ListDowntimes(time.Now()) {
		if d.ID != id {
			continue
		}
		for _, k := range d.Keys {
			if !s.visibleTarget(u, k) {
				httpErr(w, http.StatusForbidden, "this downtime covers objects you can't see")
				return
			}
		}
	}
	en, err := s.Engine.RemoveDowntime(id, u.Username)
	if err != nil {
		httpErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, en)
}
