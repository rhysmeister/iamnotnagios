package web

import (
	"net/http"
	"time"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
)

// timeRange reads since and until (RFC 3339, or back from now: 24h, 7d),
// defaulting to the last def.
func timeRange(r *http.Request, def time.Duration) (from, to time.Time, err error) {
	now := time.Now()
	from, to = now.Add(-def), now
	if v := r.URL.Query().Get("since"); v != "" {
		if from, err = parseWhen(v, now); err != nil {
			return
		}
	}
	if v := r.URL.Query().Get("until"); v != "" {
		if to, err = parseWhen(v, now); err != nil {
			return
		}
	}
	if !to.After(from) {
		err = errString("until must be after since")
	}
	return
}

type errString string

func (e errString) Error() string { return string(e) }

// timeline is GET /api/timeline?key=…&since=7d: an object's HARD states over
// a range, as segments, from the history.
func (s *Server) timeline(w http.ResponseWriter, r *http.Request, u *auth.User) {
	key := r.URL.Query().Get("key")
	if !s.visibleKey(u, key) {
		httpErr(w, http.StatusNotFound, "no such object")
		return
	}
	from, to, err := timeRange(r, 24*time.Hour)
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	segs := s.Engine.Timelines([]string{key}, from, to)[key]
	if segs == nil {
		segs = []engine.Segment{}
	}
	if to.After(time.Now()) {
		to = time.Now()
	}
	writeJSON(w, map[string]any{"key": key, "from": from, "to": to, "segments": segs})
}
