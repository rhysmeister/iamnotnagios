package register

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/status"
)

// Connection types the wizard can register besides SSH.
const (
	ConnDocker  = "docker"
	ConnKubectl = "kubectl"
	ConnWinRM   = "winrm"
)

// Conn is how the wizard reaches a host that does not use SSH, and the
// block it writes for it in data/hosts.yaml. A nil *Conn means SSH.
type Conn struct {
	Type    string        `json:"type"` // docker | kubectl | winrm
	Docker  *DockerEntry  `json:"docker,omitempty"`
	Kubectl *KubectlEntry `json:"kubectl,omitempty"`
	WinRM   *WinRMEntry   `json:"winrm,omitempty"`
}

// DockerEntry is a host's docker: block.
type DockerEntry struct {
	Container string `yaml:"container" json:"container"`
	User      string `yaml:"user,omitempty" json:"user,omitempty"`
	Socket    string `yaml:"socket,omitempty" json:"socket,omitempty"`
	Via       string `yaml:"via,omitempty" json:"via,omitempty"` // jump host
}

// KubectlEntry is a host's kubectl: block.
type KubectlEntry struct {
	Pod       string `yaml:"pod" json:"pod"`
	Namespace string `yaml:"namespace,omitempty" json:"namespace,omitempty"`
	Container string `yaml:"container,omitempty" json:"container,omitempty"`
	Cluster   string `yaml:"cluster,omitempty" json:"cluster,omitempty"`
	Via       string `yaml:"via,omitempty" json:"via,omitempty"` // jump host
}

// WinRMEntry is a host's winrm: block. https is always written, so the
// host does not depend on the winrm: section for it.
type WinRMEntry struct {
	User        string `yaml:"user" json:"user"`
	PasswordEnv string `yaml:"password_env" json:"password_env"`
	Port        int    `yaml:"port,omitempty" json:"port,omitempty"`
	HTTPS       bool   `yaml:"https" json:"https"`
	Insecure    bool   `yaml:"insecure,omitempty" json:"insecure,omitempty"`
	Auth        string `yaml:"auth,omitempty" json:"auth,omitempty"`
}

var (
	envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	k8sNameRe = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)
	ctrNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
)

// Windows reports whether the host runs Windows (winrm).
func (c *Conn) Windows() bool { return c != nil && c.Type == ConnWinRM }

// Validate checks the connection settings of one host.
func (c *Conn) Validate() error {
	if c == nil {
		return nil
	}
	switch c.Type {
	case ConnDocker:
		d := c.Docker
		if d == nil || !ctrNameRe.MatchString(d.Container) {
			return fmt.Errorf("docker: invalid container name %q", ptrField(d != nil, func() string { return d.Container }))
		}
		if d.Socket != "" && !strings.HasPrefix(d.Socket, "unix://") && !strings.HasPrefix(d.Socket, "tcp://") && !strings.HasPrefix(d.Socket, "/") {
			return fmt.Errorf("docker: invalid socket %q (use unix:///var/run/docker.sock, a socket path or tcp://host:2375)", d.Socket)
		}
		if c.Kubectl != nil || c.WinRM != nil {
			return fmt.Errorf("docker: settings of another connection type given")
		}
		if err := ValidateVia(d.Via); err != nil {
			return fmt.Errorf("docker: %v", err)
		}
	case ConnKubectl:
		k := c.Kubectl
		if k == nil || !k8sNameRe.MatchString(k.Pod) {
			return fmt.Errorf("kubectl: invalid pod name %q", ptrField(k != nil, func() string { return k.Pod }))
		}
		if k.Namespace != "" && !k8sNameRe.MatchString(k.Namespace) {
			return fmt.Errorf("kubectl: invalid namespace %q", k.Namespace)
		}
		if k.Container != "" && !k8sNameRe.MatchString(k.Container) {
			return fmt.Errorf("kubectl: invalid container name %q", k.Container)
		}
		if c.Docker != nil || c.WinRM != nil {
			return fmt.Errorf("kubectl: settings of another connection type given")
		}
		if err := ValidateVia(k.Via); err != nil {
			return fmt.Errorf("kubectl: %v", err)
		}
	case ConnWinRM:
		w := c.WinRM
		if w == nil || strings.TrimSpace(w.User) == "" {
			return fmt.Errorf("winrm: no user")
		}
		if !envNameRe.MatchString(w.PasswordEnv) {
			return fmt.Errorf("winrm: %q is not an environment variable name: give the variable that holds the password, not the password", w.PasswordEnv)
		}
		if w.Port < 0 || w.Port > 65535 {
			return fmt.Errorf("winrm: invalid port %d", w.Port)
		}
		if w.Auth != "" && w.Auth != "ntlm" && w.Auth != "basic" {
			return fmt.Errorf("winrm: invalid auth %q (use ntlm or basic)", w.Auth)
		}
		if c.Docker != nil || c.Kubectl != nil {
			return fmt.Errorf("winrm: settings of another connection type given")
		}
	default:
		return fmt.Errorf("unknown connection type %q (use ssh, docker, kubectl or winrm)", c.Type)
	}
	return nil
}

// viaRe matches a via: setting: a host name, or [user@]address[:port]
// (an IPv6 address in brackets). The configuration checks the rest.
var viaRe = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9._-]*@)?[A-Za-z0-9\[][A-Za-z0-9._:\[\]-]*$`)

// ValidateVia checks a via: setting ("" is none).
func ValidateVia(via string) error {
	if via != "" && !viaRe.MatchString(via) {
		return fmt.Errorf("invalid jump host %q: give a host's name or [user@]address[:port]", via)
	}
	return nil
}

// Via is the connection's jump host, or "".
func (c *Conn) Via() string {
	switch {
	case c == nil:
	case c.Type == ConnDocker && c.Docker != nil:
		return c.Docker.Via
	case c.Type == ConnKubectl && c.Kubectl != nil:
		return c.Kubectl.Via
	}
	return ""
}

// SetVia sets the connection's jump host. WinRM has none.
func (c *Conn) SetVia(via string) error {
	switch {
	case via == "":
	case c.Type == ConnDocker && c.Docker != nil:
		c.Docker.Via = via
	case c.Type == ConnKubectl && c.Kubectl != nil:
		c.Kubectl.Via = via
	default:
		return fmt.Errorf("%s connections can't use a jump host: only ssh, docker and kubectl can", c.Type)
	}
	return nil
}

func ptrField(ok bool, f func() string) string {
	if ok {
		return f()
	}
	return ""
}

// ConfigHost is the host as IANN's configuration would hold it, for
// config.Model.ConnFor.
func (c *Conn) ConfigHost(name, address string) config.Host {
	h := config.Host{Name: name, Address: address, Connection: c.Type}
	switch c.Type {
	case ConnDocker:
		h.Docker = &config.HostDocker{Container: c.Docker.Container, User: c.Docker.User, Socket: c.Docker.Socket, Via: c.Docker.Via}
	case ConnKubectl:
		h.Kubectl = &config.HostKubectl{Pod: c.Kubectl.Pod, Namespace: c.Kubectl.Namespace, Container: c.Kubectl.Container, Cluster: c.Kubectl.Cluster, Via: c.Kubectl.Via}
	case ConnWinRM:
		w := c.WinRM
		https, insecure := w.HTTPS, w.Insecure
		h.WinRM = &config.HostWinRM{User: w.User, PasswordEnv: w.PasswordEnv, Port: w.Port, HTTPS: &https, Auth: w.Auth}
		if insecure {
			h.WinRM.Insecure = &insecure
		}
	}
	return h
}

// ForTarget returns a copy of the connection settings for one host the
// user listed: a container name (docker), a pod or namespace/pod (kubectl),
// or host / host:port (winrm). It also returns the address to start from.
func (c *Conn) ForTarget(target string) (*Conn, string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return nil, "", fmt.Errorf("empty target")
	}
	out := &Conn{Type: c.Type}
	addr := target
	switch c.Type {
	case ConnDocker:
		d := DockerEntry{}
		if c.Docker != nil {
			d = *c.Docker
		}
		d.Container = target
		out.Docker = &d
	case ConnKubectl:
		k := KubectlEntry{}
		if c.Kubectl != nil {
			k = *c.Kubectl
		}
		if ns, pod, ok := strings.Cut(target, "/"); ok {
			k.Namespace, target = ns, pod
		}
		k.Pod, addr = target, target
		out.Kubectl = &k
	case ConnWinRM:
		w := WinRMEntry{}
		if c.WinRM != nil {
			w = *c.WinRM
		}
		if h, p, err := net.SplitHostPort(target); err == nil {
			n, err := strconv.Atoi(p)
			if err != nil || n < 1 || n > 65535 {
				return nil, "", fmt.Errorf("invalid port in %q", target)
			}
			addr, w.Port = h, n
		} else {
			addr = strings.Trim(target, "[]")
		}
		out.WinRM = &w
	default:
		return nil, "", fmt.Errorf("unknown connection type %q", c.Type)
	}
	return out, addr, out.Validate()
}

// Runner runs a command on a host through its connection: a POSIX shell
// command line on Linux, a PowerShell script on Windows.
type Runner func(ctx context.Context, cmd string) (status.ExecResult, error)

// DiscoverWith reports a host's facts through any connection. It changes
// nothing on the host.
func DiscoverWith(ctx context.Context, run Runner, windows bool) (*Facts, error) {
	script := discoverScript
	if windows {
		script = discoverWindowsScript
	}
	res, err := run(ctx, script)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(res.Stdout, "@@end") {
		hint := "The host's login shell must be a POSIX shell (sh, bash, dash, ash)."
		if windows {
			hint = "Discovery needs PowerShell 3 or later, with the CIM cmdlets (Windows Server 2012 or later)."
		}
		return nil, &status.ExecError{Kind: status.ErrBadOutput, Msg: fmt.Sprintf("discovery did not complete (exit %d): %s", res.ExitCode, firstLine(res.Stderr)), Hint: hint}
	}
	if windows {
		return ParseWindowsFacts(res.Stdout), nil
	}
	return ParseFacts(res.Stdout), nil
}

// discoverWindowsScript is the PowerShell version of discoverScript. It
// reads the same facts from CIM, and the listening ports from
// Get-NetTCPConnection (netstat on Windows before 2012).
const discoverWindowsScript = `$ErrorActionPreference = 'SilentlyContinue'
$os = Get-CimInstance Win32_OperatingSystem
$cs = Get-CimInstance Win32_ComputerSystem
'@@hostname'; $env:COMPUTERNAME
'@@os'; $os.Caption
'@@version'; $os.Version
'@@arch'; $os.OSArchitecture
'@@cpus'; $cs.NumberOfLogicalProcessors
'@@mem'; $cs.TotalPhysicalMemory
'@@model'; "$($cs.Manufacturer) $($cs.Model)"
'@@admin'; ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
'@@user'; [Security.Principal.WindowsIdentity]::GetCurrent().Name
'@@listen'
$names = @{}; Get-Process | ForEach-Object { $names[[int]$_.Id] = $_.ProcessName }
if (Get-Command Get-NetTCPConnection) {
  Get-NetTCPConnection -State Listen | ForEach-Object { '{0} {1} {2}' -f $_.LocalAddress, $_.LocalPort, $names[[int]$_.OwningProcess] }
} else {
  foreach ($p in 'TCP', 'TCPv6') {
    netstat -ano -p $p | Select-String 'LISTENING' | ForEach-Object {
      $f = -split $_.Line; $i = $f[1].LastIndexOf(':')
      '{0} {1} {2}' -f $f[1].Substring(0, $i).Trim('[', ']'), $f[1].Substring($i + 1), $names[[int]$f[4]]
    }
  }
}
'@@end'
`

// ParseWindowsFacts parses the output of discoverWindowsScript.
func ParseWindowsFacts(out string) *Facts {
	sec := sections(out)
	f := &Facts{Hostname: strings.ToLower(firstLine(sec["hostname"])), OSID: "windows", OSVersion: firstLine(sec["version"]),
		Arch: firstLine(sec["arch"]), User: firstLine(sec["user"]), Sudo: strings.EqualFold(firstLine(sec["admin"]), "true")}
	f.OS = strings.TrimPrefix(firstLine(sec["os"]), "Microsoft ")
	if f.OS == "" {
		f.OS = "Windows"
	}
	if f.OSVersion != "" {
		f.Kernel = "Windows NT " + f.OSVersion
	}
	f.CPUs, _ = strconv.Atoi(firstLine(sec["cpus"]))
	f.MemoryBytes, _ = strconv.ParseInt(firstLine(sec["mem"]), 10, 64)
	f.Virt = windowsVirt(firstLine(sec["model"]))
	addrs := map[int][]string{}
	procs := map[int]*ssEntry{}
	for _, l := range strings.Split(sec["listen"], "\n") {
		fl := strings.Fields(l)
		if len(fl) < 2 {
			continue
		}
		port, err := strconv.Atoi(fl[1])
		if err != nil || port < 1 || port > 65535 {
			continue
		}
		a := fl[0]
		if i := strings.IndexByte(a, '%'); i >= 0 {
			a = a[:i]
		}
		if ip := net.ParseIP(a); ip != nil {
			addrs[port] = appendUnique(addrs[port], ip.String())
		}
		if len(fl) >= 3 && procs[port] == nil {
			procs[port] = &ssEntry{process: fl[2]}
		}
	}
	f.Listeners = mergeListeners(addrs, procs)
	return f
}

// windowsVirt names the hypervisor from Win32_ComputerSystem's
// manufacturer and model, with systemd-detect-virt's names.
func windowsVirt(model string) string {
	m := strings.ToLower(model)
	switch {
	case strings.Contains(m, "vmware"):
		return "vmware"
	case strings.Contains(m, "virtualbox"):
		return "oracle"
	case strings.Contains(m, "microsoft") && strings.Contains(m, "virtual"):
		return "microsoft"
	case strings.Contains(m, "amazon ec2"):
		return "amazon"
	case strings.Contains(m, "google"):
		return "google"
	case strings.Contains(m, "xen") || strings.Contains(m, "hvm domu"):
		return "xen"
	case strings.Contains(m, "qemu") || strings.Contains(m, "kvm") || strings.Contains(m, "standard pc"):
		return "kvm"
	}
	return ""
}
