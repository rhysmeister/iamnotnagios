package register

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/iann/iann/internal/config"
)

// docsHostsExample returns the data/hosts.yaml example from the "Adding
// hosts" section of docs.js.
func docsHostsExample(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	const start = "${code(`\n# data/hosts.yaml (written by the host wizard)"
	i := strings.Index(src, start)
	if i < 0 {
		t.Fatal("hosts.yaml example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	return src[:strings.Index(src, "`)}")]
}

// The example must load and mean what the docs say, and it must be what
// the wizard really writes for that registration.
func TestDocsHostsExample(t *testing.T) {
	example := docsHostsExample(t)
	dir := t.TempDir()
	main := filepath.Join(dir, "iann.yaml")
	hosts := filepath.Join(dir, "hosts.yaml")
	if err := os.WriteFile(main, []byte("ssh: { user: iann }\nservice_groups:\n  - { name: web-stack, members: [\"*/https\"] }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hosts, []byte(example), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, files, probs := config.LoadWith(main, hosts)
	m := config.Resolve(cfg, files)
	if probs = append(probs, m.Problems...); probs.HasErrors() {
		t.Fatalf("docs example has errors: %v", probs)
	}
	const h = "web01-ubuntu2404"
	if m.ObjByKey[h+"/systemd"] != nil || m.ObjByKey[h+"/cpu"] == nil {
		t.Error("the example's profile must drop systemd and keep the rest of linux")
	}
	if o := m.ObjByKey[h+"/https"]; o == nil || o.Args.Map["url"] != "https://10.0.0.21/" || o.Args.Map["insecure"] != "true" {
		t.Errorf("https: %+v", o)
	}
	if g := m.ServiceGroups["web-stack"]; g == nil || len(g.Members) != 13 { // 10 linux checks + 3 port checks
		t.Errorf("web-stack should hold every service of the host: %+v", g)
	}

	// The wizard writes the same thing (comments aside).
	d := &Doc{}
	if err := d.Put(Host{Name: h, Address: "10.0.0.21", User: "iann", Environment: "prod", Groups: []string{"web"},
		Description: "Ubuntu 24.04.1 LTS · 2 CPUs · 1.9 GiB", ServiceGroup: "web-stack", Profiles: []string{"linux"}, Exclude: []string{"systemd"},
		Services: []PortService{{Name: "http", Kind: KindHTTP, Port: 80}, {Name: "https", Kind: KindHTTPSNoVerify, Port: 443},
			{Name: "admin-api", Kind: KindProcs, Port: 8081, Process: "admin-api"}}}); err != nil {
		t.Fatal(err)
	}
	b, _ := d.Bytes()
	if err := os.WriteFile(hosts, b, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg2, files2, _ := config.LoadWith(main, hosts)
	m2 := config.Resolve(cfg2, files2)
	if len(m2.Objects) != len(m.Objects) {
		t.Fatalf("the wizard writes %d checks, the docs example %d:\n%s", len(m2.Objects), len(m.Objects), b)
	}
	for k, o := range m.ObjByKey {
		o2 := m2.ObjByKey[k]
		if o2 == nil || o2.CommandName != o.CommandName || strings.Join(o2.Groups, ",") != strings.Join(o.Groups, ",") {
			t.Errorf("%s differs between the docs and what the wizard writes", k)
		}
		for a, v := range o.Args.Map {
			if o2 != nil && o2.Args.Map[a] != v {
				t.Errorf("%s arg %s: docs %q, wizard %q", k, a, v, o2.Args.Map[a])
			}
		}
	}
}

// The "other connections" example loads, means those connections, and is
// what the wizard writes for them.
func TestDocsOtherConnectionsExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	const start = "${code(`\n# data/hosts.yaml: other connections"
	i := strings.Index(src, start)
	if i < 0 {
		t.Fatal("other connections example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	example := strings.ReplaceAll(src[:strings.Index(src, "`)}")], `\\`, `\`)

	t.Setenv("IANN_WINRM_PASSWORD", "x")
	dir := t.TempDir()
	main := filepath.Join(dir, "iann.yaml")
	kc := filepath.Join(dir, "kubeconfig")
	_ = os.WriteFile(kc, []byte("apiVersion: v1\nkind: Config\n"), 0o600)
	if err := os.WriteFile(main, []byte("ssh: { user: iann }\nkubernetes:\n  - { name: prod, kubeconfig: "+kc+", context: prod }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	load := func(yamlText string) *config.Model {
		t.Helper()
		hosts := filepath.Join(dir, "hosts.yaml")
		if err := os.WriteFile(hosts, []byte(yamlText), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, files, probs := config.LoadWith(main, hosts)
		m := config.Resolve(cfg, files)
		if probs = append(probs, m.Problems...); probs.HasErrors() {
			t.Fatalf("errors: %v\n%s", probs, yamlText)
		}
		return m
	}
	m := load(example)
	want := map[string]string{"app01": "docker://app@myapp-app-1", "prometheus-0": "kubectl://monitoring/prometheus-0", "win-srv01": `winrm://LAB\monitor@10.0.0.50:5985`}
	for name, w := range want {
		if c := m.HostConn[name]; c == nil || c.String() != w {
			t.Errorf("docs %s: %v, want %s", name, c, w)
		}
	}
	if c := m.HostConn["prometheus-0"]; c != nil && (c.Kubectl.Kubeconfig != kc || c.Kubectl.Context != "prod") {
		t.Errorf("cluster: prod must bring its kubeconfig: %+v", c.Kubectl)
	}
	if m.ObjByKey["win-srv01/cpu"] == nil || m.ObjByKey["app01/cpu"] == nil {
		t.Error("profile checks missing")
	}

	d := &Doc{}
	for _, h := range []Host{
		{Name: "app01", Address: "myapp-app-1", Profiles: []string{"linux"}, Conn: &Conn{Type: ConnDocker, Docker: &DockerEntry{Container: "myapp-app-1", User: "app"}}},
		{Name: "prometheus-0", Address: "10.42.0.17", Profiles: []string{"linux"}, Conn: &Conn{Type: ConnKubectl, Kubectl: &KubectlEntry{Pod: "prometheus-0", Namespace: "monitoring", Cluster: "prod"}}},
		{Name: "win-srv01", Address: "10.0.0.50", Profiles: []string{"windows"}, Conn: &Conn{Type: ConnWinRM, WinRM: &WinRMEntry{User: `LAB\monitor`, PasswordEnv: "IANN_WINRM_PASSWORD"}}},
	} {
		if err := d.Put(h); err != nil {
			t.Fatal(err)
		}
	}
	out, _ := d.Bytes()
	if !strings.Contains(string(out), "https: false") {
		t.Errorf("the wizard must write https for WinRM hosts:\n%s", out)
	}
	m2 := load(string(out))
	for name := range want {
		if a, b := m.HostConn[name], m2.HostConn[name]; b == nil || a.String() != b.String() {
			t.Errorf("%s: docs %v, wizard %v", name, a, b)
		}
	}
	if len(m2.Objects) != len(m.Objects) {
		t.Errorf("the wizard writes %d checks, the docs %d", len(m2.Objects), len(m.Objects))
	}
}

// The "Hosts behind a jump host" example loads, and is what the wizard
// writes for such a host.
func TestDocsViaHostsExample(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	const start = "${code(`\n# data/hosts.yaml, a host added through"
	i := strings.Index(src, start)
	if i < 0 {
		t.Fatal("jump host example not found in docs.js")
	}
	example := src[i+len("${code(`\n"):]
	example = example[:strings.Index(example, "`)}")]
	dir := t.TempDir()
	main, hosts := filepath.Join(dir, "iann.yaml"), filepath.Join(dir, "hosts.yaml")
	if err := os.WriteFile(main, []byte("ssh: { user: iann }\nhosts:\n  - { name: bastion, address: 192.0.2.10, ssh: { user: jump } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hosts, []byte(example), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, files, probs := config.LoadWith(main, hosts)
	m := config.Resolve(cfg, files)
	if probs = append(probs, m.Problems...); probs.HasErrors() {
		t.Fatalf("docs example has errors: %v", probs)
	}
	if st := m.HostSSH["db01"]; st == nil || st.Via == nil || st.Via.Host != "bastion" {
		t.Fatalf("db01 is not reached through bastion: %+v", st)
	}
	if o := m.ObjByKey["db01"]; o == nil || o.CheckName != "connection" {
		t.Errorf("db01's host check: %+v", o)
	}
	if o := m.ObjByKey["db01/postgres"]; o == nil || o.Args.Map["name"] != "postgres" {
		t.Errorf("postgres: %+v", o)
	}

	// The wizard writes the same thing (comments aside).
	ports := BehindJump([]Listener{{Port: 5432, Process: "postgres"}}, "bastion")
	Suggest(ports, 22, nil)
	d := &Doc{}
	if err := d.Put(Host{Name: "db01", Address: "10.20.0.5", User: "iann", Via: "bastion", Profiles: []string{"linux"},
		Description: "Debian GNU/Linux 12 (bookworm) · 4 CPUs · 7.8 GiB",
		Services:    []PortService{{Name: ports[0].Service, Kind: ports[0].Kind, Port: 5432, Process: "postgres"}}}); err != nil {
		t.Fatal(err)
	}
	var want, got any
	wb, _ := d.Bytes()
	_ = yaml.Unmarshal([]byte(example), &want)
	_ = yaml.Unmarshal(wb, &got)
	if !reflect.DeepEqual(want, got) {
		t.Errorf("the wizard writes\n%s\nbut the docs show\n%s", wb, example)
	}
}
