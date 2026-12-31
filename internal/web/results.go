package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/status"
)

// resultReq is one submitted result.
type resultReq struct {
	Key     string          `json:"key"`     // "host/service", or give host and service
	Host    string          `json:"host"`    //
	Service string          `json:"service"` //
	Status  json.RawMessage `json:"status"`  // 0-3, or "OK", "WARNING", "CRITICAL", "UNKNOWN"
	Output  string          `json:"output"`  // plugin output: "text | perfdata", more lines are long output
}

func (q resultReq) key() string {
	if q.Key != "" {
		return q.Key
	}
	if q.Host == "" {
		return q.Service // a service without a host
	}
	return q.Host + "/" + q.Service
}

// parseStatus reads 0-3 or a state name.
func parseStatus(raw json.RawMessage) (status.Status, error) {
	var n int
	if json.Unmarshal(raw, &n) == nil {
		if n >= 0 && n <= 3 {
			return status.Status(n), nil
		}
		return 0, fmt.Errorf("status %d: use 0 (OK), 1 (WARNING), 2 (CRITICAL) or 3 (UNKNOWN)", n)
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return statusName(s)
	}
	return 0, errors.New("status is missing: give 0-3 or OK, WARNING, CRITICAL, UNKNOWN")
}

func statusName(s string) (status.Status, error) {
	if n, err := strconv.Atoi(s); err == nil && n >= 0 && n <= 3 {
		return status.Status(n), nil
	}
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "OK", "UP":
		return status.OK, nil
	case "WARNING", "WARN":
		return status.Warning, nil
	case "CRITICAL", "CRIT", "DOWN":
		return status.Critical, nil
	case "UNKNOWN":
		return status.Unknown, nil
	}
	return 0, fmt.Errorf("status %q: use 0-3 or OK, WARNING, CRITICAL, UNKNOWN", s)
}

type resultOut struct {
	Key    string `json:"key"`
	Status string `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

// submitResults is POST /api/v1/results: one result, a list, or
// {"results": [...]}. Only passive services take results.
func (s *Server) submitResults(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var body bytes.Buffer
	if _, err := body.ReadFrom(r.Body); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	b := bytes.TrimSpace(body.Bytes())
	var reqs []resultReq
	single := false
	switch {
	case len(b) > 0 && b[0] == '[':
		if err := json.Unmarshal(b, &reqs); err != nil {
			httpErr(w, http.StatusBadRequest, "bad JSON: "+err.Error())
			return
		}
	default:
		var wrap struct {
			Results []resultReq `json:"results"`
			resultReq
		}
		if err := json.Unmarshal(b, &wrap); err != nil {
			httpErr(w, http.StatusBadRequest, "bad JSON: "+err.Error())
			return
		}
		if wrap.Results != nil {
			reqs = wrap.Results
		} else {
			reqs, single = []resultReq{wrap.resultReq}, true
		}
	}
	if len(reqs) == 0 || len(reqs) > 1000 {
		httpErr(w, http.StatusBadRequest, "send 1 to 1000 results")
		return
	}
	via := u.Username
	if t, ok := viaToken(r); ok {
		via += " (token " + t.Name + ")"
	}
	var out []resultOut
	var keys []string
	accepted, code := 0, http.StatusOK
	m := s.Engine.Model()
	for _, q := range reqs {
		k := q.key()
		res := resultOut{Key: k}
		st, err := parseStatus(q.Status)
		switch {
		case k == "" || k == "/":
			err, code = errors.New("say which service: key, or host and service"), http.StatusBadRequest
		case err != nil:
			code = http.StatusBadRequest
		case m == nil || m.ObjByKey[k] == nil || !u.CanSeeEnv(m.ObjByKey[k].Environment):
			err, code = fmt.Errorf("unknown service %q", k), http.StatusNotFound
		default:
			short, long, perf := status.ParsePluginOutput(q.Output)
			if short == "" {
				short = "(no output)"
			}
			err = s.Engine.Submit(k, status.Result{Status: st, Output: short, LongOutput: long, Perfdata: perf, RanOn: "submitted by " + via})
			if errors.Is(err, engine.ErrNotPassive) {
				code = http.StatusConflict
			}
		}
		if err != nil {
			res.Error = err.Error()
		} else {
			res.Status = st.String()
			accepted++
			keys = append(keys, k)
		}
		out = append(out, res)
	}
	auditAs(r, "", keyList(keys), fmt.Sprintf("%d of %d accepted", accepted, len(reqs)))
	if single && accepted == 0 {
		httpErr(w, code, out[0].Error)
		return
	}
	if accepted == 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"accepted": 0, "results": out, "error": "no result was accepted"})
		return
	}
	writeJSON(w, map[string]any{"accepted": accepted, "results": out})
}
