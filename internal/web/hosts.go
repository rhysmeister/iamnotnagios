package web

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/register"
	"github.com/iann/iann/internal/sshx"
	"github.com/iann/iann/internal/status"
)

// The host wizard (Hosts → Add hosts): discover hosts over SSH, suggest
// checks, install IANN's key and register the hosts in data/hosts.yaml.

const maxWizardHosts = 100

func (s *Server) hostsFile() string {
	abs, _ := filepath.Abs(s.Engine.HostsFile())
	return abs
}

func (s *Server) isRegistered(h *config.Host) bool {
	abs, _ := filepath.Abs(h.Src.File)
	return abs != "" && abs == s.hostsFile()
}

type wizardProfile struct {
	Name        string          `json:"name"`
	OS          string          `json:"os,omitempty"` // linux | windows | "" (either)
	Description string          `json:"description,omitempty"`
	Services    []wizardService `json:"services"`
}

type wizardService struct {
	Name        string `json:"name"`
	Check       string `json:"check"`
	Description string `json:"description,omitempty"`
}

// hostsWizard returns what the wizard needs: defaults, profiles and the
// names that already exist.
func (s *Server) hostsWizard(w http.ResponseWriter, r *http.Request, u *auth.User) {
	m := s.Engine.Model()
	doc := map[string]any{"public_key": s.SSH.PublicKey(), "file": s.hostsFile(), "kinds": register.Kinds,
		"ssh_user": "iann", "ssh_port": 22, "profiles": []wizardProfile{}, "default_profiles": []string{"linux"}}
	if m == nil {
		writeJSON(w, doc)
		return
	}
	if m.Cfg.SSH.User != "" {
		doc["ssh_user"] = m.Cfg.SSH.User
	}
	doc["ssh_port"] = m.Cfg.SSH.Port
	doc["default_environment"] = m.Cfg.Defaults.Environment
	var profs []wizardProfile
	for name, p := range m.Cfg.Profiles {
		wp := wizardProfile{Name: name, Description: p.Description, OS: m.ProfileOS(name), Services: []wizardService{}}
		for _, sv := range m.ProfileServices(name) {
			ws := wizardService{Name: sv.Name, Check: sv.Check + sv.Command, Description: sv.Description}
			if c := m.Cfg.Checks[sv.Check]; ws.Description == "" && c != nil {
				ws.Description = c.Description
			}
			wp.Services = append(wp.Services, ws)
		}
		profs = append(profs, wp)
	}
	sort.Slice(profs, func(i, j int) bool {
		if (profs[i].Name == "linux") != (profs[j].Name == "linux") {
			return profs[i].Name == "linux"
		}
		return profs[i].Name < profs[j].Name
	})
	doc["profiles"] = profs
	var hgs, sgs []string
	for n := range m.HostGroups {
		hgs = append(hgs, n)
	}
	for n := range m.ServiceGroups {
		sgs = append(sgs, n)
	}
	sort.Strings(hgs)
	sort.Strings(sgs)
	doc["host_groups"], doc["service_groups"], doc["environments"] = hgs, sgs, sortedEnvNames(m)
	doc["connections"] = wizardConnections(m)
	writeJSON(w, doc)
}

// wizardConnections is what the wizard pre-fills for the other connection
// types: the global sections' settings, and the clusters a kubectl host can
// reuse.
func wizardConnections(m *config.Model) map[string]any {
	c := m.Cfg
	var clusters []string
	for _, k := range c.Kubernetes {
		if k != nil && k.Server == "" && !k.InCluster {
			clusters = append(clusters, k.Name)
		}
	}
	_, kerr := exec.LookPath(c.Kubectl.Binary)
	sshHosts := []string{} // jump host candidates
	for n, t := range m.HostConn {
		if t != nil && t.Type == "ssh" {
			sshHosts = append(sshHosts, n)
		}
	}
	sort.Strings(sshHosts)
	return map[string]any{
		"ssh_hosts": sshHosts,
		"docker":    map[string]any{"socket": c.Docker.Socket},
		"kubectl":   map[string]any{"namespace": c.Kubectl.Namespace, "context": c.Kubectl.Context, "clusters": clusters, "found": kerr == nil, "binary": c.Kubectl.Binary},
		"winrm": map[string]any{"user": c.WinRM.User, "password_env": c.WinRM.PasswordEnv, "port": c.WinRM.Port, "https": c.WinRM.HTTPS,
			"insecure": c.WinRM.Insecure, "auth": c.WinRM.Auth},
		"default_profiles": map[string][]string{"linux": {"linux"}, "windows": {"windows"}},
	}
}

type discoverReq struct {
	Addresses []string `json:"addresses"` // "host", "host:port", "[v6]:port"
	User      string   `json:"user"`
	Port      int      `json:"port"`
	Password  string   `json:"password"` // optional: one-time login, never stored
	// Optional: reach the hosts with docker, kubectl or winrm instead of
	// SSH. Addresses are then container names, pods (or namespace/pod) or
	// Windows hosts (host or host:port), and user, port and password are
	// not used.
	Conn *register.Conn `json:"connection,omitempty"`
	// Optional: reach the hosts through this jump host (ssh, docker and
	// kubectl): a host's name or [user@]address[:port].
	Via string `json:"via,omitempty"`
}

type discoverResult struct {
	Target      string          `json:"target"` // what was entered, to discover the host again
	Address     string          `json:"address"`
	Port        int             `json:"port"`
	Conn        *register.Conn  `json:"conn,omitempty"` // nil: SSH
	Via         string          `json:"via,omitempty"`  // SSH hosts: the jump host (docker, kubectl: in conn)
	OS          string          `json:"os"`             // linux | windows
	OK          bool            `json:"ok"`
	Error       string          `json:"error,omitempty"`
	ErrorKind   string          `json:"error_kind,omitempty"`
	Hint        string          `json:"hint,omitempty"`
	Name        string          `json:"name,omitempty"`         // suggested IANN name
	Exists      string          `json:"exists,omitempty"`       // a host with that name is defined here
	Replaces    bool            `json:"replaces,omitempty"`     // …and was registered by the wizard (it will be replaced)
	MonitoredAs string          `json:"monitored_as,omitempty"` // a host with this address already exists
	Facts       *register.Facts `json:"facts,omitempty"`
	Ports       []register.Port `json:"ports,omitempty"`
	TookMs      int64           `json:"took_ms"`
}

// splitAddress accepts "host", "host:port" and "[v6]:port".
func splitAddress(a string, defPort int) (string, int, error) {
	a = strings.TrimSpace(a)
	if h, p, err := net.SplitHostPort(a); err == nil {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", 0, fmt.Errorf("invalid port in %q", a)
		}
		return h, n, nil
	}
	return strings.Trim(a, "[]"), defPort, nil
}

func (s *Server) hostsDiscover(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var q discoverReq
	if err := readJSON(r, &q); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	var addrs []string
	for _, a := range q.Addresses {
		if a = strings.TrimSpace(a); a != "" {
			addrs = append(addrs, a)
		}
	}
	if len(addrs) == 0 {
		httpErr(w, http.StatusBadRequest, "enter at least one address")
		return
	}
	if len(addrs) > maxWizardHosts {
		httpErr(w, http.StatusBadRequest, fmt.Sprintf("at most %d hosts at a time", maxWizardHosts))
		return
	}
	m := s.Engine.Model()
	if q.Conn != nil && (q.Conn.Type == "" || q.Conn.Type == "ssh") {
		q.Conn = nil
	}
	if (q.Conn != nil || q.Via != "") && m == nil {
		httpErr(w, http.StatusServiceUnavailable, "the configuration is not loaded")
		return
	}
	via := strings.TrimSpace(q.Via)
	if err := register.ValidateVia(via); err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if q.Conn != nil {
		if err := q.Conn.SetVia(via); err != nil {
			httpErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	user, defPort := strings.TrimSpace(q.User), q.Port
	if user == "" {
		user = "iann"
		if m != nil && m.Cfg.SSH.User != "" {
			user = m.Cfg.SSH.User
		}
	}
	if defPort == 0 {
		defPort = 22
	}
	var reserved []string
	profile := "linux"
	if q.Conn.Windows() {
		profile = "windows"
	}
	for _, sv := range m.ProfileServices(profile) {
		reserved = append(reserved, sv.Name)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	out := make([]discoverResult, len(addrs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, a := range addrs {
		wg.Add(1)
		go func(i int, a string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if q.Conn != nil {
				out[i] = s.discoverConn(ctx, m, a, q.Conn, reserved)
			} else {
				out[i] = s.discoverOne(ctx, m, a, user, defPort, via, q.Password, reserved)
			}
		}(i, a)
	}
	wg.Wait()
	writeJSON(w, map[string]any{"results": out, "user": user})
}

func (s *Server) discoverOne(ctx context.Context, m *config.Model, a, user string, defPort int, via, password string, reserved []string) (res discoverResult) {
	start := time.Now()
	host, port, err := splitAddress(a, defPort)
	res = discoverResult{Target: a, Address: host, Port: port, Via: via, OS: "linux"}
	defer func() { res.TookMs = time.Since(start).Milliseconds() }()
	if err != nil {
		res.Error, res.ErrorKind = err.Error(), "config"
		return res
	}
	t, err := wizardSSHTarget(m, host, host, port, user, via)
	if err != nil {
		res.Error, res.ErrorKind = err.Error(), "config"
		return res
	}
	hctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	facts, err := register.Discover(hctx, s.SSH, t, password)
	if err != nil {
		res.Error = err.Error()
		var se *sshx.Error
		if errors.As(err, &se) {
			res.ErrorKind, res.Hint = se.Kind, se.Hint
		}
		if res.ErrorKind == status.ErrSSHAuth {
			if password == "" {
				res.Hint = "IANN's key is not installed for " + user + " on this host. Enter the password to install it, or check the user name."
			} else {
				res.Hint = "Wrong user or password, or the host does not allow password logins (PasswordAuthentication in sshd_config). " +
					"After a few wrong passwords some systems lock the account for a while (pam_faillock on Arch, RHEL, Fedora): wait, or run faillock --user " + user + " --reset on the host, then Retry."
			}
		}
		return res
	}
	res.OK, res.Facts = true, facts
	res.Name = register.NameFor(facts.Hostname, host)
	if via != "" {
		res.Ports = register.BehindJump(facts.Listeners, via)
	} else {
		res.Ports = register.Probe(hctx, host, facts.Listeners, 2*time.Second)
	}
	register.Suggest(res.Ports, port, reserved)
	s.markExisting(m, &res)
	return res
}

// containerID matches the hostname Docker gives a container by default.
var containerID = regexp.MustCompile(`^[0-9a-f]{12}$`)

// discoverConn discovers one host through a docker, kubectl or winrm
// connection: target is a container, a pod (or namespace/pod) or a Windows
// host (host or host:port).
func (s *Server) discoverConn(ctx context.Context, m *config.Model, target string, tmpl *register.Conn, reserved []string) (res discoverResult) {
	start := time.Now()
	res = discoverResult{Target: strings.TrimSpace(target), OS: "linux"}
	if tmpl.Windows() {
		res.OS = "windows"
	}
	defer func() { res.TookMs = time.Since(start).Milliseconds() }()
	c, addr, err := tmpl.ForTarget(target)
	if err != nil {
		res.Error, res.ErrorKind = err.Error(), "config"
		return res
	}
	res.Conn, res.Address = c, addr
	t, err := m.ConnFor(c.ConfigHost(register.NameFor("", addr), addr))
	if err != nil {
		res.Error, res.ErrorKind = err.Error(), "config"
		return res
	}
	hctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	fail := func(err error) discoverResult {
		res.Error = err.Error()
		var se *status.ExecError
		if errors.As(err, &se) {
			res.ErrorKind, res.Hint = se.Kind, se.Hint
		}
		return res
	}
	facts, err := register.DiscoverWith(hctx, func(ctx context.Context, cmd string) (status.ExecResult, error) {
		return s.Engine.Conns.Run(ctx, t, cmd)
	}, c.Windows())
	if err != nil {
		return fail(err)
	}
	hostname := facts.Hostname
	switch c.Type {
	case register.ConnDocker, register.ConnKubectl:
		// The port checks need an address: the container's name if IANN can
		// resolve it (a shared Docker network), else its IP address.
		wh, err := s.Engine.Conns.Locate(hctx, t)
		if err != nil {
			return fail(err)
		}
		if c.Type == register.ConnDocker && containerID.MatchString(hostname) {
			hostname = wh.Name // the default hostname: the container ID
		}
		name := c.Type == register.ConnDocker && resolves(hctx, wh.Name)
		switch {
		case c.Via() != "":
			// Behind a jump host: the port checks can't reach it anyway.
		case name:
			res.Address = wh.Name
		case len(wh.IPs) > 0:
			res.Address = wh.IPs[0]
		}
	}
	res.OK, res.Facts = true, facts
	res.Name = register.NameFor(hostname, addr)
	if c.Via() != "" {
		res.Ports = register.BehindJump(facts.Listeners, c.Via())
	} else {
		res.Ports = register.Probe(hctx, res.Address, facts.Listeners, 2*time.Second)
	}
	if c.Windows() {
		register.SuggestWindows(res.Ports, reserved)
	} else {
		register.Suggest(res.Ports, 0, reserved)
	}
	s.markExisting(m, &res)
	return res
}

// resolves reports whether IANN can look name up in DNS (quickly).
func resolves(ctx context.Context, name string) bool {
	if name == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	a, err := net.DefaultResolver.LookupHost(ctx, name)
	return err == nil && len(a) > 0
}

// markExisting notes hosts that are already monitored, by name or address.
func (s *Server) markExisting(m *config.Model, res *discoverResult) {
	host := res.Address
	if m != nil {
		if h, ok := m.Hosts[res.Name]; ok {
			res.Exists, res.Replaces = h.Src.String(), s.isRegistered(h)
		}
		for _, hn := range m.HostOrder {
			if h := m.Hosts[hn]; strings.EqualFold(h.Address, host) && hn != res.Name {
				res.MonitoredAs = hn
			}
		}
	}
}

type registerReq struct {
	User         string         `json:"user"`
	Port         int            `json:"port"`
	Password     string         `json:"password"`    // used once to install the key, never stored
	InstallKey   bool           `json:"install_key"` // install IANN's key with the password
	Environment  string         `json:"environment"`
	HostGroups   []string       `json:"host_groups"`
	ServiceGroup string         `json:"service_group"`
	Profiles     []string       `json:"profiles"`
	Exclude      []string       `json:"exclude"`
	Via          string         `json:"via"` // jump host for every host (ssh, docker, kubectl)
	Hosts        []registerHost `json:"hosts"`
	DryRun       bool           `json:"dry_run"` // only return the YAML that would be written
}

// registerHost is one host to register.
type registerHost struct {
	Name        string                 `json:"name"`
	Address     string                 `json:"address"`
	Port        int                    `json:"port"`
	Description string                 `json:"description"`
	Services    []register.PortService `json:"services"`
	Conn        *register.Conn         `json:"conn,omitempty"` // docker, kubectl or winrm, from discovery; nil: SSH
	// Optional: this host's own placement. Left out (null), the host
	// takes the request's environment, host_groups and service_group;
	// given, even empty ([] or ""), it replaces them.
	Environment  *string   `json:"environment,omitempty"`
	HostGroups   *[]string `json:"host_groups,omitempty"`
	ServiceGroup *string   `json:"service_group,omitempty"`
}

type registerResult struct {
	Name         string `json:"name"`
	OK           bool   `json:"ok"`
	KeyInstalled bool   `json:"key_installed"`
	Passwordless bool   `json:"passwordless"` // logged in with IANN's key alone
	Connected    bool   `json:"connected"`    // docker, kubectl, winrm: the connection works
	Services     int    `json:"services"`
	Error        string `json:"error,omitempty"`
	Hint         string `json:"hint,omitempty"`
}

func (s *Server) hostsRegister(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var q registerReq
	if err := readJSON(r, &q); err != nil {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	if len(q.Hosts) == 0 {
		httpErr(w, http.StatusBadRequest, "no hosts to register")
		return
	}
	if len(q.Hosts) > maxWizardHosts {
		httpErr(w, http.StatusBadRequest, fmt.Sprintf("at most %d hosts at a time", maxWizardHosts))
		return
	}
	m := s.Engine.Model()
	user := strings.TrimSpace(q.User)
	if user == "" {
		user = "iann"
		if m != nil && m.Cfg.SSH.User != "" {
			user = m.Cfg.SSH.User
		}
	}
	s.hostsMu.Lock()
	defer s.hostsMu.Unlock()
	doc, prev, err := register.Load(s.Engine.HostsFile())
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	regs := make([]register.Host, len(q.Hosts))
	seen := map[string]bool{}
	for i, h := range q.Hosts {
		env, groups, sg := q.Environment, q.HostGroups, q.ServiceGroup
		if h.Environment != nil {
			env = *h.Environment
		}
		if h.HostGroups != nil {
			groups = *h.HostGroups
		}
		if h.ServiceGroup != nil {
			sg = *h.ServiceGroup
		}
		env = strings.TrimSpace(env)
		if env != "" && !u.CanSeeEnv(env) {
			httpErr(w, http.StatusForbidden, "you cannot add hosts to environment "+env)
			return
		}
		reg := register.Host{Name: strings.TrimSpace(h.Name), Address: strings.TrimSpace(h.Address), Port: h.Port, User: user,
			Environment: env, Description: h.Description, Groups: cleanList(groups), ServiceGroup: strings.TrimSpace(sg),
			Profiles: q.Profiles, Exclude: q.Exclude, Services: h.Services, Conn: h.Conn}
		if reg.Conn != nil && (reg.Conn.Type == "" || reg.Conn.Type == "ssh") {
			reg.Conn = nil
		}
		if via := strings.TrimSpace(q.Via); reg.Conn == nil {
			reg.Via = via
		} else if err := reg.Conn.SetVia(via); err != nil {
			httpErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if reg.Port == 0 {
			reg.Port = q.Port
		}
		if err := reg.Validate(); err != nil {
			httpErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if seen[reg.Name] {
			httpErr(w, http.StatusBadRequest, fmt.Sprintf("two hosts are called %q: rename one", reg.Name))
			return
		}
		seen[reg.Name] = true
		if m != nil {
			if ex, ok := m.Hosts[reg.Name]; ok && !s.isRegistered(ex) {
				httpErr(w, http.StatusConflict, fmt.Sprintf("a host named %q is already defined in %s: choose another name", reg.Name, ex.Src))
				return
			}
		}
		regs[i] = reg
	}
	if q.DryRun {
		for _, reg := range regs {
			_ = doc.Put(reg)
		}
		b, err := doc.Bytes()
		if err != nil {
			httpErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, map[string]any{"yaml": string(b), "file": s.hostsFile()})
		return
	}

	// Install the key (if asked) and prove that IANN can log in without a
	// password before a host is registered.
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	results := make([]registerResult, len(regs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i := range regs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = s.prepareHost(ctx, m, regs[i], q.Password, q.InstallKey)
		}(i)
	}
	wg.Wait()
	var added []string
	for i, reg := range regs {
		if !results[i].OK {
			continue
		}
		if err := doc.Put(reg); err != nil {
			results[i].OK, results[i].Error = false, err.Error()
			continue
		}
		added = append(added, reg.Name)
	}
	if len(added) == 0 {
		writeJSON(w, map[string]any{"ok": false, "results": results, "file": s.hostsFile()})
		return
	}
	if err := doc.Save(s.Engine.HostsFile()); err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	probs := s.Engine.Reload(u.Username)
	if probs.HasErrors() {
		// Never leave IANN on a broken configuration: undo.
		_ = register.WriteFile(s.Engine.HostsFile(), prev)
		s.Engine.Reload(u.Username)
		var msgs []string
		for _, p := range probs {
			if p.Severity == "error" {
				msgs = append(msgs, p.String())
			}
		}
		httpErr(w, http.StatusBadRequest, "the hosts were not added: "+strings.Join(msgs, "; "))
		return
	}
	nm := s.Engine.Model()
	for i, reg := range regs {
		if !results[i].OK {
			continue
		}
		keys := []string{}
		for _, o := range nm.Objects {
			if o.Host == reg.Name {
				keys = append(keys, o.Key)
				if o.Kind == "service" {
					results[i].Services++
				}
			}
		}
		s.Engine.Recheck(keys...)
		s.Engine.AddEvent(engine.Event{Type: "config", Host: reg.Name, Env: nm.Hosts[reg.Name].Environment, User: u.Username,
			Message: fmt.Sprintf("host %s registered with the host wizard (%d services)", reg.Name, results[i].Services)})
	}
	auditAs(r, "", keyList(added), fmt.Sprintf("%d of %d added", len(added), len(regs)))
	writeJSON(w, map[string]any{"ok": len(added) == len(regs), "results": results, "added": added, "file": s.hostsFile()})
}

// prepareHost installs IANN's key (when asked) and checks that a key-only
// login works.
func (s *Server) prepareHost(ctx context.Context, m *config.Model, reg register.Host, password string, install bool) registerResult {
	res := registerResult{Name: reg.Name}
	if reg.Conn != nil {
		return s.testConn(ctx, m, reg)
	}
	port := reg.Port
	if port == 0 {
		port = 22
	}
	fail := func(err error) registerResult {
		res.Error = err.Error()
		var se *sshx.Error
		if errors.As(err, &se) {
			res.Hint = se.Hint
		}
		return res
	}
	t, err := wizardSSHTarget(m, reg.Name, reg.Address, port, reg.User, reg.Via)
	if err != nil {
		return fail(err)
	}
	if install && password != "" {
		hctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := s.SSH.Install(hctx, t, password)
		cancel()
		if err != nil {
			return fail(fmt.Errorf("installing IANN's key: %w", err))
		}
		res.KeyInstalled = true
	}
	hctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := s.SSH.Exec(hctx, t, "", "echo IANN_OK")
	if err != nil || !strings.Contains(out.Stdout, "IANN_OK") {
		if err == nil {
			err = fmt.Errorf("unexpected output %q", strings.TrimSpace(out.Stdout))
		}
		res = fail(fmt.Errorf("logging in with IANN's key: %w", err))
		if res.Hint == "" || !install {
			res.Hint = "Choose \"Password\" so IANN installs its key, or add IANN's public key to ~" + reg.User + "/.ssh/authorized_keys on the host."
		}
		return res
	}
	res.OK, res.Passwordless = true, true
	return res
}

// wizardSSHTarget is how the wizard logs in to a host it is adding: the
// global ssh: settings, and the jump host if via is set (resolved like the
// configuration would: a host's name or [user@]address[:port]).
func wizardSSHTarget(m *config.Model, name, address string, port int, user, via string) (*config.SSHTarget, error) {
	if via == "" || m == nil {
		t := &config.SSHTarget{Host: name, Address: address, Port: port, User: user, UseAgent: true}
		if m != nil {
			t.KeyFile, t.UseAgent = m.Cfg.SSH.KeyFile, m.Cfg.SSH.UseAgent == nil || *m.Cfg.SSH.UseAgent
		}
		return t, nil
	}
	ct, err := m.ConnFor(config.Host{Name: name, Address: address, Connection: "ssh",
		SSH: &config.HostSSH{User: user, Port: port, Via: via}})
	if err != nil {
		return nil, err
	}
	if ct.SSH == nil {
		return nil, fmt.Errorf("%s: no SSH connection", name)
	}
	return ct.SSH, nil
}

// testConn checks that IANN can run commands through a docker, kubectl or
// winrm connection before the host is registered.
func (s *Server) testConn(ctx context.Context, m *config.Model, reg register.Host) registerResult {
	res := registerResult{Name: reg.Name}
	t, err := m.ConnFor(reg.Conn.ConfigHost(reg.Name, reg.Address))
	if err != nil {
		res.Error = err.Error()
		return res
	}
	hctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := s.Engine.Conns.Test(hctx, t); err != nil {
		res.Error = err.Error()
		var se *status.ExecError
		if errors.As(err, &se) {
			res.Hint = se.Hint
		}
		return res
	}
	res.OK, res.Connected = true, true
	return res
}

func (s *Server) hostsRemove(w http.ResponseWriter, r *http.Request, u *auth.User) {
	name := r.PathValue("name")
	if m := s.Engine.Model(); m != nil {
		if h, ok := m.Hosts[name]; ok && !u.CanSeeEnv(h.Environment) {
			httpErr(w, http.StatusNotFound, "no such host")
			return
		}
	}
	s.hostsMu.Lock()
	defer s.hostsMu.Unlock()
	doc, prev, err := register.Load(s.Engine.HostsFile())
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !doc.Remove(name) {
		httpErr(w, http.StatusBadRequest, fmt.Sprintf("%q was not added with the host wizard (it is defined in your configuration files)", name))
		return
	}
	if err := doc.Save(s.Engine.HostsFile()); err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if probs := s.Engine.Reload(u.Username); probs.HasErrors() {
		_ = register.WriteFile(s.Engine.HostsFile(), prev)
		s.Engine.Reload(u.Username)
		httpErr(w, http.StatusBadRequest, "the host was not removed: the configuration would have errors")
		return
	}
	s.Engine.AddEvent(engine.Event{Type: "config", Host: name, User: u.Username, Message: "host " + name + " removed with the host wizard"})
	writeJSON(w, map[string]any{"ok": true})
}

// cleanList trims names and drops empty and repeated ones.
func cleanList(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
