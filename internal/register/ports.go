package register

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Check kinds the wizard can create for a port. Kind turns into a builtin
// check and its args with CheckFor.
const (
	KindTCP           = "tcp"            // TCP connect
	KindHTTP          = "http"           // HTTP answers (any status below 500)
	KindHTTPS         = "https"          // HTTPS answers, certificate verified
	KindHTTPSNoVerify = "https-noverify" // HTTPS answers, certificate not verified
	KindTLS           = "tls"            // TLS certificate valid and not expiring
	KindSSH           = "ssh"            // SSH login works with IANN's key
	KindProcs         = "procs"          // a process with this name runs (local-only ports)
)

// Kinds lists every kind, for validation and the UI.
var Kinds = []string{KindTCP, KindHTTP, KindHTTPS, KindHTTPSNoVerify, KindTLS, KindSSH, KindProcs}

// Port is a listening port with what IANN found out about it and what it
// suggests monitoring.
type Port struct {
	Listener
	Reachable  bool   `json:"reachable"`             // IANN can connect to it
	Protocol   string `json:"protocol,omitempty"`    // ssh, http, https, tls, banner, tcp
	TLSTrusted bool   `json:"tls_trusted,omitempty"` // certificate verifies for the address
	Banner     string `json:"banner,omitempty"`
	Jump       string `json:"jump,omitempty"` // behind this jump host: not probed
	Error      string `json:"error,omitempty"`

	Service  string `json:"service"`  // suggested service name
	Kind     string `json:"kind"`     // suggested check kind
	Selected bool   `json:"selected"` // ticked by default
	Note     string `json:"note,omitempty"`
}

type known struct {
	name  string
	quiet bool // don't send TLS or HTTP probes: a database or broker
}

// wellKnown names services on common ports.
var wellKnown = map[int]known{
	21: {"ftp", false}, 22: {"ssh", true}, 25: {"smtp", false}, 53: {"dns", true}, 80: {"http", false},
	110: {"pop3", false}, 143: {"imap", false}, 389: {"ldap", true}, 443: {"https", false}, 465: {"smtps", false},
	587: {"submission", false}, 636: {"ldaps", false}, 993: {"imaps", false}, 995: {"pop3s", false},
	1433: {"mssql", true}, 1521: {"oracle", true}, 2049: {"nfs", true}, 2181: {"zookeeper", true},
	2379: {"etcd", false}, 3000: {"grafana", false}, 3306: {"mysql", true}, 3389: {"rdp", true},
	5432: {"postgres", true}, 5672: {"amqp", true}, 5984: {"couchdb", false}, 6379: {"redis", true},
	6443: {"kube-apiserver", false}, 8080: {"http-alt", false}, 8443: {"https-alt", false},
	9042: {"cassandra", true}, 9090: {"prometheus", false}, 9092: {"kafka", true}, 9093: {"alertmanager", false},
	9100: {"node-exporter", false}, 9187: {"postgres-exporter", false}, 9200: {"elasticsearch", false},
	9300: {"elasticsearch-transport", true}, 11211: {"memcached", true}, 15672: {"rabbitmq-mgmt", false},
	27017: {"mongodb", true},
	// Windows
	135: {"msrpc", true}, 139: {"netbios", true}, 445: {"smb", true}, 5985: {"winrm", false}, 5986: {"winrm-https", false},
}

// Probe connects to each port that isn't local-only from the IANN server
// (up to 16 at a time) to find out whether it is reachable and what it
// speaks. It only opens connections and sends an HTTP HEAD request or a TLS
// handshake where the port might be HTTP or TLS.
func Probe(ctx context.Context, address string, ls []Listener, timeout time.Duration) []Port {
	out := make([]Port, len(ls))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for i, l := range ls {
		out[i] = Port{Listener: l}
		if l.LocalOnly {
			continue
		}
		wg.Add(1)
		go func(p *Port) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			probePort(ctx, address, p, timeout)
		}(&out[i])
	}
	wg.Wait()
	return out
}

// BehindJump is Probe for a host reached through a jump host: IANN's port
// checks run on the IANN server, which can't reach the host, so nothing is
// probed and Suggest offers process checks instead.
func BehindJump(ls []Listener, jump string) []Port {
	out := make([]Port, len(ls))
	for i, l := range ls {
		out[i] = Port{Listener: l, Jump: jump}
	}
	return out
}

func probePort(ctx context.Context, address string, p *Port, timeout time.Duration) {
	addr := net.JoinHostPort(address, strconv.Itoa(p.Port))
	d := net.Dialer{Timeout: timeout}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		p.Error = err.Error()
		return
	}
	p.Reachable = true
	// Many protocols (SSH, SMTP, FTP, MySQL) talk first.
	_ = c.SetReadDeadline(time.Now().Add(700 * time.Millisecond))
	buf := make([]byte, 256)
	n, _ := c.Read(buf)
	c.Close()
	if n > 0 {
		p.Banner = printable(buf[:n])
		if strings.HasPrefix(p.Banner, "SSH-") {
			p.Protocol = "ssh"
		} else {
			p.Protocol = "banner"
		}
		return
	}
	p.Protocol = "tcp"
	if wellKnown[p.Port].quiet {
		return
	}
	// TLS first: an HTTPS server answers a plain HTTP request with
	// "HTTP/1.x 400", which would look like plain HTTP.
	if ok, trusted, http := sniffTLS(ctx, address, addr, timeout); ok {
		p.TLSTrusted, p.Protocol = trusted, "tls"
		if http {
			p.Protocol = "https"
		}
		return
	}
	if sniffHTTP(ctx, address, addr, timeout) {
		p.Protocol = "http"
	}
}

func headRequest(host string) string {
	return "HEAD / HTTP/1.0\r\nHost: " + host + "\r\nUser-Agent: iann-discovery\r\n\r\n"
}

func sniffHTTP(ctx context.Context, host, addr string, timeout time.Duration) bool {
	d := net.Dialer{Timeout: timeout}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	if _, err := c.Write([]byte(headRequest(host))); err != nil {
		return false
	}
	line, _ := bufio.NewReader(c).ReadString('\n')
	return strings.HasPrefix(line, "HTTP/")
}

func sniffTLS(ctx context.Context, host, addr string, timeout time.Duration) (ok, trusted, http bool) {
	cfg := &tls.Config{InsecureSkipVerify: true} // verified below, so we can tell "TLS" from "trusted TLS"
	if net.ParseIP(host) == nil {
		cfg.ServerName = host
	}
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: timeout}, Config: cfg}
	nc, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false, false, false
	}
	c := nc.(*tls.Conn)
	defer c.Close()
	st := c.ConnectionState()
	if len(st.PeerCertificates) > 0 {
		pool := x509.NewCertPool()
		for _, ic := range st.PeerCertificates[1:] {
			pool.AddCert(ic)
		}
		_, verr := st.PeerCertificates[0].Verify(x509.VerifyOptions{DNSName: host, Intermediates: pool})
		trusted = verr == nil
	}
	_ = c.SetDeadline(time.Now().Add(timeout))
	if _, err := c.Write([]byte(headRequest(host))); err == nil {
		line, _ := bufio.NewReader(c).ReadString('\n')
		http = strings.HasPrefix(line, "HTTP/")
	}
	return true, trusted, http
}

func printable(b []byte) string {
	var sb strings.Builder
	for _, r := range string(b) {
		if r == '\r' || r == '\n' {
			break
		}
		if r >= 32 && r < 127 {
			sb.WriteRune(r)
		}
	}
	s := sb.String()
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

// Suggest fills in the suggested service name, check kind and default
// selection for each probed port. sshPort is the port IANN logs in on.
// reserved are service names already taken on the host (the profile's).
func Suggest(ports []Port, sshPort int, reserved []string) {
	used := map[string]bool{}
	for _, r := range reserved {
		used[r] = true
	}
	for i := range ports {
		p := &ports[i]
		name := wellKnown[p.Port].name
		switch {
		case p.LocalOnly && p.Process != "":
			p.Kind = KindProcs
			p.Note = "listens on " + strings.Join(p.Addresses, ", ") + " only, so IANN can't connect; checked as a running process instead"
			if name == "" {
				name = p.Process
			}
		case p.LocalOnly:
			p.Kind = KindTCP
			p.Note = "listens on " + strings.Join(p.Addresses, ", ") + " only and IANN can't see which process: not monitored by default"
		case p.Jump != "" && p.Process != "":
			p.Kind = KindProcs
			p.Note = "reached through the jump host " + p.Jump + ", so IANN's port checks can't connect; checked as a running process instead"
			p.Selected = p.Port != sshPort || p.Process != "sshd"
			if name == "" {
				name = p.Process
			}
		case p.Jump != "":
			p.Kind = KindTCP
			p.Note = "reached through the jump host " + p.Jump + " and IANN can't see which process: not monitored by default"
		case !p.Reachable:
			p.Kind = KindTCP
			p.Note = "IANN can't connect to this port (firewall?): " + p.Error
		case p.Port == sshPort && p.Protocol == "ssh":
			p.Kind, name = KindSSH, "ssh"
			p.Selected = true
		case p.Protocol == "https" && p.TLSTrusted:
			p.Kind = KindHTTPS
			p.Selected = true
		case p.Protocol == "https":
			p.Kind = KindHTTPSNoVerify
			p.Note = "self-signed or untrusted certificate: checked without verifying it"
			p.Selected = true
		case p.Protocol == "http":
			p.Kind = KindHTTP
			p.Selected = true
		case p.Protocol == "tls" && p.TLSTrusted:
			p.Kind = KindTLS
			p.Selected = true
		default:
			p.Kind = KindTCP
			p.Selected = true
		}
		if name == "" {
			switch {
			case p.Process != "":
				name = p.Process
			case p.Protocol == "http" || p.Protocol == "https":
				name = fmt.Sprintf("%s-%d", p.Protocol, p.Port)
			default:
				name = fmt.Sprintf("tcp-%d", p.Port)
			}
		}
		name = strings.Trim(badNameChars.ReplaceAllString(name, "-"), "-._")
		if name == "" || used[name] {
			name = fmt.Sprintf("%s-%d", strings.TrimSuffix(name, "-"), p.Port)
			name = strings.TrimPrefix(name, "-")
		}
		used[name] = true
		p.Service = name
	}
}

// CheckFor returns the builtin command and args that monitor a port with
// the given kind. Args use $HOSTADDRESS$, so they follow the host's address.
func CheckFor(kind string, port int, process string) (string, map[string]string, error) {
	ps := strconv.Itoa(port)
	switch kind {
	case KindTCP:
		return "tcp", map[string]string{"port": ps}, nil
	case KindHTTP:
		u := "http://$HOSTADDRESS$:" + ps + "/"
		if port == 80 {
			u = "http://$HOSTADDRESS$/"
		}
		return "http", map[string]string{"url": u, "expect_status": "100-499"}, nil
	case KindHTTPS, KindHTTPSNoVerify:
		u := "https://$HOSTADDRESS$:" + ps + "/"
		if port == 443 {
			u = "https://$HOSTADDRESS$/"
		}
		args := map[string]string{"url": u, "expect_status": "100-499"}
		if kind == KindHTTPSNoVerify {
			args["insecure"] = "true"
		}
		return "http", args, nil
	case KindTLS:
		return "tls", map[string]string{"port": ps}, nil
	case KindSSH:
		return "ssh", nil, nil
	case KindProcs:
		if process == "" {
			return "", nil, fmt.Errorf("port %d: a process check needs the process name", port)
		}
		return "procs", map[string]string{"name": process}, nil
	}
	return "", nil, fmt.Errorf("port %d: unknown check kind %q (use %s)", port, kind, strings.Join(Kinds, ", "))
}

// SuggestWindows is Suggest for a Windows host. Windows has no process
// check, so ports that only listen on loopback are left unmonitored; and
// the dynamic RPC ports (49152 and up), which change when Windows
// restarts, are not selected.
func SuggestWindows(ports []Port, reserved []string) {
	Suggest(ports, 0, reserved)
	for i := range ports {
		p := &ports[i]
		switch {
		case p.Kind == KindProcs:
			p.Kind, p.Selected = KindTCP, false
			p.Note = "listens on " + strings.Join(p.Addresses, ", ") + " only, so IANN can't connect: not monitored (Windows has no process check; use win_service for the service behind it)"
		case p.Port >= 49152 && p.Selected:
			p.Selected = false
			p.Note = "a dynamic port (RPC and the like): it usually changes when Windows restarts, so it is not monitored by default"
		}
	}
}
