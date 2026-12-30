package objects

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iann/iann/internal/config"
)

// docsExample returns the data/objects.yaml example from the "Groups &
// services in the UI" section of docs.js.
func docsExample(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	const start = "${code(`\n# data/objects.yaml"
	i := strings.Index(src, start)
	if i < 0 {
		t.Fatal("objects.yaml example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	return src[:strings.Index(src, "`)}")]
}

func resolveWith(t *testing.T, objectsYAML []byte) *config.Model {
	t.Helper()
	dir := t.TempDir()
	main := filepath.Join(dir, "iann.yaml")
	extra := filepath.Join(dir, "objects.yaml")
	cfg := "hosts:\n  - { name: web01, address: 192.0.2.1, check: none }\n  - { name: web02, address: 192.0.2.2, check: none }\n  - { name: db01, address: 192.0.2.3, check: none }\n"
	if err := os.WriteFile(main, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extra, objectsYAML, 0o644); err != nil {
		t.Fatal(err)
	}
	c, files, probs := config.LoadWith(main, extra)
	m := config.Resolve(c, files)
	if all := append(probs, m.Problems...); all.HasErrors() {
		t.Fatalf("errors: %v", all)
	}
	return m
}

// The example must load and mean what the docs say, and the UI must be
// able to read it and write it back without changing its meaning.
func TestDocsObjectsExample(t *testing.T) {
	ex := docsExample(t)
	m := resolveWith(t, []byte(ex))
	if g := m.HostGroups["web"]; g == nil || strings.Join(g.Members, ",") != "web01,web02" {
		t.Errorf("web: %+v", g)
	}
	if m.ObjByKey["web01/cpu"] == nil || m.ObjByKey["db01/cpu"] != nil {
		t.Error("the web group's linux profile must apply to web hosts only")
	}
	o := m.ObjByKey["web02/https"]
	if o == nil || o.Args.Map["url"] != "https://192.0.2.2/" || o.Interval.String() != "30s" { // $HOSTADDRESS$ expanded
		t.Fatalf("web02/https: %+v", o)
	}
	if g := m.ServiceGroups["web-stack"]; g == nil || !strings.Contains(strings.Join(g.Members, ","), "web01/https") {
		t.Errorf("web-stack: %+v", g)
	}

	// Round trip through the UI's own types.
	path := filepath.Join(t.TempDir(), "objects.yaml")
	if err := os.WriteFile(path, []byte(ex), 0o600); err != nil {
		t.Fatal(err)
	}
	d, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.List("host_groups")) != 1 || len(d.List("services")) != 1 || len(d.List("service_groups")) != 1 {
		t.Fatalf("loaded %d/%d/%d objects", len(d.List("host_groups")), len(d.List("services")), len(d.List("service_groups")))
	}
	b, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	m2 := resolveWith(t, b)
	if len(m2.Objects) != len(m.Objects) || m2.ObjByKey["web02/https"].Args.Map["expect_status"] != "200-399" {
		t.Fatalf("rewritten file means something else:\n%s", b)
	}
}

func TestPutAndRemove(t *testing.T) {
	d, _ := Parse(nil)
	if err := d.Put(KindHostGroup, "", Object{"name": " web ", "members": []any{"web*"}, "description": ""}); err != nil {
		t.Fatal(err)
	}
	if g, _ := d.Get("host_groups", "web"); g["description"] != nil || g["name"] != "web" {
		t.Errorf("cleaned: %v", g)
	}
	if err := d.Put(KindHostGroup, "", Object{"name": "web"}); err == nil {
		t.Error("adding a second web must fail")
	}
	if err := d.Put(KindHostGroup, "nope", Object{"name": "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("changing a group that is not there: %v", err)
	}
	for _, bad := range []Object{
		{"name": "a b", "command": "tcp"},
		{"name": "a", "command": "tcp", "timeout": "1 minute"},
		{"name": "a", "command": "tcp", "colour": "red"},
		{"name": "a", "hosts": "web01-not-a-list", "command": "tcp", "max_attempts": "three"},
	} {
		if err := d.Put("services", "", bad); err == nil {
			t.Errorf("%v must be refused", bad)
		}
	}
	err := d.Put("hosts", "", Object{"name": "h", "ssh": Object{"user": "iann", "prot": 22}})
	if err == nil || !strings.Contains(err.Error(), `unknown field "prot"`) || !strings.Contains(err.Error(), "port") {
		t.Errorf("nested unknown field: %v", err)
	}
	if err := d.Remove("host_groups", "web"); err != nil || d.Has(KindHostGroup, "web") {
		t.Errorf("remove: %v", err)
	}
	if b, _ := d.Bytes(); b != nil {
		t.Error("an empty document is no file at all")
	}
}

// Every kind and section round-trips, in a stable order, and loads as IANN
// configuration.
func TestAllKindsAndSections(t *testing.T) {
	d, _ := Parse(nil)
	put := func(kind, name string, o Object) {
		t.Helper()
		changed, created, err := d.Upsert(kind, name, o)
		if err != nil || !changed || !created {
			t.Fatalf("%s %s: %v %v %v", kind, name, changed, created, err)
		}
	}
	put("environments", "prod", Object{"description": "Production", "color": "#c33"})
	put("commands", "check-foo", Object{"line": "/usr/lib/nagios/plugins/check_foo -H $HOSTADDRESS$"})
	put("checks", "web-https", Object{"command": "http", "args": Object{"url": "https://$HOSTADDRESS$/"}, "interval": "30s"})
	put("profiles", "web", Object{"include": []any{"linux"}, "services": []any{Object{"name": "nginx", "command": "procs", "args": Object{"name": "nginx"}}}})
	put("hosts", "web09", Object{"address": "192.0.2.10", "environment": "prod", "profiles": []any{"web"}, "ssh": Object{"user": "iann"}, "check": "none"})
	put("host_groups", "web", Object{"members": []any{"web*"}})
	put("services", "https", Object{"host_groups": []any{"web"}, "check": "web-https", "groups": []any{"frontend"}})
	put("service_groups", "frontend", Object{"members": []any{"*/https"}})
	put("webhooks", "ops", Object{"type": "slack", "url_env": "OPS_SLACK"})
	put("subscriptions", "oncall", Object{"to": []any{"oncall@example.com"}, "webhooks": []any{"ops"}, "states": []any{"CRITICAL"}})
	put("kubernetes", "prod-k8s", Object{"kubeconfig": "/etc/iann/kubeconfig", "environment": "prod"})
	for sec, o := range map[string]Object{"defaults": {"interval": "2m", "max_attempts": 5}, "smtp": {"host": "smtp.example.com", "port": 587, "from": "iann@example.com"}, "notifications": {"default_rollup": "5m"}, "ssh": {"user": "iann", "use_agent": false}} {
		if changed, err := d.SetSection(sec, o); err != nil || !changed {
			t.Fatalf("section %s: %v %v", sec, changed, err)
		}
	}
	if _, err := d.SetSection("server", Object{"listen": ":9"}); err == nil {
		t.Error("server.listen must be refused")
	}
	if _, err := d.SetSection("defaults", Object{"intervall": "1m"}); err == nil {
		t.Error("unknown setting must be refused")
	}
	// Clearing a section that isn't set changes nothing; clearing one that is, does.
	if changed, err := d.SetSection("server", Object{}); err != nil || changed {
		t.Errorf("clear unset section: %v %v", changed, err)
	}
	if changed, err := d.SetSection("notifications", nil); err != nil || !changed {
		t.Errorf("clear notifications: %v %v", changed, err)
	}
	d.SetSection("notifications", Object{"default_rollup": "5m"})
	// The same again changes nothing.
	if changed, _, _ := d.Upsert("hosts", "web09", Object{"address": "192.0.2.10", "environment": "prod", "profiles": []any{"web"}, "ssh": Object{"user": "iann"}, "check": "none"}); changed {
		t.Error("an identical host reported a change")
	}
	if changed, _ := d.SetSection("defaults", Object{"max_attempts": 5, "interval": "2m"}); changed {
		t.Error("identical defaults reported a change")
	}
	b, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	order := []string{"\ndefaults:", "\nssh:", "\nnotifications:", "default_rollup:", "smtp:", "webhooks:", "subscriptions:", "\nenvironments:", "\ncommands:", "\nchecks:", "\nprofiles:", "\nhosts:", "\nhost_groups:", "\nservices:", "\nservice_groups:", "\nkubernetes:"}
	last := -1
	for _, o := range order {
		i := strings.Index(out, o)
		if i < last {
			t.Fatalf("%q out of order in:\n%s", o, out)
		}
		last = i
	}
	if !strings.Contains(out, "  - name: web09\n    address: 192.0.2.10\n    environment: prod") || !strings.Contains(out, "use_agent: false") {
		t.Errorf("fields in config order, false kept:\n%s", out)
	}
	// Reading it back gives the same file.
	d2, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := d2.Bytes()
	if string(b2) != out {
		t.Errorf("not stable:\n%s\n---\n%s", out, b2)
	}
	// And IANN loads it, kubeconfig aside (no cluster here).
	d2.Remove("kubernetes", "prod-k8s")
	b3, _ := d2.Bytes()
	m := resolveWith(t, b3)
	if m.ObjByKey["web09/https"] == nil || m.ObjByKey["web09/nginx"] == nil || m.Cfg.Defaults.MaxAttempts != 5 {
		t.Errorf("model: https=%v nginx=%v max_attempts=%d", m.ObjByKey["web09/https"], m.ObjByKey["web09/nginx"], m.Cfg.Defaults.MaxAttempts)
	}
	// Renaming a group follows references.
	d2.RenameRefs("service_groups", "frontend", "web-stack")
	if s, _ := d2.Get("services", "https"); s["groups"].([]any)[0] != "web-stack" {
		t.Errorf("rename refs: %v", s)
	}
}
