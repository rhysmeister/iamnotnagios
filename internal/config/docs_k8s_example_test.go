package config

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDocsKubernetesExample checks that the YAML example in the Kubernetes
// section of docs.js loads and resolves.
func TestDocsKubernetesExample(t *testing.T) {
	dir := t.TempDir()
	y := `
environments: [{ name: prod }, { name: staging }]
kubernetes:
  - context: prod-eks              # from ~/.kube/config (or KUBECONFIG)
    environment: prod
  - name: staging                  # several clusters from one kubeconfig
    all_contexts: true
    environment: staging
  - name: shared
    server: https://10.0.0.1:6443  # or: in_cluster: true
    token_env: SHARED_K8S_TOKEN
    ca_file: /etc/iann/shared-ca.crt
    exclude_namespaces: ["kube-*"]
    namespace_environments: { "*-staging": staging, "*": prod }
`
	p := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(p, []byte(y), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, probs := Load(p)
	if len(probs) > 0 {
		t.Fatalf("load: %v", probs)
	}
	if len(cfg.Kubernetes) != 3 {
		t.Fatalf("want 3 clusters, got %d", len(cfg.Kubernetes))
	}
	if got := cfg.Kubernetes[2].NamespaceEnvironments["*-staging"]; got != "staging" {
		t.Fatalf("namespace_environments: %q", got)
	}
}
