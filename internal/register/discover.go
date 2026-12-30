// Package register implements IANN's host wizard. It discovers hosts over
// SSH, or through a docker, kubectl or winrm connection (operating system,
// size, listening TCP ports), probes those ports
// from the IANN server, suggests what to monitor, and keeps the hosts it
// registers in data/hosts.yaml, a normal IANN configuration file.
package register

import (
	"context"
	"encoding/hex"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/sshx"
	"github.com/iann/iann/internal/status"
)

// Facts is what discovery learns about a host.
type Facts struct {
	Hostname    string     `json:"hostname"`
	OS          string     `json:"os"`         // PRETTY_NAME from /etc/os-release
	OSID        string     `json:"os_id"`      // ID: ubuntu, rocky, alpine…
	OSVersion   string     `json:"os_version"` // VERSION_ID
	Kernel      string     `json:"kernel"`
	Arch        string     `json:"arch"`
	CPUs        int        `json:"cpus"`
	MemoryBytes int64      `json:"memory_bytes"`
	Systemd     bool       `json:"systemd"`
	Container   string     `json:"container,omitempty"`      // docker, podman, lxc…
	Virt        string     `json:"virtualization,omitempty"` // kvm, oracle, vmware…
	Sudo        bool       `json:"sudo"`                     // passwordless sudo works
	User        string     `json:"user"`
	Listeners   []Listener `json:"listeners"`
}

// Listener is a listening TCP port on the host.
type Listener struct {
	Port      int      `json:"port"`
	Addresses []string `json:"addresses"`  // bound addresses: 0.0.0.0, ::, 127.0.0.1…
	LocalOnly bool     `json:"local_only"` // bound to loopback only: unreachable from IANN
	Process   string   `json:"process,omitempty"`
}

// discoverScript runs on the host as one POSIX sh command. It needs no
// tools beyond what busybox has: listening ports come from /proc/net/tcp*;
// `ss -p` (through sudo, if it works without a password) only adds the
// process names.
const discoverScript = `echo @@hostname; cat /proc/sys/kernel/hostname 2>/dev/null || hostname
echo @@os; cat /etc/os-release 2>/dev/null || cat /usr/lib/os-release 2>/dev/null
echo @@uname; uname -srm
echo @@cpus; nproc 2>/dev/null || grep -c ^processor /proc/cpuinfo
echo @@mem; grep ^MemTotal: /proc/meminfo
echo @@systemd; [ -d /run/systemd/system ] && echo yes || echo no
echo @@container; if [ -f /.dockerenv ]; then echo docker; elif [ -f /run/.containerenv ]; then echo podman; elif command -v systemd-detect-virt >/dev/null 2>&1; then systemd-detect-virt -c 2>/dev/null; elif grep -qa container= /proc/1/environ 2>/dev/null; then echo container; fi
echo @@virt; command -v systemd-detect-virt >/dev/null 2>&1 && systemd-detect-virt -v 2>/dev/null
echo @@sudo; sudo -n true >/dev/null 2>&1 && echo yes || echo no
echo @@user; id -un
echo @@ss; sudo -n ss -Hltnp 2>/dev/null || ss -Hltnp 2>/dev/null || ss -Hltn 2>/dev/null
echo @@tcp; cat /proc/net/tcp /proc/net/tcp6 2>/dev/null
echo @@end
`

// Discover logs in to t (with password if given, else IANN's keys) and
// reports the host's facts. It does not change anything on the host.
func Discover(ctx context.Context, m *sshx.Manager, t *config.SSHTarget, password string) (*Facts, error) {
	return DiscoverWith(ctx, func(ctx context.Context, cmd string) (status.ExecResult, error) { return m.Exec(ctx, t, password, cmd) }, false)
}

// ParseFacts parses the output of discoverScript.
func ParseFacts(out string) *Facts {
	sec := sections(out)
	f := &Facts{Hostname: firstLine(sec["hostname"]), User: firstLine(sec["user"]), Systemd: firstLine(sec["systemd"]) == "yes", Sudo: firstLine(sec["sudo"]) == "yes"}
	osr := map[string]string{}
	for _, l := range strings.Split(sec["os"], "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			osr[k] = strings.Trim(v, `"'`)
		}
	}
	f.OS, f.OSID, f.OSVersion = osr["PRETTY_NAME"], osr["ID"], osr["VERSION_ID"]
	if f.OS == "" {
		f.OS = strings.TrimSpace(osr["NAME"] + " " + osr["VERSION"])
	}
	if u := strings.Fields(firstLine(sec["uname"])); len(u) >= 2 {
		f.Kernel = u[0] + " " + u[1]
		if len(u) >= 3 {
			f.Arch = u[len(u)-1]
		}
	}
	f.CPUs, _ = strconv.Atoi(firstLine(sec["cpus"]))
	if m := strings.Fields(firstLine(sec["mem"])); len(m) >= 2 {
		kb, _ := strconv.ParseInt(m[1], 10, 64)
		f.MemoryBytes = kb * 1024
	}
	if c := firstLine(sec["container"]); c != "none" {
		f.Container = c
	}
	if v := firstLine(sec["virt"]); v != "none" {
		f.Virt = v
	}
	f.Listeners = mergeListeners(parseProcNetTCP(sec["tcp"]), parseSS(sec["ss"]))
	return f
}

func sections(out string) map[string]string {
	sec := map[string]string{}
	cur := ""
	var b strings.Builder
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "@@") {
			if cur != "" {
				sec[cur] = b.String()
			}
			cur = strings.TrimSpace(l[2:])
			b.Reset()
			continue
		}
		b.WriteString(l)
		b.WriteByte('\n')
	}
	if cur != "" {
		sec[cur] = b.String()
	}
	return sec
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// parseProcNetTCP returns the listening ports in /proc/net/tcp and
// /proc/net/tcp6, with the addresses each is bound to.
func parseProcNetTCP(text string) map[int][]string {
	out := map[int][]string{}
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 4 || f[3] != "0A" { // 0A = TCP_LISTEN
			continue
		}
		hexIP, hexPort, ok := strings.Cut(f[1], ":")
		if !ok {
			continue
		}
		port, err := strconv.ParseUint(hexPort, 16, 16)
		if err != nil {
			continue
		}
		ip := procIP(hexIP)
		if ip == nil {
			continue
		}
		out[int(port)] = appendUnique(out[int(port)], ip.String())
	}
	return out
}

// procIP decodes an address from /proc/net/tcp*: the address bytes printed
// as 32-bit words in host byte order (little-endian on x86 and arm64).
func procIP(h string) net.IP {
	b, err := hex.DecodeString(h)
	if err != nil || (len(b) != 4 && len(b) != 16) {
		return nil
	}
	for i := 0; i+4 <= len(b); i += 4 {
		b[i], b[i+1], b[i+2], b[i+3] = b[i+3], b[i+2], b[i+1], b[i]
	}
	return net.IP(b)
}

var ssUsers = regexp.MustCompile(`users:\(\("([^"]+)"`)

type ssEntry struct {
	addrs   []string
	process string
}

// parseSS parses `ss -Hltn[p]`: State Recv-Q Send-Q Local Peer [Process].
func parseSS(text string) map[int]*ssEntry {
	out := map[int]*ssEntry{}
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 5 || f[0] != "LISTEN" {
			continue
		}
		local := f[3]
		i := strings.LastIndexByte(local, ':')
		if i < 0 {
			continue
		}
		port, err := strconv.Atoi(local[i+1:])
		if err != nil {
			continue
		}
		addr := strings.Trim(local[:i], "[]")
		if j := strings.IndexByte(addr, '%'); j >= 0 { // 127.0.0.53%lo
			addr = addr[:j]
		}
		if addr == "*" {
			addr = "0.0.0.0"
		}
		e := out[port]
		if e == nil {
			e = &ssEntry{}
			out[port] = e
		}
		if ip := net.ParseIP(addr); ip != nil {
			e.addrs = appendUnique(e.addrs, ip.String())
		}
		if m := ssUsers.FindStringSubmatch(l); m != nil && e.process == "" {
			e.process = m[1]
		}
	}
	return out
}

func mergeListeners(proc map[int][]string, ss map[int]*ssEntry) []Listener {
	ports := map[int]bool{}
	for p := range proc {
		ports[p] = true
	}
	for p := range ss {
		ports[p] = true
	}
	var out []Listener
	for p := range ports {
		l := Listener{Port: p, Addresses: proc[p]}
		if e := ss[p]; e != nil {
			l.Process = e.process
			if len(l.Addresses) == 0 {
				l.Addresses = e.addrs
			}
		}
		sort.Strings(l.Addresses)
		l.LocalOnly = len(l.Addresses) > 0
		for _, a := range l.Addresses {
			if ip := net.ParseIP(a); ip == nil || !ip.IsLoopback() {
				l.LocalOnly = false
			}
		}
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}

func appendUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

var badNameChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// NameFor derives an IANN host name from a discovered hostname, falling
// back to the address.
func NameFor(hostname, address string) string {
	n := hostname
	if n == "" || n == "localhost" || strings.HasPrefix(n, "localhost.") {
		n = address
	}
	n = strings.Trim(badNameChars.ReplaceAllString(n, "-"), "-._")
	if n == "" {
		n = "host"
	}
	return n
}
