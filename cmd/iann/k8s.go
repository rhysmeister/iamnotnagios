package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/kube"
	"github.com/iann/iann/internal/status"
)

const k8sUsage = `Kubernetes:
  iann k8s contexts               list the contexts in your kubeconfig
  iann k8s add [CONTEXT...]       start monitoring clusters (asks which, if none given)
        -env ENV                  environment (default: guessed from the name, else "default")
        -name NAME                IANN name (default: derived from the context)
        -all                      add every context
        -simulate                 add a simulated demo cluster
  iann k8s test NAME|CONTEXT      connect now and show what IANN sees
  iann k8s list                   list monitored clusters
  iann k8s remove NAME            stop monitoring a cluster added with 'k8s add' or the web UI
  iann k8s rbac [-namespace NS] [-kubeconfig]
                                  print a read-only ServiceAccount/ClusterRole for IANN
                                  (-kubeconfig: also print how to build a kubeconfig from it)
`

// loadModel loads the configuration plus the clusters and hosts added
// through the UI or CLI (data/kubernetes.yaml, data/hosts.yaml).
func loadModel(cfgPath string) (*config.Model, config.Problems) {
	m, probs := engine.LoadModel(cfgPath)
	var managed []string
	for _, f := range engine.ManagedFileNames {
		p := filepath.Join(dataDir(cfgPath, m), f)
		if _, err := os.Stat(p); err == nil {
			managed = append(managed, p)
		}
	}
	if len(managed) > 0 {
		return engine.LoadModel(cfgPath, managed...)
	}
	return m, probs
}

func kubeManager(cfgPath string, m *config.Model) *kube.Manager {
	base := cfgPath
	if fi, err := os.Stat(cfgPath); err == nil && !fi.IsDir() {
		base = filepath.Dir(cfgPath)
	}
	return kube.NewManager(dataDir(cfgPath, m), base)
}

func colorOn() bool { return term.IsTerminal(int(os.Stdout.Fd())) }

func paint(st status.Status, s string) string {
	if !colorOn() {
		return s
	}
	c := map[status.Status]string{status.OK: "32", status.Warning: "33", status.Critical: "31", status.Unknown: "35", status.Pending: "90"}[st]
	return "\033[" + c + "m" + s + "\033[0m"
}

func dim(s string) string {
	if !colorOn() {
		return s
	}
	return "\033[2m" + s + "\033[0m"
}

func cmdK8s(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(k8sUsage)
		return nil
	}
	sub, args := args[0], args[1:]
	switch sub {
	case "contexts", "ctx":
		return k8sContexts(args)
	case "add":
		return k8sAdd(args)
	case "test", "check":
		return k8sTest(args)
	case "list", "ls":
		return k8sList(args)
	case "remove", "rm", "delete":
		return k8sRemove(args)
	case "rbac":
		return k8sRBAC(args)
	}
	fmt.Print(k8sUsage)
	return fmt.Errorf("unknown k8s command %q", sub)
}

func k8sContexts(args []string) error {
	fs := flag.NewFlagSet("k8s contexts", flag.ExitOnError)
	cfg := configFlag(fs)
	parseFlags(fs, args)
	kc, err := kube.LoadKubeconfig()
	if err != nil {
		return fmt.Errorf("%v\n  IANN reads $KUBECONFIG or ~/.kube/config of the user it runs as", err)
	}
	m, _ := loadModel(*cfg)
	var clusters map[string]*config.KubeCluster
	if m != nil {
		clusters = m.Kube
	}
	infos := kube.Monitored(kc.ListContexts(), clusters)
	fmt.Printf("  %-34s %-16s %-28s %s\n", "CONTEXT", "PLATFORM", "AUTH", "SERVER")
	for _, c := range infos {
		mark := " "
		if c.Current {
			mark = "*"
		}
		line := fmt.Sprintf("%s %-34s %-16s %-28s %s", mark, c.Name, c.Platform, c.Auth, c.Server)
		if c.Monitored != "" {
			line += paint(status.OK, "   ✔ monitored as "+c.Monitored)
		}
		if c.Problem != "" {
			line += paint(status.Warning, "   ⚠ "+c.Problem)
		}
		fmt.Println(line)
	}
	fmt.Println(dim("\n  * current context.  Add clusters with: iann k8s add CONTEXT [-env prod]"))
	return nil
}

// guessEnv picks an environment from a name: "prod-eks" → prod.
func guessEnv(name string, known []string) string {
	l := strings.ToLower(name)
	for _, e := range known {
		if e != "default" && strings.Contains(l, strings.ToLower(e)) {
			return e
		}
	}
	for _, pair := range [][2]string{{"prod", "prod"}, {"prd", "prod"}, {"stag", "staging"}, {"stg", "staging"}, {"test", "test"}, {"qa", "test"}, {"dev", "dev"},
		{"kind", "dev"}, {"minikube", "dev"}, {"docker-desktop", "dev"}, {"rancher-desktop", "dev"}, {"k3d", "dev"}} {
		if strings.Contains(l, pair[0]) {
			return pair[1]
		}
	}
	return "default"
}

func k8sAdd(args []string) error {
	fs := flag.NewFlagSet("k8s add", flag.ExitOnError)
	cfg := configFlag(fs)
	env := fs.String("env", "", "environment")
	name := fs.String("name", "", "IANN name for the cluster")
	all := fs.Bool("all", false, "add every context")
	sim := fs.Bool("simulate", false, "add a simulated demo cluster")
	pos := parseFlags(fs, args)

	m, probs := loadModel(*cfg)
	if m == nil {
		printProblems(probs)
		return errors.New("cannot load configuration (run 'iann init' first)")
	}
	km := kubeManager(*cfg, m)
	var known []string
	for _, e := range m.Envs {
		known = append(known, e.Name)
	}

	if *sim {
		n := *name
		if n == "" {
			n = "demo-k8s"
		}
		e := *env
		if e == "" {
			e = "prod"
		}
		if err := km.AddManaged(kube.ManagedCluster{Name: n, Simulate: true, Environment: e, NamespaceEnvironments: map[string]string{"*-staging": "staging"}}); err != nil {
			return err
		}
		fmt.Printf("%s added simulated cluster %s (%s) to %s\n", paint(status.OK, "✔"), n, e, km.ManagedFile())
		return nil
	}

	kc, err := kube.LoadKubeconfig()
	if err != nil {
		return fmt.Errorf("%v\n  Tip: add a cluster from the web UI by pasting a kubeconfig, or run 'iann k8s rbac' to create one", err)
	}
	infos := kube.Monitored(kc.ListContexts(), m.Kube)
	contexts := pos
	if *all {
		contexts = nil
		for _, c := range infos {
			if c.Monitored == "" {
				contexts = append(contexts, c.Name)
			}
		}
	}
	if len(contexts) == 0 {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return errors.New("name the contexts to add (see 'iann k8s contexts'), or use -all")
		}
		fmt.Println("Contexts in your kubeconfig:")
		for i, c := range infos {
			extra := ""
			if c.Monitored != "" {
				extra = paint(status.OK, "  (already monitored)")
			}
			fmt.Printf("  %2d) %-40s %s%s\n", i+1, c.Name, dim(c.Server), extra)
		}
		fmt.Print("\nAdd which? (numbers like 1,3 or 'all'): ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		line = strings.TrimSpace(line)
		for _, f := range strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ' ' }) {
			if f == "all" {
				for _, c := range infos {
					if c.Monitored == "" {
						contexts = append(contexts, c.Name)
					}
				}
				break
			}
			i, err := strconv.Atoi(f)
			if err != nil || i < 1 || i > len(infos) {
				return fmt.Errorf("not a choice: %q", f)
			}
			contexts = append(contexts, infos[i-1].Name)
		}
		if len(contexts) == 0 {
			return errors.New("nothing selected")
		}
	}
	if *name != "" && len(contexts) > 1 {
		return errors.New("-name can only be used when adding one context")
	}
	byName := map[string]kube.ContextInfo{}
	for _, c := range infos {
		byName[c.Name] = c
	}
	for _, ctxName := range contexts {
		info, ok := byName[ctxName]
		if !ok {
			return fmt.Errorf("context %q is not in your kubeconfig (see 'iann k8s contexts')", ctxName)
		}
		n := *name
		if n == "" {
			n = kube.DefaultName(ctxName)
		}
		if h, clash := m.Hosts[n]; clash && h.Kube == "" {
			return fmt.Errorf("%q is already a host name (%s); use -name", n, h.Src)
		}
		e := *env
		if e == "" {
			e = guessEnv(n, known)
		}
		fmt.Printf("→ %s (%s) … ", n, ctxName)
		res := km.Test(context.Background(), &config.KubeCluster{Name: n, Context: ctxName})
		if !res.OK {
			fmt.Println(paint(status.Critical, "cannot connect"))
			fmt.Printf("    %s\n", res.Error)
			if res.Hint != "" {
				fmt.Printf("    💡 %s\n", res.Hint)
			}
			fmt.Println(dim("    added anyway; IANN will keep trying and show the error in the UI"))
		} else {
			fmt.Printf("%s %s %s · %d nodes · %d pods · API %.0f ms\n", paint(status.OK, "✔"), res.Version, res.Platform, res.Nodes, res.Pods, res.LatencyMs)
			if len(res.Missing) > 0 {
				fmt.Printf("    %s cannot list %s – %s\n", paint(status.Warning, "⚠"), strings.Join(res.Missing, ", "), "run 'iann k8s rbac' for a read-only role")
			}
		}
		_ = info
		if err := km.AddManaged(kube.ManagedCluster{Name: n, Context: ctxName, Environment: e}); err != nil {
			return err
		}
		fmt.Printf("    environment %s · saved to %s\n", e, km.ManagedFile())
	}
	if m2, probs := loadModel(*cfg); m2 == nil || probs.HasErrors() {
		printProblems(probs)
		return errors.New("the configuration now has errors; fix them or run 'iann k8s remove NAME'")
	}
	fmt.Println(dim("\nA running 'iann serve' picks this up within a few seconds."))
	return nil
}

func k8sList(args []string) error {
	fs := flag.NewFlagSet("k8s list", flag.ExitOnError)
	cfg := configFlag(fs)
	parseFlags(fs, args)
	m, probs := loadModel(*cfg)
	if m == nil {
		printProblems(probs)
		return errors.New("cannot load configuration")
	}
	if len(m.KubeOrder) == 0 {
		fmt.Println("No Kubernetes clusters yet. Add one with: iann k8s add")
		return nil
	}
	km := kubeManager(*cfg, m)
	managed, _ := filepath.Abs(km.ManagedFile())
	fmt.Printf("%-24s %-10s %-34s %s\n", "NAME", "ENV", "CONNECTION", "DEFINED IN")
	for _, n := range m.KubeOrder {
		c := m.Kube[n]
		conn := "context " + nonEmpty(c.Context, "(current)")
		switch {
		case c.Simulate:
			conn = "simulated"
		case c.InCluster:
			conn = "in-cluster service account"
		case c.Server != "":
			conn = c.Server
		case c.Kubeconfig != "":
			conn = "kubeconfig " + filepath.Base(c.Kubeconfig)
		}
		src := c.Src.String()
		if abs, _ := filepath.Abs(c.Src.File); abs == managed {
			src = "added with k8s add / web UI"
		}
		fmt.Printf("%-24s %-10s %-34s %s\n", n, c.Environment, conn, dim(src))
	}
	return nil
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func k8sRemove(args []string) error {
	fs := flag.NewFlagSet("k8s remove", flag.ExitOnError)
	cfg := configFlag(fs)
	pos := parseFlags(fs, args)
	if len(pos) != 1 {
		return errors.New("usage: iann k8s remove NAME")
	}
	m, _ := loadModel(*cfg)
	if err := kubeManager(*cfg, m).RemoveManaged(pos[0]); err != nil {
		return err
	}
	fmt.Printf("%s %s removed\n", paint(status.OK, "✔"), pos[0])
	return nil
}

func k8sRBAC(args []string) error {
	fs := flag.NewFlagSet("k8s rbac", flag.ExitOnError)
	ns := fs.String("namespace", "iann", "namespace for the service account")
	withKC := fs.Bool("kubeconfig", false, "also print how to build a kubeconfig for IANN")
	parseFlags(fs, args)
	fmt.Print(kube.RBACManifest(*ns))
	if *withKC {
		fmt.Fprint(os.Stderr, "\n"+kube.KubeconfigScript(*ns))
	}
	return nil
}

func k8sTest(args []string) error {
	fs := flag.NewFlagSet("k8s test", flag.ExitOnError)
	cfg := configFlag(fs)
	verbose := fs.Bool("v", false, "show every check, not only problems")
	pos := parseFlags(fs, args)
	if len(pos) != 1 {
		return errors.New("usage: iann k8s test NAME|CONTEXT [-v]")
	}
	m, _ := loadModel(*cfg)
	km := kubeManager(*cfg, m)
	var c *config.KubeCluster
	if m != nil {
		c = m.Kube[pos[0]]
	}
	if c == nil {
		c = &config.KubeCluster{Name: kube.DefaultName(pos[0]), Context: pos[0]}
	}
	cp := *c
	fmt.Printf("Connecting to %s … ", cp.Name)
	start := time.Now()
	ev := km.Collect(context.Background(), &cp)
	fmt.Printf("%s\n\n", dim(time.Since(start).Round(time.Millisecond).String()))
	line := func(name string, r status.Result) {
		fmt.Printf("  %s %-40s %s\n", paint(r.Status, fmt.Sprintf("%-8s", r.Status)), name, r.Output)
		if r.Status != status.OK && r.Hint != "" {
			fmt.Printf("  %-8s %-40s %s\n", "", "", dim("💡 "+r.Hint))
		}
	}
	line(cp.Name, ev.Root)
	if ev.Inventory.Error != "" {
		return errors.New("cannot reach the cluster")
	}
	for _, sc := range config.KubeSummaryChecks {
		line(cp.Name+"/"+sc.Name, ev.Summary[sc.Name])
	}
	dyn := append([]kube.CheckResult(nil), ev.Dynamic...)
	sort.SliceStable(dyn, func(i, j int) bool { return dyn[i].Result.Status.Rank() > dyn[j].Result.Status.Rank() })
	counts := map[status.Status]int{}
	fmt.Println()
	for _, d := range dyn {
		counts[d.Result.Status]++
		if d.Result.Status != status.OK || *verbose {
			line(d.Name, d.Result)
		}
	}
	fmt.Printf("\n  %d discovered checks: %s ok, %s warning, %s critical, %s unknown\n", len(dyn),
		paint(status.OK, strconv.Itoa(counts[status.OK])), paint(status.Warning, strconv.Itoa(counts[status.Warning])),
		paint(status.Critical, strconv.Itoa(counts[status.Critical])), paint(status.Unknown, strconv.Itoa(counts[status.Unknown])))
	if !*verbose && counts[status.OK] > 0 {
		fmt.Println(dim("  (use -v to list the OK ones too)"))
	}
	return nil
}
