package conn

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/status"
)

// fakeSSHDial stands in for sshx.Manager.Dial: it opens the connection
// locally and records what was asked of the via host.
type fakeSSHDial struct {
	mu    sync.Mutex
	calls []string
	fail  error
}

func (f *fakeSSHDial) dial(ctx context.Context, v *config.SSHTarget, network, addr string) (net.Conn, error) {
	f.mu.Lock()
	f.calls = append(f.calls, v.Host+" "+network+" "+addr)
	f.mu.Unlock()
	if f.fail != nil {
		return nil, f.fail
	}
	var d net.Dialer
	return d.DialContext(ctx, network, addr)
}

func (f *fakeSSHDial) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

var dockerHost = &config.SSHTarget{Host: "docker02", Address: "192.0.2.20", Port: 22, User: "ops"}

func TestDockerVia(t *testing.T) {
	sock := fakeDocker(t)
	m := New(nil)
	f := &fakeSSHDial{}
	m.docker.sshDial = f.dial
	m.docker.diagnoseVia = func(_ context.Context, v *config.SSHTarget, network, addr string) ([]Step, bool) {
		return []Step{{Step: "Jump host " + v.Host, OK: true}, {Step: "Open " + addr + " on " + v.Host, OK: true}}, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tgt := &config.ConnTarget{Type: "docker", Host: "web", Docker: &config.DockerTarget{Container: "web", Socket: sock, Via: dockerHost}}
	r, err := m.Run(ctx, tgt, "exit 2")
	if err != nil || r.ExitCode != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	path := strings.TrimPrefix(sock, "unix://")
	if c := f.seen(); len(c) == 0 || c[0] != "docker02 unix "+path {
		t.Fatalf("not dialled through the via host: %v", c)
	}
	steps := m.Diagnose(ctx, tgt)
	if len(steps) < 3 || !strings.HasPrefix(steps[0].Step, "Jump host") || !strings.Contains(steps[2].Step, "on docker02") {
		t.Fatalf("diagnose: %+v", steps)
	}
	for _, s := range steps {
		if !s.OK {
			t.Fatalf("diagnose: %+v", s)
		}
	}
	// A separate client per via host: the same socket path elsewhere is
	// another Docker.
	direct, _ := m.docker.client(&config.DockerTarget{Socket: sock})
	via, _ := m.docker.client(tgt.Docker)
	if direct == via {
		t.Error("the direct and tunnelled Docker share a client")
	}

	// The socket missing on the via host.
	tgt.Docker.Socket = "unix:///nonexistent/docker.sock"
	_, err = m.Run(ctx, tgt, "true")
	if e, ok := err.(*status.ExecError); !ok || !strings.Contains(e.Msg, "on docker02") || !strings.Contains(e.Hint, "ops") || !strings.Contains(e.Hint, "docker group") {
		t.Errorf("no socket on the via host: %#v", err)
	}
	// The via host itself unreachable: its own error and hint come through.
	f.fail = &status.ExecError{Kind: status.ErrSSHAuth, Msg: "jump host ops@192.0.2.20:22: SSH authentication failed", Hint: "Install IANN's public key on docker02"}
	tgt.Docker.Socket = sock
	m.docker.clients = map[string]*http.Client{} // no idle connections left from before
	_, err = m.Run(ctx, tgt, "true")
	if e, ok := err.(*status.ExecError); !ok || e.Kind != status.ErrSSHAuth || !strings.Contains(e.Hint, "Install IANN's public key") {
		t.Errorf("via host login failed: %#v", err)
	}
}

func TestSocksProxy(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "api server") }))
	defer web.Close()
	f := &fakeSSHDial{}
	s := newSocksProxies(f.dial)
	p, err := s.get(dockerHost)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := s.get(dockerHost); again != p {
		t.Error("a second proxy for the same via host")
	}
	get := func(proxyURL string) (string, error) {
		u, _ := url.Parse(proxyURL)
		c := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u)}, Timeout: 5 * time.Second}
		resp, err := c.Get(web.URL)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b), nil
	}
	body, err := get(p.URL())
	if err != nil || body != "api server" {
		t.Fatalf("through the proxy: %q %v", body, err)
	}
	if c := f.seen(); len(c) != 1 || c[0] != "docker02 tcp "+strings.TrimPrefix(web.URL, "http://") {
		t.Errorf("dialled %v", c)
	}
	// Other local programs can't use it.
	bad := strings.Replace(p.URL(), p.pass, "wrong", 1)
	if _, err := get(bad); err == nil {
		t.Error("a wrong password was accepted")
	}
	noAuth := "socks5://" + p.ln.Addr().String()
	if _, err := get(noAuth); err == nil {
		t.Error("no password was accepted")
	}
	// A raw client offering only "no authentication" is turned away.
	c, err := net.Dial("tcp", p.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte{5, 1, 0})
	reply := make([]byte, 2)
	if _, err := io.ReadFull(c, reply); err != nil || reply[1] != 0xff {
		t.Errorf("no-auth greeting answered %v %v", reply, err)
	}
	if n := len(f.seen()); n != 1 {
		t.Errorf("rejected clients reached the via host: %d dials", n)
	}
	// The via host can't reach the target: the client is told.
	f.fail = errors.New("connect failed")
	if _, err := get(p.URL()); err == nil {
		t.Error("a failed dial looked like success")
	}
}

// With kubectl.via, kubectl gets the proxy and none of IANN's own proxy
// settings.
func TestKubectlViaEnv(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "kubectl")
	os.WriteFile(bin, []byte("#!/bin/sh\necho \"https=$HTTPS_PROXY http=$HTTP_PROXY no=$NO_PROXY all=$ALL_PROXY lower=$https_proxy\"\n"), 0o755)
	t.Setenv("HTTPS_PROXY", "http://corp-proxy:3128")
	t.Setenv("https_proxy", "http://corp-proxy:3128")
	t.Setenv("ALL_PROXY", "http://corp-proxy:3128")
	m := New(nil)
	f := &fakeSSHDial{}
	m.socks = newSocksProxies(f.dial)
	tgt := &config.ConnTarget{Type: "kubectl", Kubectl: &config.KubectlTarget{Pod: "p", Namespace: "n", Binary: bin, Via: dockerHost}}
	r, err := m.Run(context.Background(), tgt, "true")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := m.socks.get(dockerHost)
	want := fmt.Sprintf("https=%s http=%s no= all= lower=", p.URL(), p.URL())
	if strings.TrimSpace(r.Stdout) != want {
		t.Errorf("env:\n%s\nwant:\n%s", strings.TrimSpace(r.Stdout), want)
	}
	// Without via, kubectl gets IANN's environment as it is.
	tgt.Kubectl.Via = nil
	r, _ = m.Run(context.Background(), tgt, "true")
	if !strings.Contains(r.Stdout, "https=http://corp-proxy:3128") {
		t.Errorf("without via: %s", r.Stdout)
	}
}
