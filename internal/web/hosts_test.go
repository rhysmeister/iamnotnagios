//go:build !windows

package web

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/register"
	"github.com/iann/iann/internal/sshx"
)

// fakeHost is an SSH server that accepts one password and the keys in
// $HOME/.ssh/authorized_keys, and runs commands with the local sh in that
// $HOME. It lets the wizard's handlers run for real: discovery, key
// installation and the key-only login check.
type fakeHost struct {
	port     int
	home     string
	password string
	logins   []string // "password" or "key", in order
	forwards []string // direct-tcpip targets it opened, as a jump host
}

func startFakeHost(t *testing.T, password string) *fakeHost {
	t.Helper()
	fh := &fakeHost{home: t.TempDir(), password: password}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(priv)
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if c.User() == "iann" && string(pw) == fh.password {
				fh.logins = append(fh.logins, "password")
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			b, _ := os.ReadFile(filepath.Join(fh.home, ".ssh", "authorized_keys"))
			for len(b) > 0 {
				k, _, _, rest, err := ssh.ParseAuthorizedKey(b)
				if err != nil {
					break
				}
				if bytes.Equal(k.Marshal(), key.Marshal()) && c.User() == "iann" {
					fh.logins = append(fh.logins, "key")
					return nil, nil
				}
				b = rest
			}
			return nil, fmt.Errorf("unknown key")
		},
	}
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	fh.port = l.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			go fh.serve(nc, cfg)
		}
	}()
	return fh
}

func (fh *fakeHost) serve(nc net.Conn, cfg *ssh.ServerConfig) {
	_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
	if err != nil {
		nc.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	for nch := range chans {
		if nch.ChannelType() == "direct-tcpip" { // as a jump host
			var p struct {
				Host     string
				Port     uint32
				OrigHost string
				OrigPort uint32
			}
			_ = ssh.Unmarshal(nch.ExtraData(), &p)
			dst := net.JoinHostPort(p.Host, strconv.Itoa(int(p.Port)))
			tc, err := net.Dial("tcp", dst)
			if err != nil {
				nch.Reject(ssh.ConnectionFailed, err.Error())
				continue
			}
			fh.forwards = append(fh.forwards, dst)
			ch, creqs, err := nch.Accept()
			if err != nil {
				tc.Close()
				continue
			}
			go ssh.DiscardRequests(creqs)
			go func() { io.Copy(tc, ch); tc.Close() }()
			go func() { io.Copy(ch, tc); ch.Close() }()
			continue
		}
		ch, creqs, err := nch.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer ch.Close()
			for req := range creqs {
				if req.Type != "exec" {
					req.Reply(false, nil)
					continue
				}
				var p struct{ Cmd string }
				_ = ssh.Unmarshal(req.Payload, &p)
				req.Reply(true, nil)
				cmd := exec.Command("sh", "-c", p.Cmd)
				cmd.Dir, cmd.Env = fh.home, []string{"HOME=" + fh.home, "PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
				cmd.Stdout, cmd.Stderr = ch, ch.Stderr()
				code := 0
				if err := cmd.Run(); err != nil {
					code = 1
					if ee, ok := err.(*exec.ExitError); ok {
						code = ee.ExitCode()
					}
				}
				ch.SendRequest("exit-status", false, ssh.Marshal(struct{ C uint32 }{uint32(code)}))
				return
			}
		}()
	}
}

func newWizardServer(t *testing.T) *Server {
	return newWizardServerWith(t, "ssh: { user: iann }\nhosts:\n  - { name: legacy, address: 192.0.2.1, check: none }\n")
}

func newWizardServerWith(t *testing.T, yml string) *Server {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(cfgPath, []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(dir, "data")
	sm, err := sshx.New(data)
	if err != nil {
		t.Fatal(err)
	}
	e := engine.New(cfgPath, data, sm)
	if p := e.Reload("test"); p.HasErrors() {
		t.Fatal(p)
	}
	return &Server{Engine: e, SSH: sm}
}

var admin = &auth.User{Username: "admin", Role: auth.RoleAdmin}

func call(t *testing.T, h func(http.ResponseWriter, *http.Request, *auth.User), method, path string, body any, out any) int {
	t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	if i := strings.LastIndexByte(path, '/'); method == http.MethodDelete {
		r.SetPathValue("name", path[i+1:])
	}
	w := httptest.NewRecorder()
	h(w, r, admin)
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, w.Body.String())
		}
	}
	return w.Code
}

func TestHostWizard(t *testing.T) {
	s := newWizardServer(t)
	fh := startFakeHost(t, "s3cret")
	addr := "127.0.0.1:" + strconv.Itoa(fh.port)

	// Wizard metadata: defaults and the linux profile's services.
	var meta struct {
		SSHUser  string `json:"ssh_user"`
		Profiles []struct {
			Name     string `json:"name"`
			Services []struct{ Name string }
		}
	}
	call(t, s.hostsWizard, "GET", "/api/hosts/wizard", nil, &meta)
	if meta.SSHUser != "iann" || len(meta.Profiles) == 0 || meta.Profiles[0].Name != "linux" || len(meta.Profiles[0].Services) != 11 {
		t.Fatalf("meta: %+v", meta)
	}

	// Discovery with a wrong password: ssh_auth and a useful hint.
	var disc struct{ Results []discoverResult }
	call(t, s.hostsDiscover, "POST", "/api/hosts/discover", discoverReq{Addresses: []string{addr}, Password: "wrong"}, &disc)
	if r := disc.Results[0]; r.OK || r.ErrorKind != "ssh_auth" || !strings.Contains(r.Hint, "password") {
		t.Fatalf("wrong password: %+v", r)
	}

	// With the right password: facts come back, nothing is installed yet.
	call(t, s.hostsDiscover, "POST", "/api/hosts/discover", discoverReq{Addresses: []string{addr}, Password: "s3cret"}, &disc)
	r := disc.Results[0]
	if !r.OK || r.Facts == nil || r.Facts.User == "" || r.Name == "" || r.Port != fh.port {
		t.Fatalf("discover: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(fh.home, ".ssh", "authorized_keys")); err == nil {
		t.Fatal("discovery must not install the key")
	}

	reg := registerReq{Password: "s3cret", InstallKey: true, Environment: "lab", HostGroups: []string{"web"}, ServiceGroup: "lab-stack",
		Profiles: []string{"linux"}, Exclude: []string{"systemd"}}
	reg.Hosts = append(reg.Hosts, registerHost{Name: "web01", Address: "127.0.0.1", Port: fh.port, Services: []register.PortService{{Name: "ssh", Kind: register.KindSSH, Port: fh.port}}})

	// A name that is defined in the user's files is refused.
	reg.Hosts[0].Name = "legacy"
	if code := call(t, s.hostsRegister, "POST", "/api/hosts/register", reg, nil); code != http.StatusConflict {
		t.Fatalf("registering over a configured host: %d", code)
	}
	reg.Hosts[0].Name = "web01"

	// Dry run: the YAML, and still nothing installed or written.
	var dry struct{ YAML string }
	reg.DryRun = true
	call(t, s.hostsRegister, "POST", "/api/hosts/register", reg, &dry)
	if !strings.Contains(dry.YAML, "name: web01") || !strings.Contains(dry.YAML, "linux-without-systemd") {
		t.Fatalf("dry run yaml:\n%s", dry.YAML)
	}
	if _, err := os.Stat(s.Engine.HostsFile()); err == nil {
		t.Fatal("dry run must not write hosts.yaml")
	}

	// Register: key installed, key-only login proven, host live in the model.
	reg.DryRun = false
	var res struct {
		OK      bool
		Results []registerResult
	}
	fh.logins = nil
	call(t, s.hostsRegister, "POST", "/api/hosts/register", reg, &res)
	if !res.OK || len(res.Results) != 1 || !res.Results[0].KeyInstalled || !res.Results[0].Passwordless || res.Results[0].Services != 11 {
		t.Fatalf("register: %+v", res)
	}
	if strings.Join(fh.logins, ",") != "password,key" {
		t.Fatalf("logins: %v (want the password once, then the key alone)", fh.logins)
	}
	b, err := os.ReadFile(filepath.Join(fh.home, ".ssh", "authorized_keys"))
	if err != nil || !strings.Contains(string(b), strings.Fields(s.SSH.PublicKey())[1]) {
		t.Fatalf("authorized_keys: %q %v", b, err)
	}
	m := s.Engine.Model()
	h := m.Hosts["web01"]
	if h == nil || !s.isRegistered(h) || h.Environment != "lab" || m.ObjByKey["web01/ssh"] == nil || m.ObjByKey["web01/systemd"] != nil {
		t.Fatalf("model after register: %+v", h)
	}
	if g := m.ServiceGroups["lab-stack"]; g == nil || len(g.Members) != 11 {
		t.Fatalf("service group: %+v", g)
	}
	if hosts, _ := os.ReadFile(s.Engine.HostsFile()); strings.Contains(string(hosts), "s3cret") {
		t.Fatal("the password must never be written")
	}

	// From now on no password is needed: register again without one.
	reg.Password, reg.InstallKey = "", false
	call(t, s.hostsRegister, "POST", "/api/hosts/register", reg, &res)
	if !res.OK || res.Results[0].KeyInstalled || !res.Results[0].Passwordless {
		t.Fatalf("re-register with the key: %+v", res)
	}

	// Remove it; configured hosts cannot be removed this way.
	if code := call(t, s.hostsRemove, "DELETE", "/api/hosts/registered/legacy", nil, nil); code != http.StatusBadRequest {
		t.Fatalf("removing a configured host: %d", code)
	}
	if code := call(t, s.hostsRemove, "DELETE", "/api/hosts/registered/web01", nil, nil); code != http.StatusOK {
		t.Fatalf("remove: %d", code)
	}
	if s.Engine.Model().Hosts["web01"] != nil || s.Engine.Model().Hosts["legacy"] == nil {
		t.Fatal("web01 should be gone and legacy kept")
	}
}

func TestHostWizardWithoutKey(t *testing.T) {
	s := newWizardServer(t)
	fh := startFakeHost(t, "s3cret")
	reg := registerReq{}
	reg.Hosts = append(reg.Hosts, registerHost{Name: "web01", Address: "127.0.0.1", Port: fh.port})
	var res struct {
		OK      bool
		Results []registerResult
	}
	call(t, s.hostsRegister, "POST", "/api/hosts/register", reg, &res)
	if res.OK || res.Results[0].OK || !strings.Contains(res.Results[0].Hint, "Password") {
		t.Fatalf("a host IANN can't log in to must not be registered: %+v", res)
	}
	if s.Engine.Model().Hosts["web01"] != nil {
		t.Fatal("host registered anyway")
	}
}

// Each host can have its own environment, host groups and service group;
// a host that sets none takes the common ones. No SSH: a dry run.
func TestHostWizardPerHostPlacement(t *testing.T) {
	s := newWizardServer(t)
	body := map[string]any{
		"dry_run": true, "environment": "prod", "host_groups": []string{"web"}, "service_group": "web-stack",
		"profiles": []string{},
		"hosts": []map[string]any{
			{"name": "a1", "address": "10.0.0.1"}, // common
			{"name": "b1", "address": "10.0.0.2", "environment": "staging", "host_groups": []string{"db", " db ", ""}, "service_group": "db-stack"},
			{"name": "c1", "address": "10.0.0.3", "host_groups": []string{}, "service_group": ""}, // no groups, common env
		},
	}
	var dry struct{ YAML string }
	if code := call(t, s.hostsRegister, "POST", "/api/hosts/register", body, &dry); code != http.StatusOK {
		t.Fatalf("code %d: %s", code, dry.YAML)
	}
	var doc struct {
		Hosts []struct {
			Name, Environment string
			Groups            []string
		}
		ServiceGroups []struct {
			Name    string
			Members []string
		} `yaml:"service_groups"`
	}
	if err := yaml.Unmarshal([]byte(dry.YAML), &doc); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, h := range doc.Hosts {
		got[h.Name] = h.Environment + " " + strings.Join(h.Groups, ",")
	}
	want := map[string]string{"a1": "prod web", "b1": "staging db", "c1": "prod "}
	for n, w := range want {
		if got[n] != w {
			t.Errorf("%s: got %q, want %q\n%s", n, got[n], w, dry.YAML)
		}
	}
	members := map[string]string{}
	for _, g := range doc.ServiceGroups {
		members[g.Name] = strings.Join(g.Members, ",")
	}
	if members["web-stack"] != "a1/*" || members["db-stack"] != "b1/*" || len(members) != 2 {
		t.Errorf("service groups: %v\n%s", members, dry.YAML)
	}

}
