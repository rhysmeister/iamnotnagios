package checks

import (
	"context"
	"testing"
	"time"

	"github.com/iann/iann/internal/status"
)

func TestDummyDelayAndProblems(t *testing.T) {
	start := time.Now()
	r := checkDummy(context.Background(), &Env{Args: map[string]string{"state": "WARNING", "delay": "50ms"}})
	if r.Status != status.Warning || time.Since(start) < 50*time.Millisecond {
		t.Errorf("delay: %+v after %v", r, time.Since(start))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if r := checkDummy(ctx, &Env{Args: map[string]string{"delay": "1m"}}); r.Status != status.Unknown {
		t.Errorf("cancelled: %+v", r)
	}
	for _, bad := range []map[string]string{{"delay": "2m"}, {"delay": "soon"}, {"state": "random", "problem_pct": "120"}} {
		if r := checkDummy(context.Background(), &Env{Args: bad}); r.Status != status.Unknown || r.ErrorKind == "" {
			t.Errorf("%v: %+v", bad, r)
		}
	}
	count := func(pct string) int {
		n := 0
		for i := 0; i < 2000; i++ {
			if checkDummy(context.Background(), &Env{Args: map[string]string{"state": "random", "problem_pct": pct}}).Status != status.OK {
				n++
			}
		}
		return n
	}
	if n := count("0"); n != 0 {
		t.Errorf("0%%: %d problems", n)
	}
	if n := count("100"); n != 2000 {
		t.Errorf("100%%: %d problems", n)
	}
	if n := count("10"); n < 120 || n > 290 {
		t.Errorf("10%%: %d of 2000 problems", n)
	}
}
