package engine

import (
	"github.com/iann/iann/internal/status"
)

// Availability is the time, in seconds, spent in each HARD state over a
// range. Time in downtime and time without results are counted apart and
// left out of the percentages.
type Availability struct {
	OK       float64 `json:"ok"`
	Warning  float64 `json:"warning"`
	Critical float64 `json:"critical"`
	Unknown  float64 `json:"unknown"`
	Downtime float64 `json:"downtime"`
	NoData   float64 `json:"no_data"`
}

// Add counts a timeline.
func (a *Availability) Add(segs []Segment) {
	for _, s := range segs {
		d := s.To.Sub(s.From).Seconds()
		switch {
		case s.Downtime:
			a.Downtime += d
		case s.Status == status.OK:
			a.OK += d
		case s.Status == status.Warning:
			a.Warning += d
		case s.Status == status.Critical:
			a.Critical += d
		case s.Status == status.Unknown:
			a.Unknown += d
		default:
			a.NoData += d
		}
	}
}

// Merge adds another object's (or group's) time.
func (a *Availability) Merge(b Availability) {
	a.OK += b.OK
	a.Warning += b.Warning
	a.Critical += b.Critical
	a.Unknown += b.Unknown
	a.Downtime += b.Downtime
	a.NoData += b.NoData
}

// Counted is the time the percentages are of: with a result, out of downtime.
func (a Availability) Counted() float64 { return a.OK + a.Warning + a.Critical + a.Unknown }

// Pct is v as a percentage of the counted time (0 when there is none).
func (a Availability) Pct(v float64) float64 {
	if c := a.Counted(); c > 0 {
		return v / c * 100
	}
	return 0
}
