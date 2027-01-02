package conn

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iann/iann/internal/config"
)

// kubectl has no way to tunnel through SSH itself, but it honours
// HTTPS_PROXY with a socks5:// URL. For kubectl.via IANN runs a SOCKS5
// proxy on 127.0.0.1 that opens every connection from the via host over
// IANN's pooled SSH connection to it, and points kubectl at it. The API
// server's name is looked up on the via host, and TLS is end to end between
// kubectl and the API server, so the kubeconfig needs no change.
//
// Any local program could connect to a port on 127.0.0.1, so the proxy
// requires a username and password (RFC 1929), random per proxy, which only
// the kubectl processes IANN starts are given (in their environment).

type socksProxy struct {
	ln         net.Listener
	user, pass string
	via        atomic.Pointer[config.SSHTarget] // the latest target (config reloads)
	dial       sshDialer
}

// URL is the proxy's socks5:// URL, with its credentials.
func (p *socksProxy) URL() string {
	return (&url.URL{Scheme: "socks5", User: url.UserPassword(p.user, p.pass), Host: p.ln.Addr().String()}).String()
}

type socksProxies struct {
	mu      sync.Mutex
	proxies map[string]*socksProxy // by the via host's PoolKey
	dial    sshDialer
}

func newSocksProxies(dial sshDialer) *socksProxies {
	return &socksProxies{proxies: map[string]*socksProxy{}, dial: dial}
}

// get returns the proxy for via, starting it the first time.
func (s *socksProxies) get(via *config.SSHTarget) (*socksProxy, error) {
	if s.dial == nil {
		return nil, errors.New("no SSH connections available for kubectl.via")
	}
	key := via.PoolKey()
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.proxies[key]; ok {
		p.via.Store(via)
		return p, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &socksProxy{ln: ln, user: "iann", pass: randHex(24), dial: s.dial}
	p.via.Store(via)
	s.proxies[key] = p
	go p.serve()
	return p, nil
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (p *socksProxy) serve() {
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		go p.handle(c)
	}
}

// SOCKS5 replies (RFC 1928).
const (
	socksOK         = 0
	socksRefused    = 5
	socksBadCommand = 7
	socksBadAddress = 8
)

func (p *socksProxy) handle(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	target, err := p.handshake(c)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	out, err := p.dial(ctx, p.via.Load(), "tcp", target)
	cancel()
	if err != nil {
		log.Printf("kubectl.via: %v", err)
		reply(c, socksRefused)
		return
	}
	defer out.Close()
	if reply(c, socksOK) != nil {
		return
	}
	_ = c.SetDeadline(time.Time{})
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(out, c); done <- struct{}{} }()
	go func() { _, _ = io.Copy(c, out); done <- struct{}{} }()
	<-done
}

// handshake reads the greeting, checks the credentials and returns the
// CONNECT request's host:port.
func (p *socksProxy) handshake(c net.Conn) (string, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil || hdr[0] != 5 {
		return "", errors.New("not SOCKS5")
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(c, methods); err != nil {
		return "", err
	}
	hasUserPass := false
	for _, m := range methods {
		hasUserPass = hasUserPass || m == 2
	}
	if !hasUserPass {
		_, _ = c.Write([]byte{5, 0xff}) // no acceptable method: a password is required
		return "", errors.New("no username/password offered")
	}
	if _, err := c.Write([]byte{5, 2}); err != nil {
		return "", err
	}
	// RFC 1929: VER=1, ULEN, UNAME, PLEN, PASSWD.
	user, err := readField(c, true)
	if err != nil {
		return "", err
	}
	pass, err := readField(c, false)
	if err != nil {
		return "", err
	}
	ok := subtle.ConstantTimeCompare([]byte(user), []byte(p.user))&subtle.ConstantTimeCompare([]byte(pass), []byte(p.pass)) == 1
	if !ok {
		_, _ = c.Write([]byte{1, 1})
		return "", errors.New("bad credentials")
	}
	if _, err := c.Write([]byte{1, 0}); err != nil {
		return "", err
	}
	var req [4]byte // VER CMD RSV ATYP
	if _, err := io.ReadFull(c, req[:]); err != nil || req[0] != 5 {
		return "", errors.New("bad request")
	}
	if req[1] != 1 {
		reply(c, socksBadCommand)
		return "", errors.New("only CONNECT")
	}
	var host string
	switch req[3] {
	case 1, 4: // IPv4, IPv6
		n := 4
		if req[3] == 4 {
			n = 16
		}
		ip := make([]byte, n)
		if _, err := io.ReadFull(c, ip); err != nil {
			return "", err
		}
		host = net.IP(ip).String()
	case 3: // a name, looked up on the via host
		var l [1]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return "", err
		}
		b := make([]byte, l[0])
		if _, err := io.ReadFull(c, b); err != nil {
			return "", err
		}
		host = string(b)
	default:
		reply(c, socksBadAddress)
		return "", errors.New("bad address type")
	}
	var port [2]byte
	if _, err := io.ReadFull(c, port[:]); err != nil {
		return "", err
	}
	return net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(port[:])))), nil
}

// readField reads a version byte (first only) or nothing, then a
// length-prefixed string.
func readField(c net.Conn, withVersion bool) (string, error) {
	if withVersion {
		var v [1]byte
		if _, err := io.ReadFull(c, v[:]); err != nil || v[0] != 1 {
			return "", fmt.Errorf("bad auth version")
		}
	}
	var l [1]byte
	if _, err := io.ReadFull(c, l[:]); err != nil {
		return "", err
	}
	b := make([]byte, l[0])
	_, err := io.ReadFull(c, b)
	return string(b), err
}

func reply(c net.Conn, code byte) error {
	_, err := c.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0})
	return err
}
