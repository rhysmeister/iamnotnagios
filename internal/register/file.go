package register

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Doc is data/hosts.yaml: normal IANN configuration that the wizard
// maintains. Only the fields the wizard writes are modelled.
type Doc struct {
	Profiles      map[string]*ProfileEntry `yaml:"profiles,omitempty"`
	Hosts         []*HostEntry             `yaml:"hosts,omitempty"`
	Services      []*ServiceEntry          `yaml:"services,omitempty"`
	ServiceGroups []*GroupEntry            `yaml:"service_groups,omitempty"`
}

type ProfileEntry struct {
	Description string   `yaml:"description,omitempty"`
	Include     []string `yaml:"include,omitempty"`
	Exclude     []string `yaml:"exclude,omitempty"`
}

type HostEntry struct {
	Name        string        `yaml:"name"`
	Address     string        `yaml:"address"`
	Description string        `yaml:"description,omitempty"`
	Environment string        `yaml:"environment,omitempty"`
	Groups      []string      `yaml:"groups,omitempty"`
	SSH         *SSHEntry     `yaml:"ssh,omitempty"`
	Docker      *DockerEntry  `yaml:"docker,omitempty"`
	Kubectl     *KubectlEntry `yaml:"kubectl,omitempty"`
	WinRM       *WinRMEntry   `yaml:"winrm,omitempty"`
	Profiles    []string      `yaml:"profiles,omitempty"`
	Tags        []string      `yaml:"tags,omitempty"`
}

type SSHEntry struct {
	User string `yaml:"user,omitempty"`
	Port int    `yaml:"port,omitempty"`
	Via  string `yaml:"via,omitempty"`
}

type ServiceEntry struct {
	Name        string            `yaml:"name"`
	Hosts       []string          `yaml:"hosts"`
	Command     string            `yaml:"command"`
	Args        map[string]string `yaml:"args,omitempty"`
	Groups      []string          `yaml:"groups,omitempty"`
	Description string            `yaml:"description,omitempty"`
}

type GroupEntry struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description,omitempty"`
	Extend      bool     `yaml:"extend"`
	Members     []string `yaml:"members"`
}

// Host is one host to register.
type Host struct {
	Name         string        `json:"name"`
	Address      string        `json:"address"`
	Port         int           `json:"port"`           // SSH port (0 = 22)
	User         string        `json:"user"`           // SSH user
	Via          string        `json:"via,omitempty"`  // SSH jump host (docker and kubectl: in Conn)
	Conn         *Conn         `json:"conn,omitempty"` // docker, kubectl or winrm instead of SSH
	Environment  string        `json:"environment"`
	Description  string        `json:"description"`
	Groups       []string      `json:"groups"`        // host groups
	ServiceGroup string        `json:"service_group"` // every service of the host joins it
	Profiles     []string      `json:"profiles"`
	Exclude      []string      `json:"exclude"` // profile services to leave out
	Services     []PortService `json:"services"`
}

// PortService monitors one discovered port.
type PortService struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Port    int    `json:"port"`
	Process string `json:"process,omitempty"`
}

const header = `# Hosts registered with the IANN host wizard (Hosts → Add hosts).
# IANN loads this file together with your configuration and rewrites it when
# you add or remove hosts in the wizard. It is plain IANN YAML: safe to edit,
# or move entries into your own config files (then delete them here).
`

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@:-]*$`)

// Load reads the file; a missing file is an empty Doc.
func Load(path string) (*Doc, []byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Doc{}, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	d := &Doc{}
	if err := yaml.Unmarshal(b, d); err != nil {
		return nil, nil, fmt.Errorf("%s: %v", path, err)
	}
	return d, b, nil
}

// Bytes renders the file with its header.
func (d *Doc) Bytes() ([]byte, error) {
	b, err := yaml.Marshal(d)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(b)) == "{}" {
		b = nil
	}
	return append([]byte(header), b...), nil
}

// Save writes the file atomically (0600).
func (d *Doc) Save(path string) error {
	b, err := d.Bytes()
	if err != nil {
		return err
	}
	return WriteFile(path, b)
}

// WriteFile writes b to path atomically; nil b removes the file.
func WriteFile(path string, b []byte) error {
	if b == nil {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Has reports whether the file defines host name.
func (d *Doc) Has(name string) bool {
	for _, h := range d.Hosts {
		if h.Name == name {
			return true
		}
	}
	return false
}

// Validate checks a registration before it is written.
func (h *Host) Validate() error {
	if !nameRe.MatchString(h.Name) {
		return fmt.Errorf("invalid host name %q: use letters, digits, '.', '-', '_'", h.Name)
	}
	if strings.TrimSpace(h.Address) == "" {
		return fmt.Errorf("%s: no address", h.Name)
	}
	if h.Port < 0 || h.Port > 65535 {
		return fmt.Errorf("%s: invalid SSH port %d", h.Name, h.Port)
	}
	if err := h.Conn.Validate(); err != nil {
		return fmt.Errorf("%s: %v", h.Name, err)
	}
	if h.Via != "" && h.Conn != nil {
		return fmt.Errorf("%s: via is for ssh hosts here: a %s host's jump host goes in its connection", h.Name, h.Conn.Type)
	}
	if err := ValidateVia(h.Via); err != nil {
		return fmt.Errorf("%s: %v", h.Name, err)
	}
	for _, g := range append(append([]string{}, h.Groups...), h.ServiceGroup) {
		if g != "" && !nameRe.MatchString(g) {
			return fmt.Errorf("invalid group name %q: use letters, digits, '.', '-', '_'", g)
		}
	}
	if h.Environment != "" && !nameRe.MatchString(h.Environment) {
		return fmt.Errorf("invalid environment name %q", h.Environment)
	}
	seen := map[string]bool{}
	for _, s := range h.Services {
		if !nameRe.MatchString(s.Name) {
			return fmt.Errorf("%s: invalid service name %q", h.Name, s.Name)
		}
		if seen[s.Name] {
			return fmt.Errorf("%s: two services are called %q", h.Name, s.Name)
		}
		seen[s.Name] = true
		if s.Port < 1 || s.Port > 65535 {
			return fmt.Errorf("%s/%s: invalid port %d", h.Name, s.Name, s.Port)
		}
		if _, _, err := CheckFor(s.Kind, s.Port, s.Process); err != nil {
			return fmt.Errorf("%s/%s: %v", h.Name, s.Name, err)
		}
		if h.Conn.Windows() && s.Kind == KindProcs {
			return fmt.Errorf("%s/%s: Windows hosts have no process check: use tcp, or a win_service check", h.Name, s.Name)
		}
	}
	return nil
}

// Put adds h, replacing an earlier registration of the same name.
func (d *Doc) Put(h Host) error {
	if err := h.Validate(); err != nil {
		return err
	}
	d.Remove(h.Name)
	e := &HostEntry{Name: h.Name, Address: strings.TrimSpace(h.Address), Description: h.Description, Environment: h.Environment,
		Groups: nonEmpty(h.Groups), Tags: []string{"registered"}}
	switch {
	case h.Conn == nil:
		e.SSH = &SSHEntry{User: h.User, Via: h.Via}
		if h.Port != 0 && h.Port != 22 {
			e.SSH.Port = h.Port
		}
	case h.Conn.Type == ConnDocker:
		d := *h.Conn.Docker
		e.Docker = &d
	case h.Conn.Type == ConnKubectl:
		k := *h.Conn.Kubectl
		e.Kubectl = &k
	case h.Conn.Type == ConnWinRM:
		w := *h.Conn.WinRM
		e.WinRM = &w
	}
	e.Profiles = d.profileFor(nonEmpty(h.Profiles), nonEmpty(h.Exclude))
	d.Hosts = append(d.Hosts, e)
	for _, s := range h.Services {
		cmd, args, _ := CheckFor(s.Kind, s.Port, s.Process)
		desc := fmt.Sprintf("Discovered on tcp/%d", s.Port)
		if s.Process != "" {
			desc += " (" + s.Process + ")"
		}
		d.Services = append(d.Services, &ServiceEntry{Name: s.Name, Hosts: []string{h.Name}, Command: cmd, Args: args, Description: desc})
	}
	if h.ServiceGroup != "" {
		var g *GroupEntry
		for _, x := range d.ServiceGroups {
			if x.Name == h.ServiceGroup {
				g = x
			}
		}
		if g == nil {
			g = &GroupEntry{Name: h.ServiceGroup, Extend: true}
			d.ServiceGroups = append(d.ServiceGroups, g)
		}
		g.Members = append(g.Members, h.Name+"/*")
	}
	return nil
}

// profileFor returns the profiles for a host. Without exclusions that is
// the chosen profiles; with them, a profile in this file that includes the
// chosen ones and excludes the rest, named after what it leaves out.
func (d *Doc) profileFor(include, exclude []string) []string {
	if len(include) == 0 || len(exclude) == 0 {
		return include
	}
	ex := append([]string{}, exclude...)
	sort.Strings(ex)
	name := strings.Join(include, "-") + "-without-" + strings.Join(ex, "-")
	if d.Profiles == nil {
		d.Profiles = map[string]*ProfileEntry{}
	}
	d.Profiles[name] = &ProfileEntry{Description: strings.Join(include, " + ") + " without " + strings.Join(ex, ", ") + " (host wizard)",
		Include: append([]string{}, include...), Exclude: ex}
	return []string{name}
}

// Remove deletes a host, its services, its service-group memberships and
// anything left unused. It reports whether the host was in the file.
func (d *Doc) Remove(name string) bool {
	found := false
	var hosts []*HostEntry
	for _, h := range d.Hosts {
		if h.Name == name {
			found = true
			continue
		}
		hosts = append(hosts, h)
	}
	d.Hosts = hosts
	var svcs []*ServiceEntry
	for _, s := range d.Services {
		if len(s.Hosts) == 1 && s.Hosts[0] == name {
			continue
		}
		svcs = append(svcs, s)
	}
	d.Services = svcs
	var groups []*GroupEntry
	for _, g := range d.ServiceGroups {
		var mem []string
		for _, m := range g.Members {
			if m != name+"/*" {
				mem = append(mem, m)
			}
		}
		g.Members = mem
		if len(mem) > 0 {
			groups = append(groups, g)
		}
	}
	d.ServiceGroups = groups
	used := map[string]bool{}
	for _, h := range d.Hosts {
		for _, p := range h.Profiles {
			used[p] = true
		}
	}
	for p := range d.Profiles {
		if !used[p] {
			delete(d.Profiles, p)
		}
	}
	if len(d.Profiles) == 0 {
		d.Profiles = nil
	}
	return found
}

func nonEmpty(s []string) []string {
	var out []string
	for _, x := range s {
		if x = strings.TrimSpace(x); x != "" {
			out = appendUnique(out, x)
		}
	}
	return out
}
