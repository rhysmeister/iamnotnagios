package web

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/kube"
	"github.com/iann/iann/internal/status"
)

// clusterDoc is one card on the Kubernetes overview page.
type clusterDoc struct {
	Name        string          `json:"name"`
	Environment string          `json:"environment"`
	Description string          `json:"description,omitempty"`
	Context     string          `json:"context,omitempty"`
	Server      string          `json:"server,omitempty"`
	Version     string          `json:"version,omitempty"`
	Platform    string          `json:"platform,omitempty"`
	Status      status.Status   `json:"status"`
	Output      string          `json:"output"`
	Error       string          `json:"error,omitempty"`
	Hint        string          `json:"hint,omitempty"`
	Totals      *kube.Totals    `json:"totals,omitempty"`
	Counts      map[string]int  `json:"counts"`
	Problems    int             `json:"problems"`
	Issues      []kube.Issue    `json:"top_issues,omitempty"`
	Managed     bool            `json:"managed"`
	Simulated   bool            `json:"simulated,omitempty"`
	Src         config.Source   `json:"src"`
	APIms       float64         `json:"api_ms"`
	Metrics     bool            `json:"metrics_available"`
	CollectedAt any             `json:"collected_at,omitempty"`
	NSEnvs      map[string]bool `json:"-"`
}

func (s *Server) managedFile() string {
	if s.Engine.Kube == nil {
		return ""
	}
	abs, _ := filepath.Abs(s.Engine.Kube.ManagedFile())
	return abs
}

func (s *Server) isManaged(c *config.KubeCluster) bool {
	abs, _ := filepath.Abs(c.Src.File)
	return abs != "" && abs == s.managedFile()
}

// canSeeCluster: the cluster's own environment, or any environment that
// one of its namespaces maps to.
func canSeeCluster(u *auth.User, c *config.KubeCluster) bool {
	if u.CanSeeEnv(c.Environment) {
		return true
	}
	for _, e := range c.NamespaceEnvironments {
		if u.CanSeeEnv(e) {
			return true
		}
	}
	return false
}

func (s *Server) k8sList(w http.ResponseWriter, r *http.Request, u *auth.User) {
	m := s.Engine.Model()
	out := []clusterDoc{}
	if m != nil {
		snap := s.Engine.Snapshot(0)
		for _, name := range m.KubeOrder {
			c := m.Kube[name]
			if !canSeeCluster(u, c) {
				continue
			}
			d := clusterDoc{Name: name, Environment: c.Environment, Description: c.Description, Context: c.Context, Server: c.Server,
				Managed: s.isManaged(c), Simulated: c.Simulate, Src: c.Src, Counts: map[string]int{}, Status: status.Pending}
			if st, ok := snap.States[name]; ok {
				d.Status, d.Output = st.Status, st.Output
			}
			for _, st := range snap.States {
				if st.Host == name && st.Kind == "service" && u.CanSeeEnv(st.Environment) {
					d.Counts[st.Status.String()]++
					if st.Status != status.OK && st.Status != status.Pending && !st.Acked {
						d.Problems++
					}
				}
			}
			if inv := s.Engine.KubeInventory(name); inv != nil {
				inv = filterInventory(inv, c, u)
				d.Version, d.Platform, d.Error, d.Hint = inv.Version, inv.Platform, inv.Error, inv.Hint
				d.Totals, d.APIms, d.Metrics, d.CollectedAt = &inv.Totals, inv.APIms, inv.MetricsAvailable, inv.CollectedAt
				if inv.Server != "" {
					d.Server = inv.Server
				}
				for _, i := range inv.Issues {
					if len(d.Issues) < 3 {
						d.Issues = append(d.Issues, i)
					}
				}
			}
			out = append(out, d)
		}
	}
	_, inCluster := os.LookupEnv("KUBERNETES_SERVICE_HOST")
	writeJSON(w, map[string]any{"clusters": out, "can_manage": u.Can(auth.ActManageK8s), "managed_file": s.managedFile(), "in_cluster_available": inCluster})
}

// filterInventory removes what a user may not see. Users restricted to
// some environments see namespaces mapped to those environments, and the
// nodes only if they can see the cluster's own environment.
func filterInventory(inv *kube.Inventory, c *config.KubeCluster, u *auth.User) *kube.Inventory {
	if u.Role == auth.RoleAdmin || len(u.Environments) == 0 {
		return inv
	}
	cp := *inv
	seesNS := func(ns string) bool {
		return ns == "" && u.CanSeeEnv(c.Environment) || ns != "" && u.CanSeeEnv(kube.NamespaceEnv(c, ns))
	}
	if !u.CanSeeEnv(c.Environment) {
		cp.Nodes = []kube.NodeInfo{}
		cp.Permissions = nil
	}
	cp.Namespaces = filterSlice(inv.Namespaces, func(n kube.NamespaceInfo) bool { return seesNS(n.Name) })
	cp.Workloads = filterSlice(inv.Workloads, func(w kube.WorkloadInfo) bool { return seesNS(w.Namespace) })
	cp.Services = filterSlice(inv.Services, func(x kube.ServiceInfo) bool { return seesNS(x.Namespace) })
	cp.Issues = filterSlice(inv.Issues, func(i kube.Issue) bool { return seesNS(i.Namespace) })
	cp.Events = filterSlice(inv.Events, func(e kube.EventInfo) bool { return seesNS(e.Namespace) })
	return &cp
}

func filterSlice[T any](xs []T, keep func(T) bool) []T {
	out := make([]T, 0, len(xs))
	for _, x := range xs {
		if keep(x) {
			out = append(out, x)
		}
	}
	return out
}

func (s *Server) k8sCluster(w http.ResponseWriter, r *http.Request, u *auth.User) {
	name := r.PathValue("name")
	m := s.Engine.Model()
	if m == nil || m.Kube[name] == nil || !canSeeCluster(u, m.Kube[name]) {
		httpErr(w, http.StatusNotFound, "no such cluster")
		return
	}
	c := m.Kube[name]
	inv := s.Engine.KubeInventory(name)
	if inv == nil {
		writeJSON(w, map[string]any{"name": name, "environment": c.Environment, "pending": true, "managed": s.isManaged(c), "simulated": c.Simulate})
		return
	}
	inv = filterInventory(inv, c, u)
	cp := *inv
	cp.Managed = s.isManaged(c)
	writeJSON(w, cp)
}

func (s *Server) k8sContexts(w http.ResponseWriter, r *http.Request, u *auth.User) {
	paths := kube.DefaultKubeconfigPaths()
	doc := map[string]any{"paths": paths, "contexts": []kube.ContextInfo{}}
	kc, err := kube.LoadKubeconfig(paths...)
	if err != nil {
		doc["error"] = err.Error()
		writeJSON(w, doc)
		return
	}
	infos := kc.ListContexts()
	if m := s.Engine.Model(); m != nil {
		infos = kube.Monitored(infos, m.Kube)
	}
	doc["contexts"] = infos
	doc["current"] = kc.CurrentContext
	writeJSON(w, doc)
}

// addReq is the body of test/add requests from the "Add cluster" dialog.
type addReq struct {
	Mode                  string            `json:"mode"` // context | kubeconfig | token | in_cluster | simulate
	Name                  string            `json:"name"`
	Context               string            `json:"context"`
	Kubeconfig            string            `json:"kubeconfig"`
	Server                string            `json:"server"`
	Token                 string            `json:"token"`
	CA                    string            `json:"ca"`
	Insecure              bool              `json:"insecure"`
	Environment           string            `json:"environment"`
	NamespaceEnvironments map[string]string `json:"namespace_environments"`
	ExcludeNamespaces     []string          `json:"exclude_namespaces"`
	Description           string            `json:"description"`
}

var clusterNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@:-]{0,62}$`)

// kubeconfigData returns the self-contained kubeconfig for the paste and
// token modes.
func (q *addReq) kubeconfigData() ([]byte, string, error) {
	switch q.Mode {
	case "kubeconfig":
		if strings.TrimSpace(q.Kubeconfig) == "" {
			return nil, "", fmt.Errorf("paste a kubeconfig")
		}
		return []byte(q.Kubeconfig), q.Context, nil
	case "token":
		b, err := kube.BuildKubeconfig(q.Server, q.Token, q.CA, q.Insecure)
		return b, "", err
	}
	return nil, "", nil
}

func (s *Server) k8sTest(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var q addReq
	if err := readJSON(r, &q); err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	km := s.Engine.Kube
	var res kube.TestResult
	switch q.Mode {
	case "kubeconfig", "token":
		data, ctxName, err := q.kubeconfigData()
		if err != nil {
			res = kube.TestResult{Error: err.Error(), ErrorKind: "config"}
			break
		}
		res = km.TestKubeconfigData(r.Context(), data, ctxName)
	case "context":
		res = km.Test(r.Context(), &config.KubeCluster{Name: "test", Context: q.Context})
	case "in_cluster":
		res = km.Test(r.Context(), &config.KubeCluster{Name: "test", InCluster: true})
	case "simulate":
		res = km.Test(r.Context(), &config.KubeCluster{Name: nonEmptyStr(q.Name, "demo"), Simulate: true})
	default:
		httpErr(w, http.StatusBadRequest, "unknown mode")
		return
	}
	writeJSON(w, res)
}

func nonEmptyStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (s *Server) k8sAdd(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var q addReq
	if err := readJSON(r, &q); err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	km := s.Engine.Kube
	q.Name = strings.TrimSpace(q.Name)
	if q.Name == "" && q.Context != "" {
		q.Name = kube.DefaultName(q.Context)
	}
	if !clusterNameRe.MatchString(q.Name) {
		httpErr(w, http.StatusBadRequest, "give the cluster a name: letters, digits, '.', '-', '_' (up to 63 characters)")
		return
	}
	m := s.Engine.Model()
	if m != nil {
		if c, ok := m.Kube[q.Name]; ok && !s.isManaged(c) {
			httpErr(w, http.StatusConflict, fmt.Sprintf("a cluster named %q is already defined in %s", q.Name, c.Src))
			return
		}
		if h, ok := m.Hosts[q.Name]; ok && h.Kube == "" {
			httpErr(w, http.StatusConflict, fmt.Sprintf("a host named %q already exists (%s); choose another name", q.Name, h.Src))
			return
		}
	}
	mc := kube.ManagedCluster{Name: q.Name, Environment: strings.TrimSpace(q.Environment), Description: q.Description,
		NamespaceEnvironments: q.NamespaceEnvironments, ExcludeNamespaces: q.ExcludeNamespaces}
	switch q.Mode {
	case "context":
		if q.Context == "" {
			httpErr(w, http.StatusBadRequest, "choose a context")
			return
		}
		mc.Context = q.Context
	case "kubeconfig", "token":
		data, ctxName, err := q.kubeconfigData()
		if err != nil {
			httpErr(w, http.StatusBadRequest, err.Error())
			return
		}
		p, err := km.SaveKubeconfig(q.Name, data, ctxName)
		if err != nil {
			httpErr(w, http.StatusBadRequest, err.Error())
			return
		}
		mc.Kubeconfig, mc.Context = p, ctxName
	case "in_cluster":
		mc.InCluster = true
	case "simulate":
		mc.Simulate = true
	default:
		httpErr(w, http.StatusBadRequest, "unknown mode")
		return
	}
	prev, _ := km.ListManaged()
	if err := km.AddManaged(mc); err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	probs := s.Engine.Reload(u.Username)
	if probs.HasErrors() {
		// Never leave IANN on a broken configuration: undo.
		_ = km.RemoveManaged(q.Name)
		for _, p := range prev {
			if p.Name == q.Name {
				_ = km.AddManaged(p)
			}
		}
		s.Engine.Reload(u.Username)
		var msgs []string
		for _, p := range probs {
			if p.Severity == "error" {
				msgs = append(msgs, p.Message)
			}
		}
		httpErr(w, http.StatusBadRequest, "the cluster was not added: "+strings.Join(msgs, "; "))
		return
	}
	s.Engine.AddEvent(engine.Event{Type: "k8s", Host: q.Name, Env: mc.Environment, User: u.Username, Message: "Kubernetes cluster " + q.Name + " added"})
	s.Engine.Recheck(q.Name)
	writeJSON(w, map[string]any{"ok": true, "name": q.Name, "file": km.ManagedFile()})
}

func (s *Server) k8sRemove(w http.ResponseWriter, r *http.Request, u *auth.User) {
	name := r.PathValue("name")
	if err := s.Engine.Kube.RemoveManaged(name); err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Engine.Reload(u.Username)
	s.Engine.AddEvent(engine.Event{Type: "k8s", Host: name, User: u.Username, Message: "Kubernetes cluster " + name + " removed"})
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) k8sRBAC(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ns := r.URL.Query().Get("namespace")
	if ns != "" && !regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`).MatchString(ns) {
		httpErr(w, http.StatusBadRequest, "invalid namespace")
		return
	}
	writeJSON(w, map[string]string{"manifest": kube.RBACManifest(ns), "kubeconfig_script": kube.KubeconfigScript(ns)})
}

// sortedEnvNames lists environments for the "Add cluster" dialog.
func sortedEnvNames(m *config.Model) []string {
	var out []string
	if m == nil {
		return out
	}
	for _, e := range m.Envs {
		out = append(out, e.Name)
	}
	sort.Strings(out)
	return out
}
