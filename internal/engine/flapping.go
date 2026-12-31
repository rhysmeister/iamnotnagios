package engine

import "github.com/iann/iann/internal/status"

// Flap detection, as in Nagios: of an object's last flapWindow results, how
// many changed state, with recent changes weighing more (0.8 for the oldest
// to 1.2 for the newest). Above the object's high threshold it starts
// flapping, below the low threshold it stops.
const (
	flapWindow     = 21
	flapMinResults = 10 // too few results say nothing
)

// flapPercent returns the weighted share of state changes, 0 to 100.
func flapPercent(h []Point) float64 {
	var ss []status.Status
	for _, p := range h {
		if p.S != status.Pending {
			ss = append(ss, p.S)
		}
	}
	if len(ss) > flapWindow {
		ss = ss[len(ss)-flapWindow:]
	}
	if len(ss) < flapMinResults {
		return 0
	}
	n := len(ss) - 1 // possible changes
	var sum float64
	for i := 1; i < len(ss); i++ {
		if ss[i] != ss[i-1] {
			sum += 0.8 + 0.4*float64(i-1)/float64(max(n-1, 1))
		}
	}
	return sum / float64(n) * 100
}

// updateFlapping recomputes an object's flap state after a result and
// reports whether it started or stopped flapping.
func updateFlapping(st *State, detect bool, high, low float64) (started, stopped bool) {
	was := st.Flapping
	st.FlapPercent = flapPercent(st.History)
	switch {
	case !detect:
		st.Flapping = false
	case !was && st.FlapPercent >= high:
		st.Flapping = true
	case was && st.FlapPercent < low:
		st.Flapping = false
	}
	return !was && st.Flapping, was && !st.Flapping
}
