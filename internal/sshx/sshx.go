// Package sshx runs commands on remote hosts over SSH with automatic key
// management, trust-on-first-use host keys and connection pooling.
package sshx

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/status"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// Error is a classified SSH failure with an operator-friendly hint.
type Error = status.ExecError

// KnownKey is a trusted host key.
type KnownKey struct {
	HostPort    string    `json:"host_port"`
	Type        string    `json:"type"`
	Key         string    `json:"key"`
	Fingerprint string    `json:"fingerprint"`
	Added       time.Time `json:"added"`
	AddedBy     string    `json:"added_by"`
}

// PendingKey is a host key awaiting operator approval.
type PendingKey struct {
	HostPort       string    `json:"host_port"`
	Hosts          []string  `json:"hosts"`
	Type           string    `json:"type"`
	Key            string    `json:"key"`
	Fingerprint    string    `json:"fingerprint"`
	Reason         string    `json:"reason"` // unknown | changed
	OldFingerprint string    `json:"old_fingerprint,omitempty"`
	Seen           time.Time `json:"seen"`
}

// Manager owns SSH identity, known hosts and pooled connections.
type Manager struct {
	dir     string
	signer  ssh.Signer
	pubLine string

	mu      sync.Mutex
	known   map[string]*KnownKey
	pending map[string]*PendingKey
	clients map[string]*pooled
	dialing map[string]*dialCall // one handshake per host at a time
	cfg     config.SSHGlobal

	OnKeyApproved func(hostPort string)
}

// dialCall is a connection being set up; checks that need the same host
// wait for it instead of each starting a handshake (sshd drops connections
// past MaxStartups, 10 by default, while they are unauthenticated).
type dialCall struct {
	done chan struct{}
	p    *pooled
	err  error
}

type pooled struct {
	client   *ssh.Client
	sem      chan struct{}
	used     time.Time
	hostPort string  // the target's address, for dropping its connections
	via      *pooled // the jump host's connection this one is tunnelled through
}

// touch marks p, and the jump host connections it runs through, as in use,
// so the reaper doesn't close a jump host that other connections need.
func (p *pooled) touch(now time.Time) {
	for q := p; q != nil; q = q.via {
		q.used = now
	}
}

// New loads or creates IANN's SSH identity in dataDir/ssh.
func New(dataDir string) (*Manager, error) {
	dir := filepath.Join(dataDir, "ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	m := &Manager{dir: dir, known: map[string]*KnownKey{}, pending: map[string]*PendingKey{}, clients: map[string]*pooled{}, dialing: map[string]*dialCall{}}
	keyPath := filepath.Join(dir, "id_ed25519")
	data, err := os.ReadFile(keyPath)
	if errors.Is(err, os.ErrNotExist) {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		host, _ := os.Hostname()
		blk, err := ssh.MarshalPrivateKey(priv, "iann@"+host)
		if err != nil {
			return nil, err
		}
		data = pem.EncodeToMemory(blk)
		if err := os.WriteFile(keyPath, data, 0o600); err != nil {
			return nil, err
		}
		log.Printf("ssh: generated new IANN key %s", keyPath)
	} else if err != nil {
		return nil, err
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", keyPath, err)
	}
	m.signer = signer
	host, _ := os.Hostname()
	m.pubLine = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) + " iann@" + host
	_ = os.WriteFile(keyPath+".pub", []byte(m.pubLine+"\n"), 0o644)
	m.load()
	go m.reaper()
	return m, nil
}

// SetConfig applies global SSH settings (on config load/reload).
func (m *Manager) SetConfig(c config.SSHGlobal) {
	m.mu.Lock()
	m.cfg = c
	m.mu.Unlock()
}

// Connections is how many SSH connections are open (pooled).
func (m *Manager) Connections() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.clients)
}

// PublicKey returns IANN's public key in authorized_keys format.
func (m *Manager) PublicKey() string { return m.pubLine }

// Fingerprint returns the SHA256 fingerprint of IANN's own key.
func (m *Manager) Fingerprint() string { return ssh.FingerprintSHA256(m.signer.PublicKey()) }

func (m *Manager) load() {
	if b, err := os.ReadFile(filepath.Join(m.dir, "known_hosts.json")); err == nil {
		var list []*KnownKey
		if json.Unmarshal(b, &list) == nil {
			for _, k := range list {
				m.known[k.HostPort] = k
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(m.dir, "pending.json")); err == nil {
		var list []*PendingKey
		if json.Unmarshal(b, &list) == nil {
			for _, k := range list {
				m.pending[k.HostPort] = k
			}
		}
	}
}

func (m *Manager) saveLocked() {
	known := make([]*KnownKey, 0, len(m.known))
	for _, k := range m.known {
		known = append(known, k)
	}
	sort.Slice(known, func(i, j int) bool { return known[i].HostPort < known[j].HostPort })
	b, _ := json.MarshalIndent(known, "", "  ")
	_ = os.WriteFile(filepath.Join(m.dir, "known_hosts.json"), b, 0o600)
	pend := make([]*PendingKey, 0, len(m.pending))
	for _, k := range m.pending {
		pend = append(pend, k)
	}
	b, _ = json.MarshalIndent(pend, "", "  ")
	_ = os.WriteFile(filepath.Join(m.dir, "pending.json"), b, 0o600)
}

// Known lists trusted host keys.
func (m *Manager) Known() []*KnownKey {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*KnownKey, 0, len(m.known))
	for _, k := range m.known {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].HostPort < out[j].HostPort })
	return out
}

// Pending lists host keys awaiting approval.
func (m *Manager) Pending() []*PendingKey {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*PendingKey, 0, len(m.pending))
	for _, k := range m.pending {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].HostPort < out[j].HostPort })
	return out
}

// Approve trusts a pending key. The fingerprint must match what the
// operator saw, so a key that changes again in the meantime is not accepted.
func (m *Manager) Approve(hostPort, fingerprint, by string) error {
	m.mu.Lock()
	p, ok := m.pending[hostPort]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("no pending key for %s", hostPort)
	}
	if p.Fingerprint != fingerprint {
		m.mu.Unlock()
		return fmt.Errorf("fingerprint mismatch: the key for %s changed again, please review", hostPort)
	}
	m.known[hostPort] = &KnownKey{HostPort: hostPort, Type: p.Type, Key: p.Key, Fingerprint: p.Fingerprint, Added: time.Now(), AddedBy: by}
	delete(m.pending, hostPort)
	m.dropClientsLocked(hostPort)
	m.saveLocked()
	cb := m.OnKeyApproved
	m.mu.Unlock()
	if cb != nil {
		cb(hostPort)
	}
	return nil
}

// Reject discards a pending key.
func (m *Manager) Reject(hostPort string) {
	m.mu.Lock()
	delete(m.pending, hostPort)
	m.saveLocked()
	m.mu.Unlock()
}

// Forget removes a trusted key; the next connection will re-learn it.
func (m *Manager) Forget(hostPort string) {
	m.mu.Lock()
	delete(m.known, hostPort)
	m.dropClientsLocked(hostPort)
	m.saveLocked()
	m.mu.Unlock()
}

func (m *Manager) dropClientsLocked(hostPort string) {
	for k, c := range m.clients {
		if c.hostPort == hostPort {
			c.client.Close()
			delete(m.clients, k)
		}
	}
}

func (m *Manager) hostKeyCallback(t *config.SSHTarget, policy string, acceptNew bool) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		hp := t.HostPort()
		fp := ssh.FingerprintSHA256(key)
		enc := base64.StdEncoding.EncodeToString(key.Marshal())
		if policy == "insecure" {
			return nil
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if k, ok := m.known[hp]; ok {
			if k.Key == enc {
				return nil
			}
			m.addPendingLocked(t, key, fp, enc, "changed", k.Fingerprint)
			return &Error{Kind: status.ErrSSHKey,
				Msg:  fmt.Sprintf("SSH HOST KEY CHANGED for %s: expected %s, got %s", hp, k.Fingerprint, fp),
				Hint: "This may mean the host was rebuilt, or a man-in-the-middle attack. Verify the new fingerprint, then approve it under SSH & Keys."}
		}
		if policy == "tofu" || acceptNew {
			m.known[hp] = &KnownKey{HostPort: hp, Type: key.Type(), Key: enc, Fingerprint: fp, Added: time.Now(), AddedBy: "trust-on-first-use"}
			delete(m.pending, hp)
			m.saveLocked()
			log.Printf("ssh: trusted new host key for %s (%s)", hp, fp)
			return nil
		}
		m.addPendingLocked(t, key, fp, enc, "unknown", "")
		return &Error{Kind: status.ErrSSHKey,
			Msg:  fmt.Sprintf("SSH host key for %s is not trusted yet (%s)", hp, fp),
			Hint: "Approve the key under SSH & Keys (host_key_policy is '" + policy + "')."}
	}
}

func (m *Manager) addPendingLocked(t *config.SSHTarget, key ssh.PublicKey, fp, enc, reason, old string) {
	hp := t.HostPort()
	p, ok := m.pending[hp]
	if !ok || p.Key != enc {
		p = &PendingKey{HostPort: hp, Type: key.Type(), Key: enc, Fingerprint: fp, Reason: reason, OldFingerprint: old}
		m.pending[hp] = p
	}
	p.Seen = time.Now()
	found := false
	for _, h := range p.Hosts {
		if h == t.Host {
			found = true
		}
	}
	if !found {
		p.Hosts = append(p.Hosts, t.Host)
	}
	m.saveLocked()
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

func (m *Manager) authMethods(t *config.SSHTarget, password string) ([]ssh.AuthMethod, error) {
	var signers []ssh.Signer
	if t.KeyFile != "" {
		b, err := os.ReadFile(expandHome(t.KeyFile))
		if err != nil {
			return nil, &Error{Kind: status.ErrConfig, Msg: fmt.Sprintf("cannot read SSH key %s: %v", t.KeyFile, err), Hint: "check ssh.key_file path and permissions"}
		}
		s, err := ssh.ParsePrivateKey(b)
		if err != nil {
			return nil, &Error{Kind: status.ErrConfig, Msg: fmt.Sprintf("cannot parse SSH key %s: %v", t.KeyFile, err), Hint: "passphrase-protected keys must be loaded into ssh-agent instead"}
		}
		signers = append(signers, s)
	}
	signers = append(signers, m.signer)
	if t.UseAgent {
		if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
			if conn, err := net.Dial("unix", sock); err == nil {
				if as, err := agent.NewClient(conn).Signers(); err == nil {
					signers = append(signers, as...)
				}
				conn.Close()
			}
		}
	}
	methods := []ssh.AuthMethod{ssh.PublicKeys(signers...)}
	if password == "" && t.PasswordEnv != "" {
		password = os.Getenv(t.PasswordEnv)
	}
	if password != "" {
		methods = append(methods, ssh.Password(password),
			ssh.KeyboardInteractive(func(_, _ string, qs []string, _ []bool) ([]string, error) {
				ans := make([]string, len(qs))
				for i := range qs {
					ans[i] = password
				}
				return ans, nil
			}))
	}
	return methods, nil
}

func (m *Manager) dial(ctx context.Context, t *config.SSHTarget, password string, acceptNew bool) (*ssh.Client, error) {
	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()
	auth, err := m.authMethods(t, password)
	if err != nil {
		return nil, err
	}
	timeout := cfg.ConnectTimeout.D()
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	cc := &ssh.ClientConfig{User: t.User, Auth: auth, HostKeyCallback: m.hostKeyCallback(t, cfg.HostKeyPolicy, acceptNew), Timeout: timeout}
	var conn net.Conn
	if t.Via != nil {
		// Through the jump host, like ssh -J: its pooled connection opens a
		// TCP channel to the target; IANN logs in to the target over it.
		dctx, cancel := context.WithTimeout(ctx, timeout)
		conn, err = m.Dial(dctx, t.Via, "tcp", t.HostPort())
		cancel()
		if err != nil {
			return nil, viaErr(t, err)
		}
	} else {
		d := net.Dialer{Timeout: timeout}
		conn, err = d.DialContext(ctx, "tcp", t.HostPort())
		if err != nil {
			return nil, classifyDial(t, err)
		}
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	c, chans, reqs, err := ssh.NewClientConn(conn, t.HostPort(), cc)
	if err != nil {
		conn.Close()
		var se *Error
		if errors.As(err, &se) {
			return nil, se
		}
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, &Error{Kind: status.ErrSSHAuth,
				Msg:  fmt.Sprintf("SSH authentication failed for %s@%s", t.User, t.HostPort()),
				Hint: fmt.Sprintf("Install IANN's public key on %s (SSH & Keys > Install key, or 'iann ssh-install %s'), or check the user name.", t.Host, t.Host)}
		}
		hint := "Is an SSH server listening on that port?"
		if errors.Is(err, io.EOF) || strings.Contains(err.Error(), "connection reset") {
			// sshd answered, then hung up: usually during login, after the key
			// or password was accepted.
			hint = "The SSH server closed the connection during login. Its log on the host says why (journalctl -u sshd, or /var/log/auth.log or /var/log/secure): " +
				"often PAM account rules or a leftover /run/nologin (\"System is booting up\"), AllowUsers/DenyUsers, or MaxStartups when many connections arrive at once."
		}
		return nil, &Error{Kind: status.ErrSSHDial, Msg: fmt.Sprintf("SSH handshake with %s failed: %v", t.HostPort(), err), Hint: hint}
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

// viaErr explains a failure to reach t through its jump host.
func viaErr(t *config.SSHTarget, err error) error {
	var se *Error
	if errors.As(err, &se) {
		return err // already explained: the jump host's own failure, or a refused forward
	}
	return &Error{Kind: status.ErrSSHDial, Msg: fmt.Sprintf("jump host %s could not connect to %s: %v", t.Via.HostPort(), t.HostPort(), err),
		Hint: fmt.Sprintf("The address is looked up and dialled from %s: check it from there (nc -z %s %d), and that its sshd allows TCP forwarding (AllowTcpForwarding).", t.Via.Host, t.Address, t.Port)}
}

// Dial opens a connection to addr ("host:port" for tcp, a socket path for
// unix) from the SSH host t, over IANN's pooled connection to t, like ssh
// -L. Docker and kubectl connections with via use it.
func (m *Manager) Dial(ctx context.Context, t *config.SSHTarget, network, addr string) (net.Conn, error) {
	for attempt := 0; ; attempt++ {
		p, err := m.client(ctx, t)
		if err != nil {
			// Say it was the jump host: the caller's own target is another.
			var se *Error
			if errors.As(err, &se) {
				return nil, &Error{Kind: se.Kind, Msg: "jump host " + t.User + "@" + t.HostPort() + ": " + se.Msg, Hint: se.Hint}
			}
			return nil, fmt.Errorf("jump host %s@%s: %w", t.User, t.HostPort(), err)
		}
		c, err := p.client.DialContext(ctx, network, addr)
		if err == nil {
			return c, nil
		}
		var refused *ssh.OpenChannelError
		if errors.As(err, &refused) || ctx.Err() != nil || attempt > 0 {
			if refused != nil && refused.Reason == ssh.Prohibited {
				what := "TCP forwarding (AllowTcpForwarding)"
				if network == "unix" {
					what = "forwarding to sockets (AllowStreamLocalForwarding)"
				}
				return nil, &Error{Kind: status.ErrSSHDial, Msg: fmt.Sprintf("%s refused to forward to %s: %v", t.HostPort(), addr, err),
					Hint: "The SSH server on " + t.Host + " does not allow " + what + " for " + t.User + ": allow it in its sshd_config."}
			}
			return nil, err
		}
		m.drop(t, p) // the pooled connection has gone stale: reconnect once
	}
}

func classifyDial(t *config.SSHTarget, err error) error {
	msg := err.Error()
	e := &Error{Kind: status.ErrSSHDial, Msg: fmt.Sprintf("cannot connect to %s: %v", t.HostPort(), err)}
	switch {
	case strings.Contains(msg, "refused"):
		e.Hint = fmt.Sprintf("Nothing is listening on port %d. Is sshd running on %s?", t.Port, t.Host)
	case strings.Contains(msg, "no such host"):
		e.Hint = fmt.Sprintf("DNS lookup failed for %q. Check the host's address.", t.Address)
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline"):
		e.Hint = "Connection timed out: the host may be down, or a firewall is dropping traffic."
	case strings.Contains(msg, "no route"):
		e.Hint = "No route to host: check networking / VPN."
	}
	return e
}

func (m *Manager) client(ctx context.Context, t *config.SSHTarget) (*pooled, error) {
	key := t.PoolKey()
	m.mu.Lock()
	if p, ok := m.clients[key]; ok {
		p.touch(time.Now())
		m.mu.Unlock()
		return p, nil
	}
	if d, ok := m.dialing[key]; ok {
		m.mu.Unlock()
		select {
		case <-d.done:
			return d.p, d.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	d := &dialCall{done: make(chan struct{})}
	m.dialing[key] = d
	m.mu.Unlock()

	// Not tied to this check's context: other checks are waiting for it.
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dialTimeout(ctx))
	c, err := m.dial(dctx, t, "", false)
	cancel()
	m.mu.Lock()
	delete(m.dialing, key)
	if err == nil {
		d.p = &pooled{client: c, sem: make(chan struct{}, 8), used: time.Now(), hostPort: t.HostPort()}
		if t.Via != nil {
			d.p.via = m.clients[t.Via.PoolKey()]
		}
		m.clients[key] = d.p
	}
	d.err = err
	m.mu.Unlock()
	close(d.done)
	return d.p, d.err
}

// dialTimeout is how long the shared dial may take: the caller's deadline,
// within 5s to 30s.
func dialTimeout(ctx context.Context) time.Duration {
	t := 30 * time.Second
	if dl, ok := ctx.Deadline(); ok {
		t = time.Until(dl)
	}
	return min(max(t, 5*time.Second), 30*time.Second)
}

func (m *Manager) drop(t *config.SSHTarget, p *pooled) {
	key := t.PoolKey()
	m.mu.Lock()
	if cur, ok := m.clients[key]; ok && cur == p {
		delete(m.clients, key)
	}
	m.mu.Unlock()
	p.client.Close()
}

func (m *Manager) reaper() {
	for range time.Tick(time.Minute) {
		m.mu.Lock()
		for k, p := range m.clients {
			if time.Since(p.used) > 10*time.Minute {
				p.client.Close()
				delete(m.clients, k)
			}
		}
		m.mu.Unlock()
	}
}

// ExecResult is the raw outcome of a remote command.
type ExecResult = status.ExecResult

// Run executes cmd on the target. A non-zero exit status is not an error.
func (m *Manager) Run(ctx context.Context, t *config.SSHTarget, cmd string) (ExecResult, error) {
	for attempt, busy := 0, 0; attempt < 2; {
		p, err := m.client(ctx, t)
		if err != nil {
			return ExecResult{}, err
		}
		select {
		case p.sem <- struct{}{}:
		case <-ctx.Done():
			return ExecResult{}, &Error{Kind: status.ErrTimeout, Msg: "timed out waiting for a free SSH session on " + t.Host}
		}
		res, err, retry := m.runOn(ctx, p, cmd)
		<-p.sem
		var refused *ssh.OpenChannelError
		if errors.As(err, &refused) && busy < 20 {
			// The host refused a session (sshd's MaxSessions, which can count
			// sessions IANN has just closed). The connection is fine and other
			// checks are using it: wait for one to finish and try again.
			busy++
			select {
			case <-time.After(time.Duration(50*busy) * time.Millisecond):
				continue
			case <-ctx.Done():
				return ExecResult{}, &Error{Kind: status.ErrTimeout, Msg: "timed out waiting for " + t.Host + " to allow another SSH session (MaxSessions in sshd_config)"}
			}
		}
		if refused != nil {
			return ExecResult{}, &Error{Kind: status.ErrExec, Msg: "the host keeps refusing SSH sessions: " + refused.Error(),
				Hint: "sshd allows MaxSessions (default 10) sessions per connection; IANN uses up to 8. Check MaxSessions in sshd_config on the host."}
		}
		if retry {
			m.drop(t, p)
			attempt++
			continue
		}
		return res, err
	}
	return ExecResult{}, &Error{Kind: status.ErrSSHDial, Msg: "SSH connection to " + t.Host + " keeps dropping"}
}

func (m *Manager) runOn(ctx context.Context, p *pooled, cmd string) (ExecResult, error, bool) {
	sess, err := p.client.NewSession()
	if err != nil {
		var refused *ssh.OpenChannelError
		if errors.As(err, &refused) {
			return ExecResult{}, err, false // the connection works; the host said no
		}
		return ExecResult{}, err, true // stale connection: reconnect once
	}
	defer sess.Close()
	var stdout, stderr bytes.Buffer
	sess.Stdout = &limitWriter{w: &stdout, n: 1 << 20}
	sess.Stderr = &limitWriter{w: &stderr, n: 64 << 10}
	done := make(chan error, 1)
	go func() { done <- sess.Run(cmd) }()
	select {
	case err = <-done:
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		sess.Close()
		return ExecResult{Stdout: stdout.String(), Stderr: stderr.String()}, &Error{Kind: status.ErrTimeout, Msg: "remote command timed out"}, false
	}
	res := ExecResult{Stdout: stdout.String(), Stderr: stderr.String()}
	if err != nil {
		var ee *ssh.ExitError
		if errors.As(err, &ee) {
			res.ExitCode = ee.ExitStatus()
			return res, nil, false
		}
		var missing *ssh.ExitMissingError
		if errors.As(err, &missing) {
			res.ExitCode = 3
			return res, &Error{Kind: status.ErrExec, Msg: "remote command exited without a status (killed?)"}, false
		}
		if errors.Is(err, io.EOF) {
			return res, err, true
		}
		return res, &Error{Kind: status.ErrExec, Msg: err.Error()}, false
	}
	return res, nil, false
}

type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.n <= 0 {
		return len(p), nil
	}
	q := p
	if len(q) > l.n {
		q = q[:l.n]
	}
	l.n -= len(q)
	_, err := l.w.Write(q)
	return len(p), err
}

// Install copies IANN's public key into the target's authorized_keys using
// a one-off password login. New host keys are accepted (the operator is
// actively setting the host up) unless a known key has changed.
func (m *Manager) Install(ctx context.Context, t *config.SSHTarget, password string) error {
	c, err := m.dial(ctx, t, password, true)
	if err != nil {
		return err
	}
	defer c.Close()
	sess, err := c.NewSession()
	if err != nil {
		return err
	}
	defer sess.Close()
	key := strings.ReplaceAll(m.pubLine, "'", "")
	script := fmt.Sprintf(`umask 077; mkdir -p ~/.ssh && touch ~/.ssh/authorized_keys && (grep -qF '%s' ~/.ssh/authorized_keys || echo '%s' >> ~/.ssh/authorized_keys) && chmod 700 ~/.ssh && chmod 600 ~/.ssh/authorized_keys && echo IANN_KEY_OK`,
		strings.Fields(key)[1], key)
	out, err := sess.CombinedOutput(script)
	if err != nil || !strings.Contains(string(out), "IANN_KEY_OK") {
		return &Error{Kind: status.ErrExec, Msg: fmt.Sprintf("failed to install key: %v %s", err, strings.TrimSpace(string(out)))}
	}
	m.mu.Lock()
	m.dropClientsLocked(t.HostPort())
	m.mu.Unlock()
	return nil
}

// Exec runs one command over a new, unpooled connection, logging in with
// password (if given) as well as IANN's keys. Like Install it is started by
// an operator who is setting the host up, so a new host key is trusted
// unless a known key has changed. The host wizard uses it to discover a
// host before it is in the configuration.
func (m *Manager) Exec(ctx context.Context, t *config.SSHTarget, password, cmd string) (ExecResult, error) {
	c, err := m.dial(ctx, t, password, true)
	if err != nil {
		return ExecResult{}, err
	}
	defer c.Close()
	res, err, _ := m.runOn(ctx, &pooled{client: c}, cmd)
	return res, err
}

// DiagStep is one step of a connection diagnosis.
type DiagStep = status.DiagStep

func (m *Manager) Diagnose(ctx context.Context, t *config.SSHTarget) []DiagStep {
	var steps []DiagStep
	if t.Via != nil {
		// Through a jump host: the target is looked up and reached from there.
		var ok bool
		if steps, ok = m.diagnoseVia(ctx, t.Via, "tcp", t.HostPort()); !ok {
			return steps
		}
		return m.diagnoseLogin(ctx, t, steps)
	}
	addrs, err := net.DefaultResolver.LookupHost(ctx, t.Address)
	if err != nil {
		return append(steps, DiagStep{Step: "DNS lookup " + t.Address, Detail: err.Error(), Hint: "check the host's 'address'"})
	}
	steps = append(steps, DiagStep{Step: "DNS lookup " + t.Address, OK: true, Detail: strings.Join(addrs, ", ")})
	d := net.Dialer{Timeout: 5 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", t.HostPort())
	if err != nil {
		e := classifyDial(t, err).(*Error)
		return append(steps, DiagStep{Step: "TCP connect " + t.HostPort(), Detail: err.Error(), Hint: e.Hint})
	}
	conn.Close()
	steps = append(steps, DiagStep{Step: "TCP connect " + t.HostPort(), OK: true, Detail: "port open"})
	return m.diagnoseLogin(ctx, t, steps)
}

// DiagnoseVia checks the way to addr through the jump host via: logging in
// to it (each jump host of its own, in turn), then opening addr from it.
// ok reports whether addr could be opened.
func (m *Manager) DiagnoseVia(ctx context.Context, via *config.SSHTarget, network, addr string) ([]DiagStep, bool) {
	return m.diagnoseVia(ctx, via, network, addr)
}

func (m *Manager) diagnoseVia(ctx context.Context, via *config.SSHTarget, network, addr string) ([]DiagStep, bool) {
	var steps []DiagStep
	name := "Jump host " + via.User + "@" + via.HostPort() + via.Route()
	if _, err := m.client(ctx, via); err != nil {
		var se *Error
		hint := ""
		if errors.As(err, &se) {
			hint = se.Hint
		}
		return append(steps, DiagStep{Step: name, Detail: err.Error(), Hint: hint}), false
	}
	steps = append(steps, DiagStep{Step: name, OK: true, Detail: "logged in"})
	what := "TCP connect " + addr + " from " + via.Host
	if network == "unix" {
		what = "Open " + addr + " on " + via.Host
	}
	c, err := m.Dial(ctx, via, network, addr)
	if err != nil {
		var se *Error
		hint := fmt.Sprintf("%s could not open it: check the address as seen from %s, and that it is listening there.", via.Host, via.Host)
		if errors.As(err, &se) && se.Hint != "" {
			hint = se.Hint
		}
		return append(steps, DiagStep{Step: what, Detail: err.Error(), Hint: hint}), false
	}
	c.Close()
	return append(steps, DiagStep{Step: what, OK: true, Detail: "open"}), true
}

func (m *Manager) diagnoseLogin(ctx context.Context, t *config.SSHTarget, steps []DiagStep) []DiagStep {
	m.mu.Lock()
	m.dropClientsLocked(t.HostPort())
	m.mu.Unlock()
	res, err := m.Run(ctx, t, "echo IANN_OK; uname -srm 2>/dev/null || ver")
	if err != nil {
		var se *Error
		hint := ""
		if errors.As(err, &se) {
			hint = se.Hint
		}
		return append(steps, DiagStep{Step: "SSH login as " + t.User, Detail: err.Error(), Hint: hint})
	}
	steps = append(steps, DiagStep{Step: "SSH login as " + t.User, OK: true, Detail: "authenticated"})
	out := strings.TrimSpace(strings.Replace(res.Stdout, "IANN_OK", "", 1))
	steps = append(steps, DiagStep{Step: "Run command", OK: res.ExitCode == 0, Detail: out})
	return steps
}
