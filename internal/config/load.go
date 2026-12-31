package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Problem is a configuration error or warning with its exact location.
type Problem struct {
	Severity string `json:"severity"` // error | warning
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Object   string `json:"object,omitempty"`
	Message  string `json:"message"`
	Hint     string `json:"hint,omitempty"`
}

func (p Problem) String() string {
	var b strings.Builder
	b.WriteString(strings.ToUpper(p.Severity))
	if p.File != "" {
		fmt.Fprintf(&b, " %s", p.File)
		if p.Line > 0 {
			fmt.Fprintf(&b, ":%d", p.Line)
		}
	}
	if p.Object != "" {
		fmt.Fprintf(&b, " [%s]", p.Object)
	}
	fmt.Fprintf(&b, ": %s", p.Message)
	if p.Hint != "" {
		fmt.Fprintf(&b, "\n        hint: %s", p.Hint)
	}
	return b.String()
}

// Problems is a list of configuration problems.
type Problems []Problem

func (ps Problems) HasErrors() bool {
	for _, p := range ps {
		if p.Severity == "error" {
			return true
		}
	}
	return false
}

func (ps Problems) Errors() int {
	n := 0
	for _, p := range ps {
		if p.Severity == "error" {
			n++
		}
	}
	return n
}

// singletons may only be defined in one file.
var singletons = []string{"server", "auth", "defaults", "ssh", "docker", "kubectl", "winrm"}

// Load reads the configuration from a file or a directory of *.yaml files,
// following include globs, and returns the merged Config plus any problems.
func Load(path string) (*Config, []string, Problems) { return LoadWith(path) }

// ConfigVersion is the newest configuration format this IANN reads. It
// changes only with an incompatible change to the YAML (a major release).
const ConfigVersion = 1

// LoadWith loads path plus optional extra files (such as the clusters added
// through the UI, kept in the data directory). Extra files that don't exist
// are skipped.
func LoadWith(path string, extra ...string) (*Config, []string, Problems) {
	var probs Problems
	var files []string
	st, err := os.Stat(path)
	if err != nil {
		return nil, nil, Problems{{Severity: "error", File: path, Message: fmt.Sprintf("cannot read configuration: %v", err),
			Hint: "run 'iann init' to create a starter configuration"}}
	}
	if st.IsDir() {
		files = yamlFilesIn(path)
		if len(files) == 0 {
			return nil, nil, Problems{{Severity: "error", File: path, Message: "directory contains no .yaml files"}}
		}
	} else {
		files = []string{path}
	}
	main := map[string]bool{} // files given directly, not included or IANN's own
	for _, f := range files {
		main[f] = true
	}
	for _, x := range extra {
		if _, err := os.Stat(x); err == nil {
			files = append(files, x)
		}
	}

	merged := &Config{Commands: map[string]*Command{}, Checks: map[string]*Check{}, Profiles: map[string]*Profile{}}
	seen := map[string]bool{}
	singletonFile := map[string]string{}
	versionAt := ""
	queue := append([]string{}, files...)
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]
		abs, _ := filepath.Abs(f)
		if seen[abs] {
			continue
		}
		seen[abs] = true
		fc, keys, p := loadFile(f)
		probs = append(probs, p...)
		if fc == nil {
			continue
		}
		if l := keys["version"]; l > 0 {
			switch {
			case !main[f]:
				probs = append(probs, Problem{Severity: "warning", File: f, Line: l, Message: "version is ignored in an included file",
					Hint: "set version only in the main configuration file"})
			case versionAt != "":
				probs = append(probs, Problem{Severity: "error", File: f, Line: l, Message: "version is already set in " + versionAt,
					Hint: "set version in one file only"})
			default:
				versionAt = fmt.Sprintf("%s:%d", f, l)
				merged.Version = fc.Version
				if fc.Version < 1 || fc.Version > ConfigVersion {
					p := Problem{Severity: "error", File: f, Line: l, Message: fmt.Sprintf("unknown configuration version %d", fc.Version),
						Hint: fmt.Sprintf("this IANN reads version %d", ConfigVersion)}
					if fc.Version > ConfigVersion {
						p.Message = fmt.Sprintf("configuration version %d is newer than this IANN understands", fc.Version)
						p.Hint = fmt.Sprintf("upgrade IANN, or write it for version %d", ConfigVersion)
					}
					probs = append(probs, p)
				}
			}
		}
		for _, inc := range fc.Include {
			pattern := inc
			if !filepath.IsAbs(pattern) {
				pattern = filepath.Join(filepath.Dir(f), pattern)
			}
			matches, err := filepath.Glob(pattern)
			if err != nil {
				probs = append(probs, Problem{Severity: "error", File: f, Message: fmt.Sprintf("bad include pattern %q: %v", inc, err)})
				continue
			}
			if len(matches) == 0 {
				probs = append(probs, Problem{Severity: "warning", File: f, Message: fmt.Sprintf("include %q matched no files", inc)})
			}
			sort.Strings(matches)
			for _, m := range matches {
				if fi, err := os.Stat(m); err == nil && fi.IsDir() {
					queue = append(queue, yamlFilesIn(m)...)
				} else {
					queue = append(queue, m)
				}
			}
		}
		for _, s := range singletons {
			if keys[s] == 0 {
				continue
			}
			if prev, ok := singletonFile[s]; ok {
				probs = append(probs, Problem{Severity: "error", File: f, Line: keys[s],
					Message: fmt.Sprintf("'%s' section is already defined in %s", s, prev),
					Hint:    "global sections (server, auth, defaults, ssh, docker, kubectl, winrm) may only appear in one file"})
				continue
			}
			singletonFile[s] = fmt.Sprintf("%s:%d", f, keys[s])
			switch s {
			case "server":
				merged.Server = fc.Server
				merged.Server.Src = Source{File: f, Line: keys[s]}
				if css := merged.Server.ThemeCSS; css != "" && !filepath.IsAbs(css) {
					merged.Server.ThemeCSS = filepath.Join(filepath.Dir(f), css)
				}
			case "auth":
				merged.Auth = fc.Auth
				merged.Auth.Src = Source{File: f, Line: keys[s]}
				if o := merged.Auth.OIDC; o != nil {
					o.Src = merged.Auth.Src
				}
			case "defaults":
				merged.Defaults = fc.Defaults
			case "ssh":
				merged.SSH = fc.SSH
			case "docker":
				merged.Docker = fc.Docker
			case "kubectl":
				merged.Kubectl = fc.Kubectl
			case "winrm":
				merged.WinRM = fc.WinRM
			}
		}
		if keys["notifications"] > 0 {
			n := fc.Notifications
			if n.SMTP.Host != "" {
				merged.Notifications.SMTP = n.SMTP
			}
			if n.DefaultRollup != 0 {
				merged.Notifications.DefaultRollup = n.DefaultRollup
			}
			if n.DefaultRenotify != 0 {
				merged.Notifications.DefaultRenotify = n.DefaultRenotify
			}
			merged.Notifications.Subscriptions = append(merged.Notifications.Subscriptions, n.Subscriptions...)
			merged.Notifications.Webhooks = append(merged.Notifications.Webhooks, n.Webhooks...)
		}
		merged.Environments = append(merged.Environments, fc.Environments...)
		merged.Hosts = append(merged.Hosts, fc.Hosts...)
		merged.HostGroups = append(merged.HostGroups, fc.HostGroups...)
		merged.Services = append(merged.Services, fc.Services...)
		merged.ServiceGroups = append(merged.ServiceGroups, fc.ServiceGroups...)
		merged.Kubernetes = append(merged.Kubernetes, fc.Kubernetes...)
		merged.Downtimes = append(merged.Downtimes, fc.Downtimes...)
		merged.TimePeriods = append(merged.TimePeriods, fc.TimePeriods...)
		for name, c := range fc.Commands {
			if prev, ok := merged.Commands[name]; ok {
				probs = append(probs, dupProblem("command", name, c.Src, prev.Src))
				continue
			}
			merged.Commands[name] = c
		}
		for name, c := range fc.Checks {
			if prev, ok := merged.Checks[name]; ok {
				probs = append(probs, dupProblem("check", name, c.Src, prev.Src))
				continue
			}
			merged.Checks[name] = c
		}
		for name, p := range fc.Profiles {
			if prev, ok := merged.Profiles[name]; ok {
				probs = append(probs, dupProblem("profile", name, p.Src, prev.Src))
				continue
			}
			merged.Profiles[name] = p
		}
	}
	all := make([]string, 0, len(seen))
	for f := range seen {
		all = append(all, f)
	}
	sort.Strings(all)
	return merged, all, probs
}

func dupProblem(kind, name string, src, prev Source) Problem {
	return Problem{Severity: "error", File: src.File, Line: src.Line, Object: kind + " " + name,
		Message: fmt.Sprintf("duplicate %s %q (first defined at %s)", kind, name, prev)}
}

func yamlFilesIn(dir string) []string {
	var files []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && strings.HasPrefix(d.Name(), ".") && p != dir {
			return filepath.SkipDir
		}
		if !d.IsDir() && (strings.HasSuffix(p, ".yaml") || strings.HasSuffix(p, ".yml")) {
			files = append(files, p)
		}
		return nil
	})
	sort.Strings(files)
	return files
}

var lineRe = regexp.MustCompile(`line (\d+): (.*)`)
var fieldRe = regexp.MustCompile(`field (\S+) not found in type config\.(\w+)`)

func loadFile(f string) (*Config, map[string]int, Problems) {
	data, err := os.ReadFile(f)
	if err != nil {
		return nil, nil, Problems{{Severity: "error", File: f, Message: err.Error()}}
	}
	var probs Problems
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, nil, yamlErrors(f, err)
	}
	cfg := &Config{}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		probs = append(probs, yamlErrors(f, err)...)
		// Try a lenient decode so the rest of the file can still be validated.
		cfg = &Config{}
		if err2 := yaml.Unmarshal(data, cfg); err2 != nil {
			var te *yaml.TypeError
			if !errors.As(err2, &te) {
				return nil, nil, probs
			}
		}
	}
	keys := map[string]int{}
	if len(root.Content) == 0 {
		return cfg, keys, probs
	}
	top := root.Content[0]
	if top.Kind != yaml.MappingNode {
		return nil, nil, Problems{{Severity: "error", File: f, Line: top.Line, Message: "top level must be a mapping (key: value)"}}
	}
	for i := 0; i+1 < len(top.Content); i += 2 {
		k, v := top.Content[i], top.Content[i+1]
		keys[k.Value] = k.Line
		switch k.Value {
		case "environments":
			for j, item := range seqItems(v) {
				if j < len(cfg.Environments) && cfg.Environments[j] != nil {
					cfg.Environments[j].Src = Source{f, item.Line}
				}
			}
		case "hosts":
			for j, item := range seqItems(v) {
				if j < len(cfg.Hosts) && cfg.Hosts[j] != nil {
					cfg.Hosts[j].Src = Source{f, item.Line}
				}
			}
		case "host_groups":
			for j, item := range seqItems(v) {
				if j < len(cfg.HostGroups) && cfg.HostGroups[j] != nil {
					cfg.HostGroups[j].Src = Source{f, item.Line}
				}
			}
		case "services":
			for j, item := range seqItems(v) {
				if j < len(cfg.Services) && cfg.Services[j] != nil {
					cfg.Services[j].Src = Source{f, item.Line}
				}
			}
		case "service_groups":
			for j, item := range seqItems(v) {
				if j < len(cfg.ServiceGroups) && cfg.ServiceGroups[j] != nil {
					cfg.ServiceGroups[j].Src = Source{f, item.Line}
				}
			}
		case "kubernetes":
			for j, item := range seqItems(v) {
				if j < len(cfg.Kubernetes) && cfg.Kubernetes[j] != nil {
					cfg.Kubernetes[j].Src = Source{f, item.Line}
				}
			}
		case "downtimes":
			for j, item := range seqItems(v) {
				if j < len(cfg.Downtimes) && cfg.Downtimes[j] != nil {
					cfg.Downtimes[j].Src = Source{f, item.Line}
				}
			}
		case "time_periods":
			for j, item := range seqItems(v) {
				if j < len(cfg.TimePeriods) && cfg.TimePeriods[j] != nil {
					cfg.TimePeriods[j].Src = Source{f, item.Line}
				}
			}
		case "commands":
			for name, line := range mapKeys(v) {
				if c := cfg.Commands[name]; c != nil {
					c.Src, c.Name = Source{f, line}, name
				}
			}
		case "checks":
			for name, line := range mapKeys(v) {
				if c := cfg.Checks[name]; c != nil {
					c.Src, c.Name = Source{f, line}, name
				}
			}
		case "profiles":
			for i := 0; i+1 < len(v.Content); i += 2 {
				name, body := v.Content[i].Value, v.Content[i+1]
				p := cfg.Profiles[name]
				if p == nil {
					continue
				}
				p.Src, p.Name = Source{f, v.Content[i].Line}, name
				for j := 0; j+1 < len(body.Content); j += 2 {
					if body.Content[j].Value == "services" {
						for n, item := range seqItems(body.Content[j+1]) {
							if n < len(p.Services) && p.Services[n] != nil {
								p.Services[n].Src = Source{f, item.Line}
							}
						}
					}
				}
			}
		case "notifications":
			for j := 0; j+1 < len(v.Content); j += 2 {
				if v.Content[j].Value == "subscriptions" {
					for n, item := range seqItems(v.Content[j+1]) {
						if n < len(cfg.Notifications.Subscriptions) && cfg.Notifications.Subscriptions[n] != nil {
							cfg.Notifications.Subscriptions[n].Src = Source{f, item.Line}
							_, cfg.Notifications.Subscriptions[n].RollupSet = mapKeys(item)["rollup"]
							_, cfg.Notifications.Subscriptions[n].RenotifySet = mapKeys(item)["renotify"]
						}
					}
				}
				if v.Content[j].Value == "webhooks" {
					for n, item := range seqItems(v.Content[j+1]) {
						if n < len(cfg.Notifications.Webhooks) && cfg.Notifications.Webhooks[n] != nil {
							cfg.Notifications.Webhooks[n].Src = Source{f, item.Line}
						}
					}
				}
			}
		}
	}
	// Commands / checks defined with an empty body (e.g. "foo:") decode as nil.
	for name, c := range cfg.Commands {
		if c == nil {
			probs = append(probs, Problem{Severity: "error", File: f, Object: "command " + name, Message: "command has no definition", Hint: "add 'line:' or 'builtin:'"})
			delete(cfg.Commands, name)
		}
	}
	for name, c := range cfg.Checks {
		if c == nil {
			probs = append(probs, Problem{Severity: "error", File: f, Object: "check " + name, Message: "check has no definition", Hint: "add 'command:'"})
			delete(cfg.Checks, name)
		}
	}
	for name, p := range cfg.Profiles {
		if p == nil {
			probs = append(probs, Problem{Severity: "error", File: f, Line: keys["profiles"], Object: "profile " + name, Message: "profile has no definition", Hint: "add 'services:' or 'include:'"})
			delete(cfg.Profiles, name)
		}
	}
	return cfg, keys, probs
}

func seqItems(n *yaml.Node) []*yaml.Node {
	if n.Kind != yaml.SequenceNode {
		return nil
	}
	return n.Content
}

func mapKeys(n *yaml.Node) map[string]int {
	m := map[string]int{}
	if n.Kind != yaml.MappingNode {
		return m
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		m[n.Content[i].Value] = n.Content[i].Line
	}
	return m
}

func yamlErrors(f string, err error) Problems {
	var probs Problems
	msg := err.Error()
	msg = strings.TrimPrefix(msg, "yaml: unmarshal errors:\n")
	msg = strings.TrimPrefix(msg, "yaml: ")
	for _, l := range strings.Split(msg, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		p := Problem{Severity: "error", File: f, Message: l}
		if m := lineRe.FindStringSubmatch(l); m != nil {
			p.Line, _ = strconv.Atoi(m[1])
			p.Message = m[2]
		}
		if m := fieldRe.FindStringSubmatch(p.Message); m != nil {
			p.Message = fmt.Sprintf("unknown field %q in %s", m[1], friendlyType(m[2]))
			if s := suggestField(m[2], m[1]); s != "" {
				p.Hint = fmt.Sprintf("did you mean %q?", s)
			} else {
				p.Hint = "valid fields: " + strings.Join(fieldsOf(m[2]), ", ")
			}
		}
		if strings.Contains(p.Message, "cannot unmarshal") {
			p.Hint = "check the value type: lists use '- item' or [a, b], maps use 'key: value'"
		}
		probs = append(probs, p)
	}
	return probs
}

var typeRegistry = map[string]reflect.Type{
	"Config": reflect.TypeOf(Config{}), "Server": reflect.TypeOf(Server{}), "Defaults": reflect.TypeOf(Defaults{}),
	"SSHGlobal": reflect.TypeOf(SSHGlobal{}), "Notifications": reflect.TypeOf(Notifications{}), "SMTP": reflect.TypeOf(SMTP{}),
	"Subscription": reflect.TypeOf(Subscription{}), "Environment": reflect.TypeOf(Environment{}), "Command": reflect.TypeOf(Command{}),
	"Check": reflect.TypeOf(Check{}), "Host": reflect.TypeOf(Host{}), "HostSSH": reflect.TypeOf(HostSSH{}),
	"HostDocker": reflect.TypeOf(HostDocker{}), "HostKubectl": reflect.TypeOf(HostKubectl{}), "HostWinRM": reflect.TypeOf(HostWinRM{}),
	"DockerGlobal": reflect.TypeOf(DockerGlobal{}), "KubectlGlobal": reflect.TypeOf(KubectlGlobal{}), "WinRMGlobal": reflect.TypeOf(WinRMGlobal{}),
	"HostGroup": reflect.TypeOf(HostGroup{}), "Service": reflect.TypeOf(Service{}), "ServiceGroup": reflect.TypeOf(ServiceGroup{}), "Profile": reflect.TypeOf(Profile{}),
	"KubeCluster": reflect.TypeOf(KubeCluster{}), "KubeThresholds": reflect.TypeOf(KubeThresholds{}), "Webhook": reflect.TypeOf(Webhook{}),
}

func friendlyType(t string) string {
	switch t {
	case "Config":
		return "top level"
	case "HostSSH":
		return "host ssh block"
	case "SSHGlobal":
		return "ssh section"
	case "HostDocker", "HostKubectl", "HostWinRM":
		return "host " + strings.ToLower(strings.TrimPrefix(t, "Host")) + " block"
	case "DockerGlobal", "KubectlGlobal", "WinRMGlobal":
		return strings.ToLower(strings.TrimSuffix(t, "Global")) + " section"
	case "KubeCluster":
		return "kubernetes cluster"
	case "KubeThresholds":
		return "kubernetes thresholds"
	}
	return strings.ToLower(t)
}

func fieldsOf(t string) []string {
	rt, ok := typeRegistry[t]
	if !ok {
		return nil
	}
	var out []string
	for i := 0; i < rt.NumField(); i++ {
		tag := strings.Split(rt.Field(i).Tag.Get("yaml"), ",")[0]
		if tag != "" && tag != "-" {
			out = append(out, tag)
		}
	}
	return out
}

func suggestField(t, bad string) string {
	best, bestD := "", 4
	for _, f := range fieldsOf(t) {
		if d := levenshtein(strings.ToLower(bad), f); d < bestD {
			best, bestD = f, d
		}
	}
	return best
}

func levenshtein(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
