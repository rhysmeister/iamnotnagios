package kube

import "strings"

// RBACManifest returns a read-only ServiceAccount, ClusterRole and binding
// for IANN, plus a long-lived token Secret. Apply it with
//
//	iann k8s rbac | kubectl apply -f -
//
// It grants get/list on exactly what the collector reads; nothing else.
// Secrets and ConfigMaps are never read.
func RBACManifest(namespace string) string {
	if namespace == "" {
		namespace = "iann"
	}
	return strings.ReplaceAll(rbacTemplate, "NAMESPACE", namespace)
}

const rbacTemplate = `# IANN read-only access. Apply with:  iann k8s rbac | kubectl apply -f -
apiVersion: v1
kind: Namespace
metadata:
  name: NAMESPACE
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: iann-monitor
  namespace: NAMESPACE
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: iann-monitor
rules:
  - apiGroups: [""]
    resources: [nodes, namespaces, pods, services, persistentvolumeclaims, events]
    verbs: [get, list]
  - apiGroups: [apps]
    resources: [deployments, replicasets, statefulsets, daemonsets]
    verbs: [get, list]
  - apiGroups: [batch]
    resources: [jobs, cronjobs]
    verbs: [get, list]
  - apiGroups: [discovery.k8s.io]
    resources: [endpointslices]
    verbs: [get, list]
  - apiGroups: [metrics.k8s.io]
    resources: [nodes, pods]
    verbs: [get, list]
  - nonResourceURLs: [/version, /readyz, /livez, /healthz]
    verbs: [get]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: iann-monitor
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: iann-monitor
subjects:
  - kind: ServiceAccount
    name: iann-monitor
    namespace: NAMESPACE
---
# A token for IANN to use from outside the cluster. Read it with:
#   kubectl -n NAMESPACE get secret iann-monitor-token -o jsonpath='{.data.token}' | base64 -d
apiVersion: v1
kind: Secret
metadata:
  name: iann-monitor-token
  namespace: NAMESPACE
  annotations:
    kubernetes.io/service-account.name: iann-monitor
type: kubernetes.io/service-account-token
`

// KubeconfigScript prints shell commands that build a self-contained
// kubeconfig for the iann-monitor service account, ready to paste into
// IANN's "Add cluster" dialog.
func KubeconfigScript(namespace string) string {
	if namespace == "" {
		namespace = "iann"
	}
	return strings.ReplaceAll(`# Run with kubectl pointed at the cluster (after applying the RBAC above):
NS=NAMESPACE
SERVER=$(kubectl config view --minify -o jsonpath='{.clusters[0].cluster.server}')
CA=$(kubectl -n $NS get secret iann-monitor-token -o jsonpath='{.data.ca\.crt}')
TOKEN=$(kubectl -n $NS get secret iann-monitor-token -o jsonpath='{.data.token}' | base64 -d)
cat > iann-kubeconfig.yaml <<EOF
apiVersion: v1
kind: Config
clusters:
- name: cluster
  cluster:
    server: $SERVER
    certificate-authority-data: $CA
users:
- name: iann-monitor
  user:
    token: $TOKEN
contexts:
- name: iann
  context: {cluster: cluster, user: iann-monitor}
current-context: iann
EOF
echo "Wrote iann-kubeconfig.yaml: paste it into IANN (Kubernetes → Add cluster → Paste kubeconfig)"
`, "NAMESPACE", namespace)
}
