package conn

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strings"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/status"
)

// The kubectl connection runs `kubectl exec POD -- /bin/sh -c CMD`. kubectl
// exits with the command's exit code; its own failures (no such pod,
// forbidden, unreachable API server) are told apart by what it prints.

func kubectlArgs(t *config.KubectlTarget, rest ...string) []string {
	var a []string
	if t.Kubeconfig != "" {
		a = append(a, "--kubeconfig", t.Kubeconfig)
	}
	if t.Context != "" {
		a = append(a, "--context", t.Context)
	}
	a = append(a, "--namespace", t.Namespace)
	return append(a, rest...)
}

func execArgs(t *config.KubectlTarget, cmd string) []string {
	a := []string{"exec", t.Pod}
	if t.Container != "" {
		a = append(a, "--container", t.Container)
	}
	return kubectlArgs(t, append(a, "--", "/bin/sh", "-c", cmd)...)
}

func (m *Manager) runKubectl(ctx context.Context, t *config.KubectlTarget, cmd string) (status.ExecResult, error) {
	return m.runKubectlArgs(ctx, t, execArgs(t, cmd))
}

// kubectlEnv is kubectl's environment: IANN's own, or with kubectl.via, one
// that sends kubectl through the SOCKS5 proxy to the via host (and nothing
// else: proxy settings of IANN's own are dropped).
func (m *Manager) kubectlEnv(t *config.KubectlTarget) ([]string, error) {
	if t.Via == nil {
		return nil, nil // inherit
	}
	p, err := m.socks.get(t.Via)
	if err != nil {
		return nil, &status.ExecError{Kind: status.ErrConfig, Msg: "kubectl.via: cannot start the SOCKS proxy: " + err.Error()}
	}
	var env []string
	for _, e := range os.Environ() {
		name, _, _ := strings.Cut(e, "=")
		switch strings.ToUpper(name) {
		case "HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY":
			continue
		}
		env = append(env, e)
	}
	u := p.URL()
	return append(env, "HTTPS_PROXY="+u, "HTTP_PROXY="+u, "NO_PROXY="), nil
}

func (m *Manager) runKubectlArgs(ctx context.Context, t *config.KubectlTarget, args []string) (status.ExecResult, error) {
	env, err := m.kubectlEnv(t)
	if err != nil {
		return status.ExecResult{}, err
	}
	c := exec.CommandContext(ctx, t.Binary, args...)
	c.Env = env
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	err = c.Run()
	res := status.ExecResult{Stdout: limit(stdout.Bytes(), 1<<20), Stderr: limit(stderr.Bytes(), 64<<10)}
	if ctx.Err() != nil {
		return res, &status.ExecError{Kind: status.ErrTimeout, Msg: "kubectl exec timed out"}
	}
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return res, &status.ExecError{Kind: status.ErrConfig, Msg: fmt.Sprintf("cannot run %s: %v", t.Binary, err),
				Hint: "Install kubectl on the IANN server, or set kubectl.binary to its path."}
		}
		res.ExitCode = ee.ExitCode()
		if e := kubectlFailure(t, res); e != nil {
			return res, e
		}
	}
	return res, nil
}

// kubectlFailure recognises kubectl's own errors, which it prints to stderr
// and reports with exit code 1, as opposed to the command's.
func kubectlFailure(t *config.KubectlTarget, r status.ExecResult) error {
	se := strings.TrimSpace(r.Stderr)
	if r.ExitCode != 1 || strings.TrimSpace(r.Stdout) != "" {
		if (r.ExitCode == 126 || r.ExitCode == 127) && strings.Contains(se, "OCI runtime exec failed") {
			return &status.ExecError{Kind: status.ErrExec, Msg: fmt.Sprintf("kubectl: pod %s has no /bin/sh", t.Pod),
				Hint: "IANN runs checks with /bin/sh in the pod. Distroless images have no shell: monitor the workload from outside, or with the kubernetes: section."}
		}
		return nil
	}
	low := strings.ToLower(se)
	pod := t.Namespace + "/" + t.Pod
	switch {
	case strings.Contains(low, "notfound") || strings.Contains(low, "not found"):
		return &status.ExecError{Kind: status.ErrConnDial, Msg: "kubectl: " + firstLine(se),
			Hint: fmt.Sprintf("Check the pod name and namespace (kubectl get pod -n %s). Pods named by a Deployment change name: monitor them with the kubernetes: section instead.", t.Namespace)}
	case strings.Contains(low, "forbidden"):
		return &status.ExecError{Kind: status.ErrConnAuth, Msg: "kubectl: " + firstLine(se),
			Hint: fmt.Sprintf("The credentials may not exec into %s: RBAC needs create on pods/exec in namespace %s.", pod, t.Namespace)}
	case strings.Contains(low, "unauthorized") || strings.Contains(low, "must be logged in"):
		return &status.ExecError{Kind: status.ErrConnAuth, Msg: "kubectl: " + firstLine(se), Hint: "The kubeconfig's credentials were rejected: refresh them."}
	case strings.Contains(low, "socks connect") || strings.Contains(low, "proxyconnect"):
		hint := "kubectl could not reach the API server through the SOCKS proxy."
		if v := t.Via; v != nil {
			hint = fmt.Sprintf("kubectl reaches the API server through %s (kubectl.via): check that %s can reach the server address in the kubeconfig, and that its sshd allows TCP forwarding. IANN's log has the details.", v.Host, v.Host)
		}
		return &status.ExecError{Kind: status.ErrConnDial, Msg: "kubectl: " + firstLine(se), Hint: hint}
	case strings.Contains(low, "unable to connect") || strings.Contains(low, "connection refused") || strings.Contains(low, "no such host") || strings.Contains(low, "i/o timeout"):
		hint := "kubectl cannot reach the API server: check the context and the network."
		if v := t.Via; v != nil {
			hint = fmt.Sprintf("kubectl reaches the API server through %s (kubectl.via): check the server address in the kubeconfig from there.", v.Host)
		}
		return &status.ExecError{Kind: status.ErrConnDial, Msg: "kubectl: " + firstLine(se), Hint: hint}
	case strings.Contains(low, "context") && strings.Contains(low, "does not exist"), strings.HasPrefix(low, "error: ") && strings.Contains(low, "kubeconfig"):
		return &status.ExecError{Kind: status.ErrConfig, Msg: "kubectl: " + firstLine(se), Hint: "Check kubectl.context and kubectl.kubeconfig (kubectl config get-contexts)."}
	case strings.Contains(low, "container not found") || strings.Contains(low, "is not valid for pod"):
		return &status.ExecError{Kind: status.ErrConfig, Msg: "kubectl: " + firstLine(se), Hint: "Check kubectl.container: it must name a container of the pod."}
	}
	return nil
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

func (m *Manager) diagnoseKubectl(ctx context.Context, t *config.KubectlTarget) []Step {
	var steps []Step
	path, err := exec.LookPath(t.Binary)
	if err != nil {
		return append(steps, Step{Step: "kubectl", Detail: err.Error(), Hint: "Install kubectl on the IANN server, or set kubectl.binary to its path."})
	}
	steps = append(steps, Step{Step: "kubectl", OK: true, Detail: path})
	if t.Via != nil {
		// Through the via host: log in to it, then reach the API server from it.
		if addr := m.kubeServer(ctx, t); addr != "" {
			st, ok := m.SSH.DiagnoseVia(ctx, t.Via, "tcp", addr)
			if steps = append(steps, st...); !ok {
				return steps
			}
		}
	}
	name := "Pod " + t.Namespace + "/" + t.Pod
	r, err := m.runKubectlArgs(ctx, t, kubectlArgs(t, "get", "pod", t.Pod, "-o", "jsonpath={.status.phase}"))
	if err == nil && r.ExitCode != 0 {
		err = &status.ExecError{Kind: status.ErrConnDial, Msg: firstLine(r.Stderr)}
		if e := kubectlFailure(t, r); e != nil {
			err = e
		}
	}
	if err != nil {
		return append(steps, stepErr(name, err))
	}
	phase := strings.TrimSpace(r.Stdout)
	if phase != "Running" {
		return append(steps, Step{Step: name, Detail: "phase " + phase, Hint: "kubectl exec needs a running pod."})
	}
	steps = append(steps, Step{Step: name, OK: true, Detail: "Running"})
	r, err = m.runKubectl(ctx, t, "echo IANN_OK")
	return append(steps, stepResult("Run a command (kubectl exec)", r, err))
}

// kubeServer is the host:port of the API server in t's kubeconfig context,
// or "" if kubectl can't say.
func (m *Manager) kubeServer(ctx context.Context, t *config.KubectlTarget) string {
	c := exec.CommandContext(ctx, t.Binary, kubectlArgs(t, "config", "view", "--minify", "-o", "jsonpath={.clusters[0].cluster.server}")...)
	out, err := c.Output()
	if err != nil {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(string(out)))
	if err != nil || u.Host == "" {
		return ""
	}
	if u.Port() == "" {
		return net.JoinHostPort(u.Hostname(), "443")
	}
	return u.Host
}
