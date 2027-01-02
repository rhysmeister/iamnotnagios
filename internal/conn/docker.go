package conn

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/sshx"
	"github.com/iann/iann/internal/status"
)

// The docker connection runs `sh -c CMD` in a container through the Docker
// Engine API (exec create, start, inspect), like `docker exec`, without the
// docker CLI.

// sshDialer opens a connection from an SSH host (sshx.Manager.Dial).
type sshDialer func(ctx context.Context, t *config.SSHTarget, network, addr string) (net.Conn, error)

type dockerClients struct {
	mu          sync.Mutex
	clients     map[string]*http.Client
	sshDial     sshDialer // for docker.via
	diagnoseVia func(ctx context.Context, via *config.SSHTarget, network, addr string) ([]Step, bool)
}

func newDockerClients(ssh *sshx.Manager) *dockerClients {
	d := &dockerClients{clients: map[string]*http.Client{}}
	if ssh != nil {
		d.sshDial, d.diagnoseVia = ssh.Dial, ssh.DiagnoseVia
	}
	return d
}

// socketAddr splits a socket setting into a network and address:
// unix:///var/run/docker.sock, /var/run/docker.sock or tcp://host:2375.
func socketAddr(socket string) (network, addr string) {
	if strings.HasPrefix(socket, "tcp://") {
		return "tcp", strings.TrimPrefix(socket, "tcp://")
	}
	return "unix", strings.TrimPrefix(socket, "unix://")
}

// client returns the HTTP client and base URL for a target's socket. With
// via, the socket is on the via host and is reached through IANN's SSH
// connection to it, like ssh -L.
func (d *dockerClients) client(t *config.DockerTarget) (*http.Client, string) {
	network, addr := socketAddr(t.Socket)
	base := "http://docker"
	if network == "tcp" {
		base = "http://" + addr
	}
	key := t.Socket
	if t.Via != nil {
		key += " via " + t.Via.PoolKey()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if c, ok := d.clients[key]; ok {
		return c, base
	}
	tr := &http.Transport{MaxIdleConnsPerHost: 8, IdleConnTimeout: time.Minute}
	switch via := t.Via; {
	case via != nil:
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return d.sshDial(ctx, via, network, addr)
		}
	case network == "unix":
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dl net.Dialer
			return dl.DialContext(ctx, "unix", addr)
		}
	}
	c := &http.Client{Transport: tr}
	d.clients[key] = c
	return c, base
}

func dockerErr(t *config.DockerTarget, err error) error {
	msg := err.Error()
	e := &status.ExecError{Kind: status.ErrConnDial, Msg: fmt.Sprintf("cannot reach the Docker API at %s: %v", t.Socket, err)}
	if v := t.Via; v != nil {
		e.Msg = fmt.Sprintf("cannot reach the Docker API at %s on %s: %v", t.Socket, v.Host, err)
		var se *status.ExecError
		if errors.As(err, &se) && se.Hint != "" {
			e.Kind, e.Hint = se.Kind, se.Hint // the SSH connection to the via host, or its sshd
			if strings.HasPrefix(se.Msg, "jump host ") {
				e.Msg = "docker.via " + se.Msg
			}
			return e
		}
		e.Hint = fmt.Sprintf("IANN opens %s on %s as SSH user %s: is Docker running there, is this its socket, and may %s use it (the docker group)? "+
			"sshd gives the same answer when it doesn't allow forwarding to sockets (AllowStreamLocalForwarding, or AllowTcpForwarding for tcp://).", t.Socket, v.Host, v.User, v.User)
		return e
	}
	switch {
	case strings.Contains(msg, "permission denied"):
		e.Kind = status.ErrConnAuth
		e.Hint = "IANN may not use the Docker socket: add IANN's user to the docker group, or (in a container) mount the socket and match its group."
	case strings.Contains(msg, "no such file") || strings.Contains(msg, "refused"):
		e.Hint = "Is Docker running on the IANN server, and is this its socket? Set docker.socket (or DOCKER_HOST) otherwise."
	}
	return e
}

// call makes one API request and decodes a JSON answer into out (if not nil).
func (d *dockerClients) call(ctx context.Context, t *config.DockerTarget, method, path string, body, out any) (int, error) {
	c, base := d.client(t)
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, &status.ExecError{Kind: status.ErrTimeout, Msg: "docker exec timed out"}
		}
		return 0, dockerErr(t, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var m struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &m)
		return resp.StatusCode, apiError(t, resp.StatusCode, m.Message)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return resp.StatusCode, fmt.Errorf("docker API: %v", err)
		}
	}
	return resp.StatusCode, nil
}

func apiError(t *config.DockerTarget, code int, msg string) error {
	e := &status.ExecError{Kind: status.ErrConnDial, Msg: fmt.Sprintf("docker: %s (HTTP %d)", msg, code)}
	switch code {
	case http.StatusNotFound:
		e.Msg = fmt.Sprintf("docker: no container %q", t.Container)
		e.Hint = "Check the container name (docker ps) and the host's docker.container (it defaults to the host's address)."
	case http.StatusConflict:
		e.Msg = fmt.Sprintf("docker: container %q is not running", t.Container)
		e.Hint = "Start the container, or check why it stopped: docker logs " + t.Container
	}
	return e
}

func (d *dockerClients) run(ctx context.Context, t *config.DockerTarget, cmd string) (status.ExecResult, error) {
	var created struct {
		ID string `json:"Id"`
	}
	spec := map[string]any{"AttachStdout": true, "AttachStderr": true, "Cmd": []string{"/bin/sh", "-c", cmd}}
	if t.User != "" {
		spec["User"] = t.User
	}
	if _, err := d.call(ctx, t, "POST", "/containers/"+url.PathEscape(t.Container)+"/exec", spec, &created); err != nil {
		return status.ExecResult{}, err
	}
	c, base := d.client(t)
	b, _ := json.Marshal(map[string]bool{"Detach": false, "Tty": false})
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/exec/"+created.ID+"/start", bytes.NewReader(b))
	if err != nil {
		return status.ExecResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return status.ExecResult{}, &status.ExecError{Kind: status.ErrTimeout, Msg: "docker exec timed out"}
		}
		return status.ExecResult{}, dockerErr(t, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return status.ExecResult{}, apiError(t, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var stdout, stderr bytes.Buffer
	if err := demux(resp.Body, &stdout, &stderr); err != nil {
		if ctx.Err() != nil {
			return status.ExecResult{Stdout: limit(stdout.Bytes(), 1<<20), Stderr: limit(stderr.Bytes(), 64<<10)},
				&status.ExecError{Kind: status.ErrTimeout, Msg: "docker exec timed out"}
		}
		return status.ExecResult{}, &status.ExecError{Kind: status.ErrExec, Msg: "docker exec: " + err.Error()}
	}
	var info struct {
		ExitCode int  `json:"ExitCode"`
		Running  bool `json:"Running"`
	}
	if _, err := d.call(ctx, t, "GET", "/exec/"+created.ID+"/json", nil, &info); err != nil {
		return status.ExecResult{}, err
	}
	res := status.ExecResult{Stdout: limit(stdout.Bytes(), 1<<20), Stderr: limit(stderr.Bytes(), 64<<10), ExitCode: info.ExitCode}
	if (res.ExitCode == 126 || res.ExitCode == 127) && strings.Contains(res.Stdout+res.Stderr, "OCI runtime exec failed") {
		return res, &status.ExecError{Kind: status.ErrExec, Msg: fmt.Sprintf("docker: container %q has no /bin/sh", t.Container),
			Hint: "IANN runs checks with /bin/sh in the container. Distroless and scratch images have no shell: monitor them from outside (tcp, http) instead."}
	}
	return res, nil
}

// demux splits Docker's multiplexed stream: frames of an 8-byte header
// (stream 1 = stdout, 2 = stderr; big-endian payload size) and payload.
func demux(r io.Reader, stdout, stderr *bytes.Buffer) error {
	var hdr [8]byte
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		n := int64(binary.BigEndian.Uint32(hdr[4:]))
		w := io.Discard
		switch hdr[0] {
		case 1:
			if stdout.Len() < 1<<20 {
				w = stdout
			}
		case 2:
			if stderr.Len() < 64<<10 {
				w = stderr
			}
		}
		if _, err := io.CopyN(w, r, n); err != nil {
			return err
		}
	}
}

func (d *dockerClients) diagnose(ctx context.Context, t *config.DockerTarget) []Step {
	var steps []Step
	var ver struct {
		Version string `json:"Version"`
	}
	name := "Docker API " + t.Socket
	if t.Via != nil {
		// Through the via host: log in to it, then open the socket there.
		network, addr := socketAddr(t.Socket)
		st, ok := d.diagnoseVia(ctx, t.Via, network, addr)
		if steps = append(steps, st...); !ok {
			return steps
		}
		name += " on " + t.Via.Host
	}
	if _, err := d.call(ctx, t, "GET", "/version", nil, &ver); err != nil {
		return append(steps, stepErr(name, err))
	}
	steps = append(steps, Step{Step: name, OK: true, Detail: "Docker " + ver.Version})
	var ci struct {
		State struct {
			Status  string `json:"Status"`
			Running bool   `json:"Running"`
		} `json:"State"`
		Config struct {
			Image string `json:"Image"`
		} `json:"Config"`
	}
	name = "Container " + t.Container
	if _, err := d.call(ctx, t, "GET", "/containers/"+url.PathEscape(t.Container)+"/json", nil, &ci); err != nil {
		return append(steps, stepErr(name, err))
	}
	if !ci.State.Running {
		return append(steps, Step{Step: name, Detail: ci.State.Status, Hint: "Start the container: docker start " + t.Container})
	}
	steps = append(steps, Step{Step: name, OK: true, Detail: "running, image " + ci.Config.Image})
	r, err := d.run(ctx, t, "echo IANN_OK")
	return append(steps, stepResult("Run a command (/bin/sh)", r, err))
}

func stepErr(name string, err error) Step {
	s := Step{Step: name, Detail: err.Error()}
	if e, ok := err.(*status.ExecError); ok {
		s.Hint = e.Hint
	}
	return s
}
