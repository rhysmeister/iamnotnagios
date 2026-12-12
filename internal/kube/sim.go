package kube

import (
	"fmt"
	"hash/fnv"
	"math"
	"time"
)

// Simulate builds a realistic snapshot of a fake cluster for demos and
// tests. It changes over time: usage wobbles, a worker crash-loops for a
// few minutes every quarter hour (then recovers), a staging image is
// missing, a nightly CronJob failed and a node comes under memory
// pressure now and then.
func Simulate(name string, now time.Time) *Snapshot {
	h := fnv.New32a()
	h.Write([]byte(name))
	seed := float64(h.Sum32()%1000) / 1000
	t := float64(now.Unix())
	wobble := func(period, phase float64) float64 { return (math.Sin(t/period+phase*6.28+seed*6.28) + 1) / 2 }
	minute := now.Unix() / 60
	crashPhase := minute % 15 // crash-loops during minutes 0–5 of every 15
	s := &Snapshot{Time: now, Errors: map[string]error{}, Ready: true, MetricsAvailable: true,
		Version: Version{GitVersion: "v1.30.4-eks-a737599", Platform: "linux/amd64"}, APILatency: time.Duration(18+25*wobble(40, .3)) * time.Millisecond}
	started := now.Add(-21 * 24 * time.Hour)
	ts := func(ago time.Duration) time.Time { return now.Add(-ago) }

	// Nodes
	type nd struct {
		name, zone, itype string
		cpu, mem          float64 // cores, GiB
	}
	nodes := []nd{
		{"ip-10-0-1-21.ec2.internal", "us-east-1a", "m6i.xlarge", 4, 16},
		{"ip-10-0-2-37.ec2.internal", "us-east-1b", "m6i.xlarge", 4, 16},
		{"ip-10-0-3-54.ec2.internal", "us-east-1c", "m6i.xlarge", 4, 16},
		{"ip-10-0-1-88.ec2.internal", "us-east-1a", "r6i.large", 2, 16},
		{"ip-10-0-2-90.ec2.internal", "us-east-1b", "c6i.2xlarge", 8, 16},
	}
	pressure := minute%30 >= 20 && minute%30 < 24 // a node is under memory pressure 4 min in every 30
	for i, n := range nodes {
		node := Node{}
		node.Metadata = Meta{Name: n.name, CreationTimestamp: started.Add(time.Duration(i) * time.Hour),
			Labels: map[string]string{"node.kubernetes.io/instance-type": n.itype, "topology.kubernetes.io/zone": n.zone,
				"kubernetes.io/arch": "amd64", "eks.amazonaws.com/nodegroup": "general"}}
		node.Spec.ProviderID = "aws:///" + n.zone + "/i-0" + fmt.Sprintf("%x", 0xabc123+i*977)
		node.Status.Allocatable = map[string]string{"cpu": fmt.Sprintf("%dm", int(n.cpu*1000-90)), "memory": fmt.Sprintf("%dKi", int(n.mem*1024*1024*0.92)), "pods": "58"}
		node.Status.Capacity = node.Status.Allocatable
		node.Status.NodeInfo.KubeletVersion = "v1.30.4-eks-a737599"
		node.Status.NodeInfo.OSImage = "Amazon Linux 2023"
		node.Status.NodeInfo.Architecture = "amd64"
		memP := "False"
		msg := "kubelet has sufficient memory available"
		if pressure && i == 3 {
			memP, msg = "True", "kubelet has insufficient memory available"
		}
		node.Status.Conditions = []Condition{
			{Type: "Ready", Status: "True", Reason: "KubeletReady", LastTransitionTime: started},
			{Type: "MemoryPressure", Status: memP, Message: msg, LastTransitionTime: ts(time.Duration(minute%30-20) * time.Minute)},
			{Type: "DiskPressure", Status: "False"}, {Type: "PIDPressure", Status: "False"},
		}
		s.Nodes = append(s.Nodes, node)
		cpuUse := n.cpu * (0.18 + 0.45*wobble(300+float64(i)*37, float64(i)/5))
		memUse := n.mem * (0.35 + 0.3*wobble(900+float64(i)*53, float64(i)/7))
		if pressure && i == 3 {
			memUse = n.mem * 0.95
		}
		s.NodeMetrics = append(s.NodeMetrics, NodeMetrics{Metadata: Meta{Name: n.name},
			Usage: map[string]string{"cpu": fmt.Sprintf("%dm", int(cpuUse*1000)), "memory": fmt.Sprintf("%dKi", int(memUse*1024*1024))}})
	}

	for _, ns := range []string{"default", "kube-system", "shop", "payments", "shop-staging", "monitoring", "batch", "ingress-nginx"} {
		s.Namespaces = append(s.Namespaces, Namespace{Metadata: Meta{Name: ns, CreationTimestamp: started}})
	}

	type wl struct {
		kind, ns, name, image string
		replicas              int
		cpu, mem              string
		mode                  string // ok | crash | pull | pending | rolling
	}
	crash := "ok"
	if crashPhase < 6 {
		crash = "crash"
	}
	rolling := "ok"
	if minute%20 >= 10 && minute%20 < 12 {
		rolling = "rolling"
	}
	wls := []wl{
		{"Deployment", "shop", "web", "ghcr.io/acme/shop-web:2.14.1", 4, "250m", "256Mi", rolling},
		{"Deployment", "shop", "cart", "ghcr.io/acme/cart:1.9.0", 3, "200m", "192Mi", "ok"},
		{"Deployment", "shop", "search", "ghcr.io/acme/search:4.2.0", 2, "500m", "1Gi", "ok"},
		{"StatefulSet", "shop", "redis", "redis:7.2-alpine", 3, "100m", "512Mi", "ok"},
		{"Deployment", "payments", "api", "ghcr.io/acme/payments-api:3.4.2", 3, "300m", "384Mi", "ok"},
		{"Deployment", "payments", "ledger-worker", "ghcr.io/acme/ledger:3.4.2", 2, "200m", "256Mi", crash},
		{"StatefulSet", "payments", "postgres", "postgres:16.3", 2, "1", "4Gi", "ok"},
		{"Deployment", "shop-staging", "web", "ghcr.io/acme/shop-web:2.15.0-rc1", 2, "100m", "128Mi", "pull"},
		{"Deployment", "shop-staging", "cart", "ghcr.io/acme/cart:1.10.0-rc2", 1, "100m", "128Mi", "ok"},
		{"Deployment", "monitoring", "grafana", "grafana/grafana:11.1.0", 1, "100m", "256Mi", "ok"},
		{"StatefulSet", "monitoring", "prometheus", "prom/prometheus:v2.53.0", 1, "500m", "2Gi", "ok"},
		{"Deployment", "monitoring", "big-query-exporter", "ghcr.io/acme/bq-exporter:0.3.0", 1, "3500m", "2Gi", "pending"},
		{"Deployment", "ingress-nginx", "ingress-nginx-controller", "registry.k8s.io/ingress-nginx/controller:v1.11.1", 2, "100m", "90Mi", "ok"},
		{"Deployment", "kube-system", "coredns", "602401143452.dkr.ecr.us-east-1.amazonaws.com/eks/coredns:v1.11.1", 2, "100m", "70Mi", "ok"},
		{"DaemonSet", "kube-system", "aws-node", "602401143452.dkr.ecr.us-east-1.amazonaws.com/amazon-k8s-cni:v1.18.2", len(nodes), "25m", "50Mi", "ok"},
		{"DaemonSet", "kube-system", "kube-proxy", "602401143452.dkr.ecr.us-east-1.amazonaws.com/eks/kube-proxy:v1.30.0", len(nodes), "100m", "50Mi", "ok"},
		{"DaemonSet", "monitoring", "node-exporter", "prom/node-exporter:v1.8.1", len(nodes), "50m", "32Mi", "ok"},
	}
	podN := 0
	for wi, w := range wls {
		meta := Meta{Name: w.name, Namespace: w.ns, CreationTimestamp: started.Add(time.Duration(wi) * time.Hour), UID: fmt.Sprintf("uid-%d", wi)}
		cont := Container{Name: w.name, Image: w.image}
		cont.Resources.Requests = map[string]string{"cpu": w.cpu, "memory": w.mem}
		cont.Resources.Limits = map[string]string{"memory": w.mem}
		ready, updated := w.replicas, w.replicas
		switch w.mode {
		case "crash":
			ready = w.replicas - 1
		case "pull":
			ready = w.replicas - 1
		case "pending":
			ready = 0
		case "rolling":
			ready, updated = w.replicas-1, w.replicas/2
		}
		owner := OwnerRef{Kind: w.kind, Name: w.name, Controller: true}
		switch w.kind {
		case "Deployment":
			d := Deployment{Metadata: meta}
			r := w.replicas
			d.Spec.Replicas = &r
			d.Spec.Template.Spec.Containers = []Container{cont}
			d.Status.Replicas, d.Status.ReadyReplicas, d.Status.UpdatedReplicas, d.Status.AvailableReplicas = w.replicas, ready, updated, ready
			reason := "NewReplicaSetAvailable"
			if w.mode == "rolling" {
				reason = "ReplicaSetUpdated"
			}
			d.Status.Conditions = []Condition{{Type: "Progressing", Status: "True", Reason: reason}, {Type: "Available", Status: "True"}}
			s.Deployments = append(s.Deployments, d)
			rsName := fmt.Sprintf("%s-%x", w.name, 0x5c9f7b0+wi*4099)
			s.ReplicaSets = append(s.ReplicaSets, ReplicaSet{Metadata: Meta{Name: rsName, Namespace: w.ns, OwnerReferences: []OwnerRef{{Kind: "Deployment", Name: w.name, Controller: true}}}})
			owner = OwnerRef{Kind: "ReplicaSet", Name: rsName, Controller: true}
		case "StatefulSet":
			st := StatefulSet{Metadata: meta}
			r := w.replicas
			st.Spec.Replicas = &r
			st.Spec.Template.Spec.Containers = []Container{cont}
			st.Status.Replicas, st.Status.ReadyReplicas, st.Status.UpdatedReplicas = w.replicas, ready, updated
			st.Status.CurrentRevision, st.Status.UpdateRevision = "r1", "r1"
			s.StatefulSets = append(s.StatefulSets, st)
		case "DaemonSet":
			ds := DaemonSet{Metadata: meta}
			ds.Spec.Template.Spec.Containers = []Container{cont}
			ds.Status.DesiredNumberScheduled, ds.Status.NumberReady, ds.Status.UpdatedNumberScheduled, ds.Status.NumberAvailable = w.replicas, ready, updated, ready
			s.DaemonSets = append(s.DaemonSets, ds)
		}
		for i := 0; i < w.replicas; i++ {
			podN++
			pname := fmt.Sprintf("%s-%x-%s", w.name, 0x7d9f+wi*31, suffix(wi*10+i))
			if w.kind == "StatefulSet" {
				pname = fmt.Sprintf("%s-%d", w.name, i)
			}
			p := Pod{Metadata: Meta{Name: pname, Namespace: w.ns, CreationTimestamp: started.Add(time.Duration(wi*10+i) * time.Minute), OwnerReferences: []OwnerRef{owner}}}
			p.Spec.Containers = []Container{cont}
			p.Spec.NodeName = nodes[(wi+i)%len(nodes)].name
			if w.kind == "DaemonSet" {
				p.Spec.NodeName = nodes[i].name
			}
			p.Status.Phase = "Running"
			p.Status.Conditions = []Condition{{Type: "PodScheduled", Status: "True"}, {Type: "Ready", Status: "True", LastTransitionTime: p.Metadata.CreationTimestamp}}
			cs := ContainerStatus{Name: w.name, Ready: true, Image: w.image, RestartCount: 0}
			cs.State.Running = &struct {
				StartedAt time.Time `json:"startedAt"`
			}{p.Metadata.CreationTimestamp}
			bad := i == w.replicas-1
			switch {
			case w.mode == "crash" && bad:
				cs.Ready, cs.State.Running = false, nil
				cs.RestartCount = 3 + int(crashPhase)*2
				cs.State.Waiting = &struct {
					Reason  string `json:"reason,omitempty"`
					Message string `json:"message,omitempty"`
				}{"CrashLoopBackOff", "back-off 2m40s restarting failed container"}
				cs.LastState.Terminated = &struct {
					ExitCode   int       `json:"exitCode"`
					Reason     string    `json:"reason,omitempty"`
					Message    string    `json:"message,omitempty"`
					FinishedAt time.Time `json:"finishedAt"`
				}{137, "OOMKilled", "", now.Add(-40 * time.Second)}
				p.Status.Conditions[1] = Condition{Type: "Ready", Status: "False", LastTransitionTime: ts(time.Duration(crashPhase) * time.Minute)}
				s.Events = append(s.Events, Event{InvolvedObject: struct {
					Kind      string `json:"kind"`
					Name      string `json:"name"`
					Namespace string `json:"namespace,omitempty"`
				}{"Pod", pname, w.ns}, Reason: "BackOff", Message: "Back-off restarting failed container " + w.name, Type: "Warning", Count: cs.RestartCount, LastTimestamp: now.Add(-20 * time.Second)})
			case w.mode == "pull" && bad:
				cs.Ready, cs.State.Running = false, nil
				cs.State.Waiting = &struct {
					Reason  string `json:"reason,omitempty"`
					Message string `json:"message,omitempty"`
				}{"ImagePullBackOff", fmt.Sprintf("Back-off pulling image %q: not found", w.image)}
				p.Metadata.CreationTimestamp = ts(47 * time.Minute)
				p.Status.Phase = "Pending"
				p.Status.Conditions[1] = Condition{Type: "Ready", Status: "False", LastTransitionTime: ts(47 * time.Minute)}
				s.Events = append(s.Events, Event{InvolvedObject: struct {
					Kind      string `json:"kind"`
					Name      string `json:"name"`
					Namespace string `json:"namespace,omitempty"`
				}{"Pod", pname, w.ns}, Reason: "Failed", Message: fmt.Sprintf("Failed to pull image %q: manifest unknown", w.image), Type: "Warning", Count: 14, LastTimestamp: now.Add(-2 * time.Minute)})
			case w.mode == "pending":
				p.Spec.NodeName = ""
				p.Status.Phase = "Pending"
				p.Metadata.CreationTimestamp = ts(26 * time.Minute)
				msg := fmt.Sprintf("0/%d nodes are available: %d Insufficient cpu. preemption: 0/%d nodes are available: %d No preemption victims found for incoming pod.", len(nodes), len(nodes), len(nodes), len(nodes))
				p.Status.Conditions = []Condition{{Type: "PodScheduled", Status: "False", Reason: "Unschedulable", Message: msg, LastTransitionTime: ts(26 * time.Minute)}}
				p.Status.ContainerStatuses = nil
				s.Events = append(s.Events, Event{InvolvedObject: struct {
					Kind      string `json:"kind"`
					Name      string `json:"name"`
					Namespace string `json:"namespace,omitempty"`
				}{"Pod", pname, w.ns}, Reason: "FailedScheduling", Message: msg, Type: "Warning", Count: 31, LastTimestamp: now.Add(-50 * time.Second)})
				s.Pods = append(s.Pods, p)
				continue
			case w.mode == "rolling" && bad:
				cs.Ready = false
				p.Status.Conditions[1] = Condition{Type: "Ready", Status: "False", LastTransitionTime: now.Add(-20 * time.Second)}
			}
			if w.name == "search" && i == 0 {
				cs.RestartCount = 1
			}
			p.Status.ContainerStatuses = []ContainerStatus{cs}
			s.Pods = append(s.Pods, p)
			if p.Spec.NodeName != "" && p.Status.Phase == "Running" {
				reqCPU := ParseQuantity(w.cpu)
				reqMem := ParseQuantity(w.mem)
				s.PodMetrics = append(s.PodMetrics, PodMetrics{Metadata: Meta{Name: pname, Namespace: w.ns}, Containers: []struct {
					Name  string            `json:"name"`
					Usage map[string]string `json:"usage"`
				}{{w.name, map[string]string{
					"cpu":    fmt.Sprintf("%dm", int(reqCPU*1000*(0.2+0.9*wobble(120+float64(podN)*7, float64(podN)/9)))),
					"memory": fmt.Sprintf("%dKi", int(reqMem/1024*(0.4+0.5*wobble(600+float64(podN)*11, float64(podN)/13)))),
				}}}})
			}
		}
	}

	// CronJobs and their jobs
	type cj struct {
		ns, name, schedule string
		fail               bool
	}
	for ci, c := range []cj{{"batch", "nightly-report", "0 2 * * *", true}, {"batch", "cache-warmup", "*/30 * * * *", false}, {"payments", "settlement", "15 * * * *", false}} {
		cron := CronJob{Metadata: Meta{Name: c.name, Namespace: c.ns, CreationTimestamp: started}}
		cron.Spec.Schedule = c.schedule
		lastRun := now.Add(-time.Duration(3+ci*7) * time.Hour)
		cron.Status.LastScheduleTime = &lastRun
		if !c.fail {
			ok := lastRun.Add(2 * time.Minute)
			cron.Status.LastSuccessfulTime = &ok
		} else {
			ok := lastRun.Add(-24 * time.Hour)
			cron.Status.LastSuccessfulTime = &ok
		}
		s.CronJobs = append(s.CronJobs, cron)
		for k := 2; k >= 0; k-- {
			run := lastRun.Add(-time.Duration(k) * 24 * time.Hour)
			jn := fmt.Sprintf("%s-%d", c.name, run.Unix()/60)
			j := Job{Metadata: Meta{Name: jn, Namespace: c.ns, CreationTimestamp: run, OwnerReferences: []OwnerRef{{Kind: "CronJob", Name: c.name, Controller: true}}}}
			end := run.Add(3 * time.Minute)
			j.Status.StartTime, j.Status.CompletionTime = &run, &end
			if c.fail && k == 0 {
				j.Status.Failed = 6
				j.Status.Conditions = []Condition{{Type: "Failed", Status: "True", Reason: "BackoffLimitExceeded", Message: "Job has reached the specified backoff limit", LastTransitionTime: end}}
			} else {
				j.Status.Succeeded = 1
				j.Status.Conditions = []Condition{{Type: "Complete", Status: "True", LastTransitionTime: end}}
			}
			s.Jobs = append(s.Jobs, j)
		}
	}

	// Services and endpoints
	tru, fal := true, false
	addSvc := func(ns, name, typ string, port, ready, total int, external string) {
		sv := Service{Metadata: Meta{Name: name, Namespace: ns, CreationTimestamp: started}}
		sv.Spec.Type = typ
		sv.Spec.Selector = map[string]string{"app": name}
		sv.Spec.Ports = []ServicePort{{Port: port, Protocol: "TCP"}}
		if external != "" {
			sv.Status.LoadBalancer.Ingress = append(sv.Status.LoadBalancer.Ingress, struct {
				IP       string `json:"ip,omitempty"`
				Hostname string `json:"hostname,omitempty"`
			}{Hostname: external})
		}
		s.Services = append(s.Services, sv)
		sl := EndpointSlice{Metadata: Meta{Name: name + "-abc", Namespace: ns, Labels: map[string]string{"kubernetes.io/service-name": name}}}
		for i := 0; i < total; i++ {
			e := struct {
				Conditions struct {
					Ready   *bool `json:"ready,omitempty"`
					Serving *bool `json:"serving,omitempty"`
				} `json:"conditions"`
			}{}
			if i < ready {
				e.Conditions.Ready = &tru
			} else {
				e.Conditions.Ready = &fal
			}
			e.Conditions.Serving = e.Conditions.Ready
			sl.Endpoints = append(sl.Endpoints, e)
		}
		s.Slices = append(s.Slices, sl)
	}
	ledgerReady := 2
	if crash == "crash" {
		ledgerReady = 1
	}
	addSvc("shop", "web", "ClusterIP", 80, 4, 4, "")
	addSvc("shop", "cart", "ClusterIP", 8080, 3, 3, "")
	addSvc("shop", "search", "ClusterIP", 9200, 2, 2, "")
	addSvc("shop", "redis", "ClusterIP", 6379, 3, 3, "")
	addSvc("payments", "api", "ClusterIP", 8443, 3, 3, "")
	addSvc("payments", "ledger-worker", "ClusterIP", 9000, ledgerReady, 2, "")
	addSvc("payments", "postgres", "ClusterIP", 5432, 2, 2, "")
	addSvc("shop-staging", "web", "ClusterIP", 80, 1, 2, "")
	addSvc("monitoring", "grafana", "ClusterIP", 3000, 1, 1, "")
	addSvc("monitoring", "big-query-exporter", "ClusterIP", 9100, 0, 0, "")
	addSvc("ingress-nginx", "ingress-nginx-controller", "LoadBalancer", 443, 2, 2, "a1b2c3d4e5f6-1234567890.us-east-1.elb.amazonaws.com")
	addSvc("kube-system", "kube-dns", "ClusterIP", 53, 2, 2, "")

	// Storage
	sc := "gp3"
	for _, p := range []struct{ ns, name, phase string }{
		{"shop", "data-redis-0", "Bound"}, {"shop", "data-redis-1", "Bound"}, {"shop", "data-redis-2", "Bound"},
		{"payments", "data-postgres-0", "Bound"}, {"payments", "data-postgres-1", "Bound"},
		{"monitoring", "prometheus-data", "Bound"}, {"monitoring", "grafana-storage", "Bound"},
	} {
		pvc := PVC{Metadata: Meta{Name: p.name, Namespace: p.ns, CreationTimestamp: started}}
		pvc.Spec.StorageClassName = &sc
		pvc.Status.Phase = p.phase
		pvc.Status.Capacity = map[string]string{"storage": "20Gi"}
		s.PVCs = append(s.PVCs, pvc)
	}
	return s
}

func suffix(i int) string {
	const letters = "bcdfghjklmnpqrstvwxz2456789"
	out := make([]byte, 5)
	x := uint32(i*2654435761 + 12345)
	for k := range out {
		out[k] = letters[x%uint32(len(letters))]
		x /= uint32(len(letters))
		x += uint32(k * 7)
	}
	return string(out)
}
