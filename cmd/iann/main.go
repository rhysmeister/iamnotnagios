// Command iann is IANN - I Am Not Nagios - a modern infrastructure monitor.
package main

import (
	"bufio"
	_ "time/tzdata" // downtime timezones work without zoneinfo on the host (static binary, minimal images)

	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/iann/iann/internal/audit"
	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/notify"
	"github.com/iann/iann/internal/ping"
	"github.com/iann/iann/internal/scaffold"
	"github.com/iann/iann/internal/sshx"
	"github.com/iann/iann/internal/status"
	"github.com/iann/iann/internal/web"
	"golang.org/x/term"
)

var version = "1.0.0"

const usage = `IANN - I Am Not Nagios  v%s

Usage:
  iann init [dir]                 create a starter configuration (default: current dir)
  iann serve    [-c config]       run the monitor and web UI (default command)
  iann validate [-c config]       check configuration and print problems
  iann test     [-c config] KEY   run one check now and print the result (KEY: host or host/service)
  iann list     [-c config]       list all hosts and checks
  iann user add NAME [-role admin|operator|viewer] [-email E] [-env prod,dev]
  iann user passwd NAME           set a user's password
  iann user list
  iann token create USER -name N [-expires 90d] [-scopes read,results:write,...]
                                  create an API token (for scripts and Ansible); printed once
  iann token list [USER]          list API tokens
  iann token revoke ID            revoke an API token
  iann downtime add KEY... [-for 2h | -until "2027-01-05 02:00"] [-start T] [-comment C] [-no-services]
                                  silence hosts or services (KEY: host or host/service)
  iann downtime list              list downtimes in effect and to come
  iann downtime remove ID         end an ad-hoc downtime now
  iann submit HOST/SERVICE STATUS [OUTPUT] [-url U] [-token T]
                                  send a passive result to a running IANN ($IANN_URL, $IANN_TOKEN)
  iann backup  [-c config] [-o FILE] [-no-history]
                                  write the configuration and data directory to a .tar.gz
  iann restore [-to DIR] [-data DIR] [-force] [-list] FILE
                                  restore a backup (stop IANN first)
  iann ssh-key                    print IANN's SSH public key
  iann ssh-install [-c config] HOST [-user U]
                                  install IANN's key on HOST (asks for the password once)
  iann version

%s
The configuration path defaults to $IANN_CONFIG, ./iann.yaml, then /etc/iann/iann.yaml.
`

func main() {
	log.SetFlags(log.LstdFlags)
	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve", "run":
		err = cmdServe(args)
	case "init":
		err = cmdInit(args)
	case "validate", "check":
		err = cmdValidate(args)
	case "test":
		err = cmdTest(args)
	case "list", "ls":
		err = cmdList(args)
	case "user", "users":
		err = cmdUser(args)
	case "token", "tokens":
		err = cmdToken(args)
	case "downtime", "downtimes":
		err = cmdDowntime(args)
	case "submit":
		err = cmdSubmit(args)
	case "backup":
		err = cmdBackup(args)
	case "restore":
		err = cmdRestore(args)
	case "ssh-key":
		err = cmdSSHKey(args)
	case "k8s", "kubernetes", "kube":
		err = cmdK8s(args)
	case "ssh-install":
		err = cmdSSHInstall(args)
	case "version", "--version", "-v":
		fmt.Println("iann", version)
	case "help", "-h", "--help":
		fmt.Printf(usage, version, k8sUsage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		fmt.Printf(usage, version, k8sUsage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func defaultConfig() string {
	if c := os.Getenv("IANN_CONFIG"); c != "" {
		return c
	}
	if _, err := os.Stat("iann.yaml"); err == nil {
		return "iann.yaml"
	}
	if _, err := os.Stat("/etc/iann/iann.yaml"); err == nil {
		return "/etc/iann/iann.yaml"
	}
	return "iann.yaml"
}

// parseFlags parses flags that may appear before or after positional args.
func parseFlags(fs *flag.FlagSet, args []string) []string {
	var pos []string
	for {
		_ = fs.Parse(args)
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
	return pos
}

func configFlag(fs *flag.FlagSet) *string {
	c := fs.String("c", defaultConfig(), "configuration file or directory")
	fs.StringVar(c, "config", defaultConfig(), "configuration file or directory")
	return c
}

// dataDir resolves server.data_dir relative to the config location.
func dataDir(cfgPath string, m *config.Model) string {
	d := "./data"
	if m != nil {
		d = m.Cfg.Server.DataDir
	}
	if env := os.Getenv("IANN_DATA_DIR"); env != "" {
		d = env
	}
	if !filepath.IsAbs(d) {
		base := cfgPath
		if fi, err := os.Stat(cfgPath); err == nil && !fi.IsDir() {
			base = filepath.Dir(cfgPath)
		}
		d = filepath.Join(base, d)
	}
	return d
}

func printProblems(probs config.Problems) {
	for _, p := range probs {
		color := "\033[33m"
		if p.Severity == "error" {
			color = "\033[31m"
		}
		if !term.IsTerminal(int(os.Stderr.Fd())) {
			color = ""
		}
		reset := ""
		if color != "" {
			reset = "\033[0m"
		}
		fmt.Fprintf(os.Stderr, "%s%s%s\n", color, p.String(), reset)
	}
}

func cmdValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ExitOnError)
	cfg := configFlag(fs)
	parseFlags(fs, args)
	m, probs := loadModel(*cfg)
	printProblems(probs)
	if m == nil || probs.HasErrors() {
		return fmt.Errorf("configuration has %d error(s)", probs.Errors())
	}
	hosts, svcs := len(m.Hosts), 0
	for _, o := range m.Objects {
		if o.Kind == "service" {
			svcs++
		}
	}
	fmt.Printf("✔ configuration OK: %d files, %d environments, %d hosts, %d host groups, %d service checks, %d service groups, %d warning(s)\n",
		len(m.Files), len(m.Envs), hosts, len(m.HostGroups), svcs, len(m.ServiceGroups), len(probs))
	return nil
}

func cmdList(args []string) error {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	cfg := configFlag(fs)
	parseFlags(fs, args)
	m, probs := loadModel(*cfg)
	if m == nil {
		printProblems(probs)
		return errors.New("cannot load configuration")
	}
	fmt.Printf("%-40s %-8s %-10s %-8s %-14s %s\n", "KEY", "KIND", "ENV", "RUN ON", "CHECK", "EVERY")
	objs := append([]*config.Object{}, m.Objects...)
	sort.Slice(objs, func(i, j int) bool { return objs[i].Key < objs[j].Key })
	for _, o := range objs {
		fmt.Printf("%-40s %-8s %-10s %-8s %-14s %s\n", o.Key, o.Kind, o.Environment, o.RunOn, o.CheckName, o.Interval)
	}
	return nil
}

func cmdTest(args []string) error {
	fs := flag.NewFlagSet("test", flag.ExitOnError)
	cfg := configFlag(fs)
	pos := parseFlags(fs, args)
	if len(pos) != 1 {
		return errors.New("usage: iann test KEY   (e.g. web01 or web01/disk or website)")
	}
	m, probs := loadModel(*cfg)
	if m == nil {
		printProblems(probs)
		return errors.New("cannot load configuration")
	}
	ssh, err := sshx.New(dataDir(*cfg, m))
	if err != nil {
		return err
	}
	ssh.SetConfig(m.Cfg.SSH)
	e := engine.New(*cfg, dataDir(*cfg, m), ssh)
	e.SetModel(m)
	if m.ObjByKey[pos[0]] == nil {
		var keys []string
		for k := range m.ObjByKey {
			if strings.Contains(k, pos[0]) {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		if len(keys) > 0 {
			return fmt.Errorf("no check %q; similar: %s", pos[0], strings.Join(keys, ", "))
		}
		return fmt.Errorf("no check %q (see 'iann list')", pos[0])
	}
	res, o, err := e.RunOnce(context.Background(), pos[0])
	if err != nil {
		return err
	}
	colors := map[status.Status]string{status.OK: "\033[32m", status.Warning: "\033[33m", status.Critical: "\033[31m", status.Unknown: "\033[35m"}
	c, reset := colors[res.Status], "\033[0m"
	if !term.IsTerminal(int(os.Stdout.Fd())) {
		c, reset = "", ""
	}
	fmt.Printf("%s%s%s  %s\n", c, res.Status, reset, res.Output)
	if res.LongOutput != "" {
		fmt.Println(indent(res.LongOutput))
	}
	fmt.Printf("\n  check:     %s (command %s, defined at %s)\n", o.CheckName, o.CommandName, o.Src)
	fmt.Printf("  ran on:    %s\n  command:   %s\n  exit code: %d\n  duration:  %s\n", res.RanOn, res.Command, res.ExitCode, res.Duration.Round(time.Millisecond))
	if res.Perfdata != "" {
		fmt.Printf("  perfdata:  %s\n", res.Perfdata)
	}
	if res.Stderr != "" {
		fmt.Printf("  stderr:\n%s\n", indent(res.Stderr))
	}
	if res.ErrorKind != "" {
		fmt.Printf("  error:     %s\n", res.ErrorKind)
	}
	if res.Hint != "" {
		fmt.Printf("  💡 hint:   %s\n", res.Hint)
	}
	if p := ssh.Pending(); len(p) > 0 {
		for _, k := range p {
			fmt.Printf("\n  ⚠ pending SSH host key for %s (%s, %s) – approve it in the web UI under SSH & Keys\n", k.HostPort, k.Fingerprint, k.Reason)
		}
	}
	return nil
}

func indent(s string) string {
	return "    " + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n    ")
}

func cmdInit(args []string) error {
	dir := "."
	if len(args) > 0 {
		dir = args[0]
	}
	written, err := scaffold.Write(dir)
	if err != nil {
		return err
	}
	for _, f := range written {
		fmt.Println("  created", f)
	}
	fmt.Printf("\n✔ IANN configuration created. Next:\n\n    cd %s && iann serve\n\nthen open http://localhost:8080 (the admin password is printed on first start).\n", dir)
	return nil
}

func openUsers(cfgPath string) (*auth.Store, error) {
	m, _ := loadModel(cfgPath)
	return auth.Open(dataDir(cfgPath, m))
}

func readPassword(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	if term.IsTerminal(int(os.Stdin.Fd())) {
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimRight(line, "\r\n"), err
}

func cmdToken(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: iann token create|list|revoke ...")
	}
	sub, args := args[0], args[1:]
	fs := flag.NewFlagSet("token", flag.ExitOnError)
	cfg := configFlag(fs)
	name := fs.String("name", "", "what the token is for, e.g. ansible")
	expires := fs.String("expires", "90d", "lifetime: 30d, 90d, 1y, 12h, or never")
	scopes := fs.String("scopes", "", "limit the token: read, results:write, actions:write, config:write, admin (comma-separated; default: everything the user may do)")
	pos := parseFlags(fs, args)
	store, err := openUsers(*cfg)
	if err != nil {
		return err
	}
	switch sub {
	case "create":
		if len(pos) != 1 || *name == "" {
			return errors.New("usage: iann token create USER -name N [-expires 90d] [-scopes read,results:write]")
		}
		ttl, err := auth.ParseTTL(*expires)
		if err != nil {
			return err
		}
		secret, t, err := store.CreateScopedToken(pos[0], *name, ttl, []string{*scopes})
		if err != nil {
			return err
		}
		exp := "never expires"
		if !t.Expires.IsZero() {
			exp = "expires " + t.Expires.Format("2006-01-02")
		}
		sc := "all of the user's rights"
		if len(t.Scopes) > 0 {
			sc = "scopes " + strings.Join(t.Scopes, ", ")
		}
		fmt.Fprintf(os.Stderr, "Token %s (%s) for %s, %s, %s. It is shown only now:\n", t.Name, t.ID, t.Username, sc, exp)
		fmt.Println(secret)
		return nil
	case "list":
		user := ""
		if len(pos) > 0 {
			user = pos[0]
		}
		for _, t := range store.Tokens(user) {
			exp, used := "never", "never"
			if !t.Expires.IsZero() {
				exp = t.Expires.Format("2006-01-02")
			}
			if !t.LastUsed.IsZero() {
				used = t.LastUsed.Format("2006-01-02 15:04")
			}
			sc := "all"
			if len(t.Scopes) > 0 {
				sc = strings.Join(t.Scopes, ",")
			}
			fmt.Printf("%-12s %-16s %-20s expires=%-10s used=%-16s scopes=%s\n", t.ID, t.Name, t.Username, exp, used, sc)
		}
		return nil
	case "revoke":
		if len(pos) != 1 {
			return errors.New("usage: iann token revoke ID")
		}
		t, err := store.RevokeToken(pos[0], "")
		if err != nil {
			return err
		}
		fmt.Printf("revoked %s (%s of %s)\n", t.ID, t.Name, t.Username)
		return nil
	}
	return fmt.Errorf("unknown token command %q", sub)
}

func cmdUser(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: iann user add|passwd|list ...")
	}
	sub, args := args[0], args[1:]
	fs := flag.NewFlagSet("user", flag.ExitOnError)
	cfg := configFlag(fs)
	role := fs.String("role", "viewer", "admin, operator or viewer")
	email := fs.String("email", "", "email address (required for add)")
	envs := fs.String("env", "", "comma separated environments this user may see (default all)")
	pos := parseFlags(fs, args)
	store, err := openUsers(*cfg)
	if err != nil {
		return err
	}
	switch sub {
	case "list":
		for _, u := range store.List() {
			e := "all"
			if len(u.Environments) > 0 {
				e = strings.Join(u.Environments, ",")
			}
			dis := ""
			if u.Disabled {
				dis = " (disabled)"
			}
			fmt.Printf("%-20s %-9s envs=%-15s %s%s\n", u.Username, u.Role, e, u.Email, dis)
		}
		return nil
	case "add":
		if len(pos) != 1 {
			return errors.New("usage: iann user add NAME -email E [-role R] [-env E1,E2]")
		}
		if _, err := auth.ValidateEmail(*email); err != nil {
			return fmt.Errorf("%v: give it with -email", err)
		}
		pw, err := readPassword("Password for " + pos[0] + ": ")
		if err != nil {
			return err
		}
		var el []string
		if *envs != "" {
			el = strings.Split(*envs, ",")
		}
		if err := store.Create(auth.User{Username: pos[0], Role: auth.Role(*role), Email: *email, Environments: el}, pw); err != nil {
			return err
		}
		fmt.Printf("✔ user %s created (%s)\n", pos[0], *role)
		return nil
	case "passwd":
		if len(pos) != 1 {
			return errors.New("usage: iann user passwd NAME")
		}
		pw, err := readPassword("New password for " + pos[0] + ": ")
		if err != nil {
			return err
		}
		if err := store.SetPassword(pos[0], pw, false); err != nil {
			return err
		}
		fmt.Println("✔ password updated")
		return nil
	}
	return fmt.Errorf("unknown user command %q", sub)
}

func cmdSSHKey(args []string) error {
	fs := flag.NewFlagSet("ssh-key", flag.ExitOnError)
	cfg := configFlag(fs)
	parseFlags(fs, args)
	m, _ := loadModel(*cfg)
	ssh, err := sshx.New(dataDir(*cfg, m))
	if err != nil {
		return err
	}
	fmt.Println(ssh.PublicKey())
	return nil
}

func cmdSSHInstall(args []string) error {
	fs := flag.NewFlagSet("ssh-install", flag.ExitOnError)
	cfg := configFlag(fs)
	user := fs.String("user", "", "override SSH user")
	pos := parseFlags(fs, args)
	if len(pos) != 1 {
		return errors.New("usage: iann ssh-install HOST")
	}
	m, probs := loadModel(*cfg)
	if m == nil {
		printProblems(probs)
		return errors.New("cannot load configuration")
	}
	t := m.HostSSH[pos[0]]
	if t == nil {
		return fmt.Errorf("host %q has no SSH configured", pos[0])
	}
	tc := *t
	if *user != "" {
		tc.User = *user
	}
	ssh, err := sshx.New(dataDir(*cfg, m))
	if err != nil {
		return err
	}
	ssh.SetConfig(m.Cfg.SSH)
	pw, err := readPassword(fmt.Sprintf("Password for %s@%s: ", tc.User, tc.HostPort()))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := ssh.Install(ctx, &tc, pw); err != nil {
		var se *sshx.Error
		if errors.As(err, &se) && se.Hint != "" {
			return fmt.Errorf("%v\n  hint: %s", err, se.Hint)
		}
		return err
	}
	fmt.Printf("✔ IANN key installed for %s@%s. Checks on %s will now run over SSH.\n", tc.User, tc.Host, tc.Host)
	return nil
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	cfg := configFlag(fs)
	listen := fs.String("listen", "", "override server.listen")
	parseFlags(fs, args)

	if _, err := os.Stat(*cfg); err != nil {
		return fmt.Errorf("no configuration at %s – run 'iann init' to create one", *cfg)
	}
	m, probs := loadModel(*cfg)
	if m == nil || probs.HasErrors() {
		printProblems(probs)
		return fmt.Errorf("configuration has %d error(s); fix them and start again", probs.Errors())
	}
	dd := dataDir(*cfg, m)
	if err := os.MkdirAll(dd, 0o700); err != nil {
		return err
	}
	users, err := auth.Open(dd)
	if err != nil {
		return err
	}
	users.TTL = m.Cfg.Server.SessionTTL.D()
	if users.Count() == 0 {
		pw := os.Getenv("IANN_ADMIN_PASSWORD")
		generated := pw == ""
		if generated {
			pw = auth.RandomPassword()
		}
		admin := auth.User{Username: "admin", Name: "Administrator", Role: auth.RoleAdmin, MustChangePW: generated, Email: os.Getenv("IANN_ADMIN_EMAIL")}
		if err := users.CreateFirstAdmin(admin, pw); err != nil {
			return fmt.Errorf("create admin: %w", err)
		}
		if generated {
			banner := strings.Repeat("━", 60)
			fmt.Printf("\n%s\n  First start: created user 'admin'\n  Password:    %s\n  (you will be asked to change it on first login)\n%s\n\n", banner, pw, banner)
		}
	}
	ssh, err := sshx.New(dd)
	if err != nil {
		return err
	}
	eng := engine.New(*cfg, dd, ssh)
	notifier := notify.New()
	notifier.UserSubs = users.AllSubscriptions
	notifier.OnEvent = eng.AddEvent
	notifier.Problems = eng.NotifiedProblems
	eng.NotifyHealth = notifier.Failures
	eng.Notifier = notifier
	ssh.OnKeyApproved = eng.RecheckHostPort
	eng.Reload("startup")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	eng.Start(ctx)
	go notifier.Run(ctx)

	addr := m.Cfg.Server.Listen
	if *listen != "" {
		addr = *listen
	}
	tlsOn := m.Cfg.Server.TLSCertFile != "" && m.Cfg.Server.TLSKeyFile != ""
	auditLog, err := audit.Open(dd)
	if err != nil {
		return fmt.Errorf("audit log: %w", err)
	}
	defer auditLog.Close()
	srv := &web.Server{Engine: eng, Users: users, SSH: ssh, Notifier: notifier, Secure: tlsOn, Version: version, Audit: auditLog, Pings: ping.Open(dd)}
	hs := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	scheme := "http"
	if tlsOn {
		scheme = "https"
	}
	host := addr
	if strings.HasPrefix(host, ":") {
		host = "localhost" + host
	}
	log.Printf("IANN %s listening on %s://%s (config %s, data %s)", version, scheme, host, *cfg, dd)
	if tlsOn {
		err = hs.ListenAndServeTLS(m.Cfg.Server.TLSCertFile, m.Cfg.Server.TLSKeyFile)
	} else {
		err = hs.ListenAndServe()
	}
	if errors.Is(err, http.ErrServerClosed) {
		eng.Save()
		log.Print("IANN stopped")
		return nil
	}
	return err
}
