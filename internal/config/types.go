// Package config implements the IANN YAML configuration language.
package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is the raw, merged configuration as written in YAML.
type Config struct {
	Include       []string            `yaml:"include"`
	Server        Server              `yaml:"server"`
	Defaults      Defaults            `yaml:"defaults"`
	SSH           SSHGlobal           `yaml:"ssh"`
	Notifications Notifications       `yaml:"notifications"`
	Environments  []*Environment      `yaml:"environments"`
	Commands      map[string]*Command `yaml:"commands"`
	Checks        map[string]*Check   `yaml:"checks"`
	Hosts         []*Host             `yaml:"hosts"`
	HostGroups    []*HostGroup        `yaml:"host_groups"`
	Services      []*Service          `yaml:"services"`
	ServiceGroups []*ServiceGroup     `yaml:"service_groups"`
	Profiles      map[string]*Profile `yaml:"profiles"`
	Kubernetes    []*KubeCluster      `yaml:"kubernetes"`
}

// Source records where an object was defined, for precise error messages.
type Source struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

func (s Source) String() string {
	if s.File == "" {
		return "built-in"
	}
	return fmt.Sprintf("%s:%d", s.File, s.Line)
}

type Server struct {
	Listen     string   `yaml:"listen"`
	DataDir    string   `yaml:"data_dir"`
	BaseURL    string   `yaml:"base_url"`
	TLSCert    string   `yaml:"tls_cert"`
	TLSKey     string   `yaml:"tls_key"`
	Workers    int      `yaml:"workers"`
	SessionTTL Duration `yaml:"session_ttl"`
	Title      string   `yaml:"title"`
}

type Defaults struct {
	Interval      Duration `yaml:"interval"`
	RetryInterval Duration `yaml:"retry_interval"`
	MaxAttempts   int      `yaml:"max_attempts"`
	Timeout       Duration `yaml:"timeout"`
	Environment   string   `yaml:"environment"`
	HostCheck     string   `yaml:"host_check"`
}

type SSHGlobal struct {
	User              string   `yaml:"user"`
	Port              int      `yaml:"port"`
	KeyFile           string   `yaml:"key_file"`
	PasswordEnv       string   `yaml:"password_env"`
	UseAgent          *bool    `yaml:"use_agent"`
	HostKeyPolicy     string   `yaml:"host_key_policy"` // tofu | prompt | strict | insecure
	EnableForAllHosts bool     `yaml:"enable_for_all_hosts"`
	ConnectTimeout    Duration `yaml:"connect_timeout"`
}

type Notifications struct {
	SMTP          SMTP            `yaml:"smtp"`
	DefaultRollup Duration        `yaml:"default_rollup"`
	Subscriptions []*Subscription `yaml:"subscriptions"`
}

type SMTP struct {
	Host               string `yaml:"host"`
	Port               int    `yaml:"port"`
	Username           string `yaml:"username"`
	Password           string `yaml:"password"`
	PasswordEnv        string `yaml:"password_env"`
	From               string `yaml:"from"`
	TLS                string `yaml:"tls"` // starttls | tls | none
	InsecureSkipVerify bool   `yaml:"insecure_skip_verify"`
}

// Subscription routes alerts to email addresses. All non-empty match
// criteria must match (AND); values within one criterion are OR'ed and may
// use shell globs (web*, *-prod).
type Subscription struct {
	Name          string     `yaml:"name" json:"name"`
	To            StringList `yaml:"to" json:"to"`
	Environments  []string   `yaml:"environments" json:"environments,omitempty"`
	Hosts         []string   `yaml:"hosts" json:"hosts,omitempty"`
	HostGroups    []string   `yaml:"host_groups" json:"host_groups,omitempty"`
	Services      []string   `yaml:"services" json:"services,omitempty"`
	ServiceGroups []string   `yaml:"service_groups" json:"service_groups,omitempty"`
	Namespaces    []string   `yaml:"namespaces" json:"namespaces,omitempty"` // Kubernetes namespaces
	States        []string   `yaml:"states" json:"states,omitempty"`         // WARNING CRITICAL UNKNOWN RECOVERY
	Rollup        Duration   `yaml:"rollup" json:"rollup"`
	Src           Source     `yaml:"-" json:"-"`
}

type Environment struct {
	Name        string `yaml:"name" json:"name"`
	Description string `yaml:"description" json:"description,omitempty"`
	Color       string `yaml:"color" json:"color,omitempty"`
	Src         Source `yaml:"-" json:"-"`
}

// Command defines how to run something: either a shell command line
// (Nagios plugin compatible) or one of IANN's built-in checks.
type Command struct {
	Line        string   `yaml:"line"`
	Builtin     string   `yaml:"builtin"`
	RunOn       string   `yaml:"run_on"` // auto | local | remote
	Timeout     Duration `yaml:"timeout"`
	Description string   `yaml:"description"`
	Name        string   `yaml:"-"`
	Src         Source   `yaml:"-"`
}

// Check is a reusable check definition: a command plus arguments and
// scheduling parameters. Services reference checks by name.
type Check struct {
	Command       string   `yaml:"command"`
	Args          Args     `yaml:"args"`
	Interval      Duration `yaml:"interval"`
	RetryInterval Duration `yaml:"retry_interval"`
	MaxAttempts   int      `yaml:"max_attempts"`
	Timeout       Duration `yaml:"timeout"`
	RunOn         string   `yaml:"run_on"`
	Description   string   `yaml:"description"`
	Name          string   `yaml:"-"`
	Src           Source   `yaml:"-"`
}

type Host struct {
	Name        string            `yaml:"name"`
	Address     string            `yaml:"address"`
	Description string            `yaml:"description"`
	Environment string            `yaml:"environment"`
	Groups      []string          `yaml:"groups"`
	Check       string            `yaml:"check"` // check/command name, or "none"
	SSH         *HostSSH          `yaml:"ssh"`
	Profiles    []string          `yaml:"profiles"` // service bundles, e.g. [linux]
	Vars        map[string]string `yaml:"vars"`
	Tags        []string          `yaml:"tags"`
	Notes       string            `yaml:"notes"`
	NotesURL    string            `yaml:"notes_url"`
	Src         Source            `yaml:"-"`
	Kube        string            `yaml:"-"` // set for hosts that represent a Kubernetes cluster
}

type HostSSH struct {
	Enabled     *bool  `yaml:"enabled"`
	User        string `yaml:"user"`
	Port        int    `yaml:"port"`
	KeyFile     string `yaml:"key_file"`
	PasswordEnv string `yaml:"password_env"`
}

type HostGroup struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Members     []string `yaml:"members"`  // host name globs
	Profiles    []string `yaml:"profiles"` // applied to every member
	Src         Source   `yaml:"-"`
}

// Service is something to monitor. It may be bound to hosts / host groups
// or stand alone (e.g. a public website).
type Service struct {
	Name          string            `yaml:"name"`
	Description   string            `yaml:"description"`
	Hosts         []string          `yaml:"hosts"`
	HostGroups    []string          `yaml:"host_groups"`
	Environment   string            `yaml:"environment"`
	Check         string            `yaml:"check"`
	Command       string            `yaml:"command"`
	Args          Args              `yaml:"args"`
	Interval      Duration          `yaml:"interval"`
	RetryInterval Duration          `yaml:"retry_interval"`
	MaxAttempts   int               `yaml:"max_attempts"`
	Timeout       Duration          `yaml:"timeout"`
	RunOn         string            `yaml:"run_on"`
	Groups        []string          `yaml:"groups"`
	Vars          map[string]string `yaml:"vars"`
	Notes         string            `yaml:"notes"`
	NotesURL      string            `yaml:"notes_url"`
	Src           Source            `yaml:"-"`
}

// Profile is a named bundle of services applied to hosts with
// `profiles: [name]` (on the host or on one of its host groups). The
// built-in "linux" profile is defined in profiles.go.
type Profile struct {
	Description string     `yaml:"description"`
	Include     []string   `yaml:"include"` // other profiles to start from
	Exclude     []string   `yaml:"exclude"` // service names to drop (globs)
	Services    []*Service `yaml:"services"`
	Name        string     `yaml:"-"`
	Src         Source     `yaml:"-"`
}

type ServiceGroup struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Members     []string `yaml:"members"` // "host/service" globs or bare service names
	Src         Source   `yaml:"-"`
}

// Duration accepts "30s", "5m", "1h30m" or a bare number of seconds.
type Duration time.Duration

func (d Duration) D() time.Duration { return time.Duration(d) }

func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	s := strings.TrimSpace(n.Value)
	if s == "" || s == "0" {
		*d = 0
		return nil
	}
	if i, err := strconv.Atoi(s); err == nil {
		*d = Duration(time.Duration(i) * time.Second)
		return nil
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return typeErr("line %d: invalid duration %q (use e.g. 30s, 5m, 1h)", n.Line, s)
	}
	*d = Duration(v)
	return nil
}

func (d Duration) MarshalJSON() ([]byte, error) {
	return []byte(strconv.Quote(time.Duration(d).String())), nil
}

func (d *Duration) UnmarshalJSON(b []byte) error {
	s, err := strconv.Unquote(string(b))
	if err != nil {
		s = string(b)
	}
	if s == "" || s == "0" {
		*d = 0
		return nil
	}
	if i, err := strconv.Atoi(s); err == nil {
		*d = Duration(time.Duration(i) * time.Second)
		return nil
	}
	v, err := time.ParseDuration(s)
	*d = Duration(v)
	return err
}

// StringList accepts either a single string or a list of strings.
type StringList []string

func (l *StringList) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Value != "" {
			*l = []string{n.Value}
		}
		return nil
	case yaml.SequenceNode:
		var s []string
		if err := n.Decode(&s); err != nil {
			return err
		}
		*l = s
		return nil
	}
	return typeErr("line %d: expected a string or a list of strings", n.Line)
}

// Args are command arguments: a list ($ARG1$, $ARG2$ ...) or a map of
// named arguments ($URL$, $PORT$ ...), or a single string ($ARG1$).
type Args struct {
	List []string
	Map  map[string]string
}

func (a *Args) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		a.List = []string{n.Value}
		return nil
	case yaml.SequenceNode:
		return n.Decode(&a.List)
	case yaml.MappingNode:
		return n.Decode(&a.Map)
	}
	return typeErr("line %d: args must be a string, list or map", n.Line)
}

func (a Args) Empty() bool { return len(a.List) == 0 && len(a.Map) == 0 }

// Merge returns a copy of a overlaid with b (b wins).
func (a Args) Merge(b Args) Args {
	out := Args{}
	if len(b.List) > 0 {
		out.List = append(out.List, b.List...)
	} else {
		out.List = append(out.List, a.List...)
	}
	if len(a.Map) > 0 || len(b.Map) > 0 {
		out.Map = map[string]string{}
		for k, v := range a.Map {
			out.Map[k] = v
		}
		for k, v := range b.Map {
			out.Map[k] = v
		}
	}
	return out
}

// typeErr returns a *yaml.TypeError so the decoder keeps going and reports
// every problem in the file at once instead of stopping at the first.
func typeErr(format string, a ...any) error {
	return &yaml.TypeError{Errors: []string{fmt.Sprintf(format, a...)}}
}

// KubeCluster adds a Kubernetes cluster. The minimum is one line:
//
//	kubernetes:
//	  - context: prod-eks
//
// IANN then discovers nodes, workloads and services automatically.
type KubeCluster struct {
	Name        string `yaml:"name" json:"name"`
	Context     string `yaml:"context" json:"context,omitempty"`
	Kubeconfig  string `yaml:"kubeconfig" json:"kubeconfig,omitempty"`
	AllContexts bool   `yaml:"all_contexts" json:"all_contexts,omitempty"`
	InCluster   bool   `yaml:"in_cluster" json:"in_cluster,omitempty"`
	// Direct credentials (alternative to a kubeconfig).
	Server    string `yaml:"server" json:"server,omitempty"`
	TokenEnv  string `yaml:"token_env" json:"token_env,omitempty"`
	TokenFile string `yaml:"token_file" json:"token_file,omitempty"`
	CAFile    string `yaml:"ca_file" json:"ca_file,omitempty"`
	Insecure  bool   `yaml:"insecure" json:"insecure,omitempty"`

	Environment           string            `yaml:"environment" json:"environment,omitempty"`
	NamespaceEnvironments map[string]string `yaml:"namespace_environments" json:"namespace_environments,omitempty"`
	Description           string            `yaml:"description" json:"description,omitempty"`
	Groups                []string          `yaml:"groups" json:"groups,omitempty"`
	Interval              Duration          `yaml:"interval" json:"interval,omitempty"`
	MaxAttempts           int               `yaml:"max_attempts" json:"max_attempts,omitempty"`
	Namespaces            []string          `yaml:"namespaces" json:"namespaces,omitempty"`
	ExcludeNamespaces     []string          `yaml:"exclude_namespaces" json:"exclude_namespaces,omitempty"`
	Workloads             *bool             `yaml:"workloads" json:"workloads,omitempty"`
	NodeChecks            *bool             `yaml:"node_checks" json:"node_checks,omitempty"`
	ServiceChecks         *bool             `yaml:"service_checks" json:"service_checks,omitempty"`
	Thresholds            KubeThresholds    `yaml:"thresholds" json:"thresholds,omitempty"`
	NotesURL              string            `yaml:"notes_url" json:"notes_url,omitempty"`
	// Simulate generates a realistic fake cluster (demo and testing).
	Simulate bool `yaml:"simulate" json:"simulate,omitempty"`

	Src     Source `yaml:"-" json:"-"`
	Managed bool   `yaml:"-" json:"managed,omitempty"` // added through the UI / CLI
}

// KubeThresholds tune when Kubernetes problems become WARNING / CRITICAL.
type KubeThresholds struct {
	RestartsWarn  int      `yaml:"restarts_warn" json:"restarts_warn,omitempty"`
	RestartWindow Duration `yaml:"restart_window" json:"restart_window,omitempty"`
	PendingAfter  Duration `yaml:"pending_after" json:"pending_after,omitempty"`
	CapacityWarn  float64  `yaml:"capacity_warn" json:"capacity_warn,omitempty"`
	CapacityCrit  float64  `yaml:"capacity_crit" json:"capacity_crit,omitempty"`
	NodeUsageWarn float64  `yaml:"node_usage_warn" json:"node_usage_warn,omitempty"`
	NodeUsageCrit float64  `yaml:"node_usage_crit" json:"node_usage_crit,omitempty"`
	CertWarnDays  int      `yaml:"cert_warn_days" json:"cert_warn_days,omitempty"`
}

// Enabled returns the value of an optional boolean, defaulting to true.
func Enabled(b *bool) bool { return b == nil || *b }
