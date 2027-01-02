//go:build !windows

package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/iann/iann/internal/register"
)

// The wizard adds a host that only a jump host can reach: discovery and
// key installation go through the jump host, the port checks become
// process checks, and the host is written with ssh.via.
func TestHostWizardVia(t *testing.T) {
	jump := startFakeHost(t, "jump-pw")
	target := startFakeHost(t, "t4rget")
	s := newWizardServerWith(t, "ssh: { user: iann }\nhosts:\n  - { name: bastion, address: 127.0.0.1, ssh: { port: "+strconv.Itoa(jump.port)+" }, check: none }\n")
	// The jump host already has IANN's key; the target gets it from the wizard.
	if err := os.MkdirAll(filepath.Join(jump.home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jump.home, ".ssh", "authorized_keys"), []byte(s.SSH.PublicKey()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	addr := "127.0.0.1:" + strconv.Itoa(target.port)

	// The jump host is offered in the wizard.
	var meta struct {
		Connections struct {
			SSHHosts []string `json:"ssh_hosts"`
		}
	}
	call(t, s.hostsWizard, "GET", "/api/hosts/wizard", nil, &meta)
	if strings.Join(meta.Connections.SSHHosts, ",") != "bastion" {
		t.Fatalf("ssh_hosts: %v", meta.Connections.SSHHosts)
	}

	var disc struct{ Results []discoverResult }
	call(t, s.hostsDiscover, "POST", "/api/hosts/discover", discoverReq{Addresses: []string{addr}, Password: "t4rget", Via: "bastion"}, &disc)
	r := disc.Results[0]
	if !r.OK || r.Via != "bastion" || r.Facts == nil {
		t.Fatalf("discover via bastion: %+v", r)
	}
	if len(jump.forwards) == 0 || jump.forwards[0] != addr {
		t.Fatalf("the jump host forwarded %v, want %s", jump.forwards, addr)
	}
	if strings.Join(jump.logins, ",") != "key" || strings.Join(target.logins, ",") != "password" {
		t.Fatalf("logins: jump %v, target %v", jump.logins, target.logins)
	}
	for _, p := range r.Ports {
		if p.Jump != "bastion" || p.Reachable {
			t.Errorf("port %d was probed from the IANN server: %+v", p.Port, p)
		}
	}

	// Registration installs the key through the jump host and writes via.
	var reg struct {
		OK      bool
		Results []registerResult
	}
	call(t, s.hostsRegister, "POST", "/api/hosts/register", registerReq{Password: "t4rget", InstallKey: true, Via: "bastion", Profiles: []string{"linux"},
		Hosts: []registerHost{{Name: "db-private", Address: "127.0.0.1", Port: target.port}}}, &reg)
	if !reg.OK || !reg.Results[0].KeyInstalled || !reg.Results[0].Passwordless {
		t.Fatalf("register: %+v", reg)
	}
	if got := strings.Join(target.logins, ","); got != "password,password,key" {
		t.Fatalf("target logins %s: want discovery and install by password, then IANN's key", got)
	}
	b, _ := os.ReadFile(s.Engine.HostsFile())
	if !strings.Contains(string(b), "via: bastion") {
		t.Fatalf("hosts file has no via:\n%s", b)
	}
	m := s.Engine.Model()
	if ht := m.HostSSH["db-private"]; ht == nil || ht.Via == nil || ht.Via.Host != "bastion" {
		t.Fatalf("db-private's SSH target: %+v", ht)
	}
	if o := m.ObjByKey["db-private"]; o == nil || o.CheckName != "connection" {
		t.Fatalf("db-private's host check: %+v", o)
	}

	// An address works as well as a name.
	jump.forwards = nil
	call(t, s.hostsDiscover, "POST", "/api/hosts/discover", discoverReq{Addresses: []string{addr}, Via: "iann@127.0.0.1:" + strconv.Itoa(jump.port)}, &disc)
	if r := disc.Results[0]; !r.OK || len(jump.forwards) != 1 {
		t.Fatalf("discover via an address: %+v, forwards %v", r, jump.forwards)
	}
}

func TestHostWizardViaErrors(t *testing.T) {
	s := newWizardServer(t)
	var disc struct{ Results []discoverResult }
	// Not a host's name or an address.
	if code := call(t, s.hostsDiscover, "POST", "/api/hosts/discover", discoverReq{Addresses: []string{"10.0.0.5"}, Via: "no such host"}, nil); code != http.StatusBadRequest {
		t.Errorf("invalid via: %d", code)
	}
	// WinRM has no jump hosts.
	winrm := &register.Conn{Type: register.ConnWinRM, WinRM: &register.WinRMEntry{User: "mon", PasswordEnv: "PW"}}
	if code := call(t, s.hostsDiscover, "POST", "/api/hosts/discover", discoverReq{Addresses: []string{"win01"}, Conn: winrm, Via: "legacy"}, nil); code != http.StatusBadRequest {
		t.Errorf("winrm via: %d", code)
	}
	// A host that doesn't connect with ssh can't be a jump host.
	call(t, s.hostsDiscover, "POST", "/api/hosts/discover", discoverReq{Addresses: []string{"10.0.0.5"}, Via: "legacy"}, &disc)
	if r := disc.Results[0]; r.OK || r.ErrorKind != "config" || !strings.Contains(r.Error, "legacy") {
		t.Fatalf("via a host without ssh: %+v", r)
	}
}

// Discovery reports how long it took (it used to be set after the result
// was returned, so it was always 0).
func TestDiscoverTook(t *testing.T) {
	s := newWizardServer(t)
	var disc struct{ Results []discoverResult }
	fh := startFakeHost(t, "pw")
	call(t, s.hostsDiscover, "POST", "/api/hosts/discover", discoverReq{Addresses: []string{"127.0.0.1:" + strconv.Itoa(fh.port)}, Password: "pw"}, &disc)
	if r := disc.Results[0]; !r.OK || r.TookMs <= 0 {
		t.Fatalf("took_ms %d: %+v", r.TookMs, r)
	}
}
