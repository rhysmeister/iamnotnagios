package config

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// The Flapping example in docs.js must load and mean what it says.
func TestDocsFlappingExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "${code(`\ndefaults:\n  flap_threshold_high")
	if i < 0 {
		t.Fatal("flapping example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	ex := src[:strings.Index(src, "`)}")]
	ex += "hosts:\n  - { name: mq01, address: 10.0.3.1, check: none }\n  - { name: gw01, address: 10.0.3.2, check: ping-wan }\n"
	m := load(t, ex)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
	q, gw := m.ObjByKey["mq01/queue"], m.ObjByKey["gw01"]
	if q == nil || gw == nil {
		t.Fatalf("objects missing: %v", m.ObjByKey)
	}
	if q.FlapDetection || gw.FlapDetection {
		t.Errorf("flap_detection: false not applied: queue %v, gw01 %v", q.FlapDetection, gw.FlapDetection)
	}
	if q.FlapHigh != 25 || q.FlapLow != 10 {
		t.Errorf("thresholds = %g/%g", q.FlapHigh, q.FlapLow)
	}
}

func TestFlapDefaults(t *testing.T) {
	m := load(t, "hosts:\n  - { name: a, address: 10.0.0.1 }\n")
	o := m.ObjByKey["a"]
	if !o.FlapDetection || o.FlapHigh != 20 || o.FlapLow != 5 {
		t.Errorf("defaults: %v %g %g", o.FlapDetection, o.FlapHigh, o.FlapLow)
	}
	m = load(t, "defaults: { flap_threshold_high: 10, flap_threshold_low: 30 }\nhosts:\n  - { name: a, address: 10.0.0.1 }\n")
	if !m.Problems.HasErrors() || !strings.Contains(fmt.Sprint(m.Problems), "invalid flap thresholds") {
		t.Errorf("want invalid thresholds error, got %v", m.Problems)
	}
}
