package config

import (
	"os"
	"strings"
	"testing"
)

func TestVia(t *testing.T) {
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:2375") // IANN's own Docker: not the via host's
	m := load(t, `
ssh: { user: iann }
hosts:
  - { name: db01, address: 10.1.0.5, ssh: { via: bastion } }        # defined further down
  - { name: deep, address: 10.2.0.9, ssh: { via: db01, user: ops } }
  - { name: lit, address: 10.3.0.1, ssh: { via: "jump@gw.example.com:2222" } }
  - { name: lit6, address: 10.3.0.2, ssh: { via: "[2001:db8::1]:22" } }
  - { name: app, docker: { container: app, via: bastion } }
  - { name: app2, docker: { container: app2, via: bastion, socket: "tcp://127.0.0.1:2375" } }
  - { name: pod, kubectl: { pod: web-0, via: bastion } }
  - { name: bastion, address: 192.0.2.10, ssh: { port: 2200 } }
`)
	for _, p := range m.Problems {
		if p.Severity == "error" {
			t.Fatalf("problem: %+v", p)
		}
	}
	conn := func(h string) string { return m.HostConn[h].String() }
	for h, want := range map[string]string{
		"db01":    "ssh://iann@10.1.0.5:22 via iann@192.0.2.10:2200",
		"deep":    "ssh://ops@10.2.0.9:22 via iann@10.1.0.5:22 via iann@192.0.2.10:2200",
		"lit":     "ssh://iann@10.3.0.1:22 via jump@gw.example.com:2222",
		"lit6":    "ssh://iann@10.3.0.2:22 via iann@[2001:db8::1]:22",
		"app":     "docker://app via ssh://iann@192.0.2.10:2200",
		"pod":     "kubectl://default/web-0 via ssh://iann@192.0.2.10:2200",
		"bastion": "ssh://iann@192.0.2.10:2200",
	} {
		if got := conn(h); got != want {
			t.Errorf("%s: %s, want %s", h, got, want)
		}
	}
	// The jump host is the same target as the host's own connection.
	if m.HostSSH["db01"].Via != m.HostSSH["bastion"] {
		t.Error("db01's via is not bastion's SSH target")
	}
	if s := m.HostConn["app"].Docker.Socket; s != "unix:///var/run/docker.sock" {
		t.Errorf("app socket %s: with via, the default is the via host's socket", s)
	}
	if s := m.HostConn["app2"].Docker.Socket; s != "tcp://127.0.0.1:2375" {
		t.Errorf("app2 socket %s", s)
	}
	if k := m.HostSSH["db01"].PoolKey(); k != "iann@10.1.0.5:22 via iann@192.0.2.10:2200" {
		t.Errorf("pool key %s", k)
	}

	// The host wizard can name an existing jump host too.
	ct, err := m.ConnFor(Host{Name: "new01", Address: "10.1.0.7", SSH: &HostSSH{Via: "bastion"}})
	if err != nil || ct.SSH.Via != m.HostSSH["bastion"] {
		t.Fatalf("ConnFor: %v %+v", err, ct)
	}
}

func TestViaErrors(t *testing.T) {
	for yaml, want := range map[string]string{
		"hosts: [{ name: a, ssh: { via: a } }]":                                                   "can't be a's own ssh.via",
		"hosts: [{ name: a, ssh: { via: w } }, { name: w, winrm: { user: x, password_env: P } }]": "connects with winrm, not ssh",
		"hosts: [{ name: a, ssh: { via: b } }, { name: b, ssh: { via: a } }]":                     "loops back to itself",
		"hosts: [{ name: a, ssh: { via: \"gw:99999\" } }]":                                        "invalid port",
		"hosts: [{ name: a, ssh: { via: \"@gw\" } }]":                                             "invalid ssh.via",
		"hosts: [{ name: a, docker: { via: \"bad host\" } }]":                                     "invalid docker.via",
	} {
		m := load(t, "ssh: { user: iann }\n"+yaml+"\n")
		if !hasError(m, want) {
			t.Errorf("%s: no error %q in %v", yaml, want, m.Problems)
		}
	}
}

func TestViaLoopIsCut(t *testing.T) {
	m := load(t, "ssh: { user: iann }\nhosts: [{ name: a, ssh: { via: b } }, { name: b, ssh: { via: a } }]\n")
	// Whatever is left must not loop: a connection would recurse forever.
	for _, h := range []string{"a", "b"} {
		n := 0
		for v := m.HostSSH[h].Via; v != nil && n < 10; v = v.Via {
			n++
		}
		if n >= 10 || !strings.Contains(m.HostConn[h].String(), "ssh://") {
			t.Errorf("%s still loops", h)
		}
	}
}

// The jump host example in docs.js (Connections) must load and mean what
// it says.
func TestDocsViaExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	start := "${code(`\nssh: { user: iann }\nhosts:\n  - name: bastion\n"
	i := strings.Index(src, start)
	if i < 0 {
		t.Fatal("via example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	m := load(t, src[:strings.Index(src, "`)}")])
	if len(m.Problems) > 0 {
		t.Fatalf("problems: %v", m.Problems)
	}
	for h, want := range map[string]string{
		"db01":     "ssh://iann@10.20.0.5:22 via jump@bastion.example.com:22",
		"shop-api": "docker://api via ssh://ops@docker02.example.com:22",
		"orders-0": "kubectl://shop/orders-0 via ssh://jump@bastion.example.com:22",
	} {
		if c := m.HostConn[h]; c == nil || c.String() != want {
			t.Errorf("%s: %v, want %s", h, c, want)
		}
	}
	if s := m.HostConn["shop-api"].Docker.Socket; s != "unix:///var/run/docker.sock" {
		t.Errorf("shop-api socket %s", s)
	}
}

// A host behind a jump host can't be pinged from the IANN server, so its
// default host check logs in through the connection instead.
func TestViaHostCheck(t *testing.T) {
	m := load(t, `
ssh: { user: iann }
hosts:
  - { name: bastion, address: 192.0.2.10 }
  - { name: db01, address: 10.1.0.5, ssh: { via: bastion } }
  - { name: app, docker: { container: app, via: bastion } }
  - { name: pod, kubectl: { pod: web-0, via: bastion } }
  - { name: own, address: 10.1.0.6, ssh: { via: bastion }, check: my-check }
commands:
  my-check: { command: "true" }
`)
	for h, want := range map[string]string{"bastion": "host-alive", "db01": "connection", "app": "connection", "pod": "connection", "own": "my-check"} {
		o := m.ObjByKey[h]
		if o == nil || o.CheckName != want {
			t.Errorf("%s: host check %v, want %s", h, o, want)
		}
	}
}
