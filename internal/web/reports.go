package web

import (
	"encoding/csv"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
)

// availabilityRow is one line of an availability report.
type availabilityRow struct {
	Name    string  `json:"name"`
	Kind    string  `json:"kind,omitempty"` // by=object: host or service
	Env     string  `json:"environment,omitempty"`
	Objects int     `json:"objects"`
	Avail   float64 `json:"availability"` // OK, as a percentage of the counted time
	OKPct   float64 `json:"ok_pct"`
	WarnPct float64 `json:"warning_pct"`
	CritPct float64 `json:"critical_pct"`
	UnkPct  float64 `json:"unknown_pct"`
	engine.Availability
}

var reportGroupings = map[string]bool{"object": true, "host_group": true, "service_group": true, "environment": true}

// availability is GET /api/v1/reports/availability: the share of time each
// object or group spent in each HARD state over a range, with downtime and
// time without results apart. ?format=csv for a spreadsheet.
func (s *Server) availability(w http.ResponseWriter, r *http.Request, u *auth.User) {
	m := s.Engine.Model()
	if m == nil {
		httpErr(w, http.StatusServiceUnavailable, "no configuration loaded")
		return
	}
	q := r.URL.Query()
	by, kind := q.Get("by"), q.Get("kind")
	if by == "" {
		by = "object"
	}
	if !reportGroupings[by] {
		httpErr(w, http.StatusBadRequest, "by: object, host_group, service_group or environment")
		return
	}
	if kind != "" && kind != "host" && kind != "service" {
		httpErr(w, http.StatusBadRequest, "kind: host or service")
		return
	}
	from, to, err := timeRange(r, 30*24*time.Hour)
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if to.After(time.Now()) {
		to = time.Now()
	}
	var objs []*config.Object
	for _, o := range m.Objects {
		if o.Internal != "" || !u.CanSeeEnv(o.Environment) || kind != "" && o.Kind != kind {
			continue
		}
		if env := q.Get("environment"); env != "" && o.Environment != env {
			continue
		}
		objs = append(objs, o)
	}
	keys := make([]string, len(objs))
	for i, o := range objs {
		keys[i] = o.Key
	}
	tl := s.Engine.Timelines(keys, from, to)

	rows := map[string]*availabilityRow{}
	add := func(name string, o *config.Object) {
		row := rows[name]
		if row == nil {
			row = &availabilityRow{Name: name}
			if by == "object" {
				row.Kind, row.Env = o.Kind, o.Environment
			}
			rows[name] = row
		}
		var a engine.Availability
		a.Add(tl[o.Key])
		row.Availability.Merge(a)
		row.Objects++
	}
	hostGroups := map[string][]string{} // host → its host groups
	for _, g := range m.HostGroups {
		for _, h := range g.Members {
			hostGroups[h] = append(hostGroups[h], g.Name)
		}
	}
	svcGroups := map[string][]string{} // object key → its service groups
	for _, g := range m.ServiceGroups {
		for _, k := range g.Members {
			svcGroups[k] = append(svcGroups[k], g.Name)
		}
	}
	for _, o := range objs {
		switch by {
		case "object":
			add(o.Key, o)
		case "environment":
			add(o.Environment, o)
		case "host_group": // a host group covers its hosts and their services
			h := o.Host
			if o.Kind == "host" {
				h = o.Key
			}
			for _, g := range hostGroups[h] {
				add(g, o)
			}
		case "service_group":
			for _, g := range svcGroups[o.Key] {
				add(g, o)
			}
		}
	}
	out := make([]*availabilityRow, 0, len(rows))
	round := func(v float64) float64 { return math.Round(v*1000) / 1000 }
	for _, row := range rows {
		a := row.Availability
		row.OKPct, row.WarnPct, row.CritPct, row.UnkPct = round(a.Pct(a.OK)), round(a.Pct(a.Warning)), round(a.Pct(a.Critical)), round(a.Pct(a.Unknown))
		row.Avail = row.OKPct
		row.OK, row.Warning, row.Critical, row.Unknown, row.Downtime, row.NoData = math.Round(a.OK), math.Round(a.Warning), math.Round(a.Critical), math.Round(a.Unknown), math.Round(a.Downtime), math.Round(a.NoData)
		out = append(out, row)
	}
	// Worst first; then by name.
	sort.Slice(out, func(i, j int) bool {
		ci, cj := out[i].Counted() > 0, out[j].Counted() > 0
		if ci != cj {
			return ci
		}
		if out[i].Avail != out[j].Avail {
			return out[i].Avail < out[j].Avail
		}
		return out[i].Name < out[j].Name
	})
	if q.Get("format") == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="iann-availability-%s-%s.csv"`, from.Format("20060102"), to.Format("20060102")))
		cw := csv.NewWriter(w)
		cw.Write([]string{by, "kind", "environment", "objects", "availability_pct", "ok_pct", "warning_pct", "critical_pct", "unknown_pct", "ok_s", "warning_s", "critical_s", "unknown_s", "downtime_s", "no_data_s"})
		f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
		for _, row := range out {
			cw.Write([]string{row.Name, row.Kind, row.Env, strconv.Itoa(row.Objects), f(row.Avail), f(row.OKPct), f(row.WarnPct), f(row.CritPct), f(row.UnkPct),
				f(row.OK), f(row.Warning), f(row.Critical), f(row.Unknown), f(row.Downtime), f(row.NoData)})
		}
		cw.Flush()
		return
	}
	writeJSON(w, map[string]any{"from": from, "to": to, "by": by, "rows": out})
}
