// Command labctl registers the IANN test lab's hosts through the host
// wizard's HTTP API, exactly as the web UI does, and checks the outcome.
// test/lab/lab.sh runs it; see test/lab/README.md.
//
//	go run ./test/lab/labctl [flags] INVENTORY...
//
// An inventory has one host per line: ADDRESS ROLE ENVIRONMENT. For every
// host labctl checks that:
//
//   - a wrong password is refused with ssh_auth (on the first host);
//   - discovery works and finds the OS, CPUs, memory, passwordless sudo and
//     the listening ports the host's role runs, with the right protocol,
//     process name and suggested check;
//   - registration installs IANN's key and logs in again without a password;
//   - discovery then works with no password at all;
//   - once checked, the host check and every port check are OK, and no
//     check is UNKNOWN or failing over SSH (profile checks may WARN on a busy
//     laptop; they are reported, not failed);
//   - registering a host again replaces it, and removing one works
//     (-churn).
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"sort"
	"strings"
	"time"
)

// expect lists the listeners each role must have (besides SSH on 22); see
// docker/entrypoint.sh and vm/provision.sh.
type expect struct {
	port    int
	proto   string // what IANN should find from the server ("" for local-only ports)
	kind    string // the check the wizard should suggest
	process string // "" = don't check (VMs: names vary by distribution)
	local   bool
}

var roles = map[string][]expect{
	"web":    {{80, "http", "http", "nginx", false}, {443, "https", "https-noverify", "nginx", false}, {8081, "", "procs", "admin-api", true}},
	"db":     {{5432, "tcp", "tcp", "postgres", false}, {9187, "http", "http", "pg_exporter", false}},
	"cache":  {{6379, "tcp", "tcp", "redis-server", false}, {11211, "tcp", "tcp", "memcached", false}},
	"app":    {{8080, "http", "http", "java", false}, {9100, "http", "http", "node_exporter", false}, {5000, "", "procs", "gunicorn", true}},
	"mq":     {{5672, "tcp", "tcp", "beam.smp", false}, {15672, "http", "http", "beam.smp", false}, {4369, "tcp", "tcp", "epmd", false}},
	"vm-web": {{80, "http", "http", "", false}},
	"vm-app": {{80, "http", "http", "", false}, {8080, "http", "http", "", false}, {5000, "", "procs", "", true}},
}

type target struct{ addr, role, env string }

type port struct {
	Port      int      `json:"port"`
	Addresses []string `json:"addresses"`
	LocalOnly bool     `json:"local_only"`
	Process   string   `json:"process"`
	Reachable bool     `json:"reachable"`
	Protocol  string   `json:"protocol"`
	Error     string   `json:"error"`
	Service   string   `json:"service"`
	Kind      string   `json:"kind"`
	Selected  bool     `json:"selected"`
}

type discovered struct {
	Address   string `json:"address"`
	Port      int    `json:"port"`
	OK        bool   `json:"ok"`
	Error     string `json:"error"`
	ErrorKind string `json:"error_kind"`
	Hint      string `json:"hint"`
	Name      string `json:"name"`
	Exists    string `json:"exists"`
	Replaces  bool   `json:"replaces"`
	Facts     *struct {
		Hostname  string `json:"hostname"`
		OS        string `json:"os"`
		Kernel    string `json:"kernel"`
		CPUs      int    `json:"cpus"`
		Memory    int64  `json:"memory_bytes"`
		Sudo      bool   `json:"sudo"`
		Container string `json:"container"`
	} `json:"facts"`
	Ports  []port `json:"ports"`
	TookMs int64  `json:"took_ms"`
}

type state struct {
	Key       string `json:"key"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	Status    string `json:"status"`
	Output    string `json:"output"`
	ErrorKind string `json:"error_kind"`
	Profile   string `json:"profile"`
	CheckName string `json:"check"`
}

type client struct {
	base string
	http *http.Client
}

func (c *client) do(method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, rd)
	req.Header.Set("X-IANN", "1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		var e struct{ Error string }
		_ = json.Unmarshal(b, &e)
		return fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, nonEmpty(e.Error, strings.TrimSpace(string(b))))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

var (
	failures []string
	warnings []string
	color    = os.Getenv("NO_COLOR") == "" && isTTY()
)

func isTTY() bool {
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func paint(code, s string) string {
	if !color {
		return s
	}
	return "\033[" + code + "m" + s + "\033[0m"
}

func step(s string) { fmt.Println(paint("1;36", "==> ") + paint("1", s)) }
func pass(format string, a ...any) {
	fmt.Println("    " + paint("32", "✓ ") + fmt.Sprintf(format, a...))
}
func fail(format string, a ...any) {
	m := fmt.Sprintf(format, a...)
	failures = append(failures, m)
	fmt.Println("    " + paint("31", "✗ ") + m)
}
func warn(format string, a ...any) {
	m := fmt.Sprintf(format, a...)
	warnings = append(warnings, m)
	fmt.Println("    " + paint("33", "! ") + m)
}

func main() {
	url := flag.String("url", "http://localhost:8080", "IANN base URL")
	adminUser := flag.String("admin", "admin", "IANN user (an admin)")
	adminPW := flag.String("admin-password", os.Getenv("IANN_LAB_ADMIN_PASSWORD"), "IANN password (default $IANN_LAB_ADMIN_PASSWORD)")
	sshPW := flag.String("ssh-password", nonEmpty(os.Getenv("IANN_LAB_PASSWORD"), "iann-lab"), "the lab hosts' iann password")
	sshUser := flag.String("ssh-user", "iann", "SSH user on the lab hosts")
	timeout := flag.Duration("timeout", 6*time.Minute, "how long to wait for every check to run")
	batch := flag.Int("batch", 25, "hosts per discovery request")
	churn := flag.Bool("churn", true, "also re-register one host and remove/re-add another")
	verifyOnly := flag.Bool("verify-only", false, "skip registration; only check the hosts' current state")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: labctl [flags] INVENTORY...   (lines: ADDRESS ROLE ENVIRONMENT)")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	var targets []target
	for _, f := range flag.Args() {
		ts, err := readInventory(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		targets = append(targets, ts...)
	}
	if len(targets) == 0 {
		fmt.Fprintln(os.Stderr, "labctl: the inventory is empty: is the lab up? (test/lab/lab.sh status)")
		os.Exit(2)
	}
	jar, _ := cookiejar.New(nil)
	c := &client{base: strings.TrimRight(*url, "/"), http: &http.Client{Jar: jar, Timeout: 3 * time.Minute}}
	start := time.Now()

	step(fmt.Sprintf("Signing in to %s as %s", c.base, *adminUser))
	if err := c.do("POST", "/api/login", map[string]string{"username": *adminUser, "password": *adminPW}, nil); err != nil {
		fmt.Fprintln(os.Stderr, "labctl:", err)
		os.Exit(1)
	}
	var meta struct {
		SSHUser string `json:"ssh_user"`
	}
	if err := c.do("GET", "/api/hosts/wizard", nil, &meta); err != nil {
		fmt.Fprintln(os.Stderr, "labctl: this IANN has no host wizard:", err)
		os.Exit(1)
	}
	pass("signed in; wizard ready (default SSH user %s)", meta.SSHUser)

	names := map[string]string{} // address -> IANN name
	if !*verifyOnly {
		registerAll(c, targets, names, *sshUser, *sshPW, *batch, *churn)
	} else {
		for _, t := range targets {
			names[t.addr] = ""
		}
	}
	verify(c, targets, names, *timeout)

	fmt.Println()
	elapsed := time.Since(start).Round(time.Second)
	if len(failures) > 0 {
		fmt.Printf("%s %d failure(s), %d warning(s) in %s\n", paint("1;31", "FAIL"), len(failures), len(warnings), elapsed)
		for _, f := range failures {
			fmt.Println("  - " + f)
		}
		os.Exit(1)
	}
	fmt.Printf("%s %d hosts, %d warning(s) in %s\n", paint("1;32", "PASS"), len(targets), len(warnings), elapsed)
}

func readInventory(path string) ([]target, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []target
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		fs := strings.Fields(l)
		if len(fs) != 3 {
			return nil, fmt.Errorf("%s: want ADDRESS ROLE ENVIRONMENT, got %q", path, l)
		}
		if _, ok := roles[fs[1]]; !ok {
			return nil, fmt.Errorf("%s: unknown role %q", path, fs[1])
		}
		out = append(out, target{fs[0], fs[1], fs[2]})
	}
	return out, sc.Err()
}

func discover(c *client, addrs []string, user, password string, batch int) map[string]discovered {
	out := map[string]discovered{}
	for i := 0; i < len(addrs); i += batch {
		j := min(i+batch, len(addrs))
		var r struct{ Results []discovered }
		if err := c.do("POST", "/api/hosts/discover", map[string]any{"addresses": addrs[i:j], "user": user, "password": password}, &r); err != nil {
			for _, a := range addrs[i:j] {
				out[a] = discovered{Address: a, Error: err.Error()}
			}
			continue
		}
		for k, d := range r.Results {
			out[addrs[i+k]] = d
		}
	}
	return out
}

func registerAll(c *client, targets []target, names map[string]string, user, password string, batch int, churn bool) {
	addrs := make([]string, len(targets))
	for i, t := range targets {
		addrs[i] = t.addr
	}

	step("A wrong password is refused")
	bad := discover(c, addrs[:1], user, password+"-wrong", 1)[addrs[0]]
	if bad.OK && discover(c, addrs[:1], user, "", 1)[addrs[0]].OK {
		// IANN tries its key too, and an earlier run installed it.
		warn("%s: not tested: IANN's key is already installed there (lab.sh down and up for a clean run)", addrs[0])
	} else if bad.OK || bad.ErrorKind != "ssh_auth" || bad.Hint == "" {
		fail("%s: wrong password: ok=%v kind=%q hint=%q", addrs[0], bad.OK, bad.ErrorKind, bad.Hint)
	} else {
		pass("%s: %s (hint: %s)", addrs[0], bad.ErrorKind, bad.Hint)
	}

	step(fmt.Sprintf("Discovering %d hosts with the password", len(targets)))
	t0 := time.Now()
	found := discover(c, addrs, user, password, batch)
	fmt.Printf("    (%s)\n", time.Since(t0).Round(time.Millisecond))
	byGroup := map[[2]string][]target{}
	for _, t := range targets {
		d := found[t.addr]
		if !checkDiscovery(t, d) {
			continue
		}
		names[t.addr] = d.Name
		k := [2]string{t.env, t.role}
		byGroup[k] = append(byGroup[k], t)
	}

	step("Registering through the wizard (key install + passwordless login)")
	keys := make([][2]string, 0, len(byGroup))
	for k := range byGroup {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i][0]+keys[i][1] < keys[j][0]+keys[j][1] })
	for _, k := range keys {
		register(c, k[0], k[1], byGroup[k], found, user, password)
	}

	step("Discovery again, without a password (IANN's key only)")
	var registered []string
	for _, t := range targets {
		if names[t.addr] != "" {
			registered = append(registered, t.addr)
		}
	}
	again := discover(c, registered, user, "", batch)
	okN := 0
	for _, a := range registered {
		if d := again[a]; d.OK {
			okN++
		} else {
			fail("%s: key-only login failed: %s %s", a, d.ErrorKind, d.Error)
		}
	}
	if okN == len(registered) {
		pass("all %d hosts log in without a password", okN)
	}

	if churn && len(registered) >= 2 {
		step("Re-registering and removing")
		first, second := targets[0], targets[1]
		for _, t := range targets {
			if t.addr == registered[0] {
				first = t
			}
			if t.addr == registered[1] {
				second = t
			}
		}
		d := again[first.addr]
		if !d.Replaces {
			fail("%s: discovery should say registering it again replaces %s", first.addr, d.Name)
		}
		register(c, first.env, first.role, []target{first}, map[string]discovered{first.addr: d}, user, "")
		n := names[second.addr]
		if err := c.do("DELETE", "/api/hosts/registered/"+n, nil, nil); err != nil {
			fail("remove %s: %v", n, err)
		} else {
			pass("%s removed", n)
		}
		register(c, second.env, second.role, []target{second}, map[string]discovered{second.addr: again[second.addr]}, user, "")
	}
}

func checkDiscovery(t target, d discovered) bool {
	if !d.OK {
		fail("%s: discovery failed: %s %s (%s)", t.addr, d.ErrorKind, d.Error, d.Hint)
		return false
	}
	f := d.Facts
	var probs []string
	if f == nil || f.OS == "" || f.CPUs < 1 || f.Memory <= 0 || f.Kernel == "" {
		probs = append(probs, fmt.Sprintf("incomplete facts %+v", f))
	}
	if f != nil && !f.Sudo {
		probs = append(probs, "no passwordless sudo")
	}
	if d.Exists != "" && !d.Replaces {
		probs = append(probs, "name "+d.Name+" already defined in "+d.Exists)
	}
	byPort := map[int]port{}
	for _, p := range d.Ports {
		byPort[p.Port] = p
	}
	sshWant := expect{22, "ssh", "ssh", "sshd", false}
	if strings.HasPrefix(t.role, "vm-") {
		sshWant.process = "" // socket-activated on some distributions: the listener is systemd
	}
	for _, w := range append([]expect{sshWant}, roles[t.role]...) {
		p, ok := byPort[w.port]
		switch {
		case !ok:
			probs = append(probs, fmt.Sprintf("port %d not found", w.port))
		case p.LocalOnly != w.local:
			probs = append(probs, fmt.Sprintf("port %d local_only=%v, want %v", w.port, p.LocalOnly, w.local))
		case !w.local && !p.Reachable:
			probs = append(probs, fmt.Sprintf("port %d unreachable from IANN: %s", w.port, p.Error))
		case p.Protocol != w.proto:
			probs = append(probs, fmt.Sprintf("port %d protocol %q, want %q", w.port, p.Protocol, w.proto))
		case p.Kind != w.kind:
			probs = append(probs, fmt.Sprintf("port %d suggested %q, want %q", w.port, p.Kind, w.kind))
		case w.process != "" && p.Process != w.process:
			probs = append(probs, fmt.Sprintf("port %d process %q, want %q", w.port, p.Process, w.process))
		case w.kind == "procs" && p.Process == "":
			probs = append(probs, fmt.Sprintf("port %d: no process name, so it can't be checked", w.port))
		}
	}
	if len(probs) > 0 {
		fail("%s (%s): %s", t.addr, nonEmpty(d.Name, "?"), strings.Join(probs, "; "))
		return false
	}
	pass("%-9s %-24s %-34s %2d CPU %6.1f GiB %d ports %5dms", t.addr, d.Name, trunc(f.OS, 34), f.CPUs, float64(f.Memory)/(1<<30), len(d.Ports), d.TookMs)
	return true
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n-1] + "…"
	}
	return s
}

func register(c *client, env, role string, ts []target, found map[string]discovered, user, password string) {
	type svc struct {
		Name    string `json:"name"`
		Kind    string `json:"kind"`
		Port    int    `json:"port"`
		Process string `json:"process"`
	}
	type host struct {
		Name        string `json:"name"`
		Address     string `json:"address"`
		Port        int    `json:"port"`
		Description string `json:"description"`
		Services    []svc  `json:"services"`
	}
	var hosts []host
	for _, t := range ts {
		d := found[t.addr]
		if !d.OK || d.Facts == nil {
			fail("%s: cannot register: discovery failed (%s)", t.addr, d.Error)
			continue
		}
		h := host{Name: d.Name, Address: d.Address, Port: d.Port, Description: d.Facts.OS}
		if d.Facts.Container != "" {
			h.Description += " · " + d.Facts.Container
		}
		for _, p := range d.Ports {
			// The wizard's defaults, plus the local-only ports it can check
			// as a process (the UI leaves those for the user to tick).
			if p.Selected || p.Kind == "procs" {
				h.Services = append(h.Services, svc{p.Service, p.Kind, p.Port, p.Process})
			}
		}
		hosts = append(hosts, h)
	}
	group := strings.TrimPrefix(role, "vm-")
	req := map[string]any{"user": user, "password": password, "install_key": password != "", "environment": env,
		"host_groups": []string{group, env}, "service_group": env + "-" + group, "profiles": []string{"linux"}, "hosts": hosts}
	var res struct {
		OK      bool
		Results []struct {
			Name         string `json:"name"`
			OK           bool   `json:"ok"`
			KeyInstalled bool   `json:"key_installed"`
			Passwordless bool   `json:"passwordless"`
			Services     int    `json:"services"`
			Error        string `json:"error"`
			Hint         string `json:"hint"`
		}
	}
	if len(hosts) == 0 {
		return
	}
	if err := c.do("POST", "/api/hosts/register", req, &res); err != nil {
		fail("register %s/%s: %v", env, role, err)
		return
	}
	for _, r := range res.Results {
		switch {
		case !r.OK:
			fail("%s: not registered: %s (%s)", r.Name, r.Error, r.Hint)
		case password != "" && !r.KeyInstalled:
			fail("%s: registered but the key was not installed", r.Name)
		case !r.Passwordless:
			fail("%s: no passwordless login", r.Name)
		default:
			how := "key installed, passwordless login works"
			if password == "" {
				how = "re-registered with the key alone"
			}
			pass("%-24s %-12s %-6s %2d checks · %s", r.Name, env, group, r.Services, how)
		}
	}
}

func verify(c *client, targets []target, names map[string]string, timeout time.Duration) {
	want := map[string]bool{}
	for _, t := range targets {
		if n := names[t.addr]; n != "" {
			want[n] = true
		}
	}
	verifyAll := len(want) == 0 // -verify-only: every host in the lab's environments
	envs := map[string]bool{}
	for _, t := range targets {
		envs[t.env] = true
	}
	step(fmt.Sprintf("Waiting up to %s for every check to run", timeout))
	deadline := time.Now().Add(timeout)
	var states []state
	for {
		var snap struct {
			States []struct {
				state
				Environment string `json:"environment"`
			} `json:"states"`
		}
		if err := c.do("GET", "/api/snapshot", nil, &snap); err != nil {
			fail("snapshot: %v", err)
			return
		}
		states = states[:0]
		pending := 0
		for _, s := range snap.States {
			if (verifyAll && envs[s.Environment]) || want[s.Host] {
				states = append(states, s.state)
				if s.Status == "PENDING" {
					pending++
				}
			}
		}
		if pending == 0 && len(states) > 0 || time.Now().After(deadline) {
			if pending > 0 {
				fail("%d of %d checks still PENDING after %s", pending, len(states), timeout)
			}
			break
		}
		fmt.Printf("\r    %d of %d checks done…", len(states)-pending, len(states))
		time.Sleep(5 * time.Second)
	}
	fmt.Print("\r\033[K")

	step(fmt.Sprintf("Results: %d checks on %d hosts", len(states), countHosts(states)))
	byHost := map[string][]state{}
	for _, s := range states {
		byHost[s.Host] = append(byHost[s.Host], s)
	}
	hosts := make([]string, 0, len(byHost))
	for h := range byHost {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	total := map[string]int{}
	for _, h := range hosts {
		cnt := map[string]int{}
		var bad, soft []string
		for _, s := range byHost[h] {
			cnt[s.Status]++
			total[s.Status]++
			label := s.Name
			if s.Kind == "host" {
				label = "host check"
			}
			switch {
			case s.Status == "OK" || s.Status == "PENDING":
			case s.Status == "UNKNOWN" || strings.HasPrefix(s.ErrorKind, "ssh"):
				bad = append(bad, fmt.Sprintf("%s %s: %s", label, s.Status, s.Output))
			case s.Profile == "":
				bad = append(bad, fmt.Sprintf("%s %s: %s", label, s.Status, s.Output)) // host check and port checks must be OK
			default:
				soft = append(soft, fmt.Sprintf("%s %s: %s", label, s.Status, s.Output))
			}
		}
		line := fmt.Sprintf("%-26s %s", h, counts(cnt))
		if len(bad) > 0 {
			fail("%s\n        %s", line, strings.Join(bad, "\n        "))
			continue
		}
		if len(soft) > 0 {
			warn("%s\n        %s", line, strings.Join(soft, "\n        "))
			continue
		}
		pass("%s", line)
	}
	fmt.Printf("    total: %s\n", counts(total))
}

func countHosts(states []state) int {
	h := map[string]bool{}
	for _, s := range states {
		h[s.Host] = true
	}
	return len(h)
}

func counts(c map[string]int) string {
	var parts []string
	for _, k := range []string{"OK", "WARNING", "CRITICAL", "UNKNOWN", "PENDING"} {
		if c[k] > 0 {
			code := map[string]string{"OK": "32", "WARNING": "33", "CRITICAL": "31", "UNKNOWN": "35", "PENDING": "2"}[k]
			parts = append(parts, paint(code, fmt.Sprintf("%d %s", c[k], k)))
		}
	}
	return strings.Join(parts, " · ")
}
