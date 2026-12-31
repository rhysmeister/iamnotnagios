package web

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/status"
)

func TestEventLogAPI(t *testing.T) {
	a := newAPIEnv(t)
	e := a.s.Engine
	old := time.Now().Add(-10 * 24 * time.Hour)
	e.AddEvent(engine.Event{Time: old, Type: "state", Key: "web01", To: status.Critical, StateType: "HARD", Output: "ten days ago"})
	for i := 0; i < 7; i++ {
		e.AddEvent(engine.Event{Type: "state", Key: "web01", From: status.OK, To: status.Warning, StateType: "HARD", Output: fmt.Sprintf("warn %d", i)})
	}
	e.AddEvent(engine.Event{Type: "state", Key: "web01", From: status.Warning, To: status.OK, StateType: "HARD", Output: "recovered"})
	e.AddEvent(engine.Event{Type: "ack", Key: "web01", User: "root", Message: "needle in a haystack"})
	e.AddEvent(engine.Event{Type: "system", Message: "secret admin stuff"})

	get := func(tok, q string) []any {
		c, r := a.call(tok, "GET", "/api/events?"+q, nil)
		if c != 200 {
			t.Fatalf("%s: %d %v", q, c, r)
		}
		return r["list"].([]any)
	}
	if n := len(get(a.admin, "type=ack")); n != 1 {
		t.Errorf("type: %d", n)
	}
	if n := len(get(a.admin, "problems=1")); n != 8 {
		t.Errorf("problems: %d", n)
	}
	if n := len(get(a.admin, "problems=1&since=24h")); n != 7 {
		t.Errorf("problems since 24h: %d", n)
	}
	if l := get(a.admin, "q=HAYSTACK"); len(l) != 1 || l[0].(map[string]any)["type"] != "ack" {
		t.Errorf("text: %v", l)
	}
	// Paging, oldest first within a page.
	p1 := get(a.admin, "key=web01&type=state&limit=3")
	if len(p1) != 3 || p1[2].(map[string]any)["output"] != "recovered" {
		t.Fatalf("page 1: %v", p1)
	}
	first := int64(p1[0].(map[string]any)["id"].(float64))
	p2 := get(a.admin, fmt.Sprintf("key=web01&type=state&limit=3&before=%d", first))
	if len(p2) != 3 || int64(p2[2].(map[string]any)["id"].(float64)) >= first {
		t.Errorf("page 2: %v", p2)
	}
	all := get(a.admin, "key=web01&type=state&limit=100")
	if len(all) != 9 || all[0].(map[string]any)["output"] != "ten days ago" {
		t.Errorf("whole history: %d %v", len(all), all[0])
	}
	// Roles still apply.
	for _, ev := range get(a.viewer, "limit=1000") {
		if ty := ev.(map[string]any)["type"]; ty == "system" || ty == "config" {
			t.Errorf("viewer sees a %s event", ty)
		}
	}
	if c, _ := a.call(a.admin, "GET", "/api/events?since=last-week", nil); c != 400 {
		t.Errorf("bad since: %d", c)
	}

	// The docs: the curl query works, and the retention example loads.
	b, err := os.ReadFile("static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	sec := string(b)
	sec = sec[strings.Index(sec, "id: 'history'"):]
	m := regexp.MustCompile(`"https://iann\.example\.com(/api/v1/events\?[^"]+)"`).FindStringSubmatch(sec)
	if m == nil {
		t.Fatal("events example not found")
	}
	if c, r := a.call(a.admin, "GET", m[1], nil); c != 200 || len(r["list"].([]any)) != 7 {
		t.Errorf("docs example %s: %d %v", m[1], c, r)
	}
	i := strings.Index(sec, "${code(`\nserver:\n  history_retention:")
	if i < 0 {
		t.Fatal("retention example not found")
	}
	ex := sec[i+len("${code(`\n"):]
	ex = ex[:strings.Index(ex, "`)}")]
	dir := t.TempDir()
	p := dir + "/iann.yaml"
	os.WriteFile(p, []byte(ex+"hosts:\n  - { name: h, address: 10.0.0.1 }\n"), 0o644)
	cfg, files, probs := config.Load(p)
	md := config.Resolve(cfg, files)
	if len(probs)+len(md.Problems) > 0 || md.Cfg.Server.HistoryRetention.D() != 400*24*time.Hour {
		t.Errorf("retention example: %v %v %v", probs, md.Problems, md.Cfg.Server.HistoryRetention)
	}
}

func TestTimelineAPI(t *testing.T) {
	a := newAPIEnv(t)
	e := a.s.Engine
	e.AddEvent(engine.Event{Time: time.Now().Add(-2 * time.Hour), Type: "state", StateType: "HARD", Key: config.SelfCheckKey, From: status.OK, To: status.Critical})
	e.AddEvent(engine.Event{Time: time.Now().Add(-time.Hour), Type: "state", StateType: "HARD", Key: config.SelfCheckKey, From: status.Critical, To: status.OK})
	c, r := a.call(a.viewer, "GET", "/api/timeline?key="+config.SelfCheckKey+"&since=7d", nil)
	if c != 200 {
		t.Fatalf("%d %v", c, r)
	}
	segs := r["segments"].([]any)
	if len(segs) != 3 || segs[1].(map[string]any)["status"] != "CRITICAL" {
		t.Errorf("segments: %v", segs)
	}
	if c, _ := a.call(a.viewer, "GET", "/api/timeline?key=nope", nil); c != 404 {
		t.Errorf("unknown key: %d", c)
	}
	if c, _ := a.call(a.viewer, "GET", "/api/timeline?key="+config.SelfCheckKey+"&since=1h&until=2h", nil); c != 400 {
		t.Errorf("until before since: %d", c)
	}
}

// The snapshot leaves out each check's recent results; GET /api/state has them.
func TestSnapshotWithoutHistory(t *testing.T) {
	a := newAPIEnvWith(t, reportConfig)
	for i := 0; i < 5; i++ {
		a.s.Engine.Submit("web01/http", status.Result{Status: status.OK, Output: "fine"})
	}
	_, snap := a.call(a.admin, "GET", "/api/snapshot", nil)
	for _, x := range snap["states"].([]any) {
		if h, ok := x.(map[string]any)["history"]; ok {
			t.Fatalf("snapshot has history: %v", h)
		}
	}
	c, st := a.call(a.admin, "GET", "/api/state?key=web01/http", nil)
	if c != 200 || len(st["history"].([]any)) != 5 {
		t.Errorf("state: %d %v", c, st["history"])
	}
	if c, _ := a.call(a.admin, "GET", "/api/state?key=nope", nil); c != 404 {
		t.Errorf("unknown: %d", c)
	}
}
