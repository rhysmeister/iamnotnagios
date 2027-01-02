package sshx

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/iann/iann/internal/config"
)

// testSSH is an in-process SSH server: it runs "exec" requests by echoing
// them back, and (when forward is set) forwards TCP and socket channels
// like sshd with AllowTcpForwarding and AllowStreamLocalForwarding.
type testSSH struct {
	addr     string
	port     int
	forwards atomic.Int32 // channels forwarded
	logins   atomic.Int32
}

func startSSH(t *testing.T, name string, forward bool) *testSSH {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	hostKey, _ := ssh.NewSignerFromKey(priv)
	s := &testSSH{}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
		s.logins.Add(1)
		return nil, nil
	}}
	cfg.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	s.addr = ln.Addr().String()
	s.port = ln.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(nc, cfg, name, forward)
		}
	}()
	return s
}

func (s *testSSH) serve(nc net.Conn, cfg *ssh.ServerConfig, name string, forward bool) {
	_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nch := range chans {
		switch nch.ChannelType() {
		case "session":
			ch, in, _ := nch.Accept()
			go func() {
				defer ch.Close()
				for req := range in {
					if req.Type != "exec" {
						req.Reply(false, nil)
						continue
					}
					var p struct{ Cmd string }
					ssh.Unmarshal(req.Payload, &p)
					req.Reply(true, nil)
					io.WriteString(ch, name+": "+p.Cmd+"\n")
					ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
					return
				}
			}()
		case "direct-tcpip", "direct-streamlocal@openssh.com":
			if !forward {
				nch.Reject(ssh.Prohibited, "forwarding disabled")
				continue
			}
			network, addr := "tcp", ""
			if nch.ChannelType() == "direct-tcpip" {
				var p struct {
					Host     string
					Port     uint32
					OrigHost string
					OrigPort uint32
				}
				ssh.Unmarshal(nch.ExtraData(), &p)
				addr = net.JoinHostPort(p.Host, strconv.Itoa(int(p.Port)))
			} else {
				var p struct {
					Path      string
					Reserved0 string
					Reserved1 uint32
				}
				ssh.Unmarshal(nch.ExtraData(), &p)
				network, addr = "unix", p.Path
			}
			out, err := net.Dial(network, addr)
			if err != nil {
				nch.Reject(ssh.ConnectionFailed, err.Error())
				continue
			}
			s.forwards.Add(1)
			ch, in, _ := nch.Accept()
			go ssh.DiscardRequests(in)
			go func() { io.Copy(ch, out); ch.CloseWrite() }()
			go func() { io.Copy(out, ch); out.Close() }()
		default:
			nch.Reject(ssh.UnknownChannelType, "no")
		}
	}
}

func (s *testSSH) target(host string, via *config.SSHTarget) *config.SSHTarget {
	return &config.SSHTarget{Host: host, Address: "127.0.0.1", Port: s.port, User: "iann", Via: via}
}

func newManager(t *testing.T, policy string) *Manager {
	t.Helper()
	m, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.SetConfig(config.SSHGlobal{HostKeyPolicy: policy, ConnectTimeout: config.Duration(5 * time.Second)})
	return m
}

func TestRunViaJumpHost(t *testing.T) {
	m := newManager(t, "tofu")
	bastion := startSSH(t, "bastion", true)
	target := startSSH(t, "target", false)
	jump := bastion.target("bastion", nil)
	tt := target.target("db01", jump)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		r, err := m.Run(ctx, tt, "uptime")
		if err != nil {
			t.Fatal(err)
		}
		if r.Stdout != "target: uptime\n" {
			t.Fatalf("ran %q", r.Stdout)
		}
	}
	// One tunnel and one login to each, however many checks ran.
	if f, l := bastion.forwards.Load(), target.logins.Load(); f != 1 || l != 1 {
		t.Errorf("forwards %d, target logins %d: the connection is not pooled", f, l)
	}
	// Both host keys were learned, the target's under its own address.
	if len(m.Known()) != 2 {
		t.Errorf("known keys: %v", m.Known())
	}
	// The jump host's connection counts as in use while the target's is.
	m.mu.Lock()
	jp, tp := m.clients[jump.PoolKey()], m.clients[tt.PoolKey()]
	m.mu.Unlock()
	if jp == nil || tp == nil || tp.via != jp {
		t.Fatalf("pool: jump %v target %v", jp, tp)
	}
	jp.used = time.Now().Add(-time.Hour)
	if _, err := m.Run(ctx, tt, "x"); err != nil || time.Since(jp.used) > time.Minute {
		t.Errorf("the jump host connection was not touched: %v", err)
	}
	// The same address directly is another connection.
	if _, err := m.Run(ctx, target.target("db01", nil), "x"); err != nil || target.logins.Load() != 2 {
		t.Errorf("direct: %v, logins %d", err, target.logins.Load())
	}
}

func TestRunViaChain(t *testing.T) {
	m := newManager(t, "insecure")
	outer := startSSH(t, "outer", true)
	inner := startSSH(t, "inner", true)
	target := startSSH(t, "target", false)
	tt := target.target("app", inner.target("inner", outer.target("outer", nil)))
	r, err := m.Run(context.Background(), tt, "id")
	if err != nil || r.Stdout != "target: id\n" {
		t.Fatalf("%q %v", r.Stdout, err)
	}
	if outer.forwards.Load() != 1 || inner.forwards.Load() != 1 {
		t.Errorf("forwards outer %d inner %d", outer.forwards.Load(), inner.forwards.Load())
	}
}

func TestViaErrors(t *testing.T) {
	m := newManager(t, "insecure")
	ctx := context.Background()
	noFwd := startSSH(t, "bastion", false)
	target := startSSH(t, "target", false)
	_, err := m.Run(ctx, target.target("db01", noFwd.target("bastion", nil)), "x")
	if err == nil || !strings.Contains(err.Error(), "refused to forward") || !strings.Contains(err.(*Error).Hint, "AllowTcpForwarding") {
		t.Fatalf("forwarding disabled: %v", err)
	}
	// A port nothing listens on, seen from the jump host.
	fwd := startSSH(t, "bastion2", true)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	dead := &config.SSHTarget{Host: "gone", Address: "127.0.0.1", Port: closed, User: "iann", Via: fwd.target("bastion2", nil)}
	_, err = m.Run(ctx, dead, "x")
	if err == nil || !strings.Contains(err.Error(), "could not connect") {
		t.Fatalf("closed port: %v", err)
	}
	// The jump host itself down: the error names it.
	down := &config.SSHTarget{Host: "down", Address: "127.0.0.1", Port: closed, User: "iann"}
	_, err = m.Run(ctx, target.target("db01", down), "x")
	if err == nil || !strings.HasPrefix(err.Error(), "jump host iann@127.0.0.1:") {
		t.Fatalf("jump host down: %v", err)
	}
}

// Docker connections with via reach a socket on the jump host.
func TestDialSocketViaJumpHost(t *testing.T) {
	m := newManager(t, "insecure")
	bastion := startSSH(t, "bastion", true)
	sock := filepath.Join(t.TempDir(), "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err == nil {
			io.WriteString(c, "hello from the socket")
			c.Close()
		}
	}()
	c, err := m.Dial(context.Background(), bastion.target("bastion", nil), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(c)
	if string(b) != "hello from the socket" {
		t.Fatalf("read %q", b)
	}
}

func TestDiagnoseVia(t *testing.T) {
	m := newManager(t, "insecure")
	bastion := startSSH(t, "bastion", true)
	target := startSSH(t, "target", false)
	steps := m.Diagnose(context.Background(), target.target("db01", bastion.target("bastion", nil)))
	var names []string
	for _, s := range steps {
		if !s.OK {
			t.Errorf("step failed: %+v", s)
		}
		names = append(names, strings.SplitN(s.Step, " ", 3)[0]+" "+strings.SplitN(s.Step, " ", 3)[1])
	}
	if got := strings.Join(names, ", "); got != "Jump host, TCP connect, SSH login, Run command" {
		t.Errorf("steps: %s", got)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	steps = m.Diagnose(context.Background(), &config.SSHTarget{Host: "gone", Address: "127.0.0.1", Port: closed, User: "iann", Via: bastion.target("bastion", nil)})
	last := steps[len(steps)-1]
	if last.OK || !strings.HasPrefix(last.Step, "TCP connect") || !strings.Contains(last.Step, "from bastion") {
		t.Errorf("closed port: %+v", steps)
	}
}
