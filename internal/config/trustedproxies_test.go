package config

import (
	"strings"
	"testing"
)

func TestTrustedProxies(t *testing.T) {
	m := load(t, "server: { trusted_proxies: [10.0.0.0/8, 192.168.1.5, \"::1\", 10.1.2.3/8] }\n")
	if hasError(m, "trusted proxy") {
		t.Fatalf("valid entries refused: %v", m.Problems)
	}
	var got []string
	for _, n := range m.Cfg.Server.TrustedNets {
		got = append(got, n.String())
	}
	if strings.Join(got, " ") != "10.0.0.0/8 192.168.1.5/32 ::1/128 10.0.0.0/8" {
		t.Errorf("nets: %v", got)
	}
	m = load(t, "server: { trusted_proxies: [proxy.example.com] }\n")
	if !hasError(m, `invalid trusted proxy "proxy.example.com"`) {
		t.Errorf("hostname accepted: %v", m.Problems)
	}
}
