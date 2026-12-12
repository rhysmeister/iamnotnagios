package kube

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Kubeconfig is the subset of a kubeconfig file IANN understands.
type Kubeconfig struct {
	CurrentContext string         `yaml:"current-context"`
	Clusters       []namedCluster `yaml:"clusters"`
	Users          []namedUser    `yaml:"users"`
	Contexts       []namedContext `yaml:"contexts"`
}

type namedCluster struct {
	Name    string      `yaml:"name"`
	Cluster ClusterInfo `yaml:"cluster"`
	file    string
}

type ClusterInfo struct {
	Server                   string `yaml:"server"`
	CertificateAuthority     string `yaml:"certificate-authority"`
	CertificateAuthorityData string `yaml:"certificate-authority-data"`
	InsecureSkipTLSVerify    bool   `yaml:"insecure-skip-tls-verify"`
	TLSServerName            string `yaml:"tls-server-name"`
	ProxyURL                 string `yaml:"proxy-url"`
}

type namedUser struct {
	Name string   `yaml:"name"`
	User UserInfo `yaml:"user"`
	file string
}

type UserInfo struct {
	Token                 string        `yaml:"token"`
	TokenFile             string        `yaml:"tokenFile"`
	ClientCertificate     string        `yaml:"client-certificate"`
	ClientCertificateData string        `yaml:"client-certificate-data"`
	ClientKey             string        `yaml:"client-key"`
	ClientKeyData         string        `yaml:"client-key-data"`
	Username              string        `yaml:"username"`
	Password              string        `yaml:"password"`
	Exec                  *ExecConfig   `yaml:"exec"`
	AuthProvider          *authProvider `yaml:"auth-provider"`
}

type authProvider struct {
	Name string `yaml:"name"`
}

// ExecConfig runs a credential plugin such as "aws eks get-token".
type ExecConfig struct {
	APIVersion string   `yaml:"apiVersion"`
	Command    string   `yaml:"command"`
	Args       []string `yaml:"args"`
	Env        []struct {
		Name  string `yaml:"name"`
		Value string `yaml:"value"`
	} `yaml:"env"`
	InstallHint string `yaml:"installHint"`
}

type namedContext struct {
	Name    string `yaml:"name"`
	Context struct {
		Cluster   string `yaml:"cluster"`
		User      string `yaml:"user"`
		Namespace string `yaml:"namespace"`
	} `yaml:"context"`
}

// ContextInfo describes one kubeconfig context for the "add cluster" UI.
type ContextInfo struct {
	Name      string `json:"name"`
	Cluster   string `json:"cluster"`
	User      string `json:"user"`
	Server    string `json:"server"`
	Current   bool   `json:"current"`
	Auth      string `json:"auth"` // token | client-cert | exec: aws | basic | none
	Platform  string `json:"platform,omitempty"`
	Monitored string `json:"monitored,omitempty"` // name of the IANN cluster using it
	Problem   string `json:"problem,omitempty"`
}

// DefaultKubeconfigPaths returns $KUBECONFIG's entries or ~/.kube/config.
func DefaultKubeconfigPaths() []string {
	if v := os.Getenv("KUBECONFIG"); v != "" {
		var out []string
		for _, p := range filepath.SplitList(v) {
			if p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{filepath.Join(home, ".kube", "config")}
}

// LoadKubeconfig reads and merges kubeconfig files the way kubectl does:
// the first file to define a name (or current-context) wins.
func LoadKubeconfig(paths ...string) (*Kubeconfig, error) {
	if len(paths) == 0 {
		paths = DefaultKubeconfigPaths()
	}
	merged := &Kubeconfig{}
	seenC, seenU, seenX := map[string]bool{}, map[string]bool{}, map[string]bool{}
	var read int
	var errs []string
	for _, p := range paths {
		p = expandHome(p)
		b, err := os.ReadFile(p)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err.Error())
			}
			continue
		}
		kc, err := ParseKubeconfig(b)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", p, err))
			continue
		}
		read++
		abs, _ := filepath.Abs(p)
		if merged.CurrentContext == "" {
			merged.CurrentContext = kc.CurrentContext
		}
		for _, c := range kc.Clusters {
			if !seenC[c.Name] {
				seenC[c.Name] = true
				c.file = abs
				merged.Clusters = append(merged.Clusters, c)
			}
		}
		for _, u := range kc.Users {
			if !seenU[u.Name] {
				seenU[u.Name] = true
				u.file = abs
				merged.Users = append(merged.Users, u)
			}
		}
		for _, x := range kc.Contexts {
			if !seenX[x.Name] {
				seenX[x.Name] = true
				merged.Contexts = append(merged.Contexts, x)
			}
		}
	}
	if read == 0 {
		if len(errs) > 0 {
			return nil, errors.New(strings.Join(errs, "; "))
		}
		return nil, fmt.Errorf("no kubeconfig found (looked in %s)", strings.Join(paths, ", "))
	}
	return merged, nil
}

// ParseKubeconfig parses kubeconfig YAML.
func ParseKubeconfig(b []byte) (*Kubeconfig, error) {
	var kc Kubeconfig
	if err := yaml.Unmarshal(b, &kc); err != nil {
		return nil, fmt.Errorf("not a valid kubeconfig: %v", err)
	}
	if len(kc.Clusters) == 0 && len(kc.Contexts) == 0 {
		return nil, errors.New("not a kubeconfig: it has no clusters or contexts")
	}
	return &kc, nil
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// ContextNames returns context names in a stable order.
func (kc *Kubeconfig) ContextNames() []string {
	var out []string
	for _, c := range kc.Contexts {
		out = append(out, c.Name)
	}
	sort.Strings(out)
	return out
}

// Resolve finds the cluster and user of a context ("" = current context).
func (kc *Kubeconfig) Resolve(context string) (ctxName string, ci ClusterInfo, ui UserInfo, clusterFile, userFile string, err error) {
	if context == "" {
		context = kc.CurrentContext
	}
	if context == "" {
		if len(kc.Contexts) == 1 {
			context = kc.Contexts[0].Name
		} else {
			return "", ci, ui, "", "", fmt.Errorf("the kubeconfig has no current-context; set 'context:' to one of: %s", strings.Join(kc.ContextNames(), ", "))
		}
	}
	var x *namedContext
	for i := range kc.Contexts {
		if kc.Contexts[i].Name == context {
			x = &kc.Contexts[i]
		}
	}
	if x == nil {
		return "", ci, ui, "", "", fmt.Errorf("context %q not found in kubeconfig%s", context, suggestion(context, kc.ContextNames()))
	}
	found := false
	for _, c := range kc.Clusters {
		if c.Name == x.Context.Cluster {
			ci, clusterFile, found = c.Cluster, c.file, true
		}
	}
	if !found {
		return "", ci, ui, "", "", fmt.Errorf("context %q refers to cluster %q, which is not in the kubeconfig", context, x.Context.Cluster)
	}
	for _, u := range kc.Users {
		if u.Name == x.Context.User {
			ui, userFile = u.User, u.file
		}
	}
	return context, ci, ui, clusterFile, userFile, nil
}

// ListContexts lists contexts with a short description of each.
func (kc *Kubeconfig) ListContexts() []ContextInfo {
	var out []ContextInfo
	for _, x := range kc.Contexts {
		info := ContextInfo{Name: x.Name, Cluster: x.Context.Cluster, User: x.Context.User, Current: x.Name == kc.CurrentContext}
		_, ci, ui, _, _, err := kc.Resolve(x.Name)
		if err != nil {
			info.Problem = err.Error()
		} else {
			info.Server = ci.Server
			info.Auth = describeAuth(ui)
			info.Platform = guessPlatformFromServer(ci.Server, x.Name)
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Current != out[j].Current {
			return out[i].Current
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func describeAuth(u UserInfo) string {
	switch {
	case u.Exec != nil:
		return "exec: " + filepath.Base(u.Exec.Command)
	case u.AuthProvider != nil:
		return "auth-provider: " + u.AuthProvider.Name + " (unsupported)"
	case u.Token != "" || u.TokenFile != "":
		return "token"
	case u.ClientCertificateData != "" || u.ClientCertificate != "":
		return "client certificate"
	case u.Username != "":
		return "basic"
	}
	return "none"
}

func guessPlatformFromServer(server, ctx string) string {
	s := strings.ToLower(server + " " + ctx)
	switch {
	case strings.Contains(s, ".eks.amazonaws.com") || strings.Contains(s, "arn:aws:eks"):
		return "EKS"
	case strings.Contains(s, "azmk8s.io"):
		return "AKS"
	case strings.Contains(s, "gke_"):
		return "GKE"
	case strings.Contains(s, "kind-"):
		return "kind"
	case strings.Contains(s, "minikube"):
		return "minikube"
	case strings.Contains(s, "docker-desktop"):
		return "Docker Desktop"
	case strings.Contains(s, "rancher-desktop"):
		return "Rancher Desktop"
	case strings.Contains(s, "k3d-"):
		return "k3d"
	}
	return ""
}

// CheckInline rejects kubeconfig features that read local files or run
// programs. Kubeconfigs pasted into the web UI must be self-contained:
// otherwise an administrator could make IANN run arbitrary commands or send
// local files to a server of their choosing.
func (kc *Kubeconfig) CheckInline(context string) error {
	_, ci, ui, _, _, err := kc.Resolve(context)
	if err != nil {
		return err
	}
	var bad []string
	if ci.CertificateAuthority != "" {
		bad = append(bad, "certificate-authority (use certificate-authority-data)")
	}
	if ui.Exec != nil {
		bad = append(bad, "exec credential plugin '"+ui.Exec.Command+"'")
	}
	if ui.AuthProvider != nil {
		bad = append(bad, "auth-provider")
	}
	if ui.TokenFile != "" {
		bad = append(bad, "tokenFile (use token)")
	}
	if ui.ClientCertificate != "" || ui.ClientKey != "" {
		bad = append(bad, "client-certificate/client-key files (use the -data fields)")
	}
	if len(bad) > 0 {
		return fmt.Errorf("a pasted kubeconfig must be self-contained; it uses %s. Either create a token for IANN (iann k8s rbac shows how) or add the context from the IANN server's own kubeconfig", strings.Join(bad, ", "))
	}
	return nil
}

func suggestion(bad string, options []string) string {
	best, bestD := "", 1<<30
	for _, o := range options {
		if d := levenshtein(strings.ToLower(bad), strings.ToLower(o)); d < bestD {
			best, bestD = o, d
		}
	}
	if best != "" && bestD <= len(bad)/2+1 {
		return fmt.Sprintf(" (did you mean %q?)", best)
	}
	if len(options) > 0 && len(options) <= 8 {
		return " (available: " + strings.Join(options, ", ") + ")"
	}
	return ""
}

func levenshtein(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
