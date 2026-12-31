package register

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
)

// Output of discoverScript on an Ubuntu container with passwordless sudo.
const sampleOutput = `@@hostname
web01-ubuntu2404
@@os
PRETTY_NAME="Ubuntu 24.04.1 LTS"
NAME="Ubuntu"
VERSION_ID="24.04"
ID=ubuntu
@@uname
Linux 6.10.14-linuxkit aarch64
@@cpus
4
@@mem
MemTotal:        8029384 kB
@@systemd
no
@@container
docker
@@virt
@@sudo
yes
@@user
iann
@@ss
LISTEN 0      4096         0.0.0.0:22        0.0.0.0:*    users:(("sshd",pid=1,fd=3))
LISTEN 0      4096       127.0.0.1:8081      0.0.0.0:*    users:(("admin-api",pid=12,fd=3))
LISTEN 0      4096   127.0.0.53%lo:53        0.0.0.0:*    users:(("systemd-resolve",pid=9,fd=14))
LISTEN 0      511                *:80              *:*    users:(("nginx",pid=10,fd=6))
LISTEN 0      4096            [::]:22           [::]:*    users:(("sshd",pid=1,fd=4))
@@tcp
  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0000000000000000 100 0 0 10 0
   1: 0100007F:1F91 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 2 1 0000000000000000 100 0 0 10 0
   2: 3500007F:0035 00000000:0000 0A 00000000:00000000 00:00000000 00000000   101        0 3 1 0000000000000000 100 0 0 10 0
   3: 0200000A:0016 0300000A:D431 01 00000000:00000000 02:000A7E2B 00000000     0        0 4 4 0000000000000000 20 4 30 10 -1
  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:0016 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 5 1 0000000000000000 100 0 0 10 0
   1: 00000000000000000000000000000000:0050 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 6 1 0000000000000000 100 0 0 10 0
   2: 00000000000000000000000001000000:0019 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 7 1 0000000000000000 100 0 0 10 0
@@end
`

func TestParseFacts(t *testing.T) {
	f := ParseFacts(sampleOutput)
	if f.Hostname != "web01-ubuntu2404" || f.OS != "Ubuntu 24.04.1 LTS" || f.OSID != "ubuntu" || f.OSVersion != "24.04" {
		t.Fatalf("os facts: %+v", f)
	}
	if f.CPUs != 4 || f.MemoryBytes != 8029384*1024 || f.Kernel != "Linux 6.10.14-linuxkit" || f.Arch != "aarch64" {
		t.Fatalf("size facts: %+v", f)
	}
	if f.Systemd || f.Container != "docker" || f.Virt != "" || !f.Sudo || f.User != "iann" {
		t.Fatalf("env facts: %+v", f)
	}
	want := map[int]struct {
		local bool
		proc  string
		addrs string
	}{
		22:   {false, "sshd", "0.0.0.0 ::"},
		25:   {true, "", "::1"}, // only in /proc/net/tcp6 (ss ran without -p for it)
		53:   {true, "systemd-resolve", "127.0.0.53"},
		80:   {false, "nginx", "::"},
		8081: {true, "admin-api", "127.0.0.1"},
	}
	if len(f.Listeners) != len(want) {
		t.Fatalf("listeners: %+v", f.Listeners)
	}
	for _, l := range f.Listeners {
		w, ok := want[l.Port]
		if !ok || l.LocalOnly != w.local || l.Process != w.proc || strings.Join(l.Addresses, " ") != w.addrs {
			t.Errorf("port %d: %+v, want %+v", l.Port, l, w)
		}
	}
}

func TestParseFactsWithoutSS(t *testing.T) {
	// busybox: no ss, no sudo; ports still come from /proc/net/tcp.
	out := strings.Replace(sampleOutput, sampleOutput[strings.Index(sampleOutput, "@@ss"):strings.Index(sampleOutput, "@@tcp")], "@@ss\n", 1)
	f := ParseFacts(out)
	if len(f.Listeners) != 5 || f.Listeners[0].Port != 22 || f.Listeners[0].Process != "" {
		t.Fatalf("listeners: %+v", f.Listeners)
	}
}

func TestNameFor(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"web01", "10.0.0.1"}:            "web01",
		{"db 01.example.com", "x"}:       "db-01.example.com",
		{"localhost", "10.0.0.7"}:        "10.0.0.7",
		{"", "fe80::1"}:                  "fe80-1",
		{"localhost.localdomain", "srv"}: "srv",
	} {
		if got := NameFor(in[0], in[1]); got != want {
			t.Errorf("NameFor(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func listen(t *testing.T, serve func(net.Conn)) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go serve(c)
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func portOf(t *testing.T, url string) int {
	_, p, _ := net.SplitHostPort(strings.TrimPrefix(strings.TrimPrefix(url, "http://"), "https://"))
	n, err := strconv.Atoi(p)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestProbeAndSuggest(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	plain := httptest.NewServer(h)
	defer plain.Close()
	tlsSrv := httptest.NewTLSServer(h) // self-signed: not trusted
	defer tlsSrv.Close()
	banner := listen(t, func(c net.Conn) { c.Write([]byte("SSH-2.0-OpenSSH_9.6\r\n")); time.Sleep(2 * time.Second); c.Close() })
	silent := listen(t, func(c net.Conn) { time.Sleep(3 * time.Second); c.Close() })
	closed := listen(t, func(c net.Conn) {})
	// Find a port nothing listens on.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := l.Addr().(*net.TCPAddr).Port
	l.Close()

	ls := []Listener{
		{Port: portOf(t, plain.URL), Addresses: []string{"0.0.0.0"}},
		{Port: portOf(t, tlsSrv.URL), Addresses: []string{"0.0.0.0"}},
		{Port: banner, Addresses: []string{"0.0.0.0"}},
		{Port: silent, Addresses: []string{"::"}, Process: "redis-server"},
		{Port: dead, Addresses: []string{"0.0.0.0"}},
		{Port: 8081, Addresses: []string{"127.0.0.1"}, LocalOnly: true, Process: "admin-api"},
		{Port: 8082, Addresses: []string{"127.0.0.1"}, LocalOnly: true},
	}
	_ = closed
	ports := Probe(context.Background(), "127.0.0.1", ls, time.Second)
	Suggest(ports, banner, []string{"cpu", "disk"})
	type exp struct {
		reachable bool
		proto     string
		kind      string
		selected  bool
		service   string
	}
	want := []exp{
		{true, "http", KindHTTP, true, "http-" + strconv.Itoa(ls[0].Port)},
		{true, "https", KindHTTPSNoVerify, true, "https-" + strconv.Itoa(ls[1].Port)},
		{true, "ssh", KindSSH, true, "ssh"},
		{true, "tcp", KindTCP, true, "redis-server"},
		{false, "", KindTCP, false, "tcp-" + strconv.Itoa(dead)},
		{false, "", KindProcs, false, "admin-api"},
		{false, "", KindTCP, false, "tcp-8082"},
	}
	for i, p := range ports {
		w := want[i]
		if p.Reachable != w.reachable || p.Protocol != w.proto || p.Kind != w.kind || p.Selected != w.selected || p.Service != w.service {
			t.Errorf("port %d: reachable=%v proto=%q kind=%q selected=%v service=%q (err %q), want %+v",
				p.Port, p.Reachable, p.Protocol, p.Kind, p.Selected, p.Service, p.Error, w)
		}
	}
}

func TestSuggestNames(t *testing.T) {
	ports := []Port{
		{Listener: Listener{Port: 5432}, Reachable: true, Protocol: "tcp"},
		{Listener: Listener{Port: 80}, Reachable: true, Protocol: "http"},
		{Listener: Listener{Port: 8080}, Reachable: true, Protocol: "http"},
		{Listener: Listener{Port: 9999, Process: "cpu"}, Reachable: true, Protocol: "tcp"}, // clashes with a profile service
		{Listener: Listener{Port: 2222}, Reachable: true, Protocol: "ssh"},                 // ssh, but not the port IANN uses
	}
	Suggest(ports, 22, []string{"cpu"})
	got := []string{}
	for _, p := range ports {
		got = append(got, p.Service+":"+p.Kind)
	}
	want := "postgres:tcp http:http http-alt:http cpu-9999:tcp tcp-2222:tcp"
	if strings.Join(got, " ") != want {
		t.Fatalf("got %s\nwant %s", strings.Join(got, " "), want)
	}
}

func TestCheckFor(t *testing.T) {
	for _, c := range []struct {
		kind, proc string
		port       int
		cmd, args  string
	}{
		{KindTCP, "", 5432, "tcp", "port=5432"},
		{KindHTTP, "", 80, "http", "expect_status=100-499 url=http://$HOSTADDRESS$/"},
		{KindHTTP, "", 8080, "http", "expect_status=100-499 url=http://$HOSTADDRESS$:8080/"},
		{KindHTTPS, "", 443, "http", "expect_status=100-499 url=https://$HOSTADDRESS$/"},
		{KindHTTPSNoVerify, "", 8443, "http", "expect_status=100-499 insecure=true url=https://$HOSTADDRESS$:8443/"},
		{KindTLS, "", 636, "tls", "port=636"},
		{KindSSH, "", 22, "ssh", ""},
		{KindProcs, "nginx", 8081, "procs", "name=nginx"},
	} {
		cmd, args, err := CheckFor(c.kind, c.port, c.proc)
		var kv []string
		for _, k := range []string{"expect_status", "insecure", "name", "port", "url"} {
			if v, ok := args[k]; ok {
				kv = append(kv, k+"="+v)
			}
		}
		if err != nil || cmd != c.cmd || strings.Join(kv, " ") != c.args {
			t.Errorf("%s/%d: %s %v %v", c.kind, c.port, cmd, kv, err)
		}
	}
	if _, _, err := CheckFor(KindProcs, 1, ""); err == nil {
		t.Error("procs without a process name must fail")
	}
	if _, _, err := CheckFor("smtp", 25, ""); err == nil {
		t.Error("unknown kind must fail")
	}
}

// The file the wizard writes must be valid IANN configuration that does
// what the wizard promised: profiles minus exclusions, port services,
// host groups, and a service group that extends one declared elsewhere.
func TestDocResolves(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(main, []byte(`
ssh: { user: iann }
service_groups:
  - { name: web-stack, description: Declared by the user, members: ["*/https"] }
hosts:
  - { name: legacy, address: 10.0.0.9, ssh: {} }
services:
  - { name: https, hosts: [legacy], command: tcp, args: { port: "443" } }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	hosts := filepath.Join(dir, "data", "hosts.yaml")
	d, _, err := Load(hosts)
	if err != nil {
		t.Fatal(err)
	}
	reg := func(name, addr string, svcs ...PortService) Host {
		return Host{Name: name, Address: addr, User: "iann", Port: 2222, Environment: "lab", Groups: []string{"web", "lab"},
			ServiceGroup: "web-stack", Profiles: []string{"linux"}, Exclude: []string{"systemd", "swap"}, Services: svcs}
	}
	if err := d.Put(reg("web01", "10.0.0.1", PortService{Name: "http", Kind: KindHTTP, Port: 80}, PortService{Name: "admin", Kind: KindProcs, Port: 8081, Process: "admin-api"})); err != nil {
		t.Fatal(err)
	}
	if err := d.Put(reg("web02", "10.0.0.2", PortService{Name: "https", Kind: KindHTTPSNoVerify, Port: 443})); err != nil {
		t.Fatal(err)
	}
	// Registering web01 again replaces it.
	if err := d.Put(reg("web01", "10.0.0.11", PortService{Name: "http", Kind: KindHTTP, Port: 80})); err != nil {
		t.Fatal(err)
	}
	if err := d.Save(hosts); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(hosts); fi.Mode().Perm() != 0o600 {
		t.Errorf("hosts.yaml mode %v, want 0600", fi.Mode().Perm())
	}
	cfg, files, probs := config.LoadWith(main, hosts)
	m := config.Resolve(cfg, files)
	probs = append(probs, m.Problems...)
	if probs.HasErrors() {
		b, _ := os.ReadFile(hosts)
		t.Fatalf("problems: %v\n%s", probs, b)
	}
	h := m.Hosts["web01"]
	if h == nil || h.Address != "10.0.0.11" || h.Environment != "lab" {
		t.Fatalf("web01: %+v", h)
	}
	if ssh := m.HostSSH["web01"]; ssh == nil || ssh.Port != 2222 || ssh.User != "iann" {
		t.Fatalf("web01 ssh: %+v", ssh)
	}
	if m.ObjByKey["web01/admin"] != nil {
		t.Error("the replaced registration's services must be gone")
	}
	for _, k := range []string{"web01/http", "web01/cpu", "web01/disk", "web02/https", "web02/memory"} {
		if m.ObjByKey[k] == nil {
			t.Errorf("missing %s", k)
		}
	}
	for _, k := range []string{"web01/systemd", "web01/swap", "web02/systemd"} {
		if m.ObjByKey[k] != nil {
			t.Errorf("%s should be excluded", k)
		}
	}
	if o := m.ObjByKey["web01/http"]; o.Args.Map["url"] != "http://10.0.0.11/" {
		t.Errorf("web01/http url = %q", o.Args.Map["url"])
	}
	if g := m.HostGroups["web"]; g == nil || len(g.Members) != 2 {
		t.Errorf("host group web: %+v", g)
	}
	sg := m.ServiceGroups["web-stack"]
	if sg == nil || sg.Description != "Declared by the user" {
		t.Fatalf("service group: %+v", sg)
	}
	members := strings.Join(sg.Members, " ")
	for _, k := range []string{"legacy/https", "web01/http", "web01/cpu", "web02/https", "web02/memory"} {
		if !strings.Contains(members, k) {
			t.Errorf("web-stack lacks %s: %s", k, members)
		}
	}

	// Remove both: the generated profile and the service group entry go too.
	d.Remove("web01")
	if !d.Remove("web02") || d.Remove("web02") {
		t.Fatal("Remove should report whether the host was there")
	}
	if len(d.Hosts)+len(d.Services)+len(d.ServiceGroups)+len(d.Profiles) != 0 {
		t.Fatalf("leftovers: %+v", d)
	}
	b, _ := d.Bytes()
	if strings.Contains(string(b), "hosts:") {
		t.Fatalf("empty file still has entries:\n%s", b)
	}
}

func TestValidate(t *testing.T) {
	ok := Host{Name: "web01", Address: "10.0.0.1"}
	for _, bad := range []Host{
		{Name: "web 01", Address: "x"},
		{Name: "web01"},
		{Name: "web01", Address: "x", Groups: []string{"a/b"}},
		{Name: "web01", Address: "x", Services: []PortService{{Name: "a", Kind: KindTCP, Port: 1}, {Name: "a", Kind: KindTCP, Port: 2}}},
		{Name: "web01", Address: "x", Services: []PortService{{Name: "a", Kind: "nope", Port: 1}}},
		{Name: "web01", Address: "x", Services: []PortService{{Name: "a", Kind: KindTCP, Port: 70000}}},
	} {
		if bad.Validate() == nil {
			t.Errorf("%+v should be invalid", bad)
		}
	}
	if err := ok.Validate(); err != nil {
		t.Error(err)
	}
}
