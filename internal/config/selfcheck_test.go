package config

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestSelfCheckConfig(t *testing.T) {
	m := load(t, "hosts:\n  - { name: h, address: 10.0.0.1 }\n")
	if o := m.ObjByKey[SelfCheckKey]; o == nil || o.Internal != "self" || o.Kind != "service" {
		t.Fatalf("iann-health = %+v", o)
	}
	m = load(t, "server: { self_check: false }\nhosts:\n  - { name: h, address: 10.0.0.1 }\n")
	if m.ObjByKey[SelfCheckKey] != nil {
		t.Error("self_check: false")
	}
	m = load(t, "hosts:\n  - { name: iann-health, address: 10.0.0.1 }\n")
	if o := m.ObjByKey[SelfCheckKey]; o.Internal != "" || !strings.Contains(fmt.Sprint(m.Problems), "IANN's own health check") {
		t.Errorf("clash: %+v %v", o, m.Problems)
	}
}

func TestHeartbeatConfig(t *testing.T) {
	m := load(t, "server:\n  heartbeat: { url: https://hc-ping.example.com/abc }\nhosts:\n  - { name: h, address: 10.0.0.1 }\n")
	if m.Problems.HasErrors() || m.Cfg.Server.Heartbeat.Every.D() != time.Minute {
		t.Errorf("default every: %v %v", m.Problems, m.Cfg.Server.Heartbeat)
	}
	for cfg, want := range map[string]string{
		"{ every: 1m }":                          "heartbeat has no url",
		"{ url: https://x, url_env: X }":         "url or url_env, not both",
		"{ url: ftp://x }":                       "must start with http",
		"{ url: https://x, every: 1s }":          "too often",
		"{ url_env: IANN_TEST_UNSET_HEARTBEAT }": "IANN_TEST_UNSET_HEARTBEAT is not set",
	} {
		m := load(t, "server:\n  heartbeat: "+cfg+"\nhosts:\n  - { name: h, address: 10.0.0.1 }\n")
		if !strings.Contains(fmt.Sprint(m.Problems), want) {
			t.Errorf("%s: want %q in %v", cfg, want, m.Problems)
		}
	}
}

// The heartbeat example in docs.js must load.
func TestDocsHeartbeatExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "${code(`\nserver:\n  heartbeat:")
	if i < 0 {
		t.Fatal("heartbeat example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	ex := src[:strings.Index(src, "`)}")]
	t.Setenv("IANN_HEARTBEAT_URL", "https://hc-ping.example.com/x")
	m := load(t, ex+"hosts:\n  - { name: h, address: 10.0.0.1 }\n")
	if len(m.Problems) > 0 || m.Cfg.Server.Heartbeat.Every.D() != time.Minute {
		t.Errorf("problems %v, heartbeat %+v", m.Problems, m.Cfg.Server.Heartbeat)
	}
}

func TestDurationDays(t *testing.T) {
	var d struct {
		A Duration `yaml:"a"`
		B Duration `yaml:"b"`
	}
	if err := yaml.Unmarshal([]byte("a: 7d\nb: 1h30m\n"), &d); err != nil || d.A.D() != 7*24*time.Hour || d.B.D() != 90*time.Minute {
		t.Errorf("%v %v %v", d.A, d.B, err)
	}
	if err := yaml.Unmarshal([]byte("a: 1.5d\n"), &d); err == nil {
		t.Error("1.5d accepted")
	}
}
