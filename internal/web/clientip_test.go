package web

import (
	"net/http/httptest"
	"testing"
)

// clientIP honours X-Forwarded-For only from server.trusted_proxies, and
// reads it right to left so a client cannot put a forged address first.
func TestClientIP(t *testing.T) {
	a := newAPIEnvWith(t, `
server: { trusted_proxies: [10.0.0.0/8, 192.168.1.5] }
hosts:
  - { name: web01, address: 127.0.0.1, check: none }
`)
	for _, c := range []struct {
		peer, xff, want string
	}{
		{"203.0.113.9:4000", "", "203.0.113.9"},                        // direct, no header
		{"203.0.113.9:4000", "1.2.3.4", "203.0.113.9"},                 // header from an untrusted peer is ignored
		{"10.1.2.3:4000", "198.51.100.7", "198.51.100.7"},              // one trusted proxy
		{"10.1.2.3:4000", "", "10.1.2.3"},                              // trusted proxy, no header
		{"10.1.2.3:4000", "6.6.6.6, 198.51.100.7", "198.51.100.7"},     // forged first entry is skipped
		{"10.1.2.3:4000", "198.51.100.7, 192.168.1.5", "198.51.100.7"}, // two proxies in a chain
		{"10.1.2.3:4000", "10.9.9.9", "10.9.9.9"},                      // only proxies: the furthest one
		{"10.1.2.3:4000", "garbage", "10.1.2.3"},                       // a garbled header is not believed
		{"[::ffff:10.1.2.3]:4000", "198.51.100.7", "198.51.100.7"},     // IPv4-mapped IPv6 peer
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := a.s.clientIP(r); got != c.want {
			t.Errorf("peer %s, X-Forwarded-For %q: got %s, want %s", c.peer, c.xff, got, c.want)
		}
	}

	// Without trusted_proxies the header is never read.
	b := newAPIEnv(t)
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.1.2.3:4000"
	r.Header.Set("X-Forwarded-For", "198.51.100.7")
	if got := b.s.clientIP(r); got != "10.1.2.3" {
		t.Errorf("no trusted proxies: got %s", got)
	}
}
