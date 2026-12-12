package kube

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Snapshot is everything IANN read from a cluster in one collection.
type Snapshot struct {
	Time        time.Time
	Version     Version
	APILatency  time.Duration
	Ready       bool
	ReadyDetail string // failing /readyz checks

	Nodes        []Node
	Pods         []Pod
	ReplicaSets  []ReplicaSet
	Deployments  []Deployment
	StatefulSets []StatefulSet
	DaemonSets   []DaemonSet
	Jobs         []Job
	CronJobs     []CronJob
	Services     []Service
	Slices       []EndpointSlice
	PVCs         []PVC
	Events       []Event
	Namespaces   []Namespace
	NodeMetrics  []NodeMetrics
	PodMetrics   []PodMetrics

	MetricsAvailable bool
	// Errors holds per-resource read failures (e.g. RBAC); the evaluator
	// turns them into warnings with hints.
	Errors map[string]error
	// Fatal is set when the API server could not be reached at all.
	Fatal error
	// Certificate expiry dates, when known.
	ServerCertEnds, ClientCertEnds time.Time
}

// Permission is one read IANN needs, and whether it worked.
type Permission struct {
	Resource string `json:"resource"`
	OK       bool   `json:"ok"`
	Optional bool   `json:"optional,omitempty"`
	Error    string `json:"error,omitempty"`
}

type resource struct {
	name     string
	path     string
	optional bool
	into     func(ctx context.Context, c *Client, s *Snapshot, path string) error
}

func listInto[T any](dst func(*Snapshot) *[]T) func(context.Context, *Client, *Snapshot, string) error {
	return func(ctx context.Context, c *Client, s *Snapshot, path string) error {
		items, err := List[T](ctx, c, path)
		if err == nil {
			*dst(s) = items
		}
		return err
	}
}

// Resources lists everything the collector reads, in RBAC terms.
var resources = []resource{
	{"nodes", "/api/v1/nodes", false, listInto(func(s *Snapshot) *[]Node { return &s.Nodes })},
	{"namespaces", "/api/v1/namespaces", false, listInto(func(s *Snapshot) *[]Namespace { return &s.Namespaces })},
	{"pods", "/api/v1/pods", false, listInto(func(s *Snapshot) *[]Pod { return &s.Pods })},
	{"services", "/api/v1/services", false, listInto(func(s *Snapshot) *[]Service { return &s.Services })},
	{"persistentvolumeclaims", "/api/v1/persistentvolumeclaims", true, listInto(func(s *Snapshot) *[]PVC { return &s.PVCs })},
	{"events", "/api/v1/events?fieldSelector=type%3DWarning", true, listInto(func(s *Snapshot) *[]Event { return &s.Events })},
	{"deployments", "/apis/apps/v1/deployments", false, listInto(func(s *Snapshot) *[]Deployment { return &s.Deployments })},
	{"replicasets", "/apis/apps/v1/replicasets", false, listInto(func(s *Snapshot) *[]ReplicaSet { return &s.ReplicaSets })},
	{"statefulsets", "/apis/apps/v1/statefulsets", false, listInto(func(s *Snapshot) *[]StatefulSet { return &s.StatefulSets })},
	{"daemonsets", "/apis/apps/v1/daemonsets", false, listInto(func(s *Snapshot) *[]DaemonSet { return &s.DaemonSets })},
	{"jobs", "/apis/batch/v1/jobs", true, listInto(func(s *Snapshot) *[]Job { return &s.Jobs })},
	{"cronjobs", "/apis/batch/v1/cronjobs", true, listInto(func(s *Snapshot) *[]CronJob { return &s.CronJobs })},
	{"endpointslices", "/apis/discovery.k8s.io/v1/endpointslices", true, listInto(func(s *Snapshot) *[]EndpointSlice { return &s.Slices })},
	{"metrics: nodes", "/apis/metrics.k8s.io/v1beta1/nodes", true, listInto(func(s *Snapshot) *[]NodeMetrics { return &s.NodeMetrics })},
	{"metrics: pods", "/apis/metrics.k8s.io/v1beta1/pods", true, listInto(func(s *Snapshot) *[]PodMetrics { return &s.PodMetrics })},
}

// Collect reads a snapshot of the cluster. Lists run in parallel.
func Collect(ctx context.Context, c *Client) *Snapshot {
	s := &Snapshot{Time: time.Now(), Errors: map[string]error{}}
	start := time.Now()
	if err := c.Get(ctx, "/version", &s.Version); err != nil {
		// /version is readable by everyone; if it fails the API is down or
		// the credentials don't work at all.
		s.Fatal = err
		return s
	}
	s.APILatency = time.Since(start)
	// /readyz?verbose is text; read it raw.
	if b, err := c.raw(ctx, "/readyz?verbose", false); err == nil {
		s.Ready = true
		_ = b
	} else if ae, ok := err.(*APIError); ok && (ae.Code == 403 || ae.Code == 401 || ae.Code == 404) {
		s.Ready = true // not allowed to ask; /version worked, so assume ready
	} else if ok {
		s.Ready = false
		s.ReadyDetail = failingReadyz(ae.Message)
	} else {
		s.ReadyDetail = err.Error()
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for _, r := range resources {
		r := r
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			tmp := &Snapshot{}
			err := r.into(ctx, c, tmp, r.path)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				s.Errors[r.name] = err
				return
			}
			mergeSnapshot(s, tmp)
		}()
	}
	wg.Wait()
	if err := s.Errors["metrics: nodes"]; err != nil {
		var ae *APIError
		if errors.As(err, &ae) && (ae.Code == 404 || ae.Code == 503) {
			// metrics-server is optional (or briefly unavailable): not an error.
			delete(s.Errors, "metrics: nodes")
			delete(s.Errors, "metrics: pods")
		}
	} else {
		s.MetricsAvailable = true
	}
	if len(s.Errors) == len(resources) {
		for _, e := range s.Errors {
			s.Fatal = e
			break
		}
	}
	return s
}

func mergeSnapshot(dst, src *Snapshot) {
	if src.Nodes != nil {
		dst.Nodes = src.Nodes
	}
	if src.Pods != nil {
		dst.Pods = src.Pods
	}
	if src.ReplicaSets != nil {
		dst.ReplicaSets = src.ReplicaSets
	}
	if src.Deployments != nil {
		dst.Deployments = src.Deployments
	}
	if src.StatefulSets != nil {
		dst.StatefulSets = src.StatefulSets
	}
	if src.DaemonSets != nil {
		dst.DaemonSets = src.DaemonSets
	}
	if src.Jobs != nil {
		dst.Jobs = src.Jobs
	}
	if src.CronJobs != nil {
		dst.CronJobs = src.CronJobs
	}
	if src.Services != nil {
		dst.Services = src.Services
	}
	if src.Slices != nil {
		dst.Slices = src.Slices
	}
	if src.PVCs != nil {
		dst.PVCs = src.PVCs
	}
	if src.Events != nil {
		dst.Events = src.Events
	}
	if src.Namespaces != nil {
		dst.Namespaces = src.Namespaces
	}
	if src.NodeMetrics != nil {
		dst.NodeMetrics = src.NodeMetrics
	}
	if src.PodMetrics != nil {
		dst.PodMetrics = src.PodMetrics
	}
}

func failingReadyz(body string) string {
	var bad []string
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[-]") {
			bad = append(bad, strings.TrimPrefix(l, "[-]"))
		}
	}
	if len(bad) == 0 {
		return strings.TrimSpace(body)
	}
	return strings.Join(bad, "; ")
}

// Permissions reports which reads worked in a snapshot.
func (s *Snapshot) Permissions() []Permission {
	var out []Permission
	for _, r := range resources {
		p := Permission{Resource: r.name, OK: true, Optional: r.optional}
		if err, bad := s.Errors[r.name]; bad {
			p.OK = false
			p.Error = err.Error()
		} else if s.Fatal != nil {
			p.OK, p.Error = false, "not attempted"
		}
		if strings.HasPrefix(r.name, "metrics") && !s.MetricsAvailable && s.Errors[r.name] == nil && s.Fatal == nil {
			p.OK, p.Error = false, "metrics-server not installed (optional: enables CPU/memory usage)"
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return !out[i].Optional && out[j].Optional })
	return out
}

// TestResult summarises a connection test for the "add cluster" flow.
type TestResult struct {
	OK          bool         `json:"ok"`
	Server      string       `json:"server"`
	Version     string       `json:"version,omitempty"`
	Platform    string       `json:"platform,omitempty"`
	LatencyMs   float64      `json:"latency_ms"`
	Nodes       int          `json:"nodes"`
	Pods        int          `json:"pods"`
	Namespaces  int          `json:"namespaces"`
	Workloads   int          `json:"workloads"`
	Error       string       `json:"error,omitempty"`
	ErrorKind   string       `json:"error_kind,omitempty"`
	Hint        string       `json:"hint,omitempty"`
	Permissions []Permission `json:"permissions,omitempty"`
	Missing     []string     `json:"missing,omitempty"`
}

// Test connects to a cluster and reports what IANN would see.
func Test(ctx context.Context, c *Client) TestResult {
	s := Collect(ctx, c)
	return testFromSnapshot(c.Server, s)
}

func testFromSnapshot(server string, s *Snapshot) TestResult {
	r := TestResult{Server: server, LatencyMs: float64(s.APILatency.Microseconds()) / 1000}
	if s.Fatal != nil {
		r.Error = s.Fatal.Error()
		r.ErrorKind, r.Hint = Classify(s.Fatal)
		r.Permissions = s.Permissions()
		return r
	}
	r.OK = true
	r.Version = s.Version.GitVersion
	r.Platform = detectPlatform(s)
	r.Nodes, r.Pods, r.Namespaces = len(s.Nodes), len(s.Pods), len(s.Namespaces)
	r.Workloads = len(s.Deployments) + len(s.StatefulSets) + len(s.DaemonSets)
	r.Permissions = s.Permissions()
	for _, p := range r.Permissions {
		if !p.OK && !p.Optional {
			r.Missing = append(r.Missing, p.Resource)
		}
	}
	if len(r.Missing) > 0 {
		r.Hint = fmt.Sprintf("Connected, but IANN cannot list %s. Apply the read-only ClusterRole: iann k8s rbac | kubectl apply -f -", strings.Join(r.Missing, ", "))
	}
	return r
}
