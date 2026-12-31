package checks

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math"
	mrand "math/rand"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/iann/iann/internal/status"
)

type builtinFn func(ctx context.Context, e *Env) status.Result

var builtins = map[string]builtinFn{
	"ping":       checkPing,
	"tcp":        checkTCP,
	"http":       checkHTTP,
	"tls":        checkTLS,
	"dns":        checkDNS,
	"ssh":        checkConnection,
	"connection": checkConnection,
	"dummy":      checkDummy,
	"disk":       checkDisk,
	"load":       checkLoad,
	"memory":     checkMemory,
	"procs":      checkProcs,
	// Linux host health, see linux.go
	"inodes":  checkInodes,
	"cpu":     checkCPU,
	"swap":    checkSwap,
	"diskio":  checkDiskIO,
	"uptime":  checkUptime,
	"clock":   checkClock,
	"systemd": checkSystemd,
	// Windows host health, see windows.go
	"win_cpu":     checkWinCPU,
	"win_memory":  checkWinMemory,
	"win_disk":    checkWinDisk,
	"win_uptime":  checkWinUptime,
	"win_service": checkWinService,
}

func ok(format string, a ...any) status.Result {
	return status.Result{Status: status.OK, Output: fmt.Sprintf(format, a...)}
}

func res(st status.Status, perf, format string, a ...any) status.Result {
	return status.Result{Status: st, Output: st.String() + " - " + fmt.Sprintf(format, a...), Perfdata: perf, ExitCode: int(st)}
}

func badArg(name, val, hint string) status.Result {
	return status.Fail(status.Unknown, status.ErrConfig, fmt.Sprintf("invalid argument %s=%q", name, val), hint)
}

func num(e *Env, name string, pos int, def float64) (float64, *status.Result) {
	s := e.Arg(name, pos, "")
	if s == "" {
		return def, nil
	}
	v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
	if err != nil {
		r := badArg(name, s, "expected a number")
		return 0, &r
	}
	return v, nil
}

// threshold returns the state for value v (higher is worse).
func threshold(v, warn, crit float64) status.Status {
	switch {
	case crit > 0 && v >= crit:
		return status.Critical
	case warn > 0 && v >= warn:
		return status.Warning
	}
	return status.OK
}

func hostArg(e *Env) string {
	h := e.Arg("host", 0, "")
	if h == "" {
		h = e.Obj.Macros["HOSTADDRESS"]
	}
	return h
}

func netErr(err error, what string) status.Result {
	msg := err.Error()
	r := status.Result{Status: status.Critical, Output: "CRITICAL - " + msg, ErrorKind: status.ErrNetwork, ExitCode: 2}
	var dnsErr *net.DNSError
	switch {
	case errors.As(err, &dnsErr):
		r.Hint = fmt.Sprintf("DNS lookup for %q failed. Check the name or your resolver.", dnsErr.Name)
	case strings.Contains(msg, "refused"):
		r.Hint = "Connection refused: nothing is listening on " + what + "."
	case strings.Contains(msg, "timeout") || errors.Is(err, context.DeadlineExceeded):
		r.Hint = "Timed out connecting to " + what + ": host down or firewall dropping packets."
		r.ErrorKind = status.ErrTimeout
	case strings.Contains(msg, "x509") || strings.Contains(msg, "certificate"):
		r.Hint = "TLS certificate problem. Check expiry, hostname and chain (set insecure: true to skip verification)."
	case strings.Contains(msg, "no route"):
		r.Hint = "No route to host."
	}
	return r
}

// ---------------------------------------------------------------- ping

var lossRe = regexp.MustCompile(`([\d.]+)% packet loss`)
var rttRe = regexp.MustCompile(`= [\d.]+/([\d.]+)/`)

func checkPing(ctx context.Context, e *Env) status.Result {
	host := hostArg(e)
	count, r := num(e, "count", 0, 3)
	if r != nil {
		return *r
	}
	warnRTA, _ := num(e, "warn_rta", 0, 200)
	critRTA, _ := num(e, "crit_rta", 0, 500)
	warnLoss, _ := num(e, "warn_loss", 0, 20)
	critLoss, _ := num(e, "crit_loss", 0, 60)
	n := strconv.Itoa(int(count))
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin", "freebsd", "openbsd":
		cmd = exec.CommandContext(ctx, "ping", "-n", "-c", n, "-i", "0.2", "-W", "1000", host)
	case "windows":
		cmd = exec.CommandContext(ctx, "ping", "-n", n, host)
	default:
		cmd = exec.CommandContext(ctx, "ping", "-n", "-c", n, "-i", "0.2", "-W", "1", host)
	}
	out, err := cmd.CombinedOutput()
	if errors.Is(err, exec.ErrNotFound) {
		return tcpFallback(ctx, host)
	}
	text := string(out)
	m := lossRe.FindStringSubmatch(text)
	if m == nil {
		if strings.Contains(text, "Unknown host") || strings.Contains(text, "cannot resolve") || strings.Contains(text, "Name or service not known") {
			return status.Result{Status: status.Critical, Output: "CRITICAL - cannot resolve " + host, ErrorKind: status.ErrNetwork,
				Hint: "DNS lookup failed. Check the host's address.", ExitCode: 2}
		}
		if strings.Contains(text, "Operation not permitted") || strings.Contains(text, "permission") {
			return tcpFallback(ctx, host)
		}
		if ctx.Err() != nil {
			return status.Result{Status: status.Critical, Output: "CRITICAL - ping timed out for " + host, ErrorKind: status.ErrTimeout, ExitCode: 2}
		}
		return status.Result{Status: status.Unknown, Output: "UNKNOWN - could not parse ping output", LongOutput: text, ErrorKind: status.ErrBadOutput, ExitCode: 3}
	}
	loss, _ := strconv.ParseFloat(m[1], 64)
	rta := -1.0
	if mm := rttRe.FindStringSubmatch(text); mm != nil {
		rta, _ = strconv.ParseFloat(mm[1], 64)
	}
	perf := fmt.Sprintf("pl=%g%%;%g;%g;0;100", loss, warnLoss, critLoss)
	if rta >= 0 {
		perf = fmt.Sprintf("rta=%.3fms;%g;%g;0 %s", rta, warnRTA, critRTA, perf)
	}
	if loss >= 100 {
		return status.Result{Status: status.Critical, Output: fmt.Sprintf("CRITICAL - %s is unreachable (100%% packet loss)", host), Perfdata: perf, ExitCode: 2,
			Hint: "Host does not answer ping. It may be down, or ICMP may be blocked (use check: none, or a tcp check instead)."}
	}
	st := status.Worst(threshold(loss, warnLoss, critLoss), threshold(rta, warnRTA, critRTA))
	return res(st, perf, "%s: rta %.2fms, lost %g%%", host, rta, loss)
}

func tcpFallback(ctx context.Context, host string) status.Result {
	for _, p := range []string{"22", "443", "80"} {
		d := net.Dialer{Timeout: 3 * time.Second}
		start := time.Now()
		c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, p))
		if err == nil {
			c.Close()
			return ok("OK - %s reachable on tcp/%s in %dms (ping unavailable)", host, p, time.Since(start).Milliseconds())
		}
		if strings.Contains(err.Error(), "refused") { // host answered with RST: it's up
			return ok("OK - %s is up (tcp/%s refused; ping unavailable)", host, p)
		}
	}
	return status.Result{Status: status.Critical, Output: "CRITICAL - " + host + " unreachable (ping unavailable, no TCP response on 22/443/80)", ExitCode: 2,
		Hint: "ping is not permitted for the IANN user; install ping or grant CAP_NET_RAW."}
}

// ---------------------------------------------------------------- tcp

func checkTCP(ctx context.Context, e *Env) status.Result {
	host := hostArg(e)
	port := e.Arg("port", 1, "")
	if port == "" {
		return badArg("port", "", "tcp check needs 'port'")
	}
	warn, _ := num(e, "warn_ms", 0, 0)
	crit, _ := num(e, "crit_ms", 0, 0)
	addr := net.JoinHostPort(host, port)
	start := time.Now()
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return netErr(err, addr)
	}
	defer c.Close()
	if send := e.Arg("send", 0, ""); send != "" {
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = c.Write([]byte(strings.ReplaceAll(send, `\n`, "\n")))
	}
	if expect := e.Arg("expect", 0, ""); expect != "" {
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		buf := make([]byte, 4096)
		n, _ := io.ReadAtLeast(c, buf, 1)
		if !strings.Contains(string(buf[:n]), expect) {
			return res(status.Critical, "", "%s answered but %q not found in response %q", addr, expect, strings.TrimSpace(string(buf[:n])))
		}
	}
	ms := float64(time.Since(start).Microseconds()) / 1000
	return res(threshold(ms, warn, crit), fmt.Sprintf("time=%.3fms;%g;%g;0", ms, warn, crit), "%s accepted connection in %.1fms", addr, ms)
}

// ---------------------------------------------------------------- http

func statusMatch(code int, spec string) bool {
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if lo, hi, ok := strings.Cut(part, "-"); ok {
			l, _ := strconv.Atoi(lo)
			h, _ := strconv.Atoi(hi)
			if code >= l && code <= h {
				return true
			}
		} else if n, err := strconv.Atoi(part); err == nil && n == code {
			return true
		}
	}
	return false
}

func checkHTTP(ctx context.Context, e *Env) status.Result {
	url := e.Arg("url", 1, "")
	if url == "" {
		if h := e.Obj.Macros["HOSTADDRESS"]; h != "" {
			url = "http://" + h + "/"
		} else {
			return badArg("url", "", "http check needs 'url'")
		}
	}
	if !strings.Contains(url, "://") {
		url = "http://" + url
	}
	expect := e.Arg("expect_status", 0, "200-399")
	warn, _ := num(e, "warn_ms", 0, 0)
	crit, _ := num(e, "crit_ms", 0, 0)
	certWarn, _ := num(e, "cert_warn_days", 0, 14)
	certCrit, _ := num(e, "cert_crit_days", 0, 3)
	insecure := e.Arg("insecure", 0, "false") == "true"
	method := strings.ToUpper(e.Arg("method", 0, "GET"))
	follow := e.Arg("follow_redirects", 0, "true") == "true"

	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: insecure}, Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true}
	client := &http.Client{Transport: tr}
	if !follow {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	var body io.Reader
	if b := e.Arg("body", 0, ""); b != "" {
		body = strings.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return badArg("url", url, err.Error())
	}
	req.Header.Set("User-Agent", "IANN-monitor/1.0")
	for _, h := range strings.Split(e.Arg("headers", 0, ""), ";") {
		if k, v, ok := strings.Cut(h, ":"); ok {
			req.Header.Set(strings.TrimSpace(k), strings.TrimSpace(v))
		}
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		r := netErr(err, url)
		return r
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	ms := float64(time.Since(start).Microseconds()) / 1000
	perf := fmt.Sprintf("time=%.3fms;%g;%g;0 size=%dB;;;0", ms, warn, crit, len(data))
	if !statusMatch(resp.StatusCode, expect) {
		r := res(status.Critical, perf, "%s returned HTTP %d (expected %s)", url, resp.StatusCode, expect)
		r.LongOutput = snippet(data)
		if resp.StatusCode >= 500 {
			r.Hint = "The server returned an error. Check the application logs."
		} else if resp.StatusCode == 401 || resp.StatusCode == 403 {
			r.Hint = "Access denied. Add credentials via headers, or expect this status."
		}
		return r
	}
	if c := e.Arg("contains", 0, ""); c != "" && !strings.Contains(string(data), c) {
		r := res(status.Critical, perf, "%s: response does not contain %q", url, c)
		r.LongOutput = snippet(data)
		return r
	}
	st := threshold(ms, warn, crit)
	msg := fmt.Sprintf("HTTP %d in %.0fms, %d bytes", resp.StatusCode, ms, len(data))
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		cert := resp.TLS.PeerCertificates[0]
		days := time.Until(cert.NotAfter).Hours() / 24
		perf += fmt.Sprintf(" cert_days=%.0f;%g;%g", days, certWarn, certCrit)
		cs := status.OK
		if days <= certCrit {
			cs = status.Critical
		} else if days <= certWarn {
			cs = status.Warning
		}
		if cs != status.OK {
			msg += fmt.Sprintf(", certificate expires in %.0f days", days)
		}
		st = status.Worst(st, cs)
	}
	return res(st, perf, "%s", msg)
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 600 {
		s = s[:600] + "…"
	}
	return s
}

// ---------------------------------------------------------------- tls

func checkTLS(ctx context.Context, e *Env) status.Result {
	host := hostArg(e)
	port := e.Arg("port", 0, "443")
	warn, _ := num(e, "warn_days", 0, 21)
	crit, _ := num(e, "crit_days", 0, 7)
	sni := e.Arg("server_name", 0, host)
	addr := net.JoinHostPort(host, port)
	d := tls.Dialer{Config: &tls.Config{ServerName: sni, InsecureSkipVerify: true}}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return netErr(err, addr)
	}
	defer c.Close()
	state := c.(*tls.Conn).ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return res(status.Critical, "", "%s presented no certificate", addr)
	}
	cert := state.PeerCertificates[0]
	days := time.Until(cert.NotAfter).Hours() / 24
	perf := fmt.Sprintf("days=%.1f;%g;%g", days, warn, crit)
	// Verify chain and hostname separately so we can give a precise reason.
	pool := x509.NewCertPool()
	for _, ic := range state.PeerCertificates[1:] {
		pool.AddCert(ic)
	}
	_, verr := cert.Verify(x509.VerifyOptions{DNSName: sni, Intermediates: pool})
	if days < 0 {
		r := res(status.Critical, perf, "certificate for %s EXPIRED %.0f days ago (%s)", sni, -days, cert.NotAfter.Format("2006-01-02"))
		r.Hint = "Renew the certificate."
		return r
	}
	if verr != nil {
		r := res(status.Critical, perf, "certificate for %s is invalid: %v", sni, verr)
		r.Hint = "Check the certificate chain and that it covers this hostname."
		return r
	}
	st := status.OK
	if days <= crit {
		st = status.Critical
	} else if days <= warn {
		st = status.Warning
	}
	return res(st, perf, "%s certificate valid for %.0f more days (until %s, issuer %s)", sni, days, cert.NotAfter.Format("2006-01-02"), cert.Issuer.CommonName)
}

// ---------------------------------------------------------------- dns

func checkDNS(ctx context.Context, e *Env) status.Result {
	name := e.Arg("name", 1, "")
	if name == "" {
		name = e.Obj.Macros["HOSTADDRESS"]
	}
	if name == "" {
		return badArg("name", "", "dns check needs 'name'")
	}
	r := net.DefaultResolver
	if srv := e.Arg("server", 0, ""); srv != "" {
		if !strings.Contains(srv, ":") {
			srv += ":53"
		}
		r = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, srv)
		}}
	}
	start := time.Now()
	addrs, err := r.LookupHost(ctx, name)
	ms := float64(time.Since(start).Microseconds()) / 1000
	if err != nil {
		rr := res(status.Critical, "", "cannot resolve %s: %v", name, err)
		rr.ErrorKind, rr.Hint = status.ErrNetwork, "Check the DNS record and resolver."
		return rr
	}
	perf := fmt.Sprintf("time=%.3fms;;;0", ms)
	if exp := e.Arg("expect", 0, ""); exp != "" {
		have := map[string]bool{}
		for _, a := range addrs {
			have[a] = true
		}
		for _, want := range strings.Split(exp, ",") {
			if want = strings.TrimSpace(want); want != "" && !have[want] {
				return res(status.Critical, perf, "%s resolved to %s, expected %s", name, strings.Join(addrs, ", "), exp)
			}
		}
	}
	return res(status.OK, perf, "%s resolves to %s (%.1fms)", name, strings.Join(addrs, ", "), ms)
}

// ---------------------------------------------------------------- ssh

func checkConnection(ctx context.Context, e *Env) status.Result {
	t := e.Conn
	if t == nil {
		return status.Fail(status.Unknown, status.ErrConfig, "host "+e.Obj.Host+" has no connection", "give the host a connection, e.g. an 'ssh:' block")
	}
	took, err := e.Conns.Test(ctx, t)
	if err != nil {
		rr := fromErr(err)
		rr.Status = status.Critical
		rr.RanOn = t.String()
		return rr
	}
	ms := float64(took.Microseconds()) / 1000
	r := res(status.OK, fmt.Sprintf("time=%.3fms;;;0", ms), "%s connection to %s works (%.0fms)", t.Type, t, ms)
	if t.Type == "ssh" {
		r = res(status.OK, fmt.Sprintf("time=%.3fms;;;0", ms), "SSH login as %s@%s works (%.0fms)", t.SSH.User, t.SSH.HostPort(), ms)
	}
	r.RanOn = t.String()
	return r
}

// ---------------------------------------------------------------- dummy

func checkDummy(ctx context.Context, e *Env) status.Result {
	// delay simulates a slow check (a remote command, a slow endpoint).
	if d := e.Arg("delay", 0, ""); d != "" {
		dl, err := time.ParseDuration(d)
		if err != nil || dl < 0 || dl > time.Minute {
			return badArg("delay", d, "a duration up to 1m, e.g. 200ms")
		}
		select {
		case <-time.After(dl):
		case <-ctx.Done():
			return res(status.Unknown, "", "dummy check cancelled")
		}
	}
	if strings.EqualFold(e.Arg("state", 1, ""), "random") {
		// Mostly OK with occasional problems: handy for demos. problem_pct
		// sets how often (default 14%): half WARNING, a third CRITICAL,
		// the rest UNKNOWN.
		pct := 14.0
		if p := e.Arg("problem_pct", 0, ""); p != "" {
			v, err := strconv.ParseFloat(p, 64)
			if err != nil || v < 0 || v > 100 {
				return badArg("problem_pct", p, "a percentage, 0 to 100")
			}
			pct = v
		}
		n := mrand.Float64() * 100
		st, out := status.OK, e.Arg("output", 2, "simulated check")
		switch {
		case n >= 100-pct/7:
			st, out = status.Unknown, "simulated agent timeout"
		case n >= 100-pct/7*3:
			st, out = status.Critical, e.Arg("crit_output", 0, "simulated failure")
		case n >= 100-pct:
			st, out = status.Warning, e.Arg("warn_output", 0, "simulated degradation")
		}
		v := 5 + mrand.Float64()*60
		return status.Result{Status: st, Output: st.String() + " - " + out, ExitCode: int(st), Perfdata: fmt.Sprintf("value=%.1f;70;90;0;100", v)}
	}
	st, err := status.Parse(e.Arg("state", 1, "OK"))
	if err != nil {
		return badArg("state", e.Arg("state", 1, ""), err.Error())
	}
	out := e.Arg("output", 2, "dummy check")
	return status.Result{Status: st, Output: st.String() + " - " + out, ExitCode: int(st)}
}

// ---------------------------------------------------------------- host resources

func remote(ctx context.Context, e *Env, cmd string) (string, *status.Result) {
	r, err := e.Exec(ctx, cmd)
	if err != nil {
		rr := fromErr(err)
		return "", &rr
	}
	if r.ExitCode != 0 && strings.TrimSpace(r.Stdout) == "" {
		rr := status.Result{Status: status.Unknown, Output: fmt.Sprintf("UNKNOWN - %q failed with exit code %d: %s", cmd, r.ExitCode, firstLine(r.Stderr)),
			Stderr: r.Stderr, ErrorKind: status.ErrExec, ExitCode: 3}
		if r.ExitCode == 127 {
			rr.ErrorKind, rr.Hint = status.ErrNotFound, "A required system utility is missing on the target."
		}
		return "", &rr
	}
	return r.Stdout, nil
}

func checkDisk(ctx context.Context, e *Env) status.Result   { return diskUsage(ctx, e, false) }
func checkInodes(ctx context.Context, e *Env) status.Result { return diskUsage(ctx, e, true) }

// diskUsage implements the disk (space) and inodes builtins. path: all
// checks every local, non-pseudo filesystem listed in /proc/mounts.
func diskUsage(ctx context.Context, e *Env, inodes bool) status.Result {
	warn, rr := num(e, "warn", 1, 80)
	if rr != nil {
		return *rr
	}
	crit, rr := num(e, "crit", 2, 90)
	if rr != nil {
		return *rr
	}
	flag := "-Pk"
	if inodes {
		flag = "-Pi"
	}
	pathArg := strings.TrimSpace(e.Arg("path", 3, "/"))
	var paths []string
	if pathArg == "all" || pathArg == "*" {
		mounts, r := remote(ctx, e, "cat /proc/mounts")
		if r != nil {
			if r.ErrorKind == status.ErrExec || r.ErrorKind == status.ErrNotFound {
				r.Hint = "path: all reads /proc/mounts (Linux). Name the filesystems instead, e.g. path: /,/var"
			}
			return *r
		}
		paths = localMounts(mounts, splitList(e.Arg("exclude", 0, "")))
		if len(paths) == 0 {
			return status.Result{Status: status.Unknown, Output: "UNKNOWN - no local filesystems found in /proc/mounts", LongOutput: mounts, ErrorKind: status.ErrBadOutput, ExitCode: 3}
		}
	} else {
		paths = splitList(pathArg)
	}
	var quoted []string
	for _, p := range paths {
		if strings.ContainsAny(p, "'\n") {
			if pathArg == "all" || pathArg == "*" {
				continue // an odd mount point; skip it rather than fail the check
			}
			return badArg("path", p, "path may not contain quotes")
		}
		quoted = append(quoted, "'"+p+"'")
	}
	out, r := remote(ctx, e, "df "+flag+" "+strings.Join(quoted, " "))
	if r != nil {
		return *r
	}
	return evalDF(out, warn, crit, inodes)
}

// evalDF turns `df -Pk` / `df -Pi` output into a result.
func evalDF(out string, warn, crit float64, inodes bool) status.Result {
	worst := status.OK
	var parts, perfs, long []string
	seen := map[string]bool{}
	noLimit := 0
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 6 || f[0] == "Filesystem" {
			continue
		}
		total, _ := strconv.ParseFloat(f[1], 64)
		used, _ := strconv.ParseFloat(f[2], 64)
		avail, _ := strconv.ParseFloat(f[3], 64)
		mount := strings.Join(f[5:], " ")
		if seen[mount] {
			continue
		}
		if inodes && total == 0 { // btrfs, vfat… have no inode limit
			noLimit++
			continue
		}
		seen[mount] = true
		pct := 0.0
		if used+avail > 0 {
			pct = math.Round(used/(used+avail)*1000) / 10
		}
		st := threshold(pct, warn, crit)
		worst = status.Worst(worst, st)
		if inodes {
			parts = append(parts, fmt.Sprintf("%s %.1f%% inodes used", mount, pct))
			perfs = append(perfs, fmt.Sprintf("'%s_inodes'=%.1f%%;%g;%g;0;100", mount, pct, warn, crit))
			long = append(long, fmt.Sprintf("[%s] %s: %s of %s inodes used (%.1f%%)", st, mount, count(used), count(total), pct))
		} else {
			parts = append(parts, fmt.Sprintf("%s %.1f%% used (%s free)", mount, pct, human(avail*1024)))
			perfs = append(perfs, fmt.Sprintf("'%s'=%.1f%%;%g;%g;0;100", mount, pct, warn, crit))
			long = append(long, fmt.Sprintf("[%s] %s: %s of %s used (%.1f%%)", st, mount, human(used*1024), human(total*1024), pct))
		}
	}
	if len(parts) == 0 && noLimit > 0 {
		return res(status.OK, "", "no filesystem here has an inode limit (btrfs, vfat, …), so none can run out of inodes")
	}
	if len(parts) == 0 {
		return status.Result{Status: status.Unknown, Output: "UNKNOWN - no filesystems found in df output", LongOutput: out, ErrorKind: status.ErrBadOutput, ExitCode: 3}
	}
	r2 := res(worst, strings.Join(perfs, " "), "%s", strings.Join(parts, ", "))
	if len(long) > 1 {
		r2.LongOutput = strings.Join(long, "\n")
	}
	return r2
}

// count formats a large count compactly (1.2M).
func count(n float64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1fG", n/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1fM", n/1e6)
	case n >= 1e4:
		return fmt.Sprintf("%.0fk", n/1e3)
	}
	return fmt.Sprintf("%.0f", n)
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func human(b float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	i := 0
	for b >= 1024 && i < len(units)-1 {
		b /= 1024
		i++
	}
	return fmt.Sprintf("%.1f%s", b, units[i])
}

func triple(s string) ([3]float64, error) {
	var t [3]float64
	parts := strings.Split(s, ",")
	for i := 0; i < 3; i++ {
		p := parts[len(parts)-1]
		if i < len(parts) {
			p = parts[i]
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			return t, err
		}
		t[i] = v
	}
	return t, nil
}

func checkLoad(ctx context.Context, e *Env) status.Result {
	perCPU := e.Arg("per_cpu", 0, "true") == "true"
	defW, defC := "1.5,1.25,1", "3,2.5,2"
	if !perCPU {
		defW, defC = "8,6,4", "16,12,8"
	}
	ws, cs := e.Arg("warn", 1, defW), e.Arg("crit", 2, defC)
	warn, err := triple(ws)
	if err != nil {
		return badArg("warn", ws, "use 'l1,l5,l15' e.g. 4,3,2")
	}
	crit, err := triple(cs)
	if err != nil {
		return badArg("crit", cs, "use 'l1,l5,l15' e.g. 8,6,4")
	}
	out, r := remote(ctx, e, "(cat /proc/loadavg 2>/dev/null || sysctl -n vm.loadavg) | tr -d '{}'; getconf _NPROCESSORS_ONLN 2>/dev/null || sysctl -n hw.ncpu")
	if r != nil {
		return *r
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	f := strings.Fields(lines[0])
	if len(f) < 3 {
		return status.Result{Status: status.Unknown, Output: "UNKNOWN - cannot parse load average", LongOutput: out, ErrorKind: status.ErrBadOutput, ExitCode: 3}
	}
	cpus := 1.0
	if len(lines) > 1 {
		if n, err := strconv.ParseFloat(strings.TrimSpace(lines[len(lines)-1]), 64); err == nil && n > 0 {
			cpus = n
		}
	}
	var load [3]float64
	worst := status.OK
	var perfs []string
	labels := []string{"load1", "load5", "load15"}
	for i := 0; i < 3; i++ {
		load[i], _ = strconv.ParseFloat(f[i], 64)
		w, c := warn[i], crit[i]
		if perCPU {
			w, c = w*cpus, c*cpus
		}
		worst = status.Worst(worst, threshold(load[i], w, c))
		perfs = append(perfs, fmt.Sprintf("%s=%.2f;%.2f;%.2f;0", labels[i], load[i], w, c))
	}
	return res(worst, strings.Join(perfs, " "), "load average: %.2f, %.2f, %.2f (%d CPUs)", load[0], load[1], load[2], int(cpus))
}

func checkMemory(ctx context.Context, e *Env) status.Result {
	warn, _ := num(e, "warn", 1, 85)
	crit, _ := num(e, "crit", 2, 95)
	out, r := remote(ctx, e, "cat /proc/meminfo 2>/dev/null || (echo DARWIN; sysctl -n hw.memsize; vm_stat)")
	if r != nil {
		if r.ErrorKind == status.ErrExec {
			r.Hint = "The memory builtin supports Linux (/proc/meminfo) and macOS (vm_stat)."
		}
		return *r
	}
	vals := map[string]float64{}
	if strings.HasPrefix(out, "DARWIN") {
		vals = parseVMStat(out)
	} else {
		for _, l := range strings.Split(out, "\n") {
			if f := strings.Fields(l); len(f) >= 2 {
				v, _ := strconv.ParseFloat(f[1], 64)
				vals[strings.TrimSuffix(f[0], ":")] = v * 1024
			}
		}
	}
	total := vals["MemTotal"]
	avail, okAvail := vals["MemAvailable"]
	if !okAvail {
		avail = vals["MemFree"] + vals["Buffers"] + vals["Cached"]
	}
	if total == 0 {
		return status.Result{Status: status.Unknown, Output: "UNKNOWN - cannot parse /proc/meminfo", ErrorKind: status.ErrBadOutput, ExitCode: 3}
	}
	used := total - avail
	pct := math.Round(used/total*1000) / 10
	perf := fmt.Sprintf("mem_used=%.1f%%;%g;%g;0;100 mem_used_bytes=%.0fB;;;0;%.0f", pct, warn, crit, used, total)
	if st := vals["SwapTotal"]; st > 0 {
		perf += fmt.Sprintf(" swap_used=%.0fB;;;0;%.0f", st-vals["SwapFree"], st)
	}
	return res(threshold(pct, warn, crit), perf, "memory %.1f%% used (%s of %s, %s available)", pct, human(used), human(total), human(avail))
}

func checkProcs(ctx context.Context, e *Env) status.Result {
	name := e.Arg("name", 1, "")
	if name == "" {
		return checkProcessTotals(ctx, e)
	}
	minN, _ := num(e, "min", 2, 1)
	maxN, _ := num(e, "max", 3, 0)
	out, r := remote(ctx, e, "ps -A -o comm=")
	if r != nil {
		return *r
	}
	count := 0
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && (filepath.Base(l) == name || l == name) {
			count++
		}
	}
	perf := fmt.Sprintf("procs=%d;;;0", count)
	switch {
	case float64(count) < minN:
		rr := res(status.Critical, perf, "%d %s process(es) running, expected at least %g", count, name, minN)
		if count == 0 {
			rr.Hint = fmt.Sprintf("%s is not running. Check: systemctl status %s / journalctl -u %s", name, name, name)
		}
		return rr
	case maxN > 0 && float64(count) > maxN:
		return res(status.Warning, perf, "%d %s processes running, expected at most %g", count, name, maxN)
	}
	return res(status.OK, perf, "%d %s process(es) running", count, name)
}

// parseVMStat converts macOS "sysctl hw.memsize; vm_stat" output into
// meminfo-style values (bytes).
func parseVMStat(out string) map[string]float64 {
	lines := strings.Split(out, "\n")
	vals := map[string]float64{}
	if len(lines) < 3 {
		return vals
	}
	total, _ := strconv.ParseFloat(strings.TrimSpace(lines[1]), 64)
	page := 4096.0
	pages := map[string]float64{}
	for _, l := range lines[2:] {
		if strings.Contains(l, "page size of") {
			for _, f := range strings.Fields(l) {
				if v, err := strconv.ParseFloat(f, 64); err == nil {
					page = v
				}
			}
			continue
		}
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		n, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), "."), 64)
		if err == nil {
			pages[strings.TrimSpace(k)] = n
		}
	}
	vals["MemTotal"] = total
	vals["MemAvailable"] = (pages["Pages free"] + pages["Pages inactive"] + pages["Pages speculative"] + pages["Pages purgeable"]) * page
	return vals
}
