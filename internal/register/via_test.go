package register

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Behind a jump host nothing is probed: listening ports with a process
// become process checks, the rest are left unticked.
func TestBehindJump(t *testing.T) {
	ports := BehindJump([]Listener{
		{Port: 22, Process: "sshd"},
		{Port: 5432, Process: "postgres"},
		{Port: 9100},
	}, "bastion")
	Suggest(ports, 22, nil)
	want := map[int]struct {
		kind, svc string
		sel       bool
	}{22: {KindProcs, "ssh", false}, 5432: {KindProcs, "postgres", true}, 9100: {KindTCP, "node-exporter", false}}
	for _, p := range ports {
		w := want[p.Port]
		if p.Kind != w.kind || p.Service != w.svc || p.Selected != w.sel || p.Reachable || !strings.Contains(p.Note, "bastion") {
			t.Errorf("port %d: %+v, want %+v", p.Port, p, w)
		}
	}
}

// The wizard writes via into the host's connection block.
func TestPutVia(t *testing.T) {
	d := &Doc{}
	for _, h := range []Host{
		{Name: "db01", Address: "10.0.0.5", User: "iann", Via: "bastion"},
		{Name: "api", Address: "api", Conn: &Conn{Type: ConnDocker, Docker: &DockerEntry{Container: "api", Via: "ops@docker02:2222"}}},
		{Name: "web-0", Address: "web-0", Conn: &Conn{Type: ConnKubectl, Kubectl: &KubectlEntry{Pod: "web-0", Via: "bastion"}}},
	} {
		if err := d.Put(h); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := yaml.Marshal(d)
	for _, s := range []string{"ssh:\n        user: iann\n        via: bastion", "via: ops@docker02:2222", "pod: web-0\n        via: bastion"} {
		if !strings.Contains(string(b), s) {
			t.Errorf("missing %q in\n%s", s, b)
		}
	}
}

func TestViaValidation(t *testing.T) {
	for _, v := range []string{"bastion", "jump@10.0.0.1", "jump@10.0.0.1:2222", "[2001:db8::1]:22", "iann@[2001:db8::1]"} {
		if err := ValidateVia(v); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	for _, v := range []string{"two words", "a@b@c", "-oProxyCommand=x", "-o@host", "a;b"} {
		if err := ValidateVia(v); err == nil {
			t.Errorf("%s: accepted", v)
		}
	}
	winrm := &Conn{Type: ConnWinRM, WinRM: &WinRMEntry{User: "mon", PasswordEnv: "PW"}}
	if err := winrm.SetVia("bastion"); err == nil {
		t.Error("winrm took a jump host")
	}
	h := Host{Name: "api", Address: "api", Via: "bastion", Conn: &Conn{Type: ConnDocker, Docker: &DockerEntry{Container: "api"}}}
	if err := h.Validate(); err == nil {
		t.Error("a docker host with an ssh via was accepted")
	}
}

// A localhost-only port keeps its own explanation behind a jump host.
func TestBehindJumpLocalOnly(t *testing.T) {
	ports := BehindJump([]Listener{{Port: 41689, LocalOnly: true, Addresses: []string{"127.0.0.11"}}}, "bastion")
	Suggest(ports, 22, nil)
	if p := ports[0]; p.Selected || !strings.Contains(p.Note, "127.0.0.11 only") {
		t.Fatalf("%+v", p)
	}
}
