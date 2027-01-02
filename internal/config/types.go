// Package config implements the IANN YAML configuration language.
package config

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is the raw, merged configuration as written in YAML.
type Config struct {
	Version       int                 `yaml:"version"` // configuration format, main file only (0 means 1)
	Include       []string            `yaml:"include"`
	Server        Server              `yaml:"server"`
	Auth          Auth                `yaml:"auth"`
	Defaults      Defaults            `yaml:"defaults"`
	SSH           SSHGlobal           `yaml:"ssh"`
	Docker        DockerGlobal        `yaml:"docker"`
	Kubectl       KubectlGlobal       `yaml:"kubectl"`
	WinRM         WinRMGlobal         `yaml:"winrm"`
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
	Downtimes     []*Downtime         `yaml:"downtimes"`
	TimePeriods   []*TimePeriod       `yaml:"time_periods"`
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
	Listen      string `yaml:"listen"`
	DataDir     string `yaml:"data_dir"`
	BaseURL     string `yaml:"base_url"`
	TLSCertFile string `yaml:"tls_cert_file"`
	TLSKeyFile  string `yaml:"tls_key_file"`
	TLSCert     string `yaml:"tls_cert"` // deprecated: tls_cert_file
	TLSKey      string `yaml:"tls_key"`  // deprecated: tls_key_file
	Workers     int    `yaml:"workers"`
	// TrustedProxies are the reverse proxies (CIDRs or addresses) whose
	// X-Forwarded-For header gives the client's address.
	TrustedProxies []string       `yaml:"trusted_proxies"`
	TrustedNets    []netip.Prefix `yaml:"-" json:"-"`
	SessionTTL     Duration       `yaml:"session_ttl"`
	Title          string         `yaml:"title"`
	Theme          string         `yaml:"theme"`     // default UI theme: system (default) or a theme ID
	ThemeCSS       string         `yaml:"theme_css"` // extra stylesheet with custom themes (relative to the file)
	// SelfCheck adds the iann-health service (default true).
	SelfCheck *bool `yaml:"self_check"`
	// Heartbeat pings a dead man's switch while IANN is healthy.
	Heartbeat *Heartbeat `yaml:"heartbeat"`
	// HistoryRetention is how long data/history keeps events (default 400d).
	HistoryRetention Duration `yaml:"history_retention"`
	// Metrics is GET /metrics, in the Prometheus text format.
	Metrics Metrics `yaml:"metrics"`
	Src     Source  `yaml:"-"`
}

// Metrics configures GET /metrics.
type Metrics struct {
	Enabled *bool `yaml:"enabled"` // default true
	Public  bool  `yaml:"public"`  // no token needed (every environment is shown)
}

// On reports whether /metrics is served.
func (m Metrics) On() bool { return m.Enabled == nil || *m.Enabled }

// Heartbeat is an outbound ping to a dead man's switch (healthchecks.io,
// Cronitor, a PagerDuty or Opsgenie heartbeat): it is sent every Every
// while IANN is healthy, so the service alerts when IANN stops or hangs.
type Heartbeat struct {
	URL    string   `yaml:"url"`
	URLEnv string   `yaml:"url_env"` // environment variable holding the URL (it often contains a secret)
	Every  Duration `yaml:"every"`   // default 1m
}

type Defaults struct {
	Interval      Duration `yaml:"interval"`
	RetryInterval Duration `yaml:"retry_interval"`
	MaxAttempts   int      `yaml:"max_attempts"`
	Timeout       Duration `yaml:"timeout"`
	Environment   string   `yaml:"environment"`
	HostCheck     string   `yaml:"host_check"`
	Connection    string   `yaml:"connection"` // for hosts that name none: ssh, docker, kubectl, winrm or local (default)
	// Flap detection: a check whose recent results keep changing state is
	// "flapping" and its alerts pause until it settles.
	FlapDetection     *bool   `yaml:"flap_detection"`      // default true
	FlapThresholdHigh float64 `yaml:"flap_threshold_high"` // % of state changes that starts flapping; default 20
	FlapThresholdLow  float64 `yaml:"flap_threshold_low"`  // % below which it stops; default 5
}

type SSHGlobal struct {
	User              string   `yaml:"user"`
	Port              int      `yaml:"port"`
	KeyFile           string   `yaml:"key_file"`
	PasswordEnv       string   `yaml:"password_env"`
	UseAgent          *bool    `yaml:"use_agent"`
	HostKeyPolicy     string   `yaml:"host_key_policy"`      // tofu | prompt | strict | insecure
	EnableForAllHosts bool     `yaml:"enable_for_all_hosts"` // deprecated: defaults.connection: ssh
	ConnectTimeout    Duration `yaml:"connect_timeout"`
}

// Connections: how IANN reaches a host to run its checks. A host picks one
// with `connection:` (or by having that type's block); these are the global
// defaults of each type, which a host's block overrides.

// ConnectionTypes are the values of `connection:`.
var ConnectionTypes = []string{"ssh", "docker", "kubectl", "winrm", "local"}

type DockerGlobal struct {
	Socket string `yaml:"socket"` // Docker Engine API: unix:///var/run/docker.sock (default, or $DOCKER_HOST) or tcp://host:2375
}

type KubectlGlobal struct {
	Binary     string `yaml:"binary"`     // default: kubectl (from $PATH)
	Kubeconfig string `yaml:"kubeconfig"` // default: kubectl's own ($KUBECONFIG, ~/.kube/config)
	Context    string `yaml:"context"`
	Namespace  string `yaml:"namespace"` // default: default
}

type WinRMGlobal struct {
	User           string   `yaml:"user"`
	PasswordEnv    string   `yaml:"password_env"`
	Port           int      `yaml:"port"`     // default: 5985, or 5986 with https
	HTTPS          bool     `yaml:"https"`    // default: false (HTTP, messages encrypted by NTLM)
	Insecure       bool     `yaml:"insecure"` // https: don't verify the certificate
	CAFile         string   `yaml:"ca_file"`
	Auth           string   `yaml:"auth"` // ntlm (default) | basic
	ConnectTimeout Duration `yaml:"connect_timeout"`
}

type Notifications struct {
	SMTP          SMTP     `yaml:"smtp"`
	DefaultRollup Duration `yaml:"default_rollup"`
	// DefaultRenotify repeats HARD problems on subscriptions that don't set
	// renotify; 0 (the default) never repeats.
	DefaultRenotify Duration        `yaml:"default_renotify"`
	Webhooks        []*Webhook      `yaml:"webhooks"`
	Subscriptions   []*Subscription `yaml:"subscriptions"`
}

// WebhookTypes are the payload formats IANN can send.
var WebhookTypes = []string{"slack", "teams", "discord", "google_chat", "mattermost", "generic"}

// Webhook is an HTTP endpoint that receives alerts: a chat channel (Slack,
// Teams, Discord, Google Chat, Mattermost) or any service that accepts JSON.
// Subscriptions send to it with `webhooks: [NAME]`.
type Webhook struct {
	Name        string            `yaml:"name" json:"name"`
	Type        string            `yaml:"type" json:"type"`                 // see WebhookTypes; default generic
	URL         string            `yaml:"url" json:"-"`                     // often contains a secret: never shown or logged
	URLEnv      string            `yaml:"url_env" json:"url_env,omitempty"` // read the URL from this environment variable
	Method      string            `yaml:"method" json:"method,omitempty"`   // generic: POST (default) or PUT
	Headers     map[string]string `yaml:"headers" json:"-"`                 // values may use ${ENV_VAR}
	Body        string            `yaml:"body" json:"body,omitempty"`       // generic: Go template for the request body
	ContentType string            `yaml:"content_type" json:"content_type,omitempty"`
	Timeout     Duration          `yaml:"timeout" json:"timeout"`
	Src         Source            `yaml:"-" json:"-"`
}

type SMTP struct {
	Host               string `yaml:"host"`
	Port               int    `yaml:"port"`
	User               string `yaml:"user"`
	PasswordEnv        string `yaml:"password_env"`
	From               string `yaml:"from"`
	TLS                string `yaml:"tls"` // starttls | tls | none
	Insecure           bool   `yaml:"insecure"`
	Username           string `yaml:"username"`             // deprecated: user
	Password           string `yaml:"password"`             // deprecated: password_env
	InsecureSkipVerify bool   `yaml:"insecure_skip_verify"` // deprecated: insecure
}

// Subscription routes alerts to email addresses and webhooks. All non-empty match
// criteria must match (AND); values within one criterion are OR'ed and may
// use shell globs (web*, *-prod).
type Subscription struct {
	Name          string        `yaml:"name" json:"name"`
	To            StringList    `yaml:"to" json:"to"`
	Environments  []string      `yaml:"environments" json:"environments,omitempty"`
	Hosts         []string      `yaml:"hosts" json:"hosts,omitempty"`
	HostGroups    []string      `yaml:"host_groups" json:"host_groups,omitempty"`
	Services      []string      `yaml:"services" json:"services,omitempty"`
	ServiceGroups []string      `yaml:"service_groups" json:"service_groups,omitempty"`
	Namespaces    []string      `yaml:"namespaces" json:"namespaces,omitempty"` // Kubernetes namespaces
	States        []string      `yaml:"states" json:"states,omitempty"`         // WARNING CRITICAL UNKNOWN RECOVERY
	Rollup        Duration      `yaml:"rollup" json:"rollup"`
	Renotify      Duration      `yaml:"renotify" json:"renotify"`           // repeat a HARD problem this often until it is acked, recovers or is silenced; 0: never
	Period        string        `yaml:"period" json:"period,omitempty"`     // a time period: send only inside it
	CatchUp       bool          `yaml:"catch_up" json:"catch_up,omitempty"` // when the period opens, send the problems still open
	Escalate      []*Escalation `yaml:"escalate" json:"escalate,omitempty"` // more recipients the longer a problem stays unacknowledged; config only
	Webhooks      []string      `yaml:"webhooks" json:"webhooks,omitempty"` // names of notifications.webhooks; config only
	RollupSet     bool          `yaml:"-" json:"-"`                         // rollup was given (0s means immediate, not the default)
	RenotifySet   bool          `yaml:"-" json:"-"`                         // renotify was given (0s means never, not the default)
	Src           Source        `yaml:"-" json:"-"`
}

// Escalation is a tier of a subscription: once a problem has been notified
// for After and is still unacknowledged, it is also sent to To and Webhooks.
type Escalation struct {
	After    Duration   `yaml:"after" json:"after"`
	To       StringList `yaml:"to" json:"to,omitempty"`
	Webhooks []string   `yaml:"webhooks" json:"webhooks,omitempty"`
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
	FlapDetection *bool    `yaml:"flap_detection"` // default: defaults.flap_detection
	Name          string   `yaml:"-"`
	Src           Source   `yaml:"-"`
}

type Host struct {
	Name        string            `yaml:"name"`
	Address     string            `yaml:"address"`
	Description string            `yaml:"description"`
	Environment string            `yaml:"environment"`
	Groups      []string          `yaml:"groups"`
	Parents     []string          `yaml:"parents"`    // hosts this one is reached through (router, switch, hypervisor)
	Check       string            `yaml:"check"`      // check/command name, or "none"
	Connection  string            `yaml:"connection"` // ssh, docker, kubectl, winrm or local
	SSH         *HostSSH          `yaml:"ssh"`
	Docker      *HostDocker       `yaml:"docker"`
	Kubectl     *HostKubectl      `yaml:"kubectl"`
	WinRM       *HostWinRM        `yaml:"winrm"`
	Profiles    []string          `yaml:"profiles"` // service bundles, e.g. [linux]
	Vars        map[string]string `yaml:"vars"`
	Tags        []string          `yaml:"tags"`
	Notes       string            `yaml:"notes"`
	NotesURL    string            `yaml:"notes_url"`
	Src         Source            `yaml:"-"`
	Kube        string            `yaml:"-"` // set for hosts that represent a Kubernetes cluster
	connSet     bool              // connection: was given explicitly
}

type HostSSH struct {
	Enabled     *bool  `yaml:"enabled"`
	User        string `yaml:"user"`
	Port        int    `yaml:"port"`
	KeyFile     string `yaml:"key_file"`
	PasswordEnv string `yaml:"password_env"`
	Via         string `yaml:"via"` // jump host: an ssh host's name, or [user@]address[:port]
}

type HostDocker struct {
	Container string `yaml:"container"` // default: the host's address
	User      string `yaml:"user"`      // user in the container (docker exec --user)
	Socket    string `yaml:"socket"`    // with via: the socket on the via host
	Via       string `yaml:"via"`       // reach the Docker API through this SSH host
}

type HostKubectl struct {
	Pod        string `yaml:"pod"` // default: the host's address
	Namespace  string `yaml:"namespace"`
	Container  string `yaml:"container"`
	Cluster    string `yaml:"cluster"` // a kubernetes[] entry: use its kubeconfig and context
	Context    string `yaml:"context"`
	Kubeconfig string `yaml:"kubeconfig"`
	Via        string `yaml:"via"` // reach the API server through this SSH host
}

type HostWinRM struct {
	User        string `yaml:"user"`
	PasswordEnv string `yaml:"password_env"`
	Port        int    `yaml:"port"`
	HTTPS       *bool  `yaml:"https"`
	Insecure    *bool  `yaml:"insecure"`
	Auth        string `yaml:"auth"`
}

type HostGroup struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Members     []string `yaml:"members"`  // host name globs
	Profiles    []string `yaml:"profiles"` // applied to every member
	Parents     []string `yaml:"parents"`  // parents of every member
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
	DependsOn     []string          `yaml:"depends_on"` // "service" (same host), "host/service" or a host
	FlapDetection *bool             `yaml:"flap_detection"`
	Vars          map[string]string `yaml:"vars"`
	Notes         string            `yaml:"notes"`
	NotesURL      string            `yaml:"notes_url"`
	// Passive: IANN runs nothing; results are submitted (POST
	// /api/v1/results, iann submit). Freshness: with no result for this
	// long, the service goes CRITICAL.
	Passive   bool     `yaml:"passive"`
	Freshness Duration `yaml:"freshness"`
	Src       Source   `yaml:"-"`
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
	// Extend adds members to a service group of the same name declared
	// elsewhere, instead of declaring a new one (an error for duplicates).
	// The host wizard uses it in data/hosts.yaml.
	Extend bool   `yaml:"extend"`
	Src    Source `yaml:"-"`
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
	if days, ok := strings.CutSuffix(s, "d"); ok {
		if i, err := strconv.Atoi(days); err == nil && i >= 0 {
			*d = Duration(time.Duration(i) * 24 * time.Hour)
			return nil
		}
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return typeErr("line %d: invalid duration %q (use e.g. 30s, 5m, 1h, 7d)", n.Line, s)
	}
	*d = Duration(v)
	return nil
}

// MarshalYAML writes the duration as IANN reads it: 30s, 5m, 1h30m.
func (d Duration) MarshalYAML() (any, error) { return FormatDuration(time.Duration(d)), nil }

// FormatDuration is time.Duration.String without the trailing zero units
// ("5m", not "5m0s"); zero is "0s".
func FormatDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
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

// MarshalYAML writes args back in the form they were given.
func (a Args) MarshalYAML() (any, error) {
	if a.Map != nil {
		return a.Map, nil
	}
	if a.List != nil {
		return a.List, nil
	}
	return nil, nil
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
