// Package conn runs commands on a host through its connection: ssh,
// docker, kubectl or winrm (see config.ConnTarget). Checks call Run; the
// web UI and the connection builtin call Test and Diagnose.
package conn

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/sshx"
	"github.com/iann/iann/internal/status"
	"github.com/iann/iann/internal/winrm"
)

// Step is one line of a connection diagnosis.
type Step = status.DiagStep

// Manager owns the connections of every type. ssh connections are pooled by
// sshx, winrm shells by winrm; docker keeps one HTTP client per socket.
type Manager struct {
	SSH    *sshx.Manager
	docker *dockerClients
	winrm  *winrm.Pool
	socks  *socksProxies // kubectl.via
}

// New returns a Manager that uses ssh for SSH connections.
func New(ssh *sshx.Manager) *Manager {
	m := &Manager{SSH: ssh, docker: newDockerClients(ssh), winrm: winrm.NewPool(), socks: newSocksProxies(nil)}
	if ssh != nil {
		m.socks = newSocksProxies(ssh.Dial)
	}
	return m
}

// Run executes cmd on the target. A command that runs and exits non-zero is
// not an error; failing to run it is a *status.ExecError. On Linux targets
// cmd is a POSIX shell command line; on Windows (winrm) it is PowerShell.
func (m *Manager) Run(ctx context.Context, t *config.ConnTarget, cmd string) (status.ExecResult, error) {
	switch t.Type {
	case "ssh":
		return m.SSH.Run(ctx, t.SSH, cmd)
	case "docker":
		return m.docker.run(ctx, t.Docker, cmd)
	case "kubectl":
		return m.runKubectl(ctx, t.Kubectl, cmd)
	case "winrm":
		return m.winrm.Run(ctx, winrmTarget(t.WinRM), cmd)
	}
	return status.ExecResult{}, &status.ExecError{Kind: status.ErrConfig, Msg: fmt.Sprintf("unknown connection type %q", t.Type)}
}

// Test logs in and runs a trivial command, the same on every type.
func (m *Manager) Test(ctx context.Context, t *config.ConnTarget) (time.Duration, error) {
	start := time.Now()
	r, err := m.Run(ctx, t, "echo IANN_OK")
	if err != nil {
		return 0, err
	}
	if !strings.Contains(r.Stdout, "IANN_OK") {
		return 0, &status.ExecError{Kind: status.ErrExec, Msg: fmt.Sprintf("connected to %s, but the test command printed %q (exit code %d) %s", t,
			strings.TrimSpace(r.Stdout), r.ExitCode, strings.TrimSpace(r.Stderr))}
	}
	return time.Since(start), nil
}

// Diagnose tests the connection step by step and says where it fails.
func (m *Manager) Diagnose(ctx context.Context, t *config.ConnTarget) []Step {
	switch t.Type {
	case "ssh":
		return m.SSH.Diagnose(ctx, t.SSH)
	case "docker":
		return m.docker.diagnose(ctx, t.Docker)
	case "kubectl":
		return m.diagnoseKubectl(ctx, t.Kubectl)
	case "winrm":
		return m.winrm.Diagnose(ctx, winrmTarget(t.WinRM))
	}
	return []Step{{Step: "Connection", Detail: "unknown connection type " + t.Type}}
}

func winrmTarget(w *config.WinRMTarget) winrm.Target {
	return winrm.Target{Address: w.Address, Port: w.Port, User: w.User, Password: w.Password(), PasswordEnv: w.PasswordEnv, HTTPS: w.HTTPS,
		Insecure: w.Insecure, CAFile: w.CAFile, Auth: w.Auth, ConnectTimeout: w.ConnectTimeout}
}

// limit caps captured output, like sshx does.
func limit(b []byte, n int) string {
	if len(b) > n {
		b = b[:n]
	}
	return string(b)
}

// stepResult turns a Run outcome into a diagnosis step.
func stepResult(name string, r status.ExecResult, err error) Step {
	if err != nil {
		s := Step{Step: name, Detail: err.Error()}
		if e, ok := err.(*status.ExecError); ok {
			s.Hint = e.Hint
		}
		return s
	}
	out := strings.TrimSpace(r.Stdout)
	if !strings.Contains(out, "IANN_OK") {
		return Step{Step: name, Detail: fmt.Sprintf("printed %q, exit code %d: %s", out, r.ExitCode, strings.TrimSpace(r.Stderr))}
	}
	return Step{Step: name, OK: true, Detail: "IANN_OK"}
}
