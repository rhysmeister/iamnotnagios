package kube

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/iann/iann/internal/config"
)

// Manager collects from clusters and keeps the latest inventory of each.
type Manager struct {
	DataDir   string
	ConfigDir string // relative kubeconfig/ca paths in the config are resolved here

	mu       sync.Mutex
	fileMu   sync.Mutex
	clients  map[string]*clientEntry
	trackers map[string]*RestartTracker
	inv      map[string]*Inventory
}

type clientEntry struct {
	sig     string
	client  *Client
	created time.Time
}

func NewManager(dataDir, configDir string) *Manager {
	return &Manager{DataDir: dataDir, ConfigDir: configDir, clients: map[string]*clientEntry{},
		trackers: map[string]*RestartTracker{}, inv: map[string]*Inventory{}}
}

func connSig(c *config.KubeCluster) string {
	return fmt.Sprintf("%s|%s|%v|%s|%s|%s|%s|%v", c.Context, c.Kubeconfig, c.InCluster, c.Server, c.TokenEnv, c.TokenFile, c.CAFile, c.Insecure)
}

func (m *Manager) client(c *config.KubeCluster) (*Client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sig := connSig(c)
	if e := m.clients[c.Name]; e != nil && e.sig == sig && time.Since(e.created) < 30*time.Minute {
		return e.client, nil
	}
	cl, err := NewClient(c, m.ConfigDir)
	if err != nil {
		return nil, err
	}
	m.clients[c.Name] = &clientEntry{sig: sig, client: cl, created: time.Now()}
	return cl, nil
}

func (m *Manager) dropClient(name string) {
	m.mu.Lock()
	delete(m.clients, name)
	m.mu.Unlock()
}

// Collect reads and evaluates one cluster.
func (m *Manager) Collect(ctx context.Context, c *config.KubeCluster) Evaluation {
	start := time.Now()
	var snap *Snapshot
	var cl *Client
	if c.Simulate {
		snap = Simulate(c.Name, time.Now())
	} else {
		var err error
		cl, err = m.client(c)
		if err != nil {
			snap = &Snapshot{Time: time.Now(), Fatal: err, Errors: map[string]error{}}
		} else {
			cctx, cancel := context.WithTimeout(ctx, 50*time.Second)
			snap = Collect(cctx, cl)
			cancel()
		}
	}
	if snap.Fatal != nil {
		m.dropClient(c.Name) // rebuild next time: picks up kubeconfig changes
	}
	m.mu.Lock()
	rt := m.trackers[c.Name]
	if rt == nil {
		rt = NewRestartTracker()
		m.trackers[c.Name] = rt
	}
	m.mu.Unlock()
	if cl != nil && snap.Fatal == nil {
		snap.ServerCertEnds, snap.ClientCertEnds = cl.CertExpiry()
	}
	cc := *c
	ev := Evaluate(&cc, snap, rt)
	ev.Inventory.DurationMs = float64(time.Since(start).Microseconds()) / 1000
	if cl != nil {
		ev.Inventory.Server = cl.Server
		ev.Inventory.Context = nonEmpty(c.Context, cl.Context)
	}
	if c.Simulate {
		ev.Inventory.Server = "https://" + strings.ToUpper(fmt.Sprintf("%x", len(c.Name)*99991)) + ".gr7.us-east-1.eks.amazonaws.com (simulated)"
	}
	m.mu.Lock()
	if prev := m.inv[c.Name]; prev != nil && snap.Fatal != nil {
		// Keep showing the last known inventory, marked with the error.
		cp := *prev
		cp.Error, cp.ErrorKind, cp.Hint = ev.Inventory.Error, ev.Inventory.ErrorKind, ev.Inventory.Hint
		cp.Permissions = ev.Inventory.Permissions
		m.inv[c.Name] = &cp
	} else {
		m.inv[c.Name] = ev.Inventory
	}
	m.mu.Unlock()
	return ev
}

// Inventory returns the last inventory of a cluster (nil if none yet).
func (m *Manager) Inventory(name string) *Inventory {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inv[name]
}

// Retain forgets clusters that are no longer configured.
func (m *Manager) Retain(names map[string]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for n := range m.inv {
		if !names[n] {
			delete(m.inv, n)
			delete(m.trackers, n)
			delete(m.clients, n)
		}
	}
}

// Test connects to a cluster definition without adding it.
func (m *Manager) Test(ctx context.Context, c *config.KubeCluster) TestResult {
	if c.Simulate {
		return testFromSnapshot("simulated", Simulate(c.Name, time.Now()))
	}
	cl, err := NewClient(c, m.ConfigDir)
	if err != nil {
		kind, hint := Classify(err)
		return TestResult{Error: err.Error(), ErrorKind: kind, Hint: hint}
	}
	cctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	return Test(cctx, cl)
}

// ---------- clusters added from the UI / CLI ----------

// ManagedFile is where clusters added through the UI or `iann k8s add` are
// stored. It is plain IANN YAML, loaded together with the configuration;
// you can move entries into your own config files at any time.
func (m *Manager) ManagedFile() string { return filepath.Join(m.DataDir, "kubernetes.yaml") }

// ManagedCluster is the YAML written for a managed cluster.
type ManagedCluster struct {
	Name                  string            `yaml:"name" json:"name"`
	Context               string            `yaml:"context,omitempty" json:"context,omitempty"`
	Kubeconfig            string            `yaml:"kubeconfig,omitempty" json:"kubeconfig,omitempty"`
	InCluster             bool              `yaml:"in_cluster,omitempty" json:"in_cluster,omitempty"`
	Server                string            `yaml:"server,omitempty" json:"server,omitempty"`
	TokenEnv              string            `yaml:"token_env,omitempty" json:"token_env,omitempty"`
	Environment           string            `yaml:"environment,omitempty" json:"environment,omitempty"`
	NamespaceEnvironments map[string]string `yaml:"namespace_environments,omitempty" json:"namespace_environments,omitempty"`
	ExcludeNamespaces     []string          `yaml:"exclude_namespaces,omitempty" json:"exclude_namespaces,omitempty"`
	Description           string            `yaml:"description,omitempty" json:"description,omitempty"`
	Simulate              bool              `yaml:"simulate,omitempty" json:"simulate,omitempty"`
}

type managedDoc struct {
	Kubernetes []ManagedCluster `yaml:"kubernetes"`
}

const managedHeader = `# Kubernetes clusters added with the IANN web UI or 'iann k8s add'.
# IANN loads this file together with your configuration. It is safe to edit,
# or to move these entries into your own config files (then delete them here).
`

// ListManaged reads the managed clusters file.
func (m *Manager) ListManaged() ([]ManagedCluster, error) {
	b, err := os.ReadFile(m.ManagedFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var d managedDoc
	if err := yaml.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("%s: %v", m.ManagedFile(), err)
	}
	return d.Kubernetes, nil
}

func (m *Manager) writeManaged(list []ManagedCluster) error {
	if err := os.MkdirAll(m.DataDir, 0o700); err != nil {
		return err
	}
	b, err := yaml.Marshal(managedDoc{Kubernetes: list})
	if err != nil {
		return err
	}
	tmp := m.ManagedFile() + ".tmp"
	if err := os.WriteFile(tmp, append([]byte(managedHeader), b...), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.ManagedFile())
}

// AddManaged appends (or replaces, by name) a managed cluster.
func (m *Manager) AddManaged(c ManagedCluster) error {
	m.fileMu.Lock()
	defer m.fileMu.Unlock()
	list, err := m.ListManaged()
	if err != nil {
		return err
	}
	replaced := false
	for i := range list {
		if list[i].Name == c.Name {
			list[i], replaced = c, true
		}
	}
	if !replaced {
		list = append(list, c)
	}
	return m.writeManaged(list)
}

// RemoveManaged deletes a managed cluster (and its stored kubeconfig).
func (m *Manager) RemoveManaged(name string) error {
	m.fileMu.Lock()
	defer m.fileMu.Unlock()
	list, err := m.ListManaged()
	if err != nil {
		return err
	}
	var out []ManagedCluster
	found := false
	for _, c := range list {
		if c.Name == name {
			found = true
			if c.Kubeconfig != "" && strings.HasPrefix(c.Kubeconfig, m.kubeconfigDir()) {
				_ = os.Remove(c.Kubeconfig)
			}
			continue
		}
		out = append(out, c)
	}
	if !found {
		return fmt.Errorf("%q was not added through IANN (it is defined in your configuration files)", name)
	}
	return m.writeManaged(out)
}

func (m *Manager) kubeconfigDir() string { return filepath.Join(m.DataDir, "kube") }

// SaveKubeconfig stores a pasted kubeconfig (0600) and returns its path.
// The kubeconfig must be self-contained (see Kubeconfig.CheckInline).
func (m *Manager) SaveKubeconfig(name string, data []byte, context string) (string, error) {
	kc, err := ParseKubeconfig(data)
	if err != nil {
		return "", err
	}
	if err := kc.CheckInline(context); err != nil {
		return "", err
	}
	if err := os.MkdirAll(m.kubeconfigDir(), 0o700); err != nil {
		return "", err
	}
	p := filepath.Join(m.kubeconfigDir(), name+".kubeconfig")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return "", err
	}
	return p, nil
}

// ---------- configuration helpers ----------

var arnRe = regexp.MustCompile(`^arn:aws[\w-]*:eks:[^:]+:\d+:cluster/(.+)$`)
var badName = regexp.MustCompile(`[^A-Za-z0-9._@:-]+`)

// DefaultName derives a friendly IANN name from a kubeconfig context:
// "arn:aws:eks:eu-west-1:123:cluster/prod" becomes "prod".
func DefaultName(context string) string {
	if m := arnRe.FindStringSubmatch(context); m != nil {
		context = m[1]
	}
	n := strings.Trim(badName.ReplaceAllString(context, "-"), "-.:@_")
	if n == "" {
		n = "cluster"
	}
	return n
}

// Prepare expands all_contexts entries and fills in default names. It runs
// before the configuration is resolved.
func Prepare(cfg *config.Config, baseDir string) config.Problems {
	var probs config.Problems
	var out []*config.KubeCluster
	for _, c := range cfg.Kubernetes {
		if c == nil {
			continue
		}
		if !c.AllContexts {
			if c.Name == "" && c.Context != "" {
				c.Name = DefaultName(c.Context)
			}
			out = append(out, c)
			continue
		}
		paths := DefaultKubeconfigPaths()
		if c.Kubeconfig != "" {
			p := expandHome(c.Kubeconfig)
			if !filepath.IsAbs(p) && baseDir != "" {
				p = filepath.Join(baseDir, p)
			}
			paths = []string{p}
		}
		kc, err := LoadKubeconfig(paths...)
		if err != nil {
			probs = append(probs, config.Problem{Severity: "error", File: c.Src.File, Line: c.Src.Line, Object: "kubernetes",
				Message: "all_contexts: " + err.Error(), Hint: "point 'kubeconfig:' at a readable kubeconfig, or list contexts one by one"})
			continue
		}
		names := kc.ContextNames()
		if len(names) == 0 {
			probs = append(probs, config.Problem{Severity: "warning", File: c.Src.File, Line: c.Src.Line, Object: "kubernetes", Message: "all_contexts: the kubeconfig has no contexts"})
		}
		for _, n := range names {
			cp := *c
			cp.AllContexts = false
			cp.Context = n
			cp.Name = DefaultName(n)
			if c.Name != "" {
				cp.Name = c.Name + "-" + cp.Name
			}
			out = append(out, &cp)
		}
	}
	cfg.Kubernetes = out
	return probs
}

// Monitored marks contexts that are already monitored.
func Monitored(infos []ContextInfo, clusters map[string]*config.KubeCluster) []ContextInfo {
	for i := range infos {
		for name, c := range clusters {
			if c.Context == infos[i].Name && c.Kubeconfig == "" && !c.InCluster && c.Server == "" {
				infos[i].Monitored = name
			}
		}
	}
	sort.SliceStable(infos, func(i, j int) bool { return infos[i].Monitored == "" && infos[j].Monitored != "" })
	return infos
}

// BuildKubeconfig writes a self-contained kubeconfig for a server URL and a
// bearer token (the "API URL + token" option when adding a cluster).
func BuildKubeconfig(server, token, caPEM string, insecure bool) ([]byte, error) {
	server = strings.TrimSpace(server)
	if !strings.HasPrefix(server, "https://") && !strings.HasPrefix(server, "http://") {
		return nil, errors.New("the API server URL must start with https://")
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("a token is required")
	}
	cluster := map[string]any{"server": server}
	if strings.TrimSpace(caPEM) != "" {
		if !strings.Contains(caPEM, "BEGIN CERTIFICATE") {
			return nil, errors.New("the CA certificate must be PEM (-----BEGIN CERTIFICATE-----)")
		}
		cluster["certificate-authority-data"] = base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(caPEM) + "\n"))
	} else if insecure {
		cluster["insecure-skip-tls-verify"] = true
	}
	doc := map[string]any{
		"apiVersion":      "v1",
		"kind":            "Config",
		"clusters":        []any{map[string]any{"name": "cluster", "cluster": cluster}},
		"users":           []any{map[string]any{"name": "iann", "user": map[string]any{"token": strings.TrimSpace(token)}}},
		"contexts":        []any{map[string]any{"name": "iann", "context": map[string]any{"cluster": "cluster", "user": "iann"}}},
		"current-context": "iann",
	}
	return yaml.Marshal(doc)
}

// TestKubeconfigData tests a pasted (self-contained) kubeconfig.
func (m *Manager) TestKubeconfigData(ctx context.Context, data []byte, context string) TestResult {
	fail := func(err error) TestResult {
		kind, hint := Classify(err)
		return TestResult{Error: err.Error(), ErrorKind: kind, Hint: hint}
	}
	kc, err := ParseKubeconfig(data)
	if err != nil {
		return fail(err)
	}
	if err := kc.CheckInline(context); err != nil {
		return TestResult{Error: err.Error(), ErrorKind: "config", Hint: "IANN only accepts self-contained kubeconfigs from the browser."}
	}
	cl, err := FromKubeconfig(kc, context)
	if err != nil {
		return fail(err)
	}
	cctx, cancel := context2(ctx)
	defer cancel()
	return Test(cctx, cl)
}

func context2(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, 40*time.Second)
}
