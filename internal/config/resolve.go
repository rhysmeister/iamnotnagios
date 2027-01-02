package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/iann/iann/internal/themes"
)

// Builtins are the checks implemented inside IANN. Network builtins always
// run from the IANN server; host builtins (disk, load, memory, procs, cpu,
// ...) run a tiny POSIX command locally or over SSH and evaluate the result
// in IANN, so no plugins need to be installed on monitored hosts.
var Builtins = map[string]string{
	"ping":       "ICMP ping (args: host, count, warn_rta, crit_rta, warn_loss, crit_loss)",
	"tcp":        "TCP connect (args: host, port, warn_ms, crit_ms, send, expect)",
	"http":       "HTTP(S) request (args: url, method, body, expect_status, contains, warn_ms, crit_ms, insecure, follow_redirects, cert_warn_days, cert_crit_days, headers)",
	"tls":        "TLS certificate expiry (args: host, port, warn_days, crit_days, server_name)",
	"dns":        "DNS resolution (args: name, server, expect, type)",
	"ssh":        "SSH login test using IANN's credentials (alias of connection)",
	"connection": "Logs in through the host's connection (ssh, docker, kubectl or winrm) and runs a trivial command",
	"dummy":      "Fixed or random result for testing (args: state, output, delay, problem_pct)",
	"disk":       "Disk space via df (args: path ('all' = every local filesystem), exclude, warn, crit) - percent used",
	"inodes":     "Inode usage via df -i (args: path ('all' = every local filesystem), exclude, warn, crit) - percent used",
	"load":       "Load average (args: warn, crit as 'l1,l5,l15', per_cpu: true)",
	"memory":     "Memory usage from /proc/meminfo (args: warn, crit) - percent used",
	"procs":      "Named process running (args: name, min, max); without name: totals, zombies, blocked, PID usage",
	"cpu":        "Linux CPU busy/iowait/steal % (args: warn, crit, iowait_warn, iowait_crit, steal_warn, steal_crit, sample)",
	"swap":       "Linux swap used % and swap in/out rate (args: warn, crit, rate_warn, rate_crit, sample)",
	"diskio":     "Linux per-disk utilisation and latency (args: warn, crit, await_warn, await_crit, devices, sample)",
	"uptime":     "Time since boot (args: warn_below, crit_below, warn_above)",
	"clock":      "Clock offset from the IANN server (args: warn, crit in seconds)",
	"systemd":    "Failed systemd units (args: warn, crit, ignore)",
	// Windows, over a winrm connection (PowerShell)
	"win_cpu":     "Windows CPU busy % (args: warn, crit, sample)",
	"win_memory":  "Windows memory used % (args: warn, crit)",
	"win_disk":    "Windows disk space used % per fixed drive (args: drive ('all' = every fixed drive), exclude, warn, crit)",
	"win_uptime":  "Windows time since boot (args: warn_below, crit_below, warn_above)",
	"win_service": "Windows services running (args: name (globs, comma-separated); without name: every automatic service that is stopped, ignore)",
}

// WindowsBuiltins run PowerShell on a Windows host (connection: winrm).
var WindowsBuiltins = map[string]bool{"win_cpu": true, "win_memory": true, "win_disk": true, "win_uptime": true, "win_service": true}

// LocalOS is the OS family of the IANN server, where local checks run.
var LocalOS = func() string {
	if runtime.GOOS == "windows" {
		return "windows"
	}
	return "linux"
}()

// builtinFitsOS reports whether a builtin can run where the object runs:
// Linux builtins need a POSIX shell, Windows builtins PowerShell.
func (r *resolver) builtinFitsOS(o *Object, conn *ConnTarget, obj string) bool {
	b := o.Command.Builtin
	if b == "" || NetworkBuiltins[b] {
		return true
	}
	where, on := LocalOS, "the IANN server"
	if o.RunOn == "remote" && conn != nil {
		where, on = conn.OS(), "host "+conn.Host+" ("+conn.Type+")"
	}
	want := "linux"
	if WindowsBuiltins[b] {
		want = "windows"
	}
	if where == want {
		return true
	}
	hint := "use the win_* builtins (win_cpu, win_memory, win_disk, win_uptime, win_service) or the windows profile on Windows hosts"
	if want == "windows" {
		hint = "win_* builtins need a Windows host with connection: winrm"
	}
	r.errf(o.Src, obj, hint, "builtin '%s' is for %s, but the check runs on %s, which is %s", b, titleOS(want), on, titleOS(where))
	return false
}

func titleOS(s string) string {
	if s == "windows" {
		return "Windows"
	}
	return "Linux"
}

// NetworkBuiltins never execute on a remote host.
var NetworkBuiltins = map[string]bool{"ping": true, "tcp": true, "http": true, "tls": true, "dns": true, "ssh": true, "connection": true, "dummy": true}

const DefaultHostCheck = "host-alive"

// Model is the validated, flattened configuration used at runtime.
type Model struct {
	Cfg           *Config
	Files         []string
	Envs          []*Environment
	EnvByName     map[string]*Environment
	Hosts         map[string]*Host
	HostOrder     []string
	HostGroups    map[string]*Group
	ServiceGroups map[string]*Group
	Objects       []*Object
	ObjByKey      map[string]*Object
	HostSSH       map[string]*SSHTarget  // hosts whose connection is ssh
	HostConn      map[string]*ConnTarget // hosts with a connection (not local)
	Kube          map[string]*KubeCluster
	KubeOrder     []string
	Downtimes     []*Downtime
	TimePeriods   map[string]*TimePeriod
	Parents       map[string][]string // host → the hosts it is reached through
	Children      map[string][]string // host → hosts that have it as a parent
	Dependents    map[string][]string // object key → keys of services that depend on it
	Problems      Problems
}

// Group is a resolved host group or service group.
type Group struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Members     []string `json:"members"` // host names or object keys
	Src         Source   `json:"src"`
}

// SSHTarget is the effective SSH configuration for a host.
type SSHTarget struct {
	Host        string `json:"host"`
	Address     string `json:"address"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	KeyFile     string `json:"key_file,omitempty"`
	PasswordEnv string `json:"-"`
	UseAgent    bool   `json:"-"`
}

func (t *SSHTarget) HostPort() string {
	return fmt.Sprintf("%s:%d", t.Address, t.Port)
}

// Object is a schedulable check: a host check or a service instance.
type Object struct {
	Key           string        `json:"key"`
	Kind          string        `json:"kind"` // host | service
	Name          string        `json:"name"`
	Host          string        `json:"host,omitempty"`
	Environment   string        `json:"environment"`
	Groups        []string      `json:"groups,omitempty"`
	Description   string        `json:"description,omitempty"`
	Notes         string        `json:"notes,omitempty"`
	NotesURL      string        `json:"notes_url,omitempty"`
	CheckName     string        `json:"check"`
	CommandName   string        `json:"command"`
	Command       *Command      `json:"-"`
	Args          Args          `json:"-"`
	Interval      time.Duration `json:"interval"`
	RetryInterval time.Duration `json:"retry_interval"`
	Timeout       time.Duration `json:"timeout"`
	MaxAttempts   int           `json:"max_attempts"`
	RunOn         string        `json:"run_on"`              // local | remote
	Passive       bool          `json:"passive,omitempty"`   // results are submitted by a collector (Kubernetes)
	Internal      string        `json:"internal,omitempty"`  // "self": the built-in iann-health service
	Freshness     time.Duration `json:"freshness,omitempty"` // passive: no result for this long is CRITICAL
	Cluster       string        `json:"cluster,omitempty"`
	K8sKind       string        `json:"k8s_kind,omitempty"`
	Namespace     string        `json:"namespace,omitempty"`
	Profile       string        `json:"profile,omitempty"`    // created by this host profile
	DependsOn     []string      `json:"depends_on,omitempty"` // keys of the objects this one depends on (resolved)
	FlapDetection bool          `json:"flap_detection"`
	FlapHigh      float64       `json:"flap_high"` // % of state changes that starts flapping
	FlapLow       float64       `json:"flap_low"`  // % below which flapping stops
	dependsRaw    []string
	Macros        map[string]string `json:"-"`
	Src           Source            `json:"src"`
}

var defaultEnvColors = map[string]string{
	"prod": "#f43f5e", "production": "#f43f5e", "staging": "#f59e0b", "stage": "#f59e0b",
	"test": "#06b6d4", "qa": "#06b6d4", "uat": "#8b5cf6", "dev": "#22c55e", "development": "#22c55e", "default": "#64748b",
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@:-]*$`)

// Resolve validates a loaded Config and flattens it into a Model.
func Resolve(cfg *Config, files []string) *Model {
	m := &Model{Cfg: cfg, Files: files, EnvByName: map[string]*Environment{}, Hosts: map[string]*Host{},
		HostGroups: map[string]*Group{}, ServiceGroups: map[string]*Group{}, ObjByKey: map[string]*Object{}, HostSSH: map[string]*SSHTarget{}, HostConn: map[string]*ConnTarget{}, Kube: map[string]*KubeCluster{}}
	r := &resolver{m: m, cfg: cfg}
	r.applyDefaults()
	r.environments()
	r.commands()
	r.checks()
	r.hosts()
	r.kubernetes()
	r.selfCheck()
	r.hostGroups()
	r.services()
	r.applyProfiles()
	r.serviceGroups()
	r.dependencies()
	r.downtimes()
	r.timePeriods()
	r.webhooks()
	r.subscriptions()
	r.auth()
	sort.SliceStable(m.Problems, func(i, j int) bool {
		if m.Problems[i].Severity != m.Problems[j].Severity {
			return m.Problems[i].Severity == "error"
		}
		return false
	})
	return m
}

type resolver struct {
	m   *Model
	cfg *Config
}

func (r *resolver) errf(src Source, obj, hint, format string, a ...any) {
	r.m.Problems = append(r.m.Problems, Problem{Severity: "error", File: src.File, Line: src.Line, Object: obj, Message: fmt.Sprintf(format, a...), Hint: hint})
}

func (r *resolver) warnf(src Source, obj, hint, format string, a ...any) {
	r.m.Problems = append(r.m.Problems, Problem{Severity: "warning", File: src.File, Line: src.Line, Object: obj, Message: fmt.Sprintf(format, a...), Hint: hint})
}

func (r *resolver) applyDefaults() {
	d := &r.cfg.Defaults
	if d.Interval == 0 {
		d.Interval = Duration(time.Minute)
	}
	if d.RetryInterval == 0 {
		d.RetryInterval = Duration(15 * time.Second)
	}
	if d.MaxAttempts == 0 {
		d.MaxAttempts = 3
	}
	if d.Timeout == 0 {
		d.Timeout = Duration(30 * time.Second)
	}
	if d.Environment == "" {
		d.Environment = "default"
	}
	if d.HostCheck == "" {
		d.HostCheck = DefaultHostCheck
	}
	if d.FlapThresholdHigh == 0 {
		d.FlapThresholdHigh = 20
	}
	if d.FlapThresholdLow == 0 {
		d.FlapThresholdLow = 5
	}
	if d.FlapThresholdLow < 0 || d.FlapThresholdHigh > 100 || d.FlapThresholdLow >= d.FlapThresholdHigh {
		r.errf(Source{}, "defaults", "use 0 < flap_threshold_low < flap_threshold_high <= 100 (e.g. 5 and 20)", "invalid flap thresholds: low %g, high %g", d.FlapThresholdLow, d.FlapThresholdHigh)
		d.FlapThresholdHigh, d.FlapThresholdLow = 20, 5
	}
	r.resolveRenamed()
	s := &r.cfg.Server
	if s.Listen == "" {
		s.Listen = ":8080"
	}
	if s.DataDir == "" {
		s.DataDir = "./data"
	}
	if s.Workers <= 0 {
		s.Workers = 32
	}
	s.TrustedNets = nil
	for _, p := range s.TrustedProxies {
		n, err := ParseNet(p)
		if err != nil {
			r.errf(s.Src, "server.trusted_proxies", "use a CIDR (10.0.0.0/8) or an address (10.0.0.5)", "invalid trusted proxy %q", p)
			continue
		}
		s.TrustedNets = append(s.TrustedNets, n)
	}
	if s.SessionTTL == 0 {
		s.SessionTTL = Duration(12 * time.Hour)
	}
	if s.Title == "" {
		s.Title = "IANN"
	}
	r.theme()
	g := &r.cfg.SSH
	if g.Port == 0 {
		g.Port = 22
	}
	if g.HostKeyPolicy == "" {
		g.HostKeyPolicy = "tofu"
	}
	switch g.HostKeyPolicy {
	case "tofu", "prompt", "strict", "insecure":
	default:
		r.errf(Source{}, "ssh", "use tofu (trust first key, prompt on change), prompt (always ask), strict (known keys only) or insecure",
			"invalid host_key_policy %q", g.HostKeyPolicy)
		g.HostKeyPolicy = "tofu"
	}
	if g.ConnectTimeout == 0 {
		g.ConnectTimeout = Duration(10 * time.Second)
	}
	r.connectionDefaults()
	if r.cfg.Commands == nil {
		r.cfg.Commands = map[string]*Command{}
	}
	if r.cfg.Checks == nil {
		r.cfg.Checks = map[string]*Check{}
	}
	r.addBuiltinProfiles()
}

// theme checks server.theme and server.theme_css.
func (r *resolver) theme() {
	s := &r.cfg.Server
	var custom []themes.Theme
	if s.ThemeCSS != "" {
		b, err := os.ReadFile(s.ThemeCSS)
		if err != nil {
			r.errf(s.Src, "server", "theme_css is relative to the file that contains the server section",
				"cannot read theme_css: %v", err)
		} else if custom = themes.Parse(b); len(custom) == 0 {
			r.warnf(s.Src, "server", `define a theme with a block like [data-theme="acme"] { --theme-label: "Acme"; color-scheme: light; --accent: #e11d48; … }`,
				"theme_css %s defines no themes", s.ThemeCSS)
		} else {
			builtin := map[string]bool{}
			for _, t := range themes.Builtin() {
				builtin[t.ID] = true
			}
			for _, t := range custom {
				// A block with a built-in ID only adjusts that theme; a new theme must set every base colour.
				if m := themes.Missing(b, t.ID); !builtin[t.ID] && len(m) > 0 {
					r.warnf(s.Src, "server", "copy a complete theme from /themes.css and change it (see Documentation → Themes)",
						"theme %q in %s does not set %s", t.ID, s.ThemeCSS, strings.Join(m, " "))
				}
			}
		}
	}
	if s.Theme == "" {
		s.Theme = themes.System
	}
	if s.Theme == themes.System {
		return
	}
	ids := []string{themes.System}
	for _, t := range themes.Merge(custom) {
		if t.ID == s.Theme {
			return
		}
		ids = append(ids, t.ID)
	}
	hint := r.suggest(s.Theme, ids)
	if hint == "" {
		hint = "available: " + strings.Join(ids, ", ")
	}
	r.errf(s.Src, "server", hint, "unknown theme %q", s.Theme)
	s.Theme = themes.System
}

func (r *resolver) environments() {
	for _, e := range r.cfg.Environments {
		if e == nil {
			continue
		}
		if e.Name == "" {
			r.errf(e.Src, "environment", "", "environment needs a name")
			continue
		}
		if _, dup := r.m.EnvByName[e.Name]; dup {
			r.errf(e.Src, "environment "+e.Name, "", "duplicate environment %q", e.Name)
			continue
		}
		if e.Color == "" {
			e.Color = defaultEnvColors[strings.ToLower(e.Name)]
		}
		r.m.EnvByName[e.Name] = e
		r.m.Envs = append(r.m.Envs, e)
	}
}

// env returns the environment, auto-creating undeclared ones.
func (r *resolver) env(name string) string {
	if name == "" {
		name = r.cfg.Defaults.Environment
	}
	if _, ok := r.m.EnvByName[name]; !ok {
		c := defaultEnvColors[strings.ToLower(name)]
		if c == "" {
			c = "#64748b"
		}
		e := &Environment{Name: name, Color: c}
		r.m.EnvByName[name] = e
		r.m.Envs = append(r.m.Envs, e)
	}
	return name
}

func (r *resolver) commands() {
	for name, c := range r.cfg.Commands {
		c.Name = name
		obj := "command " + name
		if c.Line == "" && c.Builtin == "" {
			r.errf(c.Src, obj, "set 'line: /path/to/plugin -H $HOSTADDRESS$' or 'builtin: http'", "command needs 'line' or 'builtin'")
		}
		if c.Line != "" && c.Builtin != "" {
			r.errf(c.Src, obj, "", "command cannot have both 'line' and 'builtin'")
		}
		if c.Builtin != "" {
			if _, ok := Builtins[c.Builtin]; !ok {
				r.errf(c.Src, obj, "available builtins: "+strings.Join(builtinNames(), ", "), "unknown builtin %q", c.Builtin)
			}
		}
		if !validRunOn(c.RunOn) {
			r.errf(c.Src, obj, "use auto, local or remote", "invalid run_on %q", c.RunOn)
		}
	}
	// Implicit commands for every builtin, so services can say "command: http".
	for b := range Builtins {
		if _, ok := r.cfg.Commands[b]; !ok {
			r.cfg.Commands[b] = &Command{Name: b, Builtin: b, Description: Builtins[b]}
		}
	}
	if _, ok := r.cfg.Commands[DefaultHostCheck]; !ok {
		r.cfg.Commands[DefaultHostCheck] = &Command{Name: DefaultHostCheck, Builtin: "ping", Description: "Host reachability (ping)"}
	}
}

func builtinNames() []string {
	var n []string
	for b := range Builtins {
		n = append(n, b)
	}
	sort.Strings(n)
	return n
}

func validRunOn(s string) bool { return s == "" || s == "auto" || s == "local" || s == "remote" }

func (r *resolver) checks() {
	for name, c := range r.cfg.Checks {
		c.Name = name
		if c.Command == "" {
			r.errf(c.Src, "check "+name, "add 'command: <name>'", "check has no command")
			continue
		}
		if _, ok := r.cfg.Commands[c.Command]; !ok {
			r.errf(c.Src, "check "+name, r.suggest(c.Command, r.commandNames()), "check references unknown command %q", c.Command)
		}
		if !validRunOn(c.RunOn) {
			r.errf(c.Src, "check "+name, "use auto, local or remote", "invalid run_on %q", c.RunOn)
		}
	}
}

func (r *resolver) commandNames() []string {
	var n []string
	for k := range r.cfg.Commands {
		n = append(n, k)
	}
	return n
}

func (r *resolver) checkOrCommandNames() []string {
	n := r.commandNames()
	for k := range r.cfg.Checks {
		n = append(n, k)
	}
	return n
}

func (r *resolver) suggest(bad string, options []string) string {
	best, bestD := "", 4
	for _, o := range options {
		if d := levenshtein(strings.ToLower(bad), strings.ToLower(o)); d < bestD {
			best, bestD = o, d
		}
	}
	if best != "" {
		return fmt.Sprintf("did you mean %q?", best)
	}
	return ""
}

func (r *resolver) hosts() {
	for _, h := range r.cfg.Hosts {
		if h == nil {
			continue
		}
		if h.Name == "" {
			r.errf(h.Src, "host", "", "host needs a name")
			continue
		}
		obj := "host " + h.Name
		if !nameRe.MatchString(h.Name) {
			r.errf(h.Src, obj, "use letters, digits, '.', '-', '_' (no spaces or '/')", "invalid host name %q", h.Name)
			continue
		}
		if prev, dup := r.m.Hosts[h.Name]; dup {
			r.errf(h.Src, obj, "", "duplicate host %q (first defined at %s)", h.Name, prev.Src)
			continue
		}
		if h.Address == "" {
			h.Address = h.Name
		}
		h.Environment = r.env(h.Environment)
		r.m.Hosts[h.Name] = h
		r.m.HostOrder = append(r.m.HostOrder, h.Name)

		r.connection(h)

		// Host check
		chk := h.Check
		if chk == "" {
			chk = r.cfg.Defaults.HostCheck
		}
		if chk == "none" || chk == "" {
			continue
		}
		o := &Object{Key: h.Name, Kind: "host", Name: h.Name, Host: h.Name, Environment: h.Environment,
			Description: h.Description, Notes: h.Notes, NotesURL: h.NotesURL, Src: h.Src}
		if r.bindCheck(o, chk, Args{}, nil, h.Src, obj) {
			r.addObject(o, h, nil)
		}
	}
}

// bindCheck resolves a check or command reference into the object.
func (r *resolver) bindCheck(o *Object, ref string, args Args, svc *Service, src Source, obj string) bool {
	d := r.cfg.Defaults
	o.Interval, o.RetryInterval, o.Timeout, o.MaxAttempts = d.Interval.D(), d.RetryInterval.D(), d.Timeout.D(), d.MaxAttempts
	o.FlapDetection, o.FlapHigh, o.FlapLow = d.FlapDetection == nil || *d.FlapDetection, d.FlapThresholdHigh, d.FlapThresholdLow
	if svc != nil && svc.Passive {
		// Nothing to run. A submitted result counts at once unless the
		// service asks for more attempts.
		o.Passive, o.Freshness = true, svc.Freshness.D()
		o.Command, o.CommandName, o.CheckName = &Command{Name: PassiveCommand, Description: "results are submitted"}, PassiveCommand, PassiveCommand
		o.MaxAttempts = 1
		if svc.MaxAttempts != 0 {
			o.MaxAttempts = svc.MaxAttempts
		}
		if o.Freshness > 0 {
			o.Interval, o.RetryInterval = o.Freshness, o.Freshness
		}
		if svc.FlapDetection != nil {
			o.FlapDetection = *svc.FlapDetection
		}
		o.RunOn = PassiveRunOn
		return true
	}
	runOn := ""
	var cmdName string
	baseArgs := Args{}
	if c, ok := r.cfg.Checks[ref]; ok {
		o.CheckName = ref
		cmdName = c.Command
		baseArgs = c.Args
		if c.Interval != 0 {
			o.Interval = c.Interval.D()
		}
		if c.RetryInterval != 0 {
			o.RetryInterval = c.RetryInterval.D()
		}
		if c.MaxAttempts != 0 {
			o.MaxAttempts = c.MaxAttempts
		}
		if c.Timeout != 0 {
			o.Timeout = c.Timeout.D()
		}
		if o.Description == "" {
			o.Description = c.Description
		}
		if c.FlapDetection != nil {
			o.FlapDetection = *c.FlapDetection
		}
		runOn = c.RunOn
	} else if _, ok := r.cfg.Commands[ref]; ok {
		cmdName = ref
		o.CheckName = ref
	} else {
		r.errf(src, obj, r.suggest(ref, r.checkOrCommandNames()), "unknown check or command %q", ref)
		return false
	}
	cmd := r.cfg.Commands[cmdName]
	if cmd == nil {
		return false
	}
	o.Command, o.CommandName = cmd, cmdName
	if cmd.Timeout != 0 {
		o.Timeout = cmd.Timeout.D()
	}
	o.Args = baseArgs.Merge(args)
	if runOn == "" {
		runOn = cmd.RunOn
	}
	if svc != nil {
		if svc.Interval != 0 {
			o.Interval = svc.Interval.D()
		}
		if svc.RetryInterval != 0 {
			o.RetryInterval = svc.RetryInterval.D()
		}
		if svc.MaxAttempts != 0 {
			o.MaxAttempts = svc.MaxAttempts
		}
		if svc.Timeout != 0 {
			o.Timeout = svc.Timeout.D()
		}
		if svc.RunOn != "" {
			runOn = svc.RunOn
		}
		if svc.FlapDetection != nil {
			o.FlapDetection = *svc.FlapDetection
		}
	}
	o.RunOn = runOn
	return true
}

func (r *resolver) addObject(o *Object, h *Host, svc *Service) {
	obj := o.Kind + " " + o.Key
	// run_on
	isNet := o.Command.Builtin != "" && NetworkBuiltins[o.Command.Builtin]
	var conn *ConnTarget
	if h != nil {
		conn = r.m.HostConn[h.Name]
	}
	hasConn := conn != nil
	switch {
	case o.RunOn == PassiveRunOn:
	case isNet:
		o.RunOn = "local"
	case o.RunOn == "remote":
		if h == nil {
			r.errf(o.Src, obj, "remote execution needs a host; bind the service to hosts or use run_on: local", "run_on: remote but service is not attached to a host")
			return
		}
		if !hasConn {
			r.errf(o.Src, obj, fmt.Sprintf("give host %s a connection (e.g. an 'ssh:' block), or set defaults.connection", h.Name), "run_on: remote but host %s has no connection (its checks run on the IANN server)", h.Name)
			return
		}
	case o.RunOn == "local":
	default:
		if hasConn {
			o.RunOn = "remote"
		} else {
			o.RunOn = "local"
		}
	}
	if b := o.Command.Builtin; (b == "ssh" || b == "connection") && !hasConn {
		r.errf(o.Src, obj, "give the host a connection (e.g. an 'ssh:' block)", "builtin '%s' checks the host's connection, but the host has none", b)
		return
	}
	if !r.builtinFitsOS(o, conn, obj) {
		return
	}
	if o.MaxAttempts < 1 {
		o.MaxAttempts = 1
	}
	if o.Interval < time.Second {
		r.warnf(o.Src, obj, "", "interval %s is very short; using 1s", o.Interval)
		o.Interval = time.Second
	}

	// Macros
	mac := map[string]string{}
	if h != nil {
		for k, v := range h.Vars {
			mac[strings.ToUpper(k)] = v
		}
		mac["HOSTNAME"] = h.Name
		mac["HOSTADDRESS"] = h.Address
		mac["HOSTDESC"] = h.Description
	}
	if svc != nil {
		o.dependsRaw = svc.DependsOn
		for k, v := range svc.Vars {
			mac[strings.ToUpper(k)] = v
		}
		mac["SERVICENAME"] = svc.Name
		mac["SERVICEDESC"] = svc.Description
	}
	mac["ENVIRONMENT"] = o.Environment
	mac["OBJECTKEY"] = o.Key
	// Validate macro references.
	check := func(where, s string, avail map[string]string) {
		_, unknown := Expand(s, avail)
		for _, u := range unknown {
			hint := "available: " + strings.Join(sortedKeys(avail), ", ")
			if strings.HasPrefix(u, "HOST") && h == nil {
				hint = "this service is not attached to a host, so host macros are unavailable"
			} else if strings.HasPrefix(u, "ARG") {
				hint = fmt.Sprintf("pass it with 'args:' (got %d positional args)", len(o.Args.List))
			}
			r.errf(o.Src, obj, hint, "%s uses undefined macro $%s$", where, u)
		}
	}
	// Argument values may themselves use host/service macros.
	base := map[string]string{}
	for k, v := range mac {
		base[k] = v
	}
	expanded := Args{}
	for i, a := range o.Args.List {
		check("argument "+strconv.Itoa(i+1), a, base)
		v, _ := Expand(a, base)
		expanded.List = append(expanded.List, v)
		mac["ARG"+strconv.Itoa(i+1)] = v
	}
	if len(o.Args.Map) > 0 {
		expanded.Map = map[string]string{}
	}
	for k, a := range o.Args.Map {
		check("argument '"+k+"'", a, base)
		v, _ := Expand(a, base)
		expanded.Map[k] = v
		mac[strings.ToUpper(k)] = v
	}
	o.Args = expanded
	o.Macros = mac
	check("command '"+o.CommandName+"' line", o.Command.Line, mac)
	if prev, dup := r.m.ObjByKey[o.Key]; dup {
		r.errf(o.Src, obj, "give one of the services a different name", "duplicate check %q (also defined at %s)", o.Key, prev.Src)
		return
	}
	r.m.ObjByKey[o.Key] = o
	r.m.Objects = append(r.m.Objects, o)
}

func sortedKeys(m map[string]string) []string {
	var k []string
	for x := range m {
		k = append(k, x)
	}
	sort.Strings(k)
	return k
}

// KubeSummaryChecks are the cluster-level checks every cluster gets, in
// addition to its API health check (the cluster "host" check) and the
// per-node / per-workload / per-service checks discovered at run time.
var KubeSummaryChecks = []struct{ Name, Description string }{
	{"nodes", "All nodes Ready, no pressure conditions"},
	{"capacity", "CPU, memory and pod requests vs allocatable"},
	{"pods", "Pod health overview and unmanaged pods"},
	{"storage", "PersistentVolumeClaims bound"},
	{"jobs", "Jobs and CronJobs succeeding"},
}

// ApplyKubeDefaults fills in default thresholds and timing.
func ApplyKubeDefaults(c *KubeCluster) {
	t := &c.Thresholds
	if t.RestartsWarn == 0 {
		t.RestartsWarn = 3
	}
	if t.RestartWindow == 0 {
		t.RestartWindow = Duration(time.Hour)
	}
	if t.PendingAfter == 0 {
		t.PendingAfter = Duration(5 * time.Minute)
	}
	if t.CapacityWarn == 0 {
		t.CapacityWarn = 85
	}
	if t.CapacityCrit == 0 {
		t.CapacityCrit = 95
	}
	if t.NodeUsageWarn == 0 {
		t.NodeUsageWarn = 90
	}
	if t.NodeUsageCrit == 0 {
		t.NodeUsageCrit = 97
	}
	if t.CertWarnDays == 0 {
		t.CertWarnDays = 14
	}
	if c.Interval == 0 {
		c.Interval = Duration(time.Minute)
	}
	if c.MaxAttempts == 0 {
		c.MaxAttempts = 2
	}
}

func (r *resolver) kubernetes() {
	for _, c := range r.cfg.Kubernetes {
		if c == nil {
			continue
		}
		if c.AllContexts {
			r.errf(c.Src, "kubernetes", "this should have been expanded; is the kubeconfig readable?", "all_contexts could not be expanded")
			continue
		}
		if c.Name == "" {
			c.Name = c.Context
		}
		if c.Name == "" && c.InCluster {
			c.Name = "in-cluster"
		}
		if c.Name == "" {
			r.errf(c.Src, "kubernetes", "add 'context: <kubeconfig context>' (the name defaults to it) or 'name:'", "cluster needs a name or a context")
			continue
		}
		obj := "kubernetes " + c.Name
		if !nameRe.MatchString(c.Name) {
			r.errf(c.Src, obj, "use letters, digits, '.', '-', '_' (set 'name:' if the context name contains other characters)", "invalid cluster name %q", c.Name)
			continue
		}
		if prev, dup := r.m.Hosts[c.Name]; dup {
			r.errf(c.Src, obj, "give the cluster a different 'name:'", "cluster name %q clashes with host defined at %s", c.Name, prev.Src)
			continue
		}
		if c.Server != "" && c.Context != "" {
			r.errf(c.Src, obj, "", "use either 'context' (kubeconfig) or 'server' (direct credentials), not both")
			continue
		}
		ApplyKubeDefaults(c)
		env := r.env(c.Environment)
		c.Environment = env
		for _, e := range c.NamespaceEnvironments {
			r.env(e)
		}
		r.m.Kube[c.Name] = c
		r.m.KubeOrder = append(r.m.KubeOrder, c.Name)
		groups := append([]string{"kubernetes"}, c.Groups...)
		desc := c.Description
		if desc == "" {
			desc = "Kubernetes cluster"
		}
		h := &Host{Name: c.Name, Address: c.Server, Description: desc, Environment: env, Groups: groups, Check: "none",
			NotesURL: c.NotesURL, Src: c.Src, Kube: c.Name, Tags: []string{"kubernetes"}}
		if h.Address == "" {
			h.Address = c.Context
		}
		r.m.Hosts[c.Name] = h
		r.m.HostOrder = append(r.m.HostOrder, c.Name)
		cmd := &Command{Name: "kubernetes", Builtin: "kubernetes", Description: "Kubernetes collector"}
		mk := func(key, kind, name, desc string) *Object {
			return &Object{Key: key, Kind: kind, Name: name, Host: c.Name, Environment: env, Description: desc,
				CheckName: "kubernetes", CommandName: "kubernetes", Command: cmd, Interval: c.Interval.D(), RetryInterval: c.Interval.D(),
				Timeout: 60 * time.Second, MaxAttempts: c.MaxAttempts, RunOn: "iann (kubernetes API)", Passive: true, Cluster: c.Name,
				Src: c.Src, NotesURL: c.NotesURL, Macros: map[string]string{}}
		}
		objs := []*Object{mk(c.Name, "host", c.Name, "Kubernetes API server health")}
		objs[0].K8sKind = "Cluster"
		for _, sc := range KubeSummaryChecks {
			o := mk(c.Name+"/"+sc.Name, "service", sc.Name, sc.Description)
			o.Groups = []string{"kubernetes"}
			objs = append(objs, o)
		}
		for _, o := range objs {
			if prev, dup := r.m.ObjByKey[o.Key]; dup {
				r.errf(c.Src, obj, "", "check %q clashes with one defined at %s", o.Key, prev.Src)
				continue
			}
			r.m.ObjByKey[o.Key] = o
			r.m.Objects = append(r.m.Objects, o)
		}
	}
}

func (r *resolver) hostGroups() {
	declared := map[string]*HostGroup{}
	for _, g := range r.cfg.HostGroups {
		if g == nil {
			continue
		}
		if g.Name == "" {
			r.errf(g.Src, "host_group", "", "host group needs a name")
			continue
		}
		if prev, dup := declared[g.Name]; dup {
			r.errf(g.Src, "host_group "+g.Name, "", "duplicate host group (first at %s)", prev.Src)
			continue
		}
		declared[g.Name] = g
		grp := &Group{Name: g.Name, Description: g.Description, Src: g.Src}
		r.m.HostGroups[g.Name] = grp
		for _, pat := range g.Members {
			matched := false
			for _, hn := range r.m.HostOrder {
				if ok, _ := path.Match(pat, hn); ok {
					grp.Members = appendUnique(grp.Members, hn)
					matched = true
				}
			}
			if !matched {
				r.warnf(g.Src, "host_group "+g.Name, "", "member %q matches no hosts", pat)
			}
		}
	}
	for _, hn := range r.m.HostOrder {
		h := r.m.Hosts[hn]
		for _, gn := range h.Groups {
			grp, ok := r.m.HostGroups[gn]
			if !ok {
				grp = &Group{Name: gn, Src: h.Src}
				r.m.HostGroups[gn] = grp
			}
			grp.Members = appendUnique(grp.Members, hn)
		}
	}
	// annotate host objects with groups
	for name, g := range r.m.HostGroups {
		for _, hn := range g.Members {
			if o := r.m.ObjByKey[hn]; o != nil {
				o.Groups = appendUnique(o.Groups, name)
			}
		}
	}
}

func appendUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

func (r *resolver) services() {
	for _, s := range r.cfg.Services {
		if s == nil {
			continue
		}
		if s.Name == "" {
			r.errf(s.Src, "service", "", "service needs a name")
			continue
		}
		obj := "service " + s.Name
		if !nameRe.MatchString(s.Name) {
			r.errf(s.Src, obj, "use letters, digits, '.', '-', '_' (no spaces or '/')", "invalid service name %q", s.Name)
			continue
		}
		ref := s.Check
		if ref == "" {
			ref = s.Command
		}
		if s.Freshness != 0 && !s.Passive {
			r.errf(s.Src, obj, "add 'passive: true', or remove freshness", "freshness is for passive services")
			continue
		}
		if s.Passive {
			if ref != "" || s.RunOn != "" || len(s.Args.List)+len(s.Args.Map) > 0 {
				r.errf(s.Src, obj, "remove check, command, args and run_on: results are submitted to a passive service", "a passive service runs nothing")
				continue
			}
			if s.Freshness < 0 || (s.Freshness != 0 && s.Freshness.D() < 10*time.Second) {
				r.errf(s.Src, obj, "", "freshness %s is too short (at least 10s)", s.Freshness.D())
				continue
			}
			ref = PassiveCommand
		}
		if ref == "" {
			r.errf(s.Src, obj, "add 'check: <name>' or 'command: <name>' (or 'passive: true' to submit results)", "service has no check or command")
			continue
		}
		if s.Check != "" && s.Command != "" {
			r.errf(s.Src, obj, "", "service cannot have both 'check' and 'command'")
			continue
		}
		if !validRunOn(s.RunOn) {
			r.errf(s.Src, obj, "use auto, local or remote", "invalid run_on %q", s.RunOn)
			continue
		}
		_, isCheck := r.cfg.Checks[ref]
		_, isCmd := r.cfg.Commands[ref]
		badRef := !isCheck && !isCmd && !s.Passive
		if badRef {
			r.errf(s.Src, obj, r.suggest(ref, r.checkOrCommandNames()), "unknown check or command %q", ref)
		}
		var hosts []string
		for _, hp := range s.Hosts {
			matched := false
			for _, hn := range r.m.HostOrder {
				if ok, _ := path.Match(hp, hn); ok {
					hosts = appendUnique(hosts, hn)
					matched = true
				}
			}
			if !matched {
				var names []string
				names = append(names, r.m.HostOrder...)
				r.errf(s.Src, obj, r.suggest(hp, names), "unknown host %q", hp)
			}
		}
		for _, gn := range s.HostGroups {
			g, ok := r.m.HostGroups[gn]
			if !ok {
				var names []string
				for n := range r.m.HostGroups {
					names = append(names, n)
				}
				r.errf(s.Src, obj, r.suggest(gn, names), "unknown host group %q", gn)
				continue
			}
			if len(g.Members) == 0 {
				r.warnf(s.Src, obj, "", "host group %q has no members", gn)
			}
			for _, hn := range g.Members {
				hosts = appendUnique(hosts, hn)
			}
		}
		if badRef {
			continue
		}
		if len(s.Hosts) == 0 && len(s.HostGroups) == 0 {
			r.hostless(s, ref, obj)
			continue
		}
		for _, hn := range hosts {
			h := r.m.Hosts[hn]
			if s.Environment != "" && s.Environment != h.Environment {
				r.warnf(s.Src, obj, "host-bound services inherit the host's environment", "environment %q ignored for host %s (host is in %q)", s.Environment, hn, h.Environment)
			}
			r.serviceOnHost(s, ref, h, "")
		}
	}
}

// hostless creates a hostless check: a service with no hosts, run on the
// IANN server (or passive), that stands for something that isn't one
// machine: a public website, a third-party API, a script that checks many
// things. Its key is its name.
func (r *resolver) hostless(s *Service, ref, obj string) {
	if h, clash := r.m.Hosts[s.Name]; clash {
		r.errf(s.Src, obj, "rename the service, or attach it to the host with 'hosts: ["+s.Name+"]'",
			"hostless check %q has the name of host %s (defined at %s): a hostless check's name is its key, like a host's", s.Name, s.Name, h.Src)
		return
	}
	o := &Object{Key: s.Name, Kind: "service", Name: s.Name, Environment: r.env(s.Environment),
		Description: s.Description, Notes: s.Notes, NotesURL: s.NotesURL, Groups: append([]string{}, s.Groups...), Src: s.Src}
	if !r.bindCheck(o, ref, s.Args, s, s.Src, obj) {
		return
	}
	// A host builtin (disk, memory…) without a host measures the IANN
	// server, which is rarely what a hostless check means.
	if b := o.Command.Builtin; b != "" && !NetworkBuiltins[b] && !s.Passive && s.RunOn == "" {
		r.warnf(s.Src, obj, "to monitor the IANN server, add it as a host (address: localhost) and attach the service to it; or set 'run_on: local' to keep this",
			"hostless check uses the host builtin %q, so it measures the IANN server itself", b)
	}
	r.addObject(o, nil, s)
}

// serviceOnHost creates the check for service s on host h.
func (r *resolver) serviceOnHost(s *Service, ref string, h *Host, profile string) {
	obj := "service " + s.Name
	if profile != "" {
		obj = "service " + h.Name + "/" + s.Name + " (profile " + profile + ")"
	}
	o := &Object{Key: h.Name + "/" + s.Name, Kind: "service", Name: s.Name, Host: h.Name, Environment: h.Environment,
		Description: s.Description, Notes: s.Notes, NotesURL: s.NotesURL, Groups: append([]string{}, s.Groups...), Src: s.Src, Profile: profile}
	if r.bindCheck(o, ref, s.Args, s, s.Src, obj) {
		r.addObject(o, h, s)
	}
}

// LinuxDefaultGroup is the built-in service group of every host's Linux
// basics: the checks the linux profile gives it (directly, or through a
// profile that includes linux). Declaring a service group of this name
// replaces it; `extend: true` adds to it. WindowsDefaultGroup is the same
// for the windows profile.
const (
	LinuxDefaultGroup   = "linux-default"
	WindowsDefaultGroup = "windows-default"
)

// defaultGroups are the built-in service groups of the built-in profiles.
var defaultGroups = []struct{ group, profile, description string }{
	{LinuxDefaultGroup, "linux", "Linux basics on every host with the linux profile: CPU, load, memory, swap, disks, inodes, disk I/O, processes, uptime, clock, systemd"},
	{WindowsDefaultGroup, "windows", "Windows basics on every host with the windows profile: CPU, memory, disks, uptime, automatic services"},
}

func (r *resolver) serviceGroups() {
	builtin := map[string]bool{}
	for _, d := range defaultGroups {
		builtin[d.group] = true
		for _, g := range r.cfg.ServiceGroups {
			if g != nil && g.Name == d.group && !g.Extend {
				builtin[d.group] = false // the user's own group wins
			}
		}
		if builtin[d.group] {
			r.m.ServiceGroups[d.group] = &Group{Name: d.group, Description: d.description}
		}
	}
	// Declarations first, then the `extend: true` entries that add to them,
	// so the order of files doesn't matter.
	var ordered []*ServiceGroup
	for _, ext := range []bool{false, true} {
		for _, g := range r.cfg.ServiceGroups {
			if g != nil && g.Extend == ext {
				ordered = append(ordered, g)
			}
		}
	}
	for _, g := range ordered {
		if g.Name == "" {
			r.errf(g.Src, "service_group", "", "service group needs a name")
			continue
		}
		grp, dup := r.m.ServiceGroups[g.Name]
		switch {
		case dup && g.Extend:
			if grp.Description == "" {
				grp.Description = g.Description
			}
		case dup && grp.Src.File != "":
			r.errf(g.Src, "service_group "+g.Name, "to add members to it from this file, set 'extend: true'", "duplicate service group (first at %s)", grp.Src)
			continue
		default:
			grp = &Group{Name: g.Name, Description: g.Description, Src: g.Src}
			r.m.ServiceGroups[g.Name] = grp
		}
		for _, pat := range g.Members {
			matched := false
			for _, o := range r.m.Objects {
				if o.Kind != "service" {
					continue
				}
				var ok bool
				if strings.Contains(pat, "/") {
					ok, _ = path.Match(pat, o.Key)
				} else {
					ok, _ = path.Match(pat, o.Name)
				}
				if ok {
					grp.Members = appendUnique(grp.Members, o.Key)
					o.Groups = appendUnique(o.Groups, g.Name)
					matched = true
				}
			}
			if !matched {
				r.warnf(g.Src, "service_group "+g.Name, "use 'service' or 'host/service' (globs allowed)", "member %q matches no services", pat)
			}
		}
	}
	for _, d := range defaultGroups {
		if builtin[d.group] {
			r.defaultGroupMembers(d.group, d.profile)
		}
	}
	for _, o := range r.m.Objects {
		if o.Kind != "service" {
			continue
		}
		for _, gn := range o.Groups {
			grp, ok := r.m.ServiceGroups[gn]
			if !ok {
				grp = &Group{Name: gn}
				r.m.ServiceGroups[gn] = grp
			}
			grp.Members = appendUnique(grp.Members, o.Key)
		}
	}
}

// defaultGroupMembers fills a built-in group such as linux-default: on each
// host, the checks named like a service of the profile (linux) that come
// from a profile which is, or includes, it. A host whose profile drops a
// check (the wizard's linux-without-systemd) simply has fewer; one that
// replaces a check keeps it in the group. The group goes away if nothing is
// in it.
func (r *resolver) defaultGroupMembers(group, profile string) {
	grp := r.m.ServiceGroups[group]
	basics := map[string]bool{}
	if svcs, err := r.expandProfile(profile, nil); err == nil {
		for _, s := range svcs {
			basics[s.Name] = true
		}
	}
	has := map[string]bool{}
	for _, o := range r.m.Objects {
		if o.Kind != "service" || o.Profile == "" || !basics[o.Name] {
			continue
		}
		inc, seen := has[o.Profile]
		if !seen {
			inc = r.profileIncludes(o.Profile, profile, map[string]bool{})
			has[o.Profile] = inc
		}
		if inc {
			grp.Members = appendUnique(grp.Members, o.Key)
			o.Groups = appendUnique(o.Groups, group)
		}
	}
	if len(grp.Members) == 0 {
		delete(r.m.ServiceGroups, group)
	}
}

// profileIncludes reports whether profile name is want or includes it.
func (r *resolver) profileIncludes(name, want string, seen map[string]bool) bool {
	if name == want {
		return true
	}
	if seen[name] {
		return false
	}
	seen[name] = true
	p := r.cfg.Profiles[name]
	if p == nil {
		return false
	}
	for _, inc := range p.Include {
		if r.profileIncludes(inc, want, seen) {
			return true
		}
	}
	return false
}

// webhooks validates notifications.webhooks.
func (r *resolver) webhooks() {
	seen := map[string]bool{}
	for i, w := range r.cfg.Notifications.Webhooks {
		if w == nil {
			continue
		}
		if w.Name == "" {
			r.errf(w.Src, "webhook", "add 'name: ops-slack'; subscriptions refer to it with webhooks: [ops-slack]", "webhook %d needs a name", i+1)
			continue
		}
		obj := "webhook " + w.Name
		if seen[w.Name] {
			r.errf(w.Src, obj, "", "duplicate webhook %q", w.Name)
		}
		seen[w.Name] = true
		w.Type = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(w.Type), "-", "_"))
		switch w.Type {
		case "":
			w.Type = "generic"
		case "msteams", "microsoft_teams":
			w.Type = "teams"
		case "googlechat", "gchat":
			w.Type = "google_chat"
		}
		valid := false
		for _, t := range WebhookTypes {
			valid = valid || t == w.Type
		}
		if !valid {
			hint := r.suggest(w.Type, WebhookTypes)
			if hint == "" {
				hint = "use " + strings.Join(WebhookTypes, ", ")
			}
			r.errf(w.Src, obj, hint, "unknown webhook type %q", w.Type)
		}
		switch {
		case w.URL == "" && w.URLEnv == "":
			r.errf(w.Src, obj, "set url, or url_env to read it from an environment variable (recommended: webhook URLs are secrets)", "webhook has no url")
		case w.URL != "" && w.URLEnv != "":
			r.errf(w.Src, obj, "", "set url or url_env, not both")
		case w.URL != "":
			if u, err := url.Parse(w.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				r.errf(w.Src, obj, "use a full URL such as https://hooks.slack.com/services/…", "invalid webhook url")
			}
		case os.Getenv(w.URLEnv) == "":
			r.warnf(w.Src, obj, "export it in the environment IANN runs in", "environment variable %s (url_env) is not set; this webhook will fail", w.URLEnv)
		}
		for k, v := range w.Headers {
			if _, missing := ExpandEnvRefs(v); len(missing) > 0 {
				r.warnf(w.Src, obj, "", "header %s uses unset environment variable(s) %s", k, strings.Join(missing, ", "))
			}
		}
		if w.Type != "generic" {
			if w.Body != "" || w.Method != "" || w.ContentType != "" {
				r.errf(w.Src, obj, "body, method and content_type are for type: generic; the "+w.Type+" format is built in", "%s webhook cannot set body, method or content_type", w.Type)
			}
		} else {
			w.Method = strings.ToUpper(w.Method)
			switch w.Method {
			case "":
				w.Method = "POST"
			case "POST", "PUT", "PATCH":
			default:
				r.errf(w.Src, obj, "use POST, PUT or PATCH", "invalid method %q", w.Method)
			}
			if w.Body != "" {
				if _, err := ParseWebhookBody(w.Name, w.Body); err != nil {
					r.errf(w.Src, obj, "the body is a Go template; see Documentation → Notifications", "invalid body template: %v", err)
				}
			}
		}
		if w.Timeout == 0 {
			w.Timeout = Duration(10 * time.Second)
		}
	}
}

func (r *resolver) subscriptions() {
	hooks := map[string]bool{}
	var hookNames []string
	for _, w := range r.cfg.Notifications.Webhooks {
		if w != nil && w.Name != "" {
			hooks[w.Name] = true
			hookNames = append(hookNames, w.Name)
		}
	}
	emailSubs := false
	for i, s := range r.cfg.Notifications.Subscriptions {
		if s == nil {
			continue
		}
		if s.Name == "" {
			s.Name = fmt.Sprintf("subscription-%d", i+1)
		}
		obj := "subscription " + s.Name
		if len(s.To) == 0 && len(s.Webhooks) == 0 {
			r.errf(s.Src, obj, "add 'to: ops@example.com' or 'webhooks: [NAME]'", "subscription has no recipients")
		}
		if len(s.To) > 0 {
			emailSubs = true
		}
		for _, w := range s.Webhooks {
			if !hooks[w] {
				r.errf(s.Src, obj, r.suggest(w, hookNames), "unknown webhook %q (define it under notifications.webhooks)", w)
			}
		}
		for _, addr := range s.To {
			if !strings.Contains(addr, "@") {
				r.errf(s.Src, obj, "", "invalid email address %q", addr)
			}
		}
		var prev time.Duration
		for n, esc := range s.Escalate {
			if esc == nil {
				continue
			}
			tier := fmt.Sprintf("escalate[%d]", n)
			if esc.After.D() <= 0 {
				r.errf(s.Src, obj, "e.g. 'after: 30m': how long the problem has been unacknowledged", "%s needs 'after'", tier)
			} else if esc.After.D() <= prev {
				r.errf(s.Src, obj, "list the tiers in order, each later than the one before", "%s: after %s is not later than the tier before (%s)", tier, esc.After.D(), prev)
			}
			prev = max(prev, esc.After.D())
			if len(esc.To) == 0 && len(esc.Webhooks) == 0 {
				r.errf(s.Src, obj, "add 'to:' or 'webhooks:' to the tier", "%s has no recipients", tier)
			}
			if len(esc.To) > 0 {
				emailSubs = true
			}
			for _, addr := range esc.To {
				if !strings.Contains(addr, "@") {
					r.errf(s.Src, obj, "", "%s: invalid email address %q", tier, addr)
				}
			}
			for _, w := range esc.Webhooks {
				if !hooks[w] {
					r.errf(s.Src, obj, r.suggest(w, hookNames), "%s: unknown webhook %q (define it under notifications.webhooks)", tier, w)
				}
			}
		}
		for _, st := range s.States {
			switch strings.ToUpper(st) {
			case "OK", "RECOVERY", "WARNING", "CRITICAL", "UNKNOWN", "ACK", "DOWNTIME":
			default:
				r.errf(s.Src, obj, "use WARNING, CRITICAL, UNKNOWN, RECOVERY, ACK, DOWNTIME", "invalid state %q", st)
			}
		}
		for _, e := range s.Environments {
			if _, ok := r.m.EnvByName[e]; !ok && !strings.ContainsAny(e, "*?[") {
				r.warnf(s.Src, obj, "", "environment %q is not used by any host or service", e)
			}
		}
		if s.Rollup == 0 && !s.RollupSet {
			s.Rollup = r.cfg.Notifications.DefaultRollup
		}
		if s.Renotify == 0 && !s.RenotifySet {
			s.Renotify = r.cfg.Notifications.DefaultRenotify
		}
		if s.Period != "" && r.m.TimePeriods[s.Period] == nil {
			r.errf(s.Src, obj, r.suggest(s.Period, r.timePeriodNames()), "unknown time period %q (define it under time_periods)", s.Period)
		}
		if s.CatchUp && s.Period == "" {
			r.warnf(s.Src, obj, "catch_up works with 'period:'", "catch_up has no effect without a period")
		}
		if s.Renotify < 0 || (s.Renotify > 0 && s.Renotify.D() < time.Minute) {
			r.errf(s.Src, obj, "use at least 1m, or 0s for no repeats", "renotify %s is too short", s.Renotify.D())
		}
	}
	if emailSubs && r.cfg.Notifications.SMTP.Host == "" {
		r.warnf(Source{}, "notifications", "configure notifications.smtp to send email; alerts are logged until then", "subscriptions defined but no SMTP server configured")
	}
}

var macroRe = regexp.MustCompile(`\$([A-Za-z][A-Za-z0-9_]*)\$`)

// Expand substitutes $MACRO$ references (case-insensitive). "$$" yields a
// literal "$". It returns the names of macros that were not defined.
func Expand(s string, macros map[string]string) (string, []string) {
	if !strings.Contains(s, "$") {
		return s, nil
	}
	const esc = "\x00DOLLAR\x00"
	s = strings.ReplaceAll(s, "$$", esc)
	var unknown []string
	out := macroRe.ReplaceAllStringFunc(s, func(tok string) string {
		name := strings.ToUpper(tok[1 : len(tok)-1])
		if v, ok := macros[name]; ok {
			return v
		}
		unknown = append(unknown, name)
		return tok
	})
	return strings.ReplaceAll(out, esc, "$"), unknown
}

// ParseNet reads a CIDR, or a single address as a one-address network.
func ParseNet(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		return p.Masked(), err
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()), nil
}
