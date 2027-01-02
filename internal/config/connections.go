package config

import (
	"fmt"
	"maps"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ConnTarget is a host's effective connection: how IANN reaches it to run
// its checks. Exactly one of the type's fields is set. Hosts that run their
// checks on the IANN server (connection: local, or nothing configured) have
// none.
type ConnTarget struct {
	Type    string         `json:"type"` // ssh | docker | kubectl | winrm
	Host    string         `json:"host"`
	SSH     *SSHTarget     `json:"ssh,omitempty"`
	Docker  *DockerTarget  `json:"docker,omitempty"`
	Kubectl *KubectlTarget `json:"kubectl,omitempty"`
	WinRM   *WinRMTarget   `json:"winrm,omitempty"`
}

// OS is the target's operating system family: windows for winrm, linux
// (any Unix with a POSIX shell) otherwise.
func (t *ConnTarget) OS() string {
	if t.Type == "winrm" {
		return "windows"
	}
	return "linux"
}

// String is a URL-like label, shown as where a check ran.
func (t *ConnTarget) String() string {
	switch t.Type {
	case "ssh":
		return fmt.Sprintf("ssh://%s@%s", t.SSH.User, t.SSH.HostPort()) + t.SSH.Route()
	case "docker":
		s := "docker://" + t.Docker.Container
		if t.Docker.User != "" {
			s = "docker://" + t.Docker.User + "@" + t.Docker.Container
		}
		return s + viaLabel(t.Docker.Via)
	case "kubectl":
		s := "kubectl://" + t.Kubectl.Namespace + "/" + t.Kubectl.Pod
		if t.Kubectl.Container != "" {
			s += "/" + t.Kubectl.Container
		}
		return s + viaLabel(t.Kubectl.Via)
	case "winrm":
		scheme := "winrm"
		if t.WinRM.HTTPS {
			scheme = "winrms"
		}
		return fmt.Sprintf("%s://%s@%s:%d", scheme, t.WinRM.User, t.WinRM.Address, t.WinRM.Port)
	}
	return t.Type
}

// viaLabel is " via ssh://user@host:port…" for a tunnelled connection.
func viaLabel(v *SSHTarget) string {
	if v == nil {
		return ""
	}
	return " via ssh://" + v.User + "@" + v.HostPort() + v.Route()
}

// DockerTarget runs commands in a container with the Docker Engine API.
type DockerTarget struct {
	Container string `json:"container"`
	User      string `json:"user,omitempty"`
	Socket    string `json:"socket"` // with Via: the socket or address on the via host
	// Via is the SSH host the Docker API is reached through. Nil: directly.
	Via *SSHTarget `json:"via,omitempty"`
}

// KubectlTarget runs commands in a pod with kubectl exec.
type KubectlTarget struct {
	Pod        string `json:"pod"`
	Namespace  string `json:"namespace"`
	Container  string `json:"container,omitempty"`
	Context    string `json:"context,omitempty"`
	Kubeconfig string `json:"kubeconfig,omitempty"`
	Binary     string `json:"binary"`
	// Via is the SSH host kubectl reaches the API server through (a SOCKS5
	// proxy IANN runs over the SSH connection). Nil: directly.
	Via *SSHTarget `json:"via,omitempty"`
}

// WinRMTarget runs PowerShell on a Windows host over WinRM.
type WinRMTarget struct {
	Address        string        `json:"address"`
	Port           int           `json:"port"`
	User           string        `json:"user"`
	PasswordEnv    string        `json:"password_env"`
	HTTPS          bool          `json:"https"`
	Insecure       bool          `json:"insecure,omitempty"`
	CAFile         string        `json:"ca_file,omitempty"`
	Auth           string        `json:"auth"`
	ConnectTimeout time.Duration `json:"-"`
}

// Password reads the WinRM password from its environment variable.
func (t *WinRMTarget) Password() string { return os.Getenv(t.PasswordEnv) }

// connectionDefaults checks and completes the global connection settings.
func (r *resolver) connectionDefaults() {
	d := &r.cfg.Defaults
	if d.Connection != "" && !slices.Contains(ConnectionTypes, d.Connection) {
		r.errf(Source{}, "defaults", "use "+strings.Join(ConnectionTypes, ", "), "invalid connection %q", d.Connection)
		d.Connection = ""
	}
	if r.cfg.SSH.EnableForAllHosts {
		if d.Connection == "" {
			d.Connection = "ssh"
		}
		r.deprecated(Source{}, "ssh.enable_for_all_hosts")
	}
	if r.cfg.Docker.Socket == "" {
		r.cfg.Docker.Socket = "unix:///var/run/docker.sock"
		if h := os.Getenv("DOCKER_HOST"); h != "" {
			r.cfg.Docker.Socket = h
		}
	}
	r.checkSocket(Source{}, "docker", r.cfg.Docker.Socket)
	k := &r.cfg.Kubectl
	if k.Binary == "" {
		k.Binary = "kubectl"
	}
	if k.Namespace == "" {
		k.Namespace = "default"
	}
	w := &r.cfg.WinRM
	if w.Auth == "" {
		w.Auth = "ntlm"
	}
	if w.Auth != "ntlm" && w.Auth != "basic" {
		r.errf(Source{}, "winrm", "use ntlm or basic", "invalid auth %q", w.Auth)
		w.Auth = "ntlm"
	}
	if w.ConnectTimeout == 0 {
		w.ConnectTimeout = Duration(10 * time.Second)
	}
}

func (r *resolver) checkSocket(src Source, obj, s string) {
	if !strings.HasPrefix(s, "unix://") && !strings.HasPrefix(s, "tcp://") && !strings.HasPrefix(s, "/") {
		r.errf(src, obj, "use unix:///var/run/docker.sock, a socket path, or tcp://host:2375", "invalid docker socket %q", s)
	}
}

// connection works out a host's connection and records it in the model.
func (r *resolver) connection(h *Host) {
	obj := "host " + h.Name
	blocks := map[string]bool{"ssh": h.SSH != nil, "docker": h.Docker != nil, "kubectl": h.Kubectl != nil, "winrm": h.WinRM != nil}
	var given []string
	for _, t := range ConnectionTypes {
		if blocks[t] {
			given = append(given, t)
		}
	}
	typ := h.Connection
	h.connSet = typ != ""
	switch {
	case typ != "":
		if !slices.Contains(ConnectionTypes, typ) {
			r.errf(h.Src, obj, "use "+strings.Join(ConnectionTypes, ", "), "invalid connection %q", typ)
			return
		}
		for _, b := range given {
			if b != typ {
				r.errf(h.Src, obj, fmt.Sprintf("remove the '%s:' block, or set connection: %s", b, b), "connection is %s, but the host has a '%s:' block", typ, b)
				return
			}
		}
	case len(given) > 1:
		r.errf(h.Src, obj, "choose one with 'connection:' and remove the other blocks", "the host has several connection blocks (%s)", strings.Join(given, ", "))
		return
	case len(given) == 1:
		typ = given[0]
	default:
		typ = r.cfg.Defaults.Connection
	}
	if typ == "ssh" && h.SSH != nil && h.SSH.Enabled != nil && !*h.SSH.Enabled {
		typ = "local" // ssh: { enabled: false }: opt out of defaults.connection
	}
	if typ == "" {
		typ = "local"
	}
	h.Connection = typ
	t := &ConnTarget{Type: typ, Host: h.Name}
	switch typ {
	case "local":
		return
	case "ssh":
		t.SSH = r.sshTarget(h)
		r.m.HostSSH[h.Name] = t.SSH
	case "docker":
		g := r.cfg.Docker
		d := &DockerTarget{Container: h.Address, Socket: g.Socket}
		if b := h.Docker; b != nil {
			d.Container = first(b.Container, d.Container)
			d.User = b.User
			if b.Via != "" {
				// The socket is on the via host: IANN's own docker.socket
				// (or DOCKER_HOST) says nothing about it.
				d.Socket = "unix:///var/run/docker.sock"
				r.via(h, "docker.via", b.Via, func(v *SSHTarget) { d.Via = v })
			}
			if b.Socket != "" {
				d.Socket = b.Socket
				r.checkSocket(h.Src, obj, b.Socket)
			}
		}
		t.Docker = d
	case "kubectl":
		g := r.cfg.Kubectl
		k := &KubectlTarget{Pod: h.Address, Namespace: g.Namespace, Context: g.Context, Kubeconfig: g.Kubeconfig, Binary: g.Binary}
		if b := h.Kubectl; b != nil {
			if b.Cluster != "" {
				var kc *KubeCluster
				for _, c := range r.cfg.Kubernetes {
					if c != nil && c.Name == b.Cluster {
						kc = c
					}
				}
				if kc == nil {
					r.errf(h.Src, obj, "name a cluster from the kubernetes: section", "kubectl.cluster %q is not defined", b.Cluster)
					return
				}
				if kc.Server != "" || kc.InCluster {
					r.errf(h.Src, obj, "give the host kubectl.kubeconfig and kubectl.context instead", "kubectl.cluster %q has no kubeconfig to use (it is set up with server or in_cluster)", b.Cluster)
					return
				}
				k.Context, k.Kubeconfig = first(kc.Context, k.Context), first(kc.Kubeconfig, k.Kubeconfig)
			}
			k.Pod = first(b.Pod, k.Pod)
			k.Namespace = first(b.Namespace, k.Namespace)
			k.Container = b.Container
			k.Context = first(b.Context, k.Context)
			k.Kubeconfig = first(b.Kubeconfig, k.Kubeconfig)
			if b.Via != "" {
				r.via(h, "kubectl.via", b.Via, func(v *SSHTarget) { k.Via = v })
			}
		}
		t.Kubectl = k
	case "winrm":
		g := r.cfg.WinRM
		w := &WinRMTarget{Address: h.Address, Port: g.Port, User: g.User, PasswordEnv: g.PasswordEnv, HTTPS: g.HTTPS, Insecure: g.Insecure,
			CAFile: g.CAFile, Auth: g.Auth, ConnectTimeout: g.ConnectTimeout.D()}
		if b := h.WinRM; b != nil {
			w.User = first(b.User, w.User)
			w.PasswordEnv = first(b.PasswordEnv, w.PasswordEnv)
			if b.Port != 0 {
				w.Port = b.Port
			}
			if b.HTTPS != nil {
				w.HTTPS = *b.HTTPS
			}
			if b.Insecure != nil {
				w.Insecure = *b.Insecure
			}
			if b.Auth != "" {
				if b.Auth != "ntlm" && b.Auth != "basic" {
					r.errf(h.Src, obj, "use ntlm or basic", "invalid winrm.auth %q", b.Auth)
					return
				}
				w.Auth = b.Auth
			}
		}
		if w.Port == 0 {
			w.Port = 5985
			if w.HTTPS {
				w.Port = 5986
			}
		}
		if w.User == "" {
			r.errf(h.Src, obj, "set winrm.user on the host or in the winrm: section", "no WinRM user")
			return
		}
		if w.PasswordEnv == "" {
			r.errf(h.Src, obj, "set winrm.password_env to the environment variable that holds the password", "no WinRM password")
			return
		}
		if os.Getenv(w.PasswordEnv) == "" {
			r.warnf(h.Src, obj, "export "+w.PasswordEnv+" in IANN's environment (e.g. in the systemd unit)", "environment variable %s (the WinRM password) is not set", w.PasswordEnv)
		}
		if w.Auth == "basic" && !w.HTTPS {
			r.warnf(h.Src, obj, "use https: true, or auth: ntlm (which encrypts messages over HTTP)",
				"WinRM basic authentication over HTTP sends the password in the clear, and Windows refuses it unless AllowUnencrypted is set")
		}
		t.WinRM = w
	}
	r.m.HostConn[h.Name] = t
}

func (r *resolver) sshTarget(h *Host) *SSHTarget {
	g := r.cfg.SSH
	t := &SSHTarget{Host: h.Name, Address: h.Address, Port: g.Port, User: g.User, KeyFile: g.KeyFile, PasswordEnv: g.PasswordEnv, UseAgent: g.UseAgent == nil || *g.UseAgent}
	if b := h.SSH; b != nil {
		if b.Port != 0 {
			t.Port = b.Port
		}
		t.User = first(b.User, t.User)
		t.KeyFile = first(b.KeyFile, t.KeyFile)
		t.PasswordEnv = first(b.PasswordEnv, t.PasswordEnv)
		if b.Via != "" {
			r.via(h, "ssh.via", b.Via, func(v *SSHTarget) { t.Via = v })
		}
	}
	if t.User == "" {
		t.User = "iann"
		r.warnf(h.Src, "host "+h.Name, "set ssh.user globally or per host", "no SSH user configured, defaulting to 'iann'")
	}
	return t
}

func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// ConnFor works out the connection h would have in this configuration,
// without adding h to the model: the host wizard uses it to reach hosts
// before it registers them. Errors in h's connection settings come back as
// an error; warnings (an unset password variable) are left to the
// connection to report when it is used.
func (m *Model) ConnFor(h Host) (*ConnTarget, error) {
	if m == nil || m.Cfg == nil {
		return nil, fmt.Errorf("the configuration is not loaded")
	}
	// The model's hosts and SSH targets, so that via: can name them.
	tmp := &Model{Cfg: m.Cfg, Hosts: map[string]*Host{}, HostSSH: map[string]*SSHTarget{}, HostConn: map[string]*ConnTarget{}}
	maps.Copy(tmp.Hosts, m.Hosts)
	maps.Copy(tmp.HostSSH, m.HostSSH)
	r := &resolver{m: tmp, cfg: m.Cfg}
	r.connection(&h)
	r.resolveVia()
	for _, p := range tmp.Problems {
		if p.Severity == "error" {
			msg := p.Message
			if p.Hint != "" {
				msg += " (" + p.Hint + ")"
			}
			return nil, fmt.Errorf("%s", msg)
		}
	}
	t := tmp.HostConn[h.Name]
	if t == nil {
		return nil, fmt.Errorf("host %s has no connection: it would run its checks on the IANN server", h.Name)
	}
	return t, nil
}

// via is the host's via: setting for its connection, or "".
func (h *Host) via() string {
	switch {
	case h.Connection == "ssh" && h.SSH != nil:
		return h.SSH.Via
	case h.Connection == "docker" && h.Docker != nil:
		return h.Docker.Via
	case h.Connection == "kubectl" && h.Kubectl != nil:
		return h.Kubectl.Via
	}
	return ""
}

// pendingVia is a via: setting, resolved by resolveVia once every host's
// connection is known (it may name a host defined further down).
type pendingVia struct {
	host  *Host
	field string // ssh.via, docker.via, kubectl.via
	spec  string
	set   func(*SSHTarget)
}

func (r *resolver) via(h *Host, field, spec string, set func(*SSHTarget)) {
	r.vias = append(r.vias, pendingVia{host: h, field: field, spec: strings.TrimSpace(spec), set: set})
}

// resolveVia sets the jump host of every connection with via: the SSH
// connection of the host it names, or an address. Loops are errors.
func (r *resolver) resolveVia() {
	for _, p := range r.vias {
		if t := r.viaTarget(p); t != nil {
			p.set(t)
		}
	}
	vias := r.vias
	r.vias = nil
	for _, p := range vias {
		h := p.host
		t := r.m.HostSSH[h.Name]
		if t == nil || p.field != "ssh.via" {
			continue
		}
		seen := map[*SSHTarget]bool{t: true}
		for v := t.Via; v != nil; v = v.Via {
			if seen[v] {
				r.errf(h.Src, "host "+h.Name, "a host's via chain must end at a host IANN reaches directly", "ssh.via of %s loops back to itself", h.Name)
				t.Via = nil
				break
			}
			seen[v] = true
		}
	}
}

func (r *resolver) viaTarget(p pendingVia) *SSHTarget {
	h, obj := p.host, "host "+p.host.Name
	if p.spec == h.Name {
		r.errf(h.Src, obj, "name another host, the one that can reach "+h.Name, "%s can't be %s's own %s", h.Name, h.Name, p.field)
		return nil
	}
	if t, ok := r.m.HostSSH[p.spec]; ok {
		return t
	}
	if o, ok := r.m.Hosts[p.spec]; ok {
		r.errf(h.Src, obj, "a jump host must be one IANN reaches with ssh: give "+p.spec+" an ssh connection, or use its address",
			"%s names %s, which connects with %s, not ssh", p.field, p.spec, o.Connection)
		return nil
	}
	// [user@]address[:port], with the global ssh: settings.
	g := r.cfg.SSH
	t := &SSHTarget{Port: g.Port, User: g.User, KeyFile: g.KeyFile, PasswordEnv: g.PasswordEnv, UseAgent: g.UseAgent == nil || *g.UseAgent}
	addr := p.spec
	if u, rest, ok := strings.Cut(addr, "@"); ok {
		t.User, addr = u, rest
	}
	if hst, port, err := net.SplitHostPort(addr); err == nil {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			r.errf(h.Src, obj, "use host:port with a port from 1 to 65535", "%s %q has an invalid port", p.field, p.spec)
			return nil
		}
		addr, t.Port = hst, n
	} else {
		addr = strings.Trim(addr, "[]") // [::1] without a port
	}
	if addr == "" || strings.ContainsAny(addr, " /") || t.User == "" && strings.Contains(p.spec, "@") {
		r.errf(h.Src, obj, "name an ssh host from the configuration, or give [user@]address[:port]", "invalid %s %q", p.field, p.spec)
		return nil
	}
	if t.User == "" {
		t.User = "iann"
	}
	if t.Port == 0 {
		t.Port = 22
	}
	t.Host, t.Address = addr, addr
	return t
}
