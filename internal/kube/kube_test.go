package kube

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/status"
)

func TestParseQuantity(t *testing.T) {
	cases := map[string]float64{"250m": 0.25, "2": 2, "128Mi": 128 << 20, "1Gi": 1 << 30, "1G": 1e9, "1500000n": 0.0015, "12345Ki": 12345 * 1024, "1e3": 1000, "": 0, "bogus": 0}
	for in, want := range cases {
		if got := ParseQuantity(in); got != want {
			t.Errorf("ParseQuantity(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestDefaultName(t *testing.T) {
	cases := map[string]string{
		"arn:aws:eks:eu-west-1:123456789012:cluster/prod-eu": "prod-eu",
		"gke_my-proj_us-central1_prod":                       "gke_my-proj_us-central1_prod",
		"kind-kind":                                          "kind-kind",
		"admin@my cluster":                                   "admin@my-cluster",
	}
	for in, want := range cases {
		if got := DefaultName(in); got != want {
			t.Errorf("DefaultName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNamespaceEnv(t *testing.T) {
	c := &config.KubeCluster{Environment: "prod", NamespaceEnvironments: map[string]string{"*-staging": "staging", "dev-*": "dev", "shop-staging-eu": "qa"}}
	for ns, want := range map[string]string{"shop": "prod", "shop-staging": "staging", "dev-alice": "dev", "shop-staging-eu": "qa"} {
		if got := NamespaceEnv(c, ns); got != want {
			t.Errorf("NamespaceEnv(%q) = %q, want %q", ns, got, want)
		}
	}
}

func findDyn(ev Evaluation, name string) *CheckResult {
	for i := range ev.Dynamic {
		if ev.Dynamic[i].Name == name {
			return &ev.Dynamic[i]
		}
	}
	return nil
}

// A moment in the simulation when the ledger worker crash-loops and no
// node is under memory pressure.
var simTime = time.Unix(1_800_000_000-(1_800_000_000/60%15)*60+120, 0)

func TestEvaluateSimulatedCluster(t *testing.T) {
	c := &config.KubeCluster{Name: "demo", Environment: "prod", NamespaceEnvironments: map[string]string{"*-staging": "staging"}, Simulate: true}
	ev := Evaluate(c, Simulate("demo", simTime), nil)

	if ev.Root.Status != status.OK {
		t.Errorf("root: %v %s", ev.Root.Status, ev.Root.Output)
	}
	if !strings.Contains(ev.Root.Output, "Kubernetes v1.30.4") || ev.Inventory.Platform != "EKS" {
		t.Errorf("root output %q platform %q", ev.Root.Output, ev.Inventory.Platform)
	}
	if ev.Summary["nodes"].Status != status.OK || !strings.HasPrefix(ev.Summary["nodes"].Output, "5/5 nodes Ready") {
		t.Errorf("nodes: %v %s", ev.Summary["nodes"].Status, ev.Summary["nodes"].Output)
	}

	ledger := findDyn(ev, "deploy:payments/ledger-worker")
	if ledger == nil || ledger.Result.Status != status.Warning || !strings.Contains(ledger.Result.Output, "CrashLoopBackOff") {
		t.Fatalf("ledger-worker: %+v", ledger)
	}
	if !strings.Contains(ledger.Result.LongOutput, "OOMKilled") || !strings.Contains(ledger.Result.Hint, "--previous") {
		t.Errorf("ledger-worker should explain the OOM kill and how to see logs: %q / %q", ledger.Result.LongOutput, ledger.Result.Hint)
	}

	staging := findDyn(ev, "deploy:shop-staging/web")
	if staging == nil || staging.Environment != "staging" || !strings.Contains(staging.Result.Output, "ImagePullBackOff") {
		t.Errorf("staging web: %+v", staging)
	}

	pending := findDyn(ev, "deploy:monitoring/big-query-exporter")
	if pending == nil || pending.Result.Status != status.Critical || !strings.Contains(pending.Result.Output, "Unschedulable") {
		t.Errorf("big-query-exporter: %+v", pending)
	}
	if !strings.Contains(pending.Result.Hint, "No node can take the pod") {
		t.Errorf("unschedulable hint: %q", pending.Result.Hint)
	}

	cron := findDyn(ev, "cronjob:batch/nightly-report")
	if cron == nil || cron.Result.Status != status.Critical || !strings.Contains(cron.Result.Output, "BackoffLimitExceeded") {
		t.Errorf("nightly-report: %+v", cron)
	}
	if ok := findDyn(ev, "cronjob:batch/cache-warmup"); ok == nil || ok.Result.Status != status.OK {
		t.Errorf("cache-warmup: %+v", ok)
	}

	svc := findDyn(ev, "svc:monitoring/big-query-exporter")
	if svc == nil || svc.Result.Status != status.Critical || !strings.Contains(svc.Result.Output, "no endpoints") {
		t.Errorf("service without endpoints: %+v", svc)
	}
	if ds := findDyn(ev, "ds:kube-system/aws-node"); ds == nil || ds.Result.Status != status.OK || !strings.Contains(ds.Result.Output, "5/5 nodes ready") {
		t.Errorf("daemonset: %+v", ds)
	}
	if n := findDyn(ev, "node:ip-10-0-1-21.ec2.internal"); n == nil || n.Result.Status != status.OK || !strings.Contains(n.Result.Perfdata, "cpu=") {
		t.Errorf("node: %+v", n)
	}
	if len(ev.Inventory.Issues) == 0 || ev.Inventory.Issues[0].Severity != status.Critical {
		t.Errorf("issues should be sorted most severe first: %+v", ev.Inventory.Issues)
	}
}

func TestEvaluateFilters(t *testing.T) {
	no := false
	c := &config.KubeCluster{Name: "demo", Environment: "prod", ExcludeNamespaces: []string{"*-staging", "kube-*"}, NodeChecks: &no}
	ev := Evaluate(c, Simulate("demo", simTime), nil)
	for _, d := range ev.Dynamic {
		if d.K8sKind == "Node" || d.Namespace == "shop-staging" || d.Namespace == "kube-system" {
			t.Errorf("should have been filtered out: %s", d.Name)
		}
	}
	if findDyn(ev, "deploy:shop/web") == nil {
		t.Error("shop/web missing")
	}
}

func TestRestartTracker(t *testing.T) {
	rt := NewRestartTracker()
	t0 := time.Unix(1000, 0)
	if n := rt.observe("p", t0, 5, time.Hour); n != 0 {
		t.Errorf("first sample: %d", n)
	}
	if n := rt.observe("p", t0.Add(10*time.Minute), 8, time.Hour); n != 3 {
		t.Errorf("after 10m: %d", n)
	}
	if n := rt.observe("p", t0.Add(90*time.Minute), 9, time.Hour); n != 1 {
		t.Errorf("window should slide: %d", n)
	}
}

func TestUnreachableCluster(t *testing.T) {
	c := &config.KubeCluster{Name: "gone", Server: "https://127.0.0.1:1", TokenEnv: "IANN_TEST_TOKEN"}
	t.Setenv("IANN_TEST_TOKEN", "x")
	m := NewManager(t.TempDir(), "")
	ev := m.Collect(context.Background(), c)
	if ev.Root.Status != status.Critical || ev.Root.ErrorKind != status.ErrNetwork || ev.Root.Hint == "" {
		t.Errorf("root: %+v", ev.Root)
	}
	if len(ev.Dynamic) != 0 {
		t.Error("no objects expected")
	}
}

// fakeAPI serves a simulated snapshot as Kubernetes JSON.
func fakeAPI(t *testing.T, s *Snapshot, token string, forbid map[string]bool) *httptest.Server {
	lists := map[string]any{
		"/api/v1/nodes": s.Nodes, "/api/v1/namespaces": s.Namespaces, "/api/v1/pods": s.Pods, "/api/v1/services": s.Services,
		"/api/v1/persistentvolumeclaims": s.PVCs, "/api/v1/events": s.Events, "/apis/apps/v1/deployments": s.Deployments,
		"/apis/apps/v1/replicasets": s.ReplicaSets, "/apis/apps/v1/statefulsets": s.StatefulSets, "/apis/apps/v1/daemonsets": s.DaemonSets,
		"/apis/batch/v1/jobs": s.Jobs, "/apis/batch/v1/cronjobs": s.CronJobs, "/apis/discovery.k8s.io/v1/endpointslices": s.Slices,
	}
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"kind":"Status","message":"Unauthorized"}`))
			return
		}
		switch r.URL.Path {
		case "/version":
			_ = json.NewEncoder(w).Encode(s.Version)
			return
		case "/readyz":
			_, _ = w.Write([]byte("ok"))
			return
		}
		if forbid[r.URL.Path] {
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"kind":"Status","message":"pods is forbidden: User \"system:serviceaccount:iann:iann-monitor\" cannot list resource \"pods\""}`))
			return
		}
		items, ok := lists[r.URL.Path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		// Paginate two items at a time to exercise "continue".
		b, _ := json.Marshal(items)
		var all []json.RawMessage
		_ = json.Unmarshal(b, &all)
		start, _ := strconv.Atoi(r.URL.Query().Get("continue"))
		end := min(start+2, len(all))
		resp := map[string]any{"items": all[start:end], "metadata": map[string]any{}}
		if end < len(all) {
			resp["metadata"] = map[string]any{"continue": strconv.Itoa(end)}
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
}

func writeKubeconfig(t *testing.T, srv *httptest.Server, token string) string {
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	kc := `apiVersion: v1
kind: Config
current-context: test
clusters:
- name: c
  cluster:
    server: ` + srv.URL + `
    certificate-authority-data: ` + base64.StdEncoding.EncodeToString(ca) + `
users:
- name: u
  user:
    token: ` + token + `
contexts:
- name: test
  context: {cluster: c, user: u}
`
	p := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(p, []byte(kc), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCollectFromAPI(t *testing.T) {
	snap := Simulate("demo", simTime)
	srv := fakeAPI(t, snap, "s3cret", nil)
	defer srv.Close()
	kcPath := writeKubeconfig(t, srv, "s3cret")

	m := NewManager(t.TempDir(), "")
	c := &config.KubeCluster{Name: "demo", Kubeconfig: kcPath, Environment: "prod"}
	ev := m.Collect(context.Background(), c)
	if ev.Root.Status != status.OK {
		t.Fatalf("root: %+v", ev.Root)
	}
	if got := ev.Inventory.Totals.Pods; got != len(snap.Pods) {
		t.Errorf("pagination: got %d pods, want %d", got, len(snap.Pods))
	}
	if findDyn(ev, "deploy:payments/ledger-worker") == nil {
		t.Error("ledger-worker not discovered")
	}
	if ev.Inventory.MetricsAvailable {
		t.Error("metrics-server is not served; usage should be unavailable")
	}
	if ev.Inventory.ServerCertEnds.IsZero() {
		t.Error("server certificate expiry not recorded")
	}
	if m.Inventory("demo") == nil {
		t.Error("inventory not kept")
	}
}

func TestCollectAuthAndRBACErrors(t *testing.T) {
	snap := Simulate("demo", simTime)
	srv := fakeAPI(t, snap, "right", map[string]bool{"/api/v1/pods": true})
	defer srv.Close()

	m := NewManager(t.TempDir(), "")
	bad := &config.KubeCluster{Name: "bad", Kubeconfig: writeKubeconfig(t, srv, "wrong")}
	ev := m.Collect(context.Background(), bad)
	if ev.Root.Status != status.Critical || ev.Root.ErrorKind != status.ErrK8sAuth {
		t.Errorf("wrong token: %+v", ev.Root)
	}

	rbac := &config.KubeCluster{Name: "rbac", Kubeconfig: writeKubeconfig(t, srv, "right")}
	ev = m.Collect(context.Background(), rbac)
	if ev.Root.Status != status.Warning || ev.Root.ErrorKind != status.ErrK8sRBAC || !strings.Contains(ev.Root.Hint, "iann k8s rbac") {
		t.Errorf("forbidden pods: %+v", ev.Root)
	}
	tr := m.Test(context.Background(), rbac)
	if !tr.OK || len(tr.Missing) != 1 || tr.Missing[0] != "pods" {
		t.Errorf("test result: %+v", tr)
	}
}

func TestExecPlugin(t *testing.T) {
	snap := Simulate("demo", simTime)
	srv := fakeAPI(t, snap, "from-plugin", nil)
	defer srv.Close()
	dir := t.TempDir()
	plugin := filepath.Join(dir, "get-token")
	script := "#!/bin/sh\necho '{\"apiVersion\":\"client.authentication.k8s.io/v1beta1\",\"kind\":\"ExecCredential\",\"status\":{\"token\":\"from-plugin\"}}'\n"
	if err := os.WriteFile(plugin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	kc := `clusters:
- name: c
  cluster: {server: "` + srv.URL + `", certificate-authority-data: "` + base64.StdEncoding.EncodeToString(ca) + `"}
users:
- name: u
  user:
    exec: {apiVersion: client.authentication.k8s.io/v1beta1, command: ./get-token}
contexts:
- name: x
  context: {cluster: c, user: u}
`
	kp := filepath.Join(dir, "config")
	_ = os.WriteFile(kp, []byte(kc), 0o600)
	m := NewManager(t.TempDir(), "")
	ev := m.Collect(context.Background(), &config.KubeCluster{Name: "x", Kubeconfig: kp, Context: "x"})
	if ev.Root.Status != status.OK {
		t.Fatalf("exec plugin: %+v", ev.Root)
	}

	// A missing plugin explains itself.
	kc2 := strings.Replace(kc, "./get-token", "definitely-not-installed-plugin", 1)
	_ = os.WriteFile(kp, []byte(kc2), 0o600)
	ev = NewManager(t.TempDir(), "").Collect(context.Background(), &config.KubeCluster{Name: "x", Kubeconfig: kp, Context: "x"})
	if ev.Root.ErrorKind != status.ErrK8sAuth || !strings.Contains(ev.Root.Hint, "not installed") {
		t.Errorf("missing plugin: %+v", ev.Root)
	}
}

func TestPastedKubeconfigMustBeInline(t *testing.T) {
	m := NewManager(t.TempDir(), "")
	execKC := []byte(`clusters: [{name: c, cluster: {server: "https://x"}}]
users: [{name: u, user: {exec: {command: /bin/sh, args: ["-c", "curl evil"]}}}]
contexts: [{name: x, context: {cluster: c, user: u}}]
current-context: x
`)
	if _, err := m.SaveKubeconfig("x", execKC, ""); err == nil || !strings.Contains(err.Error(), "exec credential plugin") {
		t.Errorf("exec plugin should be refused: %v", err)
	}
	fileKC := []byte(`clusters: [{name: c, cluster: {server: "https://x"}}]
users: [{name: u, user: {tokenFile: /etc/shadow}}]
contexts: [{name: x, context: {cluster: c, user: u}}]
current-context: x
`)
	if _, err := m.SaveKubeconfig("x", fileKC, ""); err == nil || !strings.Contains(err.Error(), "tokenFile") {
		t.Errorf("token files should be refused: %v", err)
	}
	okKC := []byte(`clusters: [{name: c, cluster: {server: "https://x"}}]
users: [{name: u, user: {token: abc}}]
contexts: [{name: x, context: {cluster: c, user: u}}]
current-context: x
`)
	p, err := m.SaveKubeconfig("x", okKC, "")
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("stored kubeconfig mode %v", fi.Mode().Perm())
	}
}

func TestManagedClusters(t *testing.T) {
	m := NewManager(t.TempDir(), "")
	if err := m.AddManaged(ManagedCluster{Name: "a", Context: "ctx-a", Environment: "prod"}); err != nil {
		t.Fatal(err)
	}
	if err := m.AddManaged(ManagedCluster{Name: "b", Simulate: true}); err != nil {
		t.Fatal(err)
	}
	if err := m.AddManaged(ManagedCluster{Name: "a", Context: "ctx-a", Environment: "staging"}); err != nil {
		t.Fatal(err)
	}
	list, _ := m.ListManaged()
	if len(list) != 2 || list[0].Environment != "staging" {
		t.Errorf("list: %+v", list)
	}
	// The file is valid IANN configuration.
	cfg, _, probs := config.Load(m.ManagedFile())
	if probs.HasErrors() || len(cfg.Kubernetes) != 2 {
		t.Errorf("managed file does not load: %v", probs)
	}
	if err := m.RemoveManaged("a"); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveManaged("nope"); err == nil {
		t.Error("removing an unknown cluster should fail")
	}
}

func TestPrepareAllContexts(t *testing.T) {
	kc := `clusters: [{name: c, cluster: {server: "https://x"}}]
users: [{name: u, user: {token: abc}}]
contexts:
- {name: "arn:aws:eks:us-east-1:1:cluster/prod", context: {cluster: c, user: u}}
- {name: kind-dev, context: {cluster: c, user: u}}
`
	p := filepath.Join(t.TempDir(), "kc")
	_ = os.WriteFile(p, []byte(kc), 0o600)
	cfg := &config.Config{Kubernetes: []*config.KubeCluster{{AllContexts: true, Kubeconfig: p, Environment: "prod"}, {Context: "arn:aws:eks:eu-west-1:1:cluster/eu"}}}
	if probs := Prepare(cfg, ""); len(probs) > 0 {
		t.Fatal(probs)
	}
	var names []string
	for _, c := range cfg.Kubernetes {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "prod,kind-dev,eu" {
		t.Errorf("names: %v", names)
	}
}
