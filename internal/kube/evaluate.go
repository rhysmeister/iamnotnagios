package kube

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/status"
)

// CheckResult is the result for one IANN object of a cluster.
type CheckResult struct {
	Key         string
	Name        string // e.g. "deploy:payments/api"
	K8sKind     string // Node, Deployment, StatefulSet, DaemonSet, CronJob, Service
	Namespace   string
	Environment string
	Description string
	Group       string
	Result      status.Result
}

// Evaluation is the outcome of evaluating one snapshot.
type Evaluation struct {
	Root      status.Result
	Summary   map[string]status.Result // nodes, capacity, pods, storage, jobs
	Dynamic   []CheckResult
	Inventory *Inventory
}

// Inventory is what the Kubernetes pages of the UI show.
type Inventory struct {
	Name             string          `json:"name"`
	Environment      string          `json:"environment"`
	Context          string          `json:"context,omitempty"`
	Server           string          `json:"server,omitempty"`
	Version          string          `json:"version,omitempty"`
	Platform         string          `json:"platform,omitempty"`
	APIms            float64         `json:"api_ms"`
	CollectedAt      time.Time       `json:"collected_at"`
	DurationMs       float64         `json:"duration_ms"`
	Error            string          `json:"error,omitempty"`
	ErrorKind        string          `json:"error_kind,omitempty"`
	Hint             string          `json:"hint,omitempty"`
	Ready            bool            `json:"ready"`
	ReadyDetail      string          `json:"ready_detail,omitempty"`
	MetricsAvailable bool            `json:"metrics_available"`
	Simulated        bool            `json:"simulated,omitempty"`
	Managed          bool            `json:"managed,omitempty"`
	Src              config.Source   `json:"src"`
	Totals           Totals          `json:"totals"`
	Nodes            []NodeInfo      `json:"nodes"`
	Namespaces       []NamespaceInfo `json:"namespaces"`
	Workloads        []WorkloadInfo  `json:"workloads"`
	Services         []ServiceInfo   `json:"services"`
	Issues           []Issue         `json:"issues"`
	Events           []EventInfo     `json:"events"`
	Permissions      []Permission    `json:"permissions,omitempty"`
	ServerCertEnds   time.Time       `json:"server_cert_expires,omitempty"`
	ClientCertEnds   time.Time       `json:"client_cert_expires,omitempty"`
}

type Totals struct {
	Nodes         int     `json:"nodes"`
	NodesReady    int     `json:"nodes_ready"`
	Pods          int     `json:"pods"`
	PodsRunning   int     `json:"pods_running"`
	PodsPending   int     `json:"pods_pending"`
	PodsSucceeded int     `json:"pods_succeeded"`
	PodsFailed    int     `json:"pods_failed"`
	PodsProblem   int     `json:"pods_problem"`
	PodCap        int     `json:"pod_capacity"`
	Namespaces    int     `json:"namespaces"`
	Workloads     int     `json:"workloads"`
	Services      int     `json:"services"`
	PVCs          int     `json:"pvcs"`
	PVCsBound     int     `json:"pvcs_bound"`
	CronJobs      int     `json:"cronjobs"`
	JobsRunning   int     `json:"jobs_running"`
	CPUAlloc      float64 `json:"cpu_alloc"`
	CPUReq        float64 `json:"cpu_req"`
	CPUUse        float64 `json:"cpu_use"`
	MemAlloc      float64 `json:"mem_alloc"`
	MemReq        float64 `json:"mem_req"`
	MemUse        float64 `json:"mem_use"`
}

type NodeInfo struct {
	Key          string        `json:"key"`
	Name         string        `json:"name"`
	Ready        bool          `json:"ready"`
	Cordoned     bool          `json:"cordoned"`
	Roles        []string      `json:"roles,omitempty"`
	Status       status.Status `json:"status"`
	Conditions   []string      `json:"conditions,omitempty"`
	CPUAlloc     float64       `json:"cpu_alloc"`
	CPUReq       float64       `json:"cpu_req"`
	CPUUse       float64       `json:"cpu_use"`
	MemAlloc     float64       `json:"mem_alloc"`
	MemReq       float64       `json:"mem_req"`
	MemUse       float64       `json:"mem_use"`
	Pods         int           `json:"pods"`
	PodCap       int           `json:"pod_capacity"`
	Kubelet      string        `json:"kubelet,omitempty"`
	InstanceType string        `json:"instance_type,omitempty"`
	Zone         string        `json:"zone,omitempty"`
	Arch         string        `json:"arch,omitempty"`
	OS           string        `json:"os,omitempty"`
	Created      time.Time     `json:"created"`
	Summary      string        `json:"summary"`
}

type NamespaceInfo struct {
	Name        string        `json:"name"`
	Environment string        `json:"environment"`
	Pods        int           `json:"pods"`
	Workloads   int           `json:"workloads"`
	Problems    int           `json:"problems"`
	Status      status.Status `json:"status"`
	CPUUse      float64       `json:"cpu_use"`
	MemUse      float64       `json:"mem_use"`
	Excluded    bool          `json:"excluded,omitempty"`
}

type PodBrief struct {
	Name     string        `json:"name"`
	Phase    string        `json:"phase"`
	Node     string        `json:"node,omitempty"`
	Ready    bool          `json:"ready"`
	Restarts int           `json:"restarts"`
	Reason   string        `json:"reason,omitempty"`
	Status   status.Status `json:"status"`
}

type WorkloadInfo struct {
	Key         string        `json:"key"`
	Kind        string        `json:"kind"`
	Namespace   string        `json:"namespace"`
	Name        string        `json:"name"`
	Environment string        `json:"environment"`
	Desired     int           `json:"desired"`
	Ready       int           `json:"ready"`
	Updated     int           `json:"updated"`
	Status      status.Status `json:"status"`
	Summary     string        `json:"summary"`
	Reason      string        `json:"reason,omitempty"`
	Restarts    int           `json:"restarts"`
	Images      []string      `json:"images,omitempty"`
	CPUUse      float64       `json:"cpu_use"`
	MemUse      float64       `json:"mem_use"`
	CPUReq      float64       `json:"cpu_req"`
	MemReq      float64       `json:"mem_req"`
	MemLimit    float64       `json:"mem_limit"`
	Pods        []PodBrief    `json:"pods,omitempty"`
	Created     time.Time     `json:"created"`
	Schedule    string        `json:"schedule,omitempty"`
}

type ServiceInfo struct {
	Key       string        `json:"key,omitempty"`
	Namespace string        `json:"namespace"`
	Name      string        `json:"name"`
	Type      string        `json:"type"`
	Ready     int           `json:"ready"`
	Total     int           `json:"total"`
	Ports     []string      `json:"ports,omitempty"`
	External  string        `json:"external,omitempty"`
	Status    status.Status `json:"status"`
	Summary   string        `json:"summary"`
}

// Issue is one concrete problem, explained.
type Issue struct {
	Key       string        `json:"key,omitempty"` // IANN object that reports it
	Namespace string        `json:"namespace,omitempty"`
	Kind      string        `json:"kind"`
	Object    string        `json:"object"`
	Container string        `json:"container,omitempty"`
	Reason    string        `json:"reason"`
	Message   string        `json:"message,omitempty"`
	Hint      string        `json:"hint,omitempty"`
	Command   string        `json:"command,omitempty"` // a kubectl command that shows more
	Severity  status.Status `json:"severity"`
	Since     time.Time     `json:"since,omitempty"`
}

type EventInfo struct {
	Time      time.Time `json:"time"`
	Namespace string    `json:"namespace,omitempty"`
	Kind      string    `json:"kind"`
	Object    string    `json:"object"`
	Reason    string    `json:"reason"`
	Message   string    `json:"message"`
	Count     int       `json:"count"`
}

// RestartTracker remembers container restart counts between collections so
// IANN can say "5 restarts in the last hour" rather than a lifetime total.
type RestartTracker struct {
	samples map[string][]restartSample
}

type restartSample struct {
	t     time.Time
	count int
}

func NewRestartTracker() *RestartTracker {
	return &RestartTracker{samples: map[string][]restartSample{}}
}

// observe records count for key and returns the restarts within window.
func (t *RestartTracker) observe(key string, now time.Time, count int, window time.Duration) int {
	ss := append(t.samples[key], restartSample{now, count})
	cut := now.Add(-window)
	i := 0
	for i < len(ss)-1 && ss[i+1].t.Before(cut) {
		i++
	}
	ss = ss[i:]
	t.samples[key] = ss
	d := count - ss[0].count
	if d < 0 { // pod recreated with the same name
		d = 0
	}
	return d
}

func (t *RestartTracker) prune(seen map[string]bool) {
	for k := range t.samples {
		if !seen[k] {
			delete(t.samples, k)
		}
	}
}

// evaluator holds per-evaluation lookups.
type evaluator struct {
	c       *config.KubeCluster
	s       *Snapshot
	now     time.Time
	th      config.KubeThresholds
	rt      *RestartTracker
	seenRT  map[string]bool
	rsOwner map[string]string // ns/rs -> deployment name
	jobOwn  map[string]string // ns/job -> cronjob name
	podsBy  map[string][]*Pod // "Kind:ns/name" of top-level owner -> pods
	podUse  map[string][2]float64
	events  map[string][]Event // "Kind:ns/name" -> warning events
	inv     *Inventory
	issues  []Issue
}

// Evaluate turns a snapshot into results and an inventory.
func Evaluate(c *config.KubeCluster, s *Snapshot, rt *RestartTracker) Evaluation {
	if rt == nil {
		rt = NewRestartTracker()
	}
	config.ApplyKubeDefaults(c)
	ev := &evaluator{c: c, s: s, now: s.Time, th: c.Thresholds, rt: rt, seenRT: map[string]bool{},
		rsOwner: map[string]string{}, jobOwn: map[string]string{}, podsBy: map[string][]*Pod{},
		podUse: map[string][2]float64{}, events: map[string][]Event{}}
	if ev.now.IsZero() {
		ev.now = time.Now()
	}
	inv := &Inventory{Name: c.Name, Environment: c.Environment, Context: c.Context, Server: c.Server, CollectedAt: ev.now,
		Simulated: c.Simulate, Src: c.Src, Nodes: []NodeInfo{}, Namespaces: []NamespaceInfo{}, Workloads: []WorkloadInfo{},
		Services: []ServiceInfo{}, Issues: []Issue{}, Events: []EventInfo{}}
	ev.inv = inv
	out := Evaluation{Summary: map[string]status.Result{}, Inventory: inv}
	if s.Fatal != nil {
		kind, hint := Classify(s.Fatal)
		out.Root = status.Result{Status: status.Critical, Output: "Kubernetes API unreachable: " + s.Fatal.Error(), ErrorKind: kind, Hint: hint, ExitCode: 2}
		inv.Error, inv.ErrorKind, inv.Hint = s.Fatal.Error(), kind, hint
		inv.Permissions = s.Permissions()
		return out
	}
	inv.Version = s.Version.GitVersion
	inv.Platform = detectPlatform(s)
	inv.APIms = float64(s.APILatency.Microseconds()) / 1000
	inv.Ready, inv.ReadyDetail = s.Ready, s.ReadyDetail
	inv.MetricsAvailable = s.MetricsAvailable
	inv.Permissions = s.Permissions()
	inv.ServerCertEnds, inv.ClientCertEnds = s.ServerCertEnds, s.ClientCertEnds

	ev.index()
	nodesRes := ev.nodes(&out)
	capRes := ev.capacity()
	ev.workloads(&out)
	ev.cronJobs(&out)
	ev.services(&out)
	podsRes := ev.podsSummary()
	storRes := ev.storage()
	jobsRes := ev.jobsSummary()
	ev.namespaces(&out)
	ev.warningEvents()
	rt.prune(ev.seenRT)

	out.Summary["nodes"] = nodesRes
	out.Summary["capacity"] = capRes
	out.Summary["pods"] = podsRes
	out.Summary["storage"] = storRes
	out.Summary["jobs"] = jobsRes
	out.Root = ev.root()
	sort.SliceStable(ev.issues, func(i, j int) bool {
		if (ev.issues[i].Severity).Rank() != (ev.issues[j].Severity).Rank() {
			return (ev.issues[i].Severity).Rank() > (ev.issues[j].Severity).Rank()
		}
		return ev.issues[i].Namespace+ev.issues[i].Object < ev.issues[j].Namespace+ev.issues[j].Object
	})
	inv.Issues = ev.issues
	if len(inv.Issues) > 300 {
		inv.Issues = inv.Issues[:300]
	}
	return out
}

// NamespaceEnv maps a namespace to an environment.
func NamespaceEnv(c *config.KubeCluster, ns string) string {
	if e, ok := c.NamespaceEnvironments[ns]; ok {
		return e
	}
	var pats []string
	for p := range c.NamespaceEnvironments {
		pats = append(pats, p)
	}
	sort.Slice(pats, func(i, j int) bool { return len(pats[i]) > len(pats[j]) })
	for _, p := range pats {
		if config.Glob(p, ns) {
			return c.NamespaceEnvironments[p]
		}
	}
	return c.Environment
}

// NamespaceIncluded applies namespaces / exclude_namespaces.
func NamespaceIncluded(c *config.KubeCluster, ns string) bool {
	if len(c.Namespaces) > 0 && !config.GlobAny(c.Namespaces, ns) {
		return false
	}
	return !config.GlobAny(c.ExcludeNamespaces, ns)
}

// ObjectKey builds the IANN key for a cluster object.
func ObjectKey(cluster, name string) string { return cluster + "/" + name }

func (ev *evaluator) included(ns string) bool { return NamespaceIncluded(ev.c, ns) }

func (ev *evaluator) index() {
	for _, rs := range ev.s.ReplicaSets {
		for _, o := range rs.Metadata.OwnerReferences {
			if o.Kind == "Deployment" {
				ev.rsOwner[rs.Metadata.Namespace+"/"+rs.Metadata.Name] = o.Name
			}
		}
	}
	for _, j := range ev.s.Jobs {
		for _, o := range j.Metadata.OwnerReferences {
			if o.Kind == "CronJob" {
				ev.jobOwn[j.Metadata.Namespace+"/"+j.Metadata.Name] = o.Name
			}
		}
	}
	for i := range ev.s.Pods {
		p := &ev.s.Pods[i]
		k, n := ev.topOwner(p)
		ev.podsBy[k+":"+p.Metadata.Namespace+"/"+n] = append(ev.podsBy[k+":"+p.Metadata.Namespace+"/"+n], p)
	}
	for _, pm := range ev.s.PodMetrics {
		var cpu, mem float64
		for _, c := range pm.Containers {
			cpu += ParseQuantity(c.Usage["cpu"])
			mem += ParseQuantity(c.Usage["memory"])
		}
		ev.podUse[pm.Metadata.Namespace+"/"+pm.Metadata.Name] = [2]float64{cpu, mem}
	}
	cut := ev.now.Add(-time.Hour)
	for _, e := range ev.s.Events {
		if e.When().Before(cut) {
			continue
		}
		io := e.InvolvedObject
		ev.events[io.Kind+":"+io.Namespace+"/"+io.Name] = append(ev.events[io.Kind+":"+io.Namespace+"/"+io.Name], e)
	}
}

// topOwner returns the workload a pod belongs to: Deployment (via its
// ReplicaSet), StatefulSet, DaemonSet, Job/CronJob, another controller, or
// the pod itself.
func (ev *evaluator) topOwner(p *Pod) (kind, name string) {
	for _, o := range p.Metadata.OwnerReferences {
		if !o.Controller {
			continue
		}
		switch o.Kind {
		case "ReplicaSet":
			if d, ok := ev.rsOwner[p.Metadata.Namespace+"/"+o.Name]; ok {
				return "Deployment", d
			}
			return "ReplicaSet", o.Name
		case "Job":
			if cj, ok := ev.jobOwn[p.Metadata.Namespace+"/"+o.Name]; ok {
				return "CronJob", cj
			}
			return "Job", o.Name
		default:
			return o.Kind, o.Name
		}
	}
	return "Pod", p.Metadata.Name
}

// ---------- pods ----------

var reasonHints = map[string]string{
	"CrashLoopBackOff":           "The container starts, then exits, over and over. The logs of the previous run say why.",
	"ImagePullBackOff":           "The image can't be pulled. Check the image name and tag exist, and that private registries have imagePullSecrets.",
	"ErrImagePull":               "The image can't be pulled. Check the image name and tag exist, and that private registries have imagePullSecrets.",
	"InvalidImageName":           "The image reference is malformed. Fix the image field of the pod template.",
	"CreateContainerConfigError": "A ConfigMap or Secret (or a key in one) that the pod references doesn't exist.",
	"CreateContainerError":       "The container runtime could not create the container; describe the pod for details.",
	"RunContainerError":          "The container failed to start (often a bad command or entrypoint).",
	"OOMKilled":                  "The container used more memory than its limit and was killed. Raise resources.limits.memory or find the leak.",
	"Unschedulable":              "No node can take the pod. Add nodes (or let the autoscaler), lower the pod's requests, or check taints, node selectors and affinity.",
	"ContainerCreating":          "The pod has been starting for a long time; usually a volume that can't be attached or mounted, or a missing Secret.",
	"NotReady":                   "The readiness probe is failing, so the pod gets no traffic.",
	"Evicted":                    "The node ran short of resources (usually disk or memory) and evicted the pod.",
	"Terminating":                "The pod is stuck terminating; often a finalizer or an unreachable node.",
	"Error":                      "The container exited with an error.",
}

type podIssue struct {
	Issue
	hard bool // makes the workload at least WARNING even if replicas are ready
}

func (ev *evaluator) podIssues(p *Pod) []podIssue {
	var out []podIssue
	ns, name := p.Metadata.Namespace, p.Metadata.Name
	add := func(container, reason, msg string, sev status.Status, since time.Time, hard bool) {
		hint := reasonHints[reason]
		cmd := fmt.Sprintf("kubectl describe pod -n %s %s", ns, name)
		switch reason {
		case "CrashLoopBackOff", "Error", "RunContainerError":
			cmd = fmt.Sprintf("kubectl logs -n %s %s -c %s --previous", ns, name, container)
		}
		out = append(out, podIssue{Issue{Namespace: ns, Kind: "Pod", Object: name, Container: container, Reason: reason, Message: msg,
			Hint: hint, Command: cmd, Severity: sev, Since: since}, hard})
	}
	age := ev.now.Sub(p.Metadata.CreationTimestamp)
	if p.Metadata.DeletionTimestamp != nil {
		if ev.now.Sub(*p.Metadata.DeletionTimestamp) > 5*time.Minute {
			add("", "Terminating", "terminating since "+p.Metadata.DeletionTimestamp.Format("15:04"), status.Warning, *p.Metadata.DeletionTimestamp, true)
		}
		return out
	}
	if p.Status.Phase == "Failed" {
		reason := p.Status.Reason
		if reason == "" {
			reason = "Failed"
		}
		add("", reason, p.Status.Message, status.Warning, p.Metadata.CreationTimestamp, false)
		return out
	}
	if p.Status.Phase == "Succeeded" {
		return out
	}
	if c := cond(p.Status.Conditions, "PodScheduled"); c != nil && c.Status == "False" {
		if age > ev.th.PendingAfter.D() {
			add("", "Unschedulable", c.Message, status.Critical, c.LastTransitionTime, true)
		}
		return out
	}
	statuses := append(append([]ContainerStatus{}, p.Status.InitContainerStatuses...), p.Status.ContainerStatuses...)
	for _, cs := range statuses {
		if cs.RestartCount > 0 {
			k := ns + "/" + name + "/" + cs.Name
			ev.seenRT[k] = true
		}
		if w := cs.State.Waiting; w != nil {
			switch w.Reason {
			case "CrashLoopBackOff", "ImagePullBackOff", "ErrImagePull", "InvalidImageName", "CreateContainerConfigError", "CreateContainerError", "RunContainerError":
				msg := w.Message
				if t := cs.LastState.Terminated; t != nil && w.Reason == "CrashLoopBackOff" {
					msg = fmt.Sprintf("last exit: %s (code %d) at %s", nonEmpty(t.Reason, "Error"), t.ExitCode, t.FinishedAt.Format("15:04:05"))
					if t.Reason == "OOMKilled" {
						msg += "; it ran out of memory"
					}
				}
				add(cs.Name, w.Reason, msg, status.Critical, unreadySince(p), true)
			case "ContainerCreating", "PodInitializing":
				if age > ev.th.PendingAfter.D() {
					msg := ""
					if evs := ev.events["Pod:"+ns+"/"+name]; len(evs) > 0 {
						msg = evs[len(evs)-1].Reason + ": " + evs[len(evs)-1].Message
					}
					add(cs.Name, "ContainerCreating", msg, status.Warning, p.Metadata.CreationTimestamp, true)
				}
			}
		}
		if t := cs.LastState.Terminated; t != nil && t.Reason == "OOMKilled" && ev.now.Sub(t.FinishedAt) < ev.th.RestartWindow.D() {
			if cs.State.Waiting == nil || cs.State.Waiting.Reason != "CrashLoopBackOff" {
				add(cs.Name, "OOMKilled", fmt.Sprintf("killed for using too much memory at %s", t.FinishedAt.Format("15:04:05")), status.Warning, t.FinishedAt, false)
			}
		}
	}
	if p.Status.Phase == "Running" && len(out) == 0 {
		if c := cond(p.Status.Conditions, "Ready"); c != nil && c.Status != "True" && ev.now.Sub(c.LastTransitionTime) > ev.th.PendingAfter.D() {
			msg := c.Message
			if evs := ev.events["Pod:"+ns+"/"+name]; len(evs) > 0 {
				msg = evs[len(evs)-1].Message
			}
			add("", "NotReady", msg, status.Warning, c.LastTransitionTime, false)
		}
	}
	return out
}

// unreadySince is when the pod stopped being ready (or was created).
func unreadySince(p *Pod) time.Time {
	if c := cond(p.Status.Conditions, "Ready"); c != nil && c.Status != "True" && !c.LastTransitionTime.IsZero() {
		return c.LastTransitionTime
	}
	return p.Metadata.CreationTimestamp
}

func podReady(p *Pod) bool {
	c := cond(p.Status.Conditions, "Ready")
	return c != nil && c.Status == "True"
}

func podRestarts(p *Pod) int {
	n := 0
	for _, cs := range p.Status.ContainerStatuses {
		n += cs.RestartCount
	}
	return n
}

func podRequests(p *Pod) (cpu, mem, memLimit float64) {
	for _, c := range p.Spec.Containers {
		cpu += ParseQuantity(c.Resources.Requests["cpu"])
		mem += ParseQuantity(c.Resources.Requests["memory"])
		memLimit += ParseQuantity(c.Resources.Limits["memory"])
	}
	return
}

func podActive(p *Pod) bool { return p.Status.Phase == "Running" || p.Status.Phase == "Pending" }

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ---------- nodes ----------

func nodeRoles(n *Node) []string {
	var roles []string
	for l := range n.Metadata.Labels {
		if strings.HasPrefix(l, "node-role.kubernetes.io/") {
			roles = append(roles, strings.TrimPrefix(l, "node-role.kubernetes.io/"))
		}
	}
	sort.Strings(roles)
	return roles
}

func pct(a, b float64) float64 {
	if b <= 0 {
		return 0
	}
	return a / b * 100
}

func (ev *evaluator) nodes(out *Evaluation) status.Result {
	th := ev.th
	use := map[string][2]float64{}
	for _, m := range ev.s.NodeMetrics {
		use[m.Metadata.Name] = [2]float64{ParseQuantity(m.Usage["cpu"]), ParseQuantity(m.Usage["memory"])}
	}
	type req struct {
		cpu, mem float64
		pods     int
	}
	reqs := map[string]*req{}
	for i := range ev.s.Pods {
		p := &ev.s.Pods[i]
		if p.Spec.NodeName == "" || !podActive(p) {
			continue
		}
		r := reqs[p.Spec.NodeName]
		if r == nil {
			r = &req{}
			reqs[p.Spec.NodeName] = r
		}
		c, m, _ := podRequests(p)
		r.cpu += c
		r.mem += m
		r.pods++
	}
	tot := &ev.inv.Totals
	var notReady, joining, pressured []string
	for i := range ev.s.Nodes {
		n := &ev.s.Nodes[i]
		name := n.Metadata.Name
		ni := NodeInfo{Key: ObjectKey(ev.c.Name, "node:"+name), Name: name, Cordoned: n.Spec.Unschedulable, Roles: nodeRoles(n),
			CPUAlloc: ParseQuantity(n.Status.Allocatable["cpu"]), MemAlloc: ParseQuantity(n.Status.Allocatable["memory"]),
			PodCap: int(ParseQuantity(n.Status.Allocatable["pods"])), Kubelet: n.Status.NodeInfo.KubeletVersion,
			InstanceType: nonEmpty(n.Metadata.Labels["node.kubernetes.io/instance-type"], n.Metadata.Labels["beta.kubernetes.io/instance-type"]),
			Zone:         n.Metadata.Labels["topology.kubernetes.io/zone"], Arch: n.Status.NodeInfo.Architecture, OS: n.Status.NodeInfo.OSImage,
			Created: n.Metadata.CreationTimestamp}
		if r := reqs[name]; r != nil {
			ni.CPUReq, ni.MemReq, ni.Pods = r.cpu, r.mem, r.pods
		}
		if u, ok := use[name]; ok {
			ni.CPUUse, ni.MemUse = u[0], u[1]
		}
		res := status.Result{Status: status.OK}
		var parts, long []string
		rc := cond(n.Status.Conditions, "Ready")
		ni.Ready = rc != nil && rc.Status == "True"
		age := ev.now.Sub(n.Metadata.CreationTimestamp)
		if ni.Ready {
			parts = append(parts, "Ready")
		} else {
			msg := "kubelet is not reporting"
			if rc != nil && rc.Message != "" {
				msg = rc.Message
			}
			if age < 3*time.Minute {
				res = status.Result{Status: status.Warning, ErrorKind: status.ErrK8s, Hint: "The node joined the cluster moments ago and is still starting."}
				parts = append(parts, "joining the cluster")
				joining = append(joining, name)
			} else {
				res = status.Result{Status: status.Critical, ErrorKind: status.ErrK8s,
					Hint: "The node's kubelet stopped reporting. Check the machine is running, then kubelet and the container runtime on it (journalctl -u kubelet). Pods on it will be evicted after a few minutes."}
				parts = append(parts, "NotReady: "+msg)
				notReady = append(notReady, name)
			}
			ni.Conditions = append(ni.Conditions, "NotReady")
			ev.issues = append(ev.issues, Issue{Key: ni.Key, Kind: "Node", Object: name, Reason: "NotReady", Message: msg, Hint: res.Hint,
				Command: "kubectl describe node " + name, Severity: res.Status, Since: condSince(rc)})
		}
		for _, ct := range []string{"MemoryPressure", "DiskPressure", "PIDPressure", "NetworkUnavailable"} {
			if c := cond(n.Status.Conditions, ct); c != nil && c.Status == "True" {
				sev := status.Warning
				hint := map[string]string{
					"MemoryPressure":     "The node is low on memory and will start evicting pods. Check which pods use the most (kubectl top pods -A --sort-by=memory).",
					"DiskPressure":       "The node is low on disk (often container images or logs). Pods may be evicted. Clean up images or grow the disk.",
					"PIDPressure":        "The node is running out of process IDs, usually a pod spawning too many processes.",
					"NetworkUnavailable": "The node's network is not configured; check the CNI plugin pods on it.",
				}[ct]
				if ct == "NetworkUnavailable" {
					sev = status.Critical
				}
				if (sev).Rank() > (res.Status).Rank() {
					res.Status, res.ErrorKind, res.Hint = sev, status.ErrK8s, hint
				}
				parts = append(parts, ct)
				ni.Conditions = append(ni.Conditions, ct)
				pressured = append(pressured, name+" ("+ct+")")
				ev.issues = append(ev.issues, Issue{Key: ni.Key, Kind: "Node", Object: name, Reason: ct, Message: c.Message, Hint: hint,
					Command: "kubectl describe node " + name, Severity: sev, Since: c.LastTransitionTime})
			}
		}
		if ni.Cordoned {
			parts = append(parts, "cordoned")
			ni.Conditions = append(ni.Conditions, "SchedulingDisabled")
		}
		var perf []string
		if _, ok := use[name]; ok && ni.Ready {
			cpuP, memP := pct(ni.CPUUse, ni.CPUAlloc), pct(ni.MemUse, ni.MemAlloc)
			parts = append(parts, fmt.Sprintf("cpu %.0f%%", cpuP), fmt.Sprintf("mem %.0f%%", memP))
			perf = append(perf, fmt.Sprintf("cpu=%.1f%%;%g;%g;0;100", cpuP, th.NodeUsageWarn, th.NodeUsageCrit),
				fmt.Sprintf("memory=%.1f%%;%g;%g;0;100", memP, th.NodeUsageWarn, th.NodeUsageCrit))
			worst := memP
			what := "memory"
			if cpuP > worst {
				worst, what = cpuP, "CPU"
			}
			sev := status.OK
			if worst >= th.NodeUsageCrit {
				sev = status.Critical
			} else if worst >= th.NodeUsageWarn {
				sev = status.Warning
			}
			if (sev).Rank() > (res.Status).Rank() {
				res.Status, res.ErrorKind = sev, status.ErrK8s
				res.Hint = fmt.Sprintf("The node's %s use is %.0f%% of allocatable. Spread the load (more nodes) or find the busy pods: kubectl top pods -A --sort-by=%s", what, worst, map[string]string{"CPU": "cpu", "memory": "memory"}[what])
			}
		}
		parts = append(parts, fmt.Sprintf("pods %d/%d", ni.Pods, ni.PodCap))
		perf = append(perf, fmt.Sprintf("pods=%d;;;0;%d", ni.Pods, ni.PodCap))
		if ni.Kubelet != "" {
			parts = append(parts, ni.Kubelet)
		}
		if ni.InstanceType != "" {
			parts = append(parts, ni.InstanceType)
		}
		long = append(long, fmt.Sprintf("requests: cpu %.2f/%.2f cores (%.0f%%), memory %s/%s (%.0f%%)", ni.CPUReq, ni.CPUAlloc, pct(ni.CPUReq, ni.CPUAlloc),
			HumanBytes(ni.MemReq), HumanBytes(ni.MemAlloc), pct(ni.MemReq, ni.MemAlloc)))
		if len(ni.Roles) > 0 {
			long = append(long, "roles: "+strings.Join(ni.Roles, ", "))
		}
		if ni.Zone != "" {
			long = append(long, "zone: "+ni.Zone)
		}
		res.Output = strings.Join(parts, " · ")
		res.LongOutput = strings.Join(long, "\n")
		res.Perfdata = strings.Join(perf, " ")
		res.ExitCode = int(res.Status)
		ni.Status, ni.Summary = res.Status, res.Output
		ev.inv.Nodes = append(ev.inv.Nodes, ni)

		tot.Nodes++
		tot.CPUUse += ni.CPUUse
		tot.MemUse += ni.MemUse
		if ni.Ready {
			tot.NodesReady++
			if !ni.Cordoned {
				tot.CPUAlloc += ni.CPUAlloc
				tot.MemAlloc += ni.MemAlloc
				tot.PodCap += ni.PodCap
			}
		}
		tot.CPUReq += ni.CPUReq
		tot.MemReq += ni.MemReq
		if config.Enabled(ev.c.NodeChecks) {
			out.Dynamic = append(out.Dynamic, CheckResult{Key: ni.Key, Name: "node:" + name, K8sKind: "Node", Environment: ev.c.Environment,
				Description: "Kubernetes node " + name, Group: "k8s-nodes", Result: res})
		}
	}
	sort.Slice(ev.inv.Nodes, func(i, j int) bool { return ev.inv.Nodes[i].Name < ev.inv.Nodes[j].Name })

	r := status.Result{Status: status.OK}
	r.Output = fmt.Sprintf("%d/%d nodes Ready", tot.NodesReady, tot.Nodes)
	r.Perfdata = fmt.Sprintf("ready=%d;;;0;%d", tot.NodesReady, tot.Nodes)
	switch {
	case tot.Nodes == 0:
		r.Status, r.Output, r.ErrorKind = status.Warning, "the cluster has no nodes", status.ErrK8s
		r.Hint = "No nodes are registered. Managed clusters may be scaling up from zero; otherwise check node groups."
	case len(notReady) > 0:
		r.Status, r.ErrorKind = status.Critical, status.ErrK8s
		r.Output += " · NotReady: " + limitList(notReady, 4)
		r.Hint = "Open the node checks for details."
	case len(joining) > 0:
		r.Status, r.ErrorKind = status.Warning, status.ErrK8s
		r.Output += " · joining: " + limitList(joining, 4)
	}
	if len(pressured) > 0 {
		if r.Status == status.OK {
			r.Status, r.ErrorKind = status.Warning, status.ErrK8s
		}
		r.Output += " · pressure: " + limitList(pressured, 3)
	}
	r.ExitCode = int(r.Status)
	return r
}

func condSince(c *Condition) time.Time {
	if c == nil {
		return time.Time{}
	}
	return c.LastTransitionTime
}

func limitList(xs []string, n int) string {
	if len(xs) <= n {
		return strings.Join(xs, ", ")
	}
	return strings.Join(xs[:n], ", ") + fmt.Sprintf(" +%d more", len(xs)-n)
}

// HumanBytes formats bytes as Ki/Mi/Gi.
func HumanBytes(b float64) string {
	switch {
	case b >= 1<<40:
		return fmt.Sprintf("%.1fTi", b/(1<<40))
	case b >= 1<<30:
		return fmt.Sprintf("%.1fGi", b/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.0fMi", b/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.0fKi", b/(1<<10))
	}
	return fmt.Sprintf("%.0fB", b)
}

// ---------- capacity ----------

func (ev *evaluator) capacity() status.Result {
	t := ev.inv.Totals
	th := ev.th
	cpuP, memP := pct(t.CPUReq, t.CPUAlloc), pct(t.MemReq, t.MemAlloc)
	active := 0
	for i := range ev.s.Pods {
		if ev.s.Pods[i].Spec.NodeName != "" && podActive(&ev.s.Pods[i]) {
			active++
		}
	}
	podP := pct(float64(active), float64(t.PodCap))
	r := status.Result{Status: status.OK}
	r.Output = fmt.Sprintf("requests: cpu %.0f%% · memory %.0f%% · pods %.0f%%", cpuP, memP, podP)
	r.Perfdata = fmt.Sprintf("cpu_requests=%.1f%%;%g;%g;0;100 memory_requests=%.1f%%;%g;%g;0;100 pods=%.1f%%;%g;%g;0;100",
		cpuP, th.CapacityWarn, th.CapacityCrit, memP, th.CapacityWarn, th.CapacityCrit, podP, th.CapacityWarn, th.CapacityCrit)
	if ev.s.MetricsAvailable {
		r.Output += fmt.Sprintf(" · usage: cpu %.0f%% · memory %.0f%%", pct(t.CPUUse, t.CPUAlloc), pct(t.MemUse, t.MemAlloc))
		r.Perfdata += fmt.Sprintf(" cpu_usage=%.1f%%;;;0;100 memory_usage=%.1f%%;;;0;100", pct(t.CPUUse, t.CPUAlloc), pct(t.MemUse, t.MemAlloc))
	}
	r.LongOutput = fmt.Sprintf("allocatable (Ready, schedulable nodes): %.1f cores, %s, %d pods\nrequested: %.1f cores, %s, %d pods",
		t.CPUAlloc, HumanBytes(t.MemAlloc), t.PodCap, t.CPUReq, HumanBytes(t.MemReq), active)
	worst, what := cpuP, "CPU"
	if memP > worst {
		worst, what = memP, "memory"
	}
	if podP > worst {
		worst, what = podP, "pod slots"
	}
	switch {
	case worst >= th.CapacityCrit:
		r.Status = status.Critical
	case worst >= th.CapacityWarn:
		r.Status = status.Warning
	}
	if r.Status != status.OK {
		r.ErrorKind = status.ErrK8s
		r.Hint = fmt.Sprintf("Pods have requested %.0f%% of the cluster's %s. New or rescheduled pods may not fit. Add nodes, enable the cluster autoscaler, or right-size requests.", worst, what)
	}
	r.ExitCode = int(r.Status)
	return r
}

// ---------- workloads ----------

type workloadSpec struct {
	kind, short, ns, name              string
	desired, ready, updated, available int
	rolling, stuck, paused             bool
	stuckMsg                           string
	containers                         []Container
	created                            time.Time
}

func (ev *evaluator) workloads(out *Evaluation) {
	var specs []workloadSpec
	for _, d := range ev.s.Deployments {
		desired := 1
		if d.Spec.Replicas != nil {
			desired = *d.Spec.Replicas
		}
		w := workloadSpec{kind: "Deployment", short: "deploy", ns: d.Metadata.Namespace, name: d.Metadata.Name, desired: desired,
			ready: d.Status.ReadyReplicas, updated: d.Status.UpdatedReplicas, available: d.Status.AvailableReplicas, paused: d.Spec.Paused,
			containers: d.Spec.Template.Spec.Containers, created: d.Metadata.CreationTimestamp}
		if c := cond(d.Status.Conditions, "Progressing"); c != nil {
			if c.Status == "False" && c.Reason == "ProgressDeadlineExceeded" {
				w.stuck, w.stuckMsg = true, c.Message
			} else if c.Reason != "NewReplicaSetAvailable" && (d.Status.UpdatedReplicas < desired || d.Status.Replicas > desired) {
				w.rolling = true
			}
		}
		specs = append(specs, w)
	}
	for _, s := range ev.s.StatefulSets {
		desired := 1
		if s.Spec.Replicas != nil {
			desired = *s.Spec.Replicas
		}
		specs = append(specs, workloadSpec{kind: "StatefulSet", short: "sts", ns: s.Metadata.Namespace, name: s.Metadata.Name, desired: desired,
			ready: s.Status.ReadyReplicas, updated: s.Status.UpdatedReplicas, available: s.Status.ReadyReplicas,
			rolling:    s.Status.UpdateRevision != "" && s.Status.UpdateRevision != s.Status.CurrentRevision,
			containers: s.Spec.Template.Spec.Containers, created: s.Metadata.CreationTimestamp})
	}
	for _, d := range ev.s.DaemonSets {
		specs = append(specs, workloadSpec{kind: "DaemonSet", short: "ds", ns: d.Metadata.Namespace, name: d.Metadata.Name,
			desired: d.Status.DesiredNumberScheduled, ready: d.Status.NumberReady, updated: d.Status.UpdatedNumberScheduled,
			available: d.Status.NumberAvailable, rolling: d.Status.UpdatedNumberScheduled < d.Status.DesiredNumberScheduled,
			containers: d.Spec.Template.Spec.Containers, created: d.Metadata.CreationTimestamp})
	}
	for _, w := range specs {
		if !ev.included(w.ns) {
			continue
		}
		ev.inv.Totals.Workloads++
		wi, res := ev.evalWorkload(w)
		ev.inv.Workloads = append(ev.inv.Workloads, wi)
		if config.Enabled(ev.c.Workloads) {
			out.Dynamic = append(out.Dynamic, CheckResult{Key: wi.Key, Name: w.short + ":" + w.ns + "/" + w.name, K8sKind: w.kind, Namespace: w.ns,
				Environment: wi.Environment, Description: w.kind + " " + w.ns + "/" + w.name, Group: "k8s-workloads", Result: res})
		}
	}
}

func (ev *evaluator) evalWorkload(w workloadSpec) (WorkloadInfo, status.Result) {
	key := ObjectKey(ev.c.Name, w.short+":"+w.ns+"/"+w.name)
	wi := WorkloadInfo{Key: key, Kind: w.kind, Namespace: w.ns, Name: w.name, Environment: NamespaceEnv(ev.c, w.ns),
		Desired: w.desired, Ready: w.ready, Updated: w.updated, Created: w.created}
	seenImg := map[string]bool{}
	for _, c := range w.containers {
		if !seenImg[c.Image] {
			seenImg[c.Image] = true
			wi.Images = append(wi.Images, c.Image)
		}
	}
	pods := ev.podsBy[w.kind+":"+w.ns+"/"+w.name]
	var issues []podIssue
	restartsWindow := 0
	var lastRestartReason string
	for _, p := range pods {
		pi := ev.podIssues(p)
		pb := PodBrief{Name: p.Metadata.Name, Phase: p.Status.Phase, Node: p.Spec.NodeName, Ready: podReady(p), Restarts: podRestarts(p), Status: status.OK}
		if p.Metadata.DeletionTimestamp != nil {
			pb.Phase = "Terminating"
		}
		if !pb.Ready && p.Status.Phase != "Succeeded" {
			pb.Status = status.Warning
		}
		for _, i := range pi {
			if (i.Severity).Rank() > (pb.Status).Rank() {
				pb.Status = i.Severity
			}
			if pb.Reason == "" {
				pb.Reason = i.Reason
			}
		}
		for _, cs := range p.Status.ContainerStatuses {
			n := ev.rt.observe(p.Metadata.Namespace+"/"+p.Metadata.Name+"/"+cs.Name, ev.now, cs.RestartCount, ev.th.RestartWindow.D())
			ev.seenRT[p.Metadata.Namespace+"/"+p.Metadata.Name+"/"+cs.Name] = true
			restartsWindow += n
			if n > 0 && cs.LastState.Terminated != nil {
				lastRestartReason = nonEmpty(cs.LastState.Terminated.Reason, fmt.Sprintf("exit %d", cs.LastState.Terminated.ExitCode))
			}
		}
		wi.Restarts += pb.Restarts
		if podActive(p) {
			c, m, ml := podRequests(p)
			wi.CPUReq += c
			wi.MemReq += m
			wi.MemLimit += ml
			if u, ok := ev.podUse[p.Metadata.Namespace+"/"+p.Metadata.Name]; ok {
				wi.CPUUse += u[0]
				wi.MemUse += u[1]
			}
		}
		if len(wi.Pods) < 60 {
			wi.Pods = append(wi.Pods, pb)
		}
		issues = append(issues, pi...)
	}
	sort.Slice(wi.Pods, func(i, j int) bool { return wi.Pods[i].Name < wi.Pods[j].Name })

	res := status.Result{Status: status.OK}
	var parts []string
	unit := "ready"
	if w.kind == "DaemonSet" {
		unit = "nodes ready"
	}
	parts = append(parts, fmt.Sprintf("%d/%d %s", w.ready, w.desired, unit))
	hardIssues := 0
	for _, i := range issues {
		if i.hard {
			hardIssues++
		}
	}
	raise := func(s status.Status) {
		if (s).Rank() > (res.Status).Rank() {
			res.Status = s
		}
	}
	switch {
	case w.desired == 0:
		if w.kind == "DaemonSet" {
			parts = []string{"no nodes match its node selector"}
		} else {
			parts = []string{"scaled to 0"}
		}
	case w.stuck:
		raise(status.Critical)
		parts = append(parts, "rollout stuck")
		res.Hint = "The rollout passed its progress deadline: new pods are not becoming ready. " + w.stuckMsg + " Fix the new version or roll back: kubectl rollout undo -n " + w.ns + " deploy/" + w.name
	case w.ready == 0:
		raise(status.Critical)
	case w.ready < w.desired:
		if w.rolling && hardIssues == 0 {
			parts = append(parts, fmt.Sprintf("rolling out (%d/%d updated)", w.updated, w.desired))
		} else {
			raise(status.Warning)
		}
	case w.rolling:
		parts = append(parts, fmt.Sprintf("rolling out (%d/%d updated)", w.updated, w.desired))
	}
	if w.paused {
		parts = append(parts, "rollout paused")
	}
	// Explain *why*, with the most severe pod problem first.
	sort.SliceStable(issues, func(i, j int) bool { return (issues[i].Severity).Rank() > (issues[j].Severity).Rank() })
	byReason := map[string][]string{}
	var reasons []string
	for _, i := range issues {
		if _, ok := byReason[i.Reason]; !ok {
			reasons = append(reasons, i.Reason)
		}
		byReason[i.Reason] = append(byReason[i.Reason], i.Object)
	}
	for _, r := range reasons {
		pods := byReason[r]
		if len(pods) == 1 {
			parts = append(parts, fmt.Sprintf("%s (%s)", r, pods[0]))
		} else {
			parts = append(parts, fmt.Sprintf("%d pods %s", len(pods), r))
		}
	}
	if hardIssues > 0 {
		raise(status.Warning)
	}
	if len(issues) > 0 {
		wi.Reason = issues[0].Reason
		if res.Hint == "" {
			res.Hint = issues[0].Hint
			if issues[0].Command != "" {
				res.Hint += " Run: " + issues[0].Command
			}
		}
		for _, i := range issues {
			i.Key = key
			ev.issues = append(ev.issues, i.Issue)
		}
	}
	if restartsWindow >= ev.th.RestartsWarn {
		raise(status.Warning)
		s := fmt.Sprintf("%d restarts in %s", restartsWindow, shortDur(ev.th.RestartWindow.D()))
		if lastRestartReason != "" {
			s += " (last: " + lastRestartReason + ")"
		}
		parts = append(parts, s)
		if res.Hint == "" {
			res.Hint = "Containers keep restarting. See the previous run's logs: kubectl logs -n " + w.ns + " <pod> --previous"
			if lastRestartReason == "OOMKilled" {
				res.Hint = reasonHints["OOMKilled"]
			}
		}
	}
	if res.Status != status.OK {
		res.ErrorKind = status.ErrK8s
	}
	res.Output = strings.Join(parts, " · ")
	var long []string
	for _, i := range issues {
		l := fmt.Sprintf("%s %s", i.Object, i.Reason)
		if i.Container != "" {
			l = fmt.Sprintf("%s [%s] %s", i.Object, i.Container, i.Reason)
		}
		if i.Message != "" {
			l += ": " + i.Message
		}
		long = append(long, l)
	}
	for _, p := range pods {
		for _, e := range lastN(ev.events["Pod:"+w.ns+"/"+p.Metadata.Name], 2) {
			long = append(long, fmt.Sprintf("event %s %s: %s", e.When().Format("15:04"), e.Reason, e.Message))
		}
	}
	for _, e := range lastN(ev.events[w.kind+":"+w.ns+"/"+w.name], 3) {
		long = append(long, fmt.Sprintf("event %s %s: %s", e.When().Format("15:04"), e.Reason, e.Message))
	}
	if len(long) > 25 {
		long = append(long[:25], fmt.Sprintf("… %d more", len(long)-25))
	}
	if len(wi.Images) > 0 {
		long = append(long, "images: "+strings.Join(wi.Images, ", "))
	}
	res.LongOutput = strings.Join(long, "\n")
	perf := []string{fmt.Sprintf("ready=%d;;;0;%d", w.ready, w.desired), fmt.Sprintf("restarts=%d;%d;;0", restartsWindow, ev.th.RestartsWarn)}
	if ev.s.MetricsAvailable {
		perf = append(perf, fmt.Sprintf("cpu=%.0fm;;;0", wi.CPUUse*1000), fmt.Sprintf("memory=%.0fB;;;0", wi.MemUse))
	}
	res.Perfdata = strings.Join(perf, " ")
	res.ExitCode = int(res.Status)
	wi.Status, wi.Summary = res.Status, res.Output
	return wi, res
}

func lastN[T any](xs []T, n int) []T {
	if len(xs) <= n {
		return xs
	}
	return xs[len(xs)-n:]
}

func shortDur(d time.Duration) string {
	switch {
	case d%time.Hour == 0:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d%time.Minute == 0:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return d.String()
}

// ---------- cronjobs ----------

func jobFailed(j *Job) *Condition {
	if c := cond(j.Status.Conditions, "Failed"); c != nil && c.Status == "True" {
		return c
	}
	return nil
}

func jobDone(j *Job) bool {
	c := cond(j.Status.Conditions, "Complete")
	return c != nil && c.Status == "True"
}

func (ev *evaluator) cronJobs(out *Evaluation) {
	jobsOf := map[string][]*Job{}
	for i := range ev.s.Jobs {
		j := &ev.s.Jobs[i]
		if cj, ok := ev.jobOwn[j.Metadata.Namespace+"/"+j.Metadata.Name]; ok {
			jobsOf[j.Metadata.Namespace+"/"+cj] = append(jobsOf[j.Metadata.Namespace+"/"+cj], j)
		}
		if j.Status.Active > 0 {
			ev.inv.Totals.JobsRunning++
		}
	}
	for _, cj := range ev.s.CronJobs {
		ns, name := cj.Metadata.Namespace, cj.Metadata.Name
		if !ev.included(ns) {
			continue
		}
		ev.inv.Totals.CronJobs++
		ev.inv.Totals.Workloads++
		key := ObjectKey(ev.c.Name, "cronjob:"+ns+"/"+name)
		res := status.Result{Status: status.OK}
		jobs := jobsOf[ns+"/"+name]
		sort.Slice(jobs, func(i, j int) bool {
			return jobs[i].Metadata.CreationTimestamp.Before(jobs[j].Metadata.CreationTimestamp)
		})
		var last *Job
		for i := len(jobs) - 1; i >= 0; i-- {
			if jobs[i].Status.Active == 0 {
				last = jobs[i]
				break
			}
		}
		running := len(jobs) > 0 && jobs[len(jobs)-1].Status.Active > 0
		var parts []string
		suspended := cj.Spec.Suspend != nil && *cj.Spec.Suspend
		switch {
		case suspended:
			parts = append(parts, "suspended")
		case last == nil && cj.Status.LastSuccessfulTime == nil:
			parts = append(parts, "no finished runs yet")
		case last != nil && jobFailed(last) != nil:
			c := jobFailed(last)
			res.Status, res.ErrorKind = status.Critical, status.ErrK8s
			parts = append(parts, fmt.Sprintf("last run failed %s ago (%s)", ago(ev.now, c.LastTransitionTime), nonEmpty(c.Reason, "Failed")))
			if c.Message != "" {
				parts = append(parts, c.Message)
			}
			res.Hint = fmt.Sprintf("The latest job failed. See its logs: kubectl logs -n %s job/%s", ns, last.Metadata.Name)
			ev.issues = append(ev.issues, Issue{Key: key, Namespace: ns, Kind: "Job", Object: last.Metadata.Name, Reason: nonEmpty(c.Reason, "JobFailed"),
				Message: c.Message, Hint: res.Hint, Command: "kubectl logs -n " + ns + " job/" + last.Metadata.Name, Severity: status.Critical, Since: c.LastTransitionTime})
		case cj.Status.LastSuccessfulTime != nil:
			parts = append(parts, "last success "+ago(ev.now, *cj.Status.LastSuccessfulTime)+" ago")
		case last != nil && jobDone(last):
			parts = append(parts, "last run succeeded")
		}
		if running {
			parts = append(parts, "running now")
		}
		parts = append(parts, "schedule "+cj.Spec.Schedule)
		res.Output = strings.Join(parts, " · ")
		var long []string
		for i := len(jobs) - 1; i >= 0 && len(long) < 5; i-- {
			j := jobs[i]
			st := "running"
			if jobFailed(j) != nil {
				st = "failed"
			} else if jobDone(j) {
				st = "succeeded"
			}
			long = append(long, fmt.Sprintf("%s %s (started %s)", j.Metadata.Name, st, j.Metadata.CreationTimestamp.Format("2006-01-02 15:04")))
		}
		res.LongOutput = strings.Join(long, "\n")
		res.ExitCode = int(res.Status)
		wi := WorkloadInfo{Key: key, Kind: "CronJob", Namespace: ns, Name: name, Environment: NamespaceEnv(ev.c, ns), Status: res.Status,
			Summary: res.Output, Created: cj.Metadata.CreationTimestamp, Schedule: cj.Spec.Schedule}
		if res.Status != status.OK {
			wi.Reason = "JobFailed"
		}
		ev.inv.Workloads = append(ev.inv.Workloads, wi)
		if config.Enabled(ev.c.Workloads) {
			out.Dynamic = append(out.Dynamic, CheckResult{Key: key, Name: "cronjob:" + ns + "/" + name, K8sKind: "CronJob", Namespace: ns,
				Environment: wi.Environment, Description: "CronJob " + ns + "/" + name, Group: "k8s-cronjobs", Result: res})
		}
	}
}

func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// ---------- services ----------

func (ev *evaluator) services(out *Evaluation) {
	_, slicesErr := ev.s.Errors["endpointslices"]
	type epc struct{ ready, total int }
	eps := map[string]*epc{}
	for _, sl := range ev.s.Slices {
		svc := sl.Metadata.Labels["kubernetes.io/service-name"]
		if svc == "" {
			continue
		}
		k := sl.Metadata.Namespace + "/" + svc
		e := eps[k]
		if e == nil {
			e = &epc{}
			eps[k] = e
		}
		for _, ep := range sl.Endpoints {
			e.total++
			if ep.Conditions.Ready == nil || *ep.Conditions.Ready {
				e.ready++
			}
		}
	}
	for _, s := range ev.s.Services {
		ns, name := s.Metadata.Namespace, s.Metadata.Name
		if !ev.included(ns) || (ns == "default" && name == "kubernetes") {
			continue
		}
		ev.inv.Totals.Services++
		si := ServiceInfo{Namespace: ns, Name: name, Type: s.Spec.Type, Status: status.OK}
		for _, p := range s.Spec.Ports {
			ps := fmt.Sprintf("%d/%s", p.Port, nonEmpty(p.Protocol, "TCP"))
			if p.NodePort > 0 && s.Spec.Type != "ClusterIP" {
				ps += fmt.Sprintf(":%d", p.NodePort)
			}
			si.Ports = append(si.Ports, ps)
		}
		for _, in := range s.Status.LoadBalancer.Ingress {
			si.External = nonEmpty(in.IP, in.Hostname)
		}
		checkable := s.Spec.Type != "ExternalName" && len(s.Spec.Selector) > 0 && !slicesErr
		if e := eps[ns+"/"+name]; e != nil {
			si.Ready, si.Total = e.ready, e.total
		}
		res := status.Result{Status: status.OK}
		var parts []string
		switch {
		case s.Spec.Type == "ExternalName":
			parts = append(parts, "ExternalName")
		case len(s.Spec.Selector) == 0:
			parts = append(parts, fmt.Sprintf("%d endpoints (no selector: managed outside Kubernetes)", si.Total))
		case si.Total == 0:
			res.Status, res.ErrorKind = status.Critical, status.ErrK8s
			parts = append(parts, "no endpoints: no running pod matches "+selectorString(s.Spec.Selector))
			res.Hint = "Traffic to this service goes nowhere: either no pod has the labels " + selectorString(s.Spec.Selector) + ", or the matching pods are not running (check the workload behind it). kubectl get pods -n " + ns + " -l " + selectorString(s.Spec.Selector)
		case si.Ready == 0:
			res.Status, res.ErrorKind = status.Critical, status.ErrK8s
			parts = append(parts, fmt.Sprintf("0/%d endpoints ready", si.Total))
			res.Hint = "Pods match the selector but none is ready, so the service has nowhere to send traffic. Check the workload behind it."
		default:
			parts = append(parts, fmt.Sprintf("%d/%d endpoints ready", si.Ready, si.Total))
		}
		if s.Spec.Type == "LoadBalancer" {
			if si.External != "" {
				parts = append(parts, "LoadBalancer "+si.External)
			} else if ev.now.Sub(s.Metadata.CreationTimestamp) > ev.th.PendingAfter.D() {
				if res.Status == status.OK {
					res.Status, res.ErrorKind = status.Warning, status.ErrK8s
					res.Hint = "No external address has been assigned. Check the cloud load balancer controller (or MetalLB on bare metal) and the service's events: kubectl describe svc -n " + ns + " " + name
				}
				parts = append(parts, "LoadBalancer address pending")
			}
		}
		if len(si.Ports) > 0 {
			parts = append(parts, "ports "+strings.Join(si.Ports, ","))
		}
		res.Output = strings.Join(parts, " · ")
		res.Perfdata = fmt.Sprintf("endpoints_ready=%d;;;0;%d", si.Ready, si.Total)
		res.ExitCode = int(res.Status)
		si.Status, si.Summary = res.Status, res.Output
		if checkable && config.Enabled(ev.c.ServiceChecks) {
			si.Key = ObjectKey(ev.c.Name, "svc:"+ns+"/"+name)
			out.Dynamic = append(out.Dynamic, CheckResult{Key: si.Key, Name: "svc:" + ns + "/" + name, K8sKind: "Service", Namespace: ns,
				Environment: NamespaceEnv(ev.c, ns), Description: "Service " + ns + "/" + name, Group: "k8s-services", Result: res})
			if res.Status != status.OK {
				ev.issues = append(ev.issues, Issue{Key: si.Key, Namespace: ns, Kind: "Service", Object: name, Reason: strings.SplitN(parts[0], ":", 2)[0],
					Message: res.Output, Hint: res.Hint, Severity: res.Status})
			}
		}
		ev.inv.Services = append(ev.inv.Services, si)
	}
	sort.Slice(ev.inv.Services, func(i, j int) bool {
		a, b := ev.inv.Services[i], ev.inv.Services[j]
		return a.Namespace+"/"+a.Name < b.Namespace+"/"+b.Name
	})
}

func selectorString(sel map[string]string) string {
	var ks []string
	for k, v := range sel {
		ks = append(ks, k+"="+v)
	}
	sort.Strings(ks)
	return strings.Join(ks, ",")
}

// ---------- pods summary, storage, jobs ----------

func (ev *evaluator) podsSummary() status.Result {
	t := &ev.inv.Totals
	r := status.Result{Status: status.OK}
	var unmanaged []string
	var long []string
	for i := range ev.s.Pods {
		p := &ev.s.Pods[i]
		if !ev.included(p.Metadata.Namespace) {
			continue
		}
		t.Pods++
		switch p.Status.Phase {
		case "Running":
			t.PodsRunning++
		case "Pending":
			t.PodsPending++
		case "Succeeded":
			t.PodsSucceeded++
		case "Failed":
			t.PodsFailed++
		}
		kind, owner := ev.topOwner(p)
		issues := ev.podIssues(p)
		if len(issues) > 0 && p.Status.Phase != "Failed" {
			t.PodsProblem++
		}
		switch kind {
		case "Deployment", "StatefulSet", "DaemonSet", "CronJob":
			if config.Enabled(ev.c.Workloads) {
				continue // reported by the workload's own check
			}
		}
		for _, i := range issues {
			if i.Reason == "Evicted" || (kind == "Job" && p.Status.Phase == "Failed") {
				continue // leftovers; counted, not alerted
			}
			what := p.Metadata.Namespace + "/" + p.Metadata.Name
			if kind != "Pod" {
				what += " (" + kind + " " + owner + ")"
			}
			unmanaged = append(unmanaged, what+": "+i.Reason)
			long = append(long, what+" "+i.Reason+": "+i.Message)
			i.Key = ObjectKey(ev.c.Name, "pods")
			ev.issues = append(ev.issues, i.Issue)
			if (i.Severity).Rank() > (r.Status).Rank() {
				r.Status = status.Warning // pods outside a known controller: warn, never page
				r.Hint = i.Hint
			}
		}
	}
	r.Output = fmt.Sprintf("%d pods: %d running, %d pending, %d succeeded, %d failed", t.Pods, t.PodsRunning, t.PodsPending, t.PodsSucceeded, t.PodsFailed)
	if len(unmanaged) > 0 {
		r.ErrorKind = status.ErrK8s
		r.Output += " · problems outside monitored workloads: " + limitList(unmanaged, 3)
	}
	r.LongOutput = strings.Join(long, "\n")
	r.Perfdata = fmt.Sprintf("pods=%d;;;0 running=%d;;;0 pending=%d;;;0 failed=%d;;;0 problem=%d;;;0", t.Pods, t.PodsRunning, t.PodsPending, t.PodsFailed, t.PodsProblem)
	r.ExitCode = int(r.Status)
	return r
}

func (ev *evaluator) storage() status.Result {
	t := &ev.inv.Totals
	r := status.Result{Status: status.OK}
	if _, bad := ev.s.Errors["persistentvolumeclaims"]; bad {
		r.Status, r.ErrorKind = status.Unknown, status.ErrK8sRBAC
		r.Output = "cannot list PersistentVolumeClaims"
		r.Hint = "Apply IANN's read-only ClusterRole: iann k8s rbac | kubectl apply -f -"
		r.ExitCode = 3
		return r
	}
	var bad, long []string
	for _, p := range ev.s.PVCs {
		if !ev.included(p.Metadata.Namespace) {
			continue
		}
		t.PVCs++
		what := p.Metadata.Namespace + "/" + p.Metadata.Name
		key := ObjectKey(ev.c.Name, "storage")
		switch p.Status.Phase {
		case "Bound":
			t.PVCsBound++
		case "Lost":
			r.Status = status.Critical
			bad = append(bad, what+" Lost")
			ev.issues = append(ev.issues, Issue{Key: key, Namespace: p.Metadata.Namespace, Kind: "PersistentVolumeClaim", Object: p.Metadata.Name, Reason: "Lost",
				Hint: "The volume behind this claim no longer exists. Data may be gone; restore from backup.", Severity: status.Critical})
		default:
			if ev.now.Sub(p.Metadata.CreationTimestamp) > ev.th.PendingAfter.D() {
				if r.Status == status.OK {
					r.Status = status.Warning
				}
				msg := ""
				if evs := ev.events["PersistentVolumeClaim:"+p.Metadata.Namespace+"/"+p.Metadata.Name]; len(evs) > 0 {
					msg = evs[len(evs)-1].Message
				}
				bad = append(bad, what+" "+nonEmpty(p.Status.Phase, "Pending"))
				long = append(long, what+": "+msg)
				ev.issues = append(ev.issues, Issue{Key: key, Namespace: p.Metadata.Namespace, Kind: "PersistentVolumeClaim", Object: p.Metadata.Name, Reason: "Pending",
					Message: msg, Hint: "No volume has been provisioned. Check the StorageClass exists and its provisioner (CSI driver) is running.",
					Command: "kubectl describe pvc -n " + p.Metadata.Namespace + " " + p.Metadata.Name, Severity: status.Warning, Since: p.Metadata.CreationTimestamp})
			}
		}
	}
	r.Output = fmt.Sprintf("%d/%d PersistentVolumeClaims bound", t.PVCsBound, t.PVCs)
	if len(bad) > 0 {
		r.ErrorKind = status.ErrK8s
		r.Output += " · " + limitList(bad, 3)
		r.Hint = "A claim is not bound, so pods that use it cannot start. Check the StorageClass and its CSI driver."
	}
	r.LongOutput = strings.Join(long, "\n")
	r.Perfdata = fmt.Sprintf("bound=%d;;;0;%d", t.PVCsBound, t.PVCs)
	r.ExitCode = int(r.Status)
	return r
}

func (ev *evaluator) jobsSummary() status.Result {
	r := status.Result{Status: status.OK}
	failing := 0
	for _, w := range ev.inv.Workloads {
		if w.Kind == "CronJob" && w.Status != status.OK {
			failing++
		}
	}
	var badJobs []string
	for i := range ev.s.Jobs {
		j := &ev.s.Jobs[i]
		if !ev.included(j.Metadata.Namespace) {
			continue
		}
		if _, owned := ev.jobOwn[j.Metadata.Namespace+"/"+j.Metadata.Name]; owned {
			continue
		}
		if c := jobFailed(j); c != nil && ev.now.Sub(c.LastTransitionTime) < 24*time.Hour {
			badJobs = append(badJobs, j.Metadata.Namespace+"/"+j.Metadata.Name)
			ev.issues = append(ev.issues, Issue{Key: ObjectKey(ev.c.Name, "jobs"), Namespace: j.Metadata.Namespace, Kind: "Job", Object: j.Metadata.Name,
				Reason: nonEmpty(c.Reason, "JobFailed"), Message: c.Message, Hint: "The job failed. See its logs.",
				Command: "kubectl logs -n " + j.Metadata.Namespace + " job/" + j.Metadata.Name, Severity: status.Warning, Since: c.LastTransitionTime})
		}
	}
	r.Output = fmt.Sprintf("%d CronJobs (%d failing) · %d jobs running", ev.inv.Totals.CronJobs, failing, ev.inv.Totals.JobsRunning)
	if len(badJobs) > 0 {
		r.Status, r.ErrorKind = status.Warning, status.ErrK8s
		r.Output += " · failed in the last 24h: " + limitList(badJobs, 3)
		r.Hint = "A one-off Job failed. See its logs: kubectl logs -n <namespace> job/<name>"
	}
	r.Perfdata = fmt.Sprintf("cronjobs=%d;;;0 failing=%d;;;0 running=%d;;;0", ev.inv.Totals.CronJobs, failing, ev.inv.Totals.JobsRunning)
	r.ExitCode = int(r.Status)
	return r
}

func (ev *evaluator) namespaces(out *Evaluation) {
	byNS := map[string]*NamespaceInfo{}
	get := func(ns string) *NamespaceInfo {
		n := byNS[ns]
		if n == nil {
			n = &NamespaceInfo{Name: ns, Environment: NamespaceEnv(ev.c, ns), Status: status.OK, Excluded: !ev.included(ns)}
			byNS[ns] = n
		}
		return n
	}
	for _, n := range ev.s.Namespaces {
		get(n.Metadata.Name)
	}
	for i := range ev.s.Pods {
		p := &ev.s.Pods[i]
		n := get(p.Metadata.Namespace)
		if podActive(p) {
			n.Pods++
		}
		if u, ok := ev.podUse[p.Metadata.Namespace+"/"+p.Metadata.Name]; ok {
			n.CPUUse += u[0]
			n.MemUse += u[1]
		}
	}
	for _, w := range ev.inv.Workloads {
		n := get(w.Namespace)
		n.Workloads++
		if w.Status != status.OK {
			n.Problems++
		}
		if (w.Status).Rank() > (n.Status).Rank() {
			n.Status = w.Status
		}
	}
	for _, s := range ev.inv.Services {
		if s.Key != "" && (s.Status).Rank() > (get(s.Namespace).Status).Rank() {
			get(s.Namespace).Status = s.Status
		}
	}
	for _, n := range byNS {
		ev.inv.Namespaces = append(ev.inv.Namespaces, *n)
	}
	sort.Slice(ev.inv.Namespaces, func(i, j int) bool { return ev.inv.Namespaces[i].Name < ev.inv.Namespaces[j].Name })
	ev.inv.Totals.Namespaces = len(ev.inv.Namespaces)
	_ = out
}

func (ev *evaluator) warningEvents() {
	var evs []Event
	cut := ev.now.Add(-time.Hour)
	for _, e := range ev.s.Events {
		if e.When().After(cut) && ev.included(e.InvolvedObject.Namespace) {
			evs = append(evs, e)
		}
	}
	sort.Slice(evs, func(i, j int) bool { return evs[i].When().After(evs[j].When()) })
	if len(evs) > 100 {
		evs = evs[:100]
	}
	for _, e := range evs {
		ev.inv.Events = append(ev.inv.Events, EventInfo{Time: e.When(), Namespace: e.InvolvedObject.Namespace, Kind: e.InvolvedObject.Kind,
			Object: e.InvolvedObject.Name, Reason: e.Reason, Message: e.Message, Count: max(e.Count, 1)})
	}
}

// ---------- the cluster check ----------

func (ev *evaluator) root() status.Result {
	inv := ev.inv
	r := status.Result{Status: status.OK}
	ver := ev.s.Version.GitVersion
	if inv.Platform != "" {
		ver += " (" + inv.Platform + ")"
	}
	parts := []string{"Kubernetes " + ver, fmt.Sprintf("API %.0f ms", inv.APIms), fmt.Sprintf("%d nodes", inv.Totals.Nodes), fmt.Sprintf("%d pods", inv.Totals.Pods)}
	var long []string
	if !ev.s.Ready {
		r.Status, r.ErrorKind = status.Warning, status.ErrK8sAPI
		parts = append(parts, "API server not ready: "+ev.s.ReadyDetail)
		r.Hint = "The API server answers but reports failing health checks (often etcd). Check the control plane: kubectl get --raw='/readyz?verbose'"
	}
	var missing []string
	for _, p := range inv.Permissions {
		if !p.OK && !p.Optional {
			missing = append(missing, p.Resource)
		}
		if !p.OK && p.Error != "" {
			long = append(long, fmt.Sprintf("cannot read %s: %s", p.Resource, p.Error))
		}
	}
	if len(missing) > 0 {
		if r.Status == status.OK {
			r.Status, r.ErrorKind = status.Warning, status.ErrK8sRBAC
			r.Hint = "IANN can't read " + strings.Join(missing, ", ") + ", so those checks are incomplete. Apply the read-only ClusterRole: iann k8s rbac | kubectl apply -f -"
		}
		parts = append(parts, "cannot list "+limitList(missing, 4))
	}
	if !ev.s.MetricsAvailable {
		long = append(long, "metrics-server is not installed: node and workload CPU/memory usage are not available")
	}
	if days := ev.th.CertWarnDays; days > 0 {
		check := func(what string, t time.Time) {
			if t.IsZero() {
				return
			}
			left := t.Sub(ev.now)
			long = append(long, fmt.Sprintf("%s certificate expires %s", what, t.Format("2006-01-02")))
			if left < time.Duration(days)*24*time.Hour {
				sev := status.Warning
				if left <= 0 {
					sev = status.Critical
				}
				if (sev).Rank() > (r.Status).Rank() {
					r.Status, r.ErrorKind = sev, status.ErrK8sAuth
					r.Hint = fmt.Sprintf("The %s certificate expires on %s. Rotate it before then or IANN (and anyone using it) will be locked out.", what, t.Format("2006-01-02"))
				}
				parts = append(parts, fmt.Sprintf("%s certificate expires in %s", what, ago(t, ev.now)))
			}
		}
		check("API server", inv.ServerCertEnds)
		check("client", inv.ClientCertEnds)
	}
	r.Output = strings.Join(parts, " · ")
	r.LongOutput = strings.Join(long, "\n")
	r.Perfdata = fmt.Sprintf("api_latency=%.1fms;;;0 nodes=%d;;;0 pods=%d;;;0", inv.APIms, inv.Totals.Nodes, inv.Totals.Pods)
	r.ExitCode = int(r.Status)
	return r
}

// detectPlatform guesses the distribution from versions, labels and
// provider IDs.
func detectPlatform(s *Snapshot) string {
	v := s.Version.GitVersion
	switch {
	case strings.Contains(v, "-eks-"):
		return "EKS"
	case strings.Contains(v, "-gke."):
		return "GKE"
	case strings.Contains(v, "+k3s"):
		return "k3s"
	case strings.Contains(v, "+rke2"):
		return "RKE2"
	}
	for _, n := range s.Nodes {
		l := n.Metadata.Labels
		pid := n.Spec.ProviderID
		switch {
		case l["kubernetes.azure.com/cluster"] != "":
			return "AKS"
		case l["node.openshift.io/os_id"] != "":
			return "OpenShift"
		case l["minikube.k8s.io/name"] != "":
			return "minikube"
		case strings.HasPrefix(pid, "kind://"):
			return "kind"
		case n.Metadata.Name == "docker-desktop":
			return "Docker Desktop"
		case l["k3s.io/hostname"] != "" || strings.HasPrefix(pid, "k3s://"):
			return "k3s"
		case strings.HasPrefix(pid, "aws://"):
			return "AWS"
		case strings.HasPrefix(pid, "gce://"):
			return "GCP"
		case strings.HasPrefix(pid, "azure://"):
			return "Azure"
		case strings.HasPrefix(pid, "digitalocean://"):
			return "DigitalOcean"
		}
	}
	return ""
}
