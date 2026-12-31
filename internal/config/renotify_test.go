package config

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRenotifyConfig(t *testing.T) {
	m := load(t, `
notifications:
  default_renotify: 1h
  subscriptions:
    - { name: a, to: [a@example.com] }
    - { name: b, to: [b@example.com], renotify: 15m }
    - { name: c, to: [c@example.com], renotify: 0s }
hosts:
  - { name: h, address: 10.0.0.1 }
`)
	got := map[string]time.Duration{}
	for _, s := range m.Cfg.Notifications.Subscriptions {
		got[s.Name] = s.Renotify.D()
	}
	if got["a"] != time.Hour || got["b"] != 15*time.Minute || got["c"] != 0 {
		t.Errorf("renotify = %v", got)
	}
	m = load(t, "notifications:\n  subscriptions:\n    - { name: a, to: [a@example.com], renotify: 10s }\nhosts:\n  - { name: h, address: 10.0.0.1 }\n")
	if !strings.Contains(fmt.Sprint(m.Problems), "renotify 10s is too short") {
		t.Errorf("want too short error: %v", m.Problems)
	}
}

// The Notifications example in docs.js must load, with its repeat.
func TestDocsNotificationsExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "${code(`\nnotifications:\n  default_rollup: 5m")
	if i < 0 {
		t.Fatal("notifications example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	ex := src[:strings.Index(src, "`)}")]
	ex += "environments: [{ name: prod }]\nhost_groups: [{ name: databases }]\nhosts:\n  - { name: h, address: 10.0.0.1, environment: prod }\n"
	m := load(t, ex)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
	got := map[string]time.Duration{}
	for _, s := range m.Cfg.Notifications.Subscriptions {
		got[s.Name] = s.Renotify.D()
	}
	if got["prod-oncall"] != 30*time.Minute || got["db-team"] != 0 {
		t.Errorf("renotify = %v", got)
	}
}

// The ACK example in docs.js must load.
func TestDocsAckExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "${code(`\nnotifications:\n  subscriptions:\n    - name: oncall-channel")
	if i < 0 {
		t.Fatal("ACK example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	ex := src[:strings.Index(src, "`)}")]
	ex = strings.Replace(ex, "notifications:\n", "notifications:\n  webhooks:\n    - { name: ops-slack, type: slack, url: https://hooks.example.com/x }\n", 1)
	ex += "hosts:\n  - { name: h, address: 10.0.0.1 }\n"
	m := load(t, ex)
	if m.Problems.HasErrors() {
		t.Fatalf("problems: %v", m.Problems)
	}
}
