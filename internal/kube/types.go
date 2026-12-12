// Package kube monitors Kubernetes clusters without client-go: a small
// read-only REST client (kubeconfig, exec plugins, in-cluster, tokens), a
// collector that lists the objects IANN cares about, and an evaluator that
// turns them into Nagios-style results with clear reasons and hints.
package kube

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// Only the fields IANN reads are declared.

type Meta struct {
	Name              string            `json:"name"`
	Namespace         string            `json:"namespace,omitempty"`
	UID               string            `json:"uid,omitempty"`
	CreationTimestamp time.Time         `json:"creationTimestamp"`
	Labels            map[string]string `json:"labels,omitempty"`
	Annotations       map[string]string `json:"annotations,omitempty"`
	OwnerReferences   []OwnerRef        `json:"ownerReferences,omitempty"`
	DeletionTimestamp *time.Time        `json:"deletionTimestamp,omitempty"`
}

type OwnerRef struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	UID        string `json:"uid"`
	Controller bool   `json:"controller"`
}

type Condition struct {
	Type               string    `json:"type"`
	Status             string    `json:"status"`
	Reason             string    `json:"reason,omitempty"`
	Message            string    `json:"message,omitempty"`
	LastTransitionTime time.Time `json:"lastTransitionTime"`
}

type Taint struct {
	Key    string `json:"key"`
	Value  string `json:"value,omitempty"`
	Effect string `json:"effect"`
}

type Node struct {
	Metadata Meta `json:"metadata"`
	Spec     struct {
		Unschedulable bool    `json:"unschedulable,omitempty"`
		ProviderID    string  `json:"providerID,omitempty"`
		Taints        []Taint `json:"taints,omitempty"`
	} `json:"spec"`
	Status struct {
		Capacity    map[string]string `json:"capacity,omitempty"`
		Allocatable map[string]string `json:"allocatable,omitempty"`
		Conditions  []Condition       `json:"conditions,omitempty"`
		NodeInfo    struct {
			KubeletVersion          string `json:"kubeletVersion"`
			OSImage                 string `json:"osImage"`
			ContainerRuntimeVersion string `json:"containerRuntimeVersion"`
			Architecture            string `json:"architecture"`
		} `json:"nodeInfo"`
	} `json:"status"`
}

type Container struct {
	Name      string `json:"name"`
	Image     string `json:"image"`
	Resources struct {
		Requests map[string]string `json:"requests,omitempty"`
		Limits   map[string]string `json:"limits,omitempty"`
	} `json:"resources"`
}

type ContainerState struct {
	Waiting *struct {
		Reason  string `json:"reason,omitempty"`
		Message string `json:"message,omitempty"`
	} `json:"waiting,omitempty"`
	Running *struct {
		StartedAt time.Time `json:"startedAt"`
	} `json:"running,omitempty"`
	Terminated *struct {
		ExitCode   int       `json:"exitCode"`
		Reason     string    `json:"reason,omitempty"`
		Message    string    `json:"message,omitempty"`
		FinishedAt time.Time `json:"finishedAt"`
	} `json:"terminated,omitempty"`
}

type ContainerStatus struct {
	Name         string         `json:"name"`
	Ready        bool           `json:"ready"`
	RestartCount int            `json:"restartCount"`
	Image        string         `json:"image"`
	State        ContainerState `json:"state"`
	LastState    ContainerState `json:"lastTerminationState"`
}

type Pod struct {
	Metadata Meta `json:"metadata"`
	Spec     struct {
		NodeName       string      `json:"nodeName,omitempty"`
		Containers     []Container `json:"containers"`
		InitContainers []Container `json:"initContainers,omitempty"`
	} `json:"spec"`
	Status struct {
		Phase                 string            `json:"phase"`
		Reason                string            `json:"reason,omitempty"`
		Message               string            `json:"message,omitempty"`
		Conditions            []Condition       `json:"conditions,omitempty"`
		ContainerStatuses     []ContainerStatus `json:"containerStatuses,omitempty"`
		InitContainerStatuses []ContainerStatus `json:"initContainerStatuses,omitempty"`
		StartTime             *time.Time        `json:"startTime,omitempty"`
	} `json:"status"`
}

type ReplicaSet struct {
	Metadata Meta `json:"metadata"`
}

type Deployment struct {
	Metadata Meta `json:"metadata"`
	Spec     struct {
		Replicas *int `json:"replicas,omitempty"`
		Paused   bool `json:"paused,omitempty"`
		Template struct {
			Spec struct {
				Containers []Container `json:"containers"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
	Status struct {
		ObservedGeneration  int64       `json:"observedGeneration"`
		Replicas            int         `json:"replicas"`
		UpdatedReplicas     int         `json:"updatedReplicas"`
		ReadyReplicas       int         `json:"readyReplicas"`
		AvailableReplicas   int         `json:"availableReplicas"`
		UnavailableReplicas int         `json:"unavailableReplicas"`
		Conditions          []Condition `json:"conditions,omitempty"`
	} `json:"status"`
}

type StatefulSet struct {
	Metadata Meta `json:"metadata"`
	Spec     struct {
		Replicas *int `json:"replicas,omitempty"`
		Template struct {
			Spec struct {
				Containers []Container `json:"containers"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
	Status struct {
		Replicas        int    `json:"replicas"`
		ReadyReplicas   int    `json:"readyReplicas"`
		CurrentReplicas int    `json:"currentReplicas"`
		UpdatedReplicas int    `json:"updatedReplicas"`
		CurrentRevision string `json:"currentRevision"`
		UpdateRevision  string `json:"updateRevision"`
	} `json:"status"`
}

type DaemonSet struct {
	Metadata Meta `json:"metadata"`
	Spec     struct {
		Template struct {
			Spec struct {
				Containers []Container `json:"containers"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
	Status struct {
		DesiredNumberScheduled int `json:"desiredNumberScheduled"`
		CurrentNumberScheduled int `json:"currentNumberScheduled"`
		NumberReady            int `json:"numberReady"`
		NumberAvailable        int `json:"numberAvailable"`
		NumberMisscheduled     int `json:"numberMisscheduled"`
		UpdatedNumberScheduled int `json:"updatedNumberScheduled"`
	} `json:"status"`
}

type Job struct {
	Metadata Meta `json:"metadata"`
	Status   struct {
		Active         int         `json:"active"`
		Succeeded      int         `json:"succeeded"`
		Failed         int         `json:"failed"`
		StartTime      *time.Time  `json:"startTime,omitempty"`
		CompletionTime *time.Time  `json:"completionTime,omitempty"`
		Conditions     []Condition `json:"conditions,omitempty"`
	} `json:"status"`
}

type CronJob struct {
	Metadata Meta `json:"metadata"`
	Spec     struct {
		Schedule string `json:"schedule"`
		Suspend  *bool  `json:"suspend,omitempty"`
	} `json:"spec"`
	Status struct {
		Active             []struct{ Name string } `json:"active,omitempty"`
		LastScheduleTime   *time.Time              `json:"lastScheduleTime,omitempty"`
		LastSuccessfulTime *time.Time              `json:"lastSuccessfulTime,omitempty"`
	} `json:"status"`
}

type ServicePort struct {
	Name     string `json:"name,omitempty"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol,omitempty"`
	NodePort int    `json:"nodePort,omitempty"`
}

type Service struct {
	Metadata Meta `json:"metadata"`
	Spec     struct {
		Type      string            `json:"type"`
		ClusterIP string            `json:"clusterIP,omitempty"`
		Selector  map[string]string `json:"selector,omitempty"`
		Ports     []ServicePort     `json:"ports,omitempty"`
	} `json:"spec"`
	Status struct {
		LoadBalancer struct {
			Ingress []struct {
				IP       string `json:"ip,omitempty"`
				Hostname string `json:"hostname,omitempty"`
			} `json:"ingress,omitempty"`
		} `json:"loadBalancer"`
	} `json:"status"`
}

type EndpointSlice struct {
	Metadata  Meta `json:"metadata"`
	Endpoints []struct {
		Conditions struct {
			Ready   *bool `json:"ready,omitempty"`
			Serving *bool `json:"serving,omitempty"`
		} `json:"conditions"`
	} `json:"endpoints"`
}

type PVC struct {
	Metadata Meta `json:"metadata"`
	Spec     struct {
		StorageClassName *string `json:"storageClassName,omitempty"`
		VolumeName       string  `json:"volumeName,omitempty"`
	} `json:"spec"`
	Status struct {
		Phase    string            `json:"phase"`
		Capacity map[string]string `json:"capacity,omitempty"`
	} `json:"status"`
}

type Event struct {
	Metadata       Meta `json:"metadata"`
	InvolvedObject struct {
		Kind      string `json:"kind"`
		Name      string `json:"name"`
		Namespace string `json:"namespace,omitempty"`
	} `json:"involvedObject"`
	Reason         string    `json:"reason"`
	Message        string    `json:"message"`
	Type           string    `json:"type"`
	Count          int       `json:"count"`
	FirstTimestamp time.Time `json:"firstTimestamp"`
	LastTimestamp  time.Time `json:"lastTimestamp"`
	EventTime      time.Time `json:"eventTime"`
}

// When returns the most useful timestamp of an event.
func (e Event) When() time.Time {
	switch {
	case !e.LastTimestamp.IsZero():
		return e.LastTimestamp
	case !e.EventTime.IsZero():
		return e.EventTime
	case !e.FirstTimestamp.IsZero():
		return e.FirstTimestamp
	}
	return e.Metadata.CreationTimestamp
}

type Namespace struct {
	Metadata Meta `json:"metadata"`
	Status   struct {
		Phase string `json:"phase"`
	} `json:"status"`
}

type NodeMetrics struct {
	Metadata Meta              `json:"metadata"`
	Usage    map[string]string `json:"usage"`
}

type PodMetrics struct {
	Metadata   Meta `json:"metadata"`
	Containers []struct {
		Name  string            `json:"name"`
		Usage map[string]string `json:"usage"`
	} `json:"containers"`
}

// Version is the response of GET /version.
type Version struct {
	GitVersion string `json:"gitVersion"`
	Platform   string `json:"platform"`
}

// ParseQuantity converts a Kubernetes resource quantity ("250m", "2",
// "128Mi", "1.5G", "1e3", "12345n") into a float in base units (cores or
// bytes). Malformed values return 0.
func ParseQuantity(q string) float64 {
	q = strings.TrimSpace(q)
	if q == "" {
		return 0
	}
	suffixes := []struct {
		s string
		m float64
	}{
		{"Ki", 1 << 10}, {"Mi", 1 << 20}, {"Gi", 1 << 30}, {"Ti", 1 << 40}, {"Pi", 1 << 50}, {"Ei", 1 << 60},
		{"n", 1e-9}, {"u", 1e-6}, {"m", 1e-3}, {"k", 1e3}, {"K", 1e3}, {"M", 1e6}, {"G", 1e9}, {"T", 1e12}, {"P", 1e15}, {"E", 1e18},
	}
	for _, sf := range suffixes {
		if strings.HasSuffix(q, sf.s) {
			v, err := strconv.ParseFloat(strings.TrimSuffix(q, sf.s), 64)
			if err != nil {
				return 0
			}
			return v * sf.m
		}
	}
	v, err := strconv.ParseFloat(q, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func cond(cs []Condition, t string) *Condition {
	for i := range cs {
		if cs[i].Type == t {
			return &cs[i]
		}
	}
	return nil
}
