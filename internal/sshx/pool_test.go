package sshx

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/iann/iann/internal/config"
)

// Many checks starting at once on a host with no connection yet (a host
// just added, IANN just started) must share one SSH handshake: sshd drops
// unauthenticated connections past MaxStartups (10 by default).
func TestPoolDialsOncePerHost(t *testing.T) {
	m, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.SetConfig(config.SSHGlobal{HostKeyPolicy: "insecure"})

	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	hostKey, _ := ssh.NewSignerFromKey(priv)
	var handshakes atomic.Int32
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
		handshakes.Add(1)
		time.Sleep(100 * time.Millisecond) // a slow handshake widens the race
		return nil, nil
	}}
	cfg.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for ch := range chans {
					ch.Reject(ssh.Prohibited, "test")
				}
			}()
		}
	}()

	port := ln.Addr().(*net.TCPAddr).Port
	target := &config.SSHTarget{Host: "h", Address: "127.0.0.1", Port: port, User: "iann"}
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err := m.client(ctx, target)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	// One key is offered per handshake; the public key callback runs once
	// for the query and possibly once to sign, per connection.
	if n := handshakes.Load(); n > 2 {
		t.Fatalf("20 concurrent checks made %d auth attempts: they should share one connection", n)
	}
}

// A host that refuses sessions past a limit (sshd's MaxSessions) must not
// make IANN drop the connection, which would kill every other check on it.
func TestRefusedSessionKeepsConnection(t *testing.T) {
	m, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.SetConfig(config.SSHGlobal{HostKeyPolicy: "insecure"})
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	hostKey, _ := ssh.NewSignerFromKey(priv)
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return nil, nil }}
	cfg.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var conns, refused atomic.Int32
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				var open atomic.Int32
				for nch := range chans {
					if open.Add(1) > 3 {
						open.Add(-1)
						refused.Add(1)
						nch.Reject(ssh.Prohibited, "no more sessions")
						continue
					}
					ch, chReqs, err := nch.Accept()
					if err != nil {
						open.Add(-1)
						continue
					}
					go func() {
						defer open.Add(-1)
						for r := range chReqs {
							if r.Type == "exec" {
								r.Reply(true, nil)
								time.Sleep(30 * time.Millisecond)
								ch.Write([]byte("ok\n"))
								ch.SendRequest("exit-status", false, ssh.Marshal(struct{ S uint32 }{0}))
								ch.Close()
								return
							}
							r.Reply(false, nil)
						}
					}()
				}
			}()
		}
	}()
	target := &config.SSHTarget{Host: "h", Address: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, User: "iann"}
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			res, err := m.Run(ctx, target, "true")
			if err == nil && res.Stdout != "ok\n" {
				err = &Error{Msg: "stdout " + res.Stdout}
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if refused.Load() == 0 {
		t.Fatal("the test host never refused a session: the test proves nothing")
	}
	if n := conns.Load(); n != 1 {
		t.Fatalf("%d connections: a refused session must not drop the connection", n)
	}
}
