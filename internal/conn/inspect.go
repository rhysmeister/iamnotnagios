package conn

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/status"
)

// Where is what the container runtime knows about a docker or kubectl
// target's network identity. The host wizard uses it to pick the address
// that IANN's port checks connect to.
type Where struct {
	Name     string   `json:"name"`     // container name (docker) or pod name (kubectl)
	Hostname string   `json:"hostname"` // the container's hostname (docker)
	IPs      []string `json:"ips"`      // container or pod IP addresses
}

// Locate asks Docker or Kubernetes where the target is. Other types have
// an address of their own and return an empty Where.
func (m *Manager) Locate(ctx context.Context, t *config.ConnTarget) (Where, error) {
	switch t.Type {
	case "docker":
		return m.docker.locate(ctx, t.Docker)
	case "kubectl":
		return m.locateKubectl(ctx, t.Kubectl)
	}
	return Where{}, nil
}

func (d *dockerClients) locate(ctx context.Context, t *config.DockerTarget) (Where, error) {
	var ci struct {
		Name   string `json:"Name"`
		Config struct {
			Hostname string `json:"Hostname"`
		} `json:"Config"`
		NetworkSettings struct {
			Networks map[string]struct {
				IPAddress         string `json:"IPAddress"`
				GlobalIPv6Address string `json:"GlobalIPv6Address"`
			} `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	if _, err := d.call(ctx, t, "GET", "/containers/"+url.PathEscape(t.Container)+"/json", nil, &ci); err != nil {
		return Where{}, err
	}
	w := Where{Name: strings.TrimPrefix(ci.Name, "/"), Hostname: ci.Config.Hostname}
	var nets []string
	for n := range ci.NetworkSettings.Networks {
		nets = append(nets, n)
	}
	sort.Strings(nets)
	for _, n := range nets {
		e := ci.NetworkSettings.Networks[n]
		for _, ip := range []string{e.IPAddress, e.GlobalIPv6Address} {
			if ip != "" {
				w.IPs = append(w.IPs, ip)
			}
		}
	}
	return w, nil
}

func (m *Manager) locateKubectl(ctx context.Context, t *config.KubectlTarget) (Where, error) {
	r, err := m.runKubectlArgs(ctx, t, kubectlArgs(t, "get", "pod", t.Pod, "-o", "jsonpath={.status.podIP}"))
	if err != nil {
		return Where{}, err
	}
	if r.ExitCode != 0 {
		if e := kubectlFailure(t, r); e != nil {
			return Where{}, e
		}
		return Where{}, &status.ExecError{Kind: status.ErrConnDial, Msg: fmt.Sprintf("kubectl get pod %s: %s", t.Pod, firstLine(r.Stderr))}
	}
	w := Where{Name: t.Pod}
	if ip := strings.TrimSpace(r.Stdout); ip != "" {
		w.IPs = []string{ip}
	}
	return w, nil
}
