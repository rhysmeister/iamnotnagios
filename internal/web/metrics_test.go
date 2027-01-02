package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/status"
	"gopkg.in/yaml.v3"
)

const metricsConfig = `
server: { self_check: false %s}
environments: [{ name: prod }, { name: test }]
defaults: { interval: 2s, host_check: none }
hosts:
  - { name: web01, address: 127.0.0.1, environment: prod }
  - { name: web02, address: 127.0.0.1, environment: test }
commands:
  fakedisk: { line: "echo 'DISK WARNING - 85% used | used=85%;80;90;0;100 inodes=12%;~:80;@10:20 load=1.5'; exit 1", run_on: local }
services:
  - { name: disk, hosts: [web01, web02], command: fakedisk }
`

// metricsServer runs its checks once and returns when they have results.
func metricsServer(t *testing.T, server string) *Server {
	t.Helper()
	// Not t.TempDir: the engine saves its state as it stops.
	dir, err := os.MkdirTemp("", "iann-metrics")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		time.Sleep(200 * time.Millisecond)
		_ = os.RemoveAll(dir)
	})
	p := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(p, []byte(strings.Replace(metricsConfig, "%s", server, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	e := engine.New(p, filepath.Join(dir, "data"), nil)
	if pr := e.Reload("test"); pr.HasErrors() {
		t.Fatal(pr)
	}
	e.Start(ctx)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		done := true
		for _, st := range e.States([]string{"web01/disk", "web02/disk"}) {
			done = done && st.Status != status.Pending
		}
		if done {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return &Server{Engine: e, Version: "1.2.3"}
}

func scrape(s *Server, token string) (int, string) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	s.metrics(w, r)
	return w.Code, w.Body.String()
}

func TestMetrics(t *testing.T) {
	s := metricsServer(t, ", metrics: { public: true }")
	c, body := scrape(s, "")
	if c != http.StatusOK {
		t.Fatalf("%d %s", c, body)
	}
	for _, want := range []string{
		`iann_build_info{version="1.2.3"} 1`,
		"# TYPE iann_check_state gauge",
		`iann_check_state{key="web01/disk",host="web01",service="disk",env="prod",kind="service"} 1`,
		`iann_check_state{key="web02/disk",host="web02",service="disk",env="test",kind="service"} 1`,
		`iann_perfdata{key="web01/disk",host="web01",service="disk",env="prod",label="used",uom="%"} 85`,
		`iann_perfdata_warn{key="web01/disk",host="web01",service="disk",env="prod",label="used",uom="%"} 80`,
		`iann_perfdata_crit{key="web01/disk",host="web01",service="disk",env="prod",label="used",uom="%"} 90`,
		`iann_perfdata_max{key="web01/disk",host="web01",service="disk",env="prod",label="used",uom="%"} 100`,
		`iann_perfdata_warn{key="web01/disk",host="web01",service="disk",env="prod",label="inodes",uom="%"} 80`,
		`iann_perfdata{key="web01/disk",host="web01",service="disk",env="prod",label="load",uom=""} 1.5`,
		`iann_config_reloads_total{result="ok"} 1`,
		"# TYPE iann_notifications_total counter",
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	// Ranges with two ends have no single threshold.
	if strings.Contains(body, `iann_perfdata_crit{key="web01/disk",host="web01",service="disk",env="prod",label="inodes"`) {
		t.Error("@10:20 should be left out")
	}
	// Hosts with host_check: none are pending: left out.
	if strings.Contains(body, `iann_check_state{key="web01",`) {
		t.Error("pending host exported")
	}
	// Every line is a comment or a valid sample, and each family is declared once.
	sample := regexp.MustCompile(`^[a-z_]+(\{([a-z_]+="([^"\\]|\\.)*",?)*\})? [-+0-9.eE]+$|^[a-z_]+(\{.*\})? (NaN|[+-]Inf)$`)
	types := map[string]int{}
	for _, l := range strings.Split(strings.TrimSpace(body), "\n") {
		if strings.HasPrefix(l, "# TYPE ") {
			types[strings.Fields(l)[2]]++
			continue
		}
		if !strings.HasPrefix(l, "#") && !sample.MatchString(l) {
			t.Errorf("bad line %q", l)
		}
	}
	for n, c := range types {
		if c != 1 {
			t.Errorf("%s declared %d times", n, c)
		}
	}
}

func TestMetricsAuth(t *testing.T) {
	s := metricsServer(t, "")
	users, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Users = users
	if c, _ := scrape(s, ""); c != http.StatusUnauthorized {
		t.Errorf("no token: %d", c)
	}
	if c, _ := scrape(s, "iann_bogus"); c != http.StatusUnauthorized {
		t.Errorf("bad token: %d", c)
	}
	if err := users.Create(auth.User{Username: "grafana", Email: "grafana@example.com", Role: auth.RoleViewer, Environments: []string{"test"}}, "metrics-test-pw-1"); err != nil {
		t.Fatal(err)
	}
	tok, _, err := users.CreateToken("grafana", "prometheus", 0)
	if err != nil {
		t.Fatal(err)
	}
	c, body := scrape(s, tok)
	if c != http.StatusOK || !strings.Contains(body, `key="web02/disk"`) || strings.Contains(body, `key="web01/disk"`) {
		t.Errorf("token limited to test: %d\n%s", c, body)
	}

	s = metricsServer(t, ", metrics: { enabled: false }")
	if c, _ := scrape(s, ""); c != http.StatusNotFound {
		t.Errorf("disabled: %d", c)
	}
}

func TestEscapeLabel(t *testing.T) {
	if got := escapeLabel("a\"b\\c\nd"); got != `a\"b\\c\nd` {
		t.Errorf("got %s", got)
	}
}

// The scrape config in docs.js must parse, every metric the docs list must
// exist, and every metric the Grafana dashboard queries must exist.
func TestDocsMetricsExample(t *testing.T) {
	b, err := os.ReadFile("static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "${code(`\nscrape_configs:")
	if i < 0 {
		t.Fatal("scrape config not found in docs.js")
	}
	ex := src[i+len("${code(`\n"):]
	ex = ex[:strings.Index(ex, "`)}")]
	var sc struct {
		ScrapeConfigs []struct {
			JobName       string `yaml:"job_name"`
			MetricsPath   string `yaml:"metrics_path"`
			Authorization struct {
				CredentialsFile string `yaml:"credentials_file"`
			} `yaml:"authorization"`
			StaticConfigs []struct {
				Targets []string `yaml:"targets"`
			} `yaml:"static_configs"`
		} `yaml:"scrape_configs"`
	}
	if err := yaml.Unmarshal([]byte(ex), &sc); err != nil {
		t.Fatal(err)
	}
	if len(sc.ScrapeConfigs) != 1 || sc.ScrapeConfigs[0].MetricsPath != "/metrics" || sc.ScrapeConfigs[0].Authorization.CredentialsFile == "" || len(sc.ScrapeConfigs[0].StaticConfigs) != 1 {
		t.Errorf("scrape config: %+v", sc)
	}

	s := metricsServer(t, ", metrics: { public: true }")
	_, body := scrape(s, "")
	have := map[string]bool{}
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "# TYPE ") {
			have[strings.Fields(l)[2]] = true
		}
	}
	sec := src[strings.Index(src, "id: 'metrics'"):]
	sec = sec[:strings.Index(sec, "<h3>Grafana</h3>")]
	listed := map[string]bool{}
	for _, m := range regexp.MustCompile(`<code>(iann_[a-z_]+)</code>`).FindAllStringSubmatch(sec, -1) {
		listed[m[1]] = true
		if !have[m[1]] {
			t.Errorf("docs list %s, /metrics has no such family", m[1])
		}
	}
	for _, short := range []string{"_crit", "_min", "_max"} {
		if !have["iann_perfdata"+short] {
			t.Errorf("iann_perfdata%s missing", short)
		}
		listed["iann_perfdata"+short] = true
	}
	for m := range have {
		if !listed[m] {
			t.Errorf("%s is exported but not in the docs table", m)
		}
	}

	dash, err := os.ReadFile("../../contrib/grafana/iann-dashboard.json")
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(dash, &v); err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	for _, m := range regexp.MustCompile(`iann_[a-z_]+`).FindAllString(string(dash), -1) {
		if !have[m] && m != "iann_dashboard" {
			t.Errorf("the dashboard queries %s, which /metrics doesn't export", m)
		}
	}
}
