package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/sshx"
)

const apiTestConfig = `
server: { title: api-test }
hosts:
  - { name: web01, address: 127.0.0.1, check: none }
host_groups:
  - { name: core, members: [web01] }
`

type apiEnv struct {
	t        *testing.T
	ts       *httptest.Server
	s        *Server
	cfgPath  string
	dataDir  string
	admin    string // token secrets
	viewer   string
	original []byte
}

func newAPIEnv(t *testing.T) *apiEnv {
	t.Helper()
	return newAPIEnvWith(t, apiTestConfig)
}

// newAPIEnvWith is newAPIEnv with another configuration.
func newAPIEnvWith(t *testing.T, cfg string) *apiEnv {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "iann.yaml")
	os.WriteFile(cfgPath, []byte(cfg), 0o644)
	data := filepath.Join(dir, "data")
	sm, err := sshx.New(data)
	if err != nil {
		t.Fatal(err)
	}
	e := engine.New(cfgPath, data, sm)
	if p := e.Reload("test"); p.HasErrors() {
		t.Fatal(p)
	}
	users, _ := auth.Open(data)
	users.Create(auth.User{Username: "root", Email: "root@example.com", Role: auth.RoleAdmin}, "a-long-password-1")
	users.Create(auth.User{Username: "watcher", Email: "watcher@example.com", Role: auth.RoleViewer}, "a-long-password-2")
	adm, _, err := users.CreateToken("root", "ansible", 0)
	if err != nil {
		t.Fatal(err)
	}
	vw, _, _ := users.CreateToken("watcher", "dash", time.Hour)
	s := &Server{Engine: e, Users: users, SSH: sm}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return &apiEnv{t: t, ts: ts, s: s, cfgPath: cfgPath, dataDir: data, admin: adm, viewer: vw, original: []byte(cfg)}
}

// call sends a request with a bearer token (no CSRF header: not needed).
func (a *apiEnv) call(token, method, path string, body any) (int, map[string]any) {
	a.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, a.ts.URL+path, rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	b, _ := io.ReadAll(resp.Body)
	if json.Unmarshal(b, &out) != nil {
		var list []any
		if json.Unmarshal(b, &list) == nil {
			out = map[string]any{"list": list}
		}
	}
	return resp.StatusCode, out
}

func TestConfigAPI(t *testing.T) {
	a := newAPIEnv(t)
	objFile := filepath.Join(a.dataDir, "objects.yaml")

	// Authentication.
	if code, _ := a.call("", "GET", "/api/v1/config", nil); code != 401 {
		t.Errorf("no token: %d", code)
	}
	if code, _ := a.call("iann_wrong", "GET", "/api/v1/config", nil); code != 401 {
		t.Errorf("bad token: %d", code)
	}
	if code, _ := a.call(a.viewer, "GET", "/api/v1/config/hosts", nil); code != 403 {
		t.Errorf("viewer reads config: %d", code) // view_config is operator+
	}
	if code, _ := a.call(a.admin, "POST", "/api/me/tokens", map[string]string{"name": "x"}); code != 403 {
		t.Errorf("a token minted a token: %d", code)
	}

	// Schema.
	code, schema := a.call(a.admin, "GET", "/api/v1/config/schema", nil)
	if code != 200 || !strings.Contains(mustJSON(schema), `"name":"ssh","type":"object"`) {
		t.Fatalf("schema: %d %s", code, mustJSON(schema)[:300])
	}

	// Add a host: created, then the same again is no change.
	host := map[string]any{"address": "192.0.2.20", "environment": "prod", "groups": []string{"core"}, "ssh": map[string]any{"user": "iann"}, "check": "none"}
	code, r := a.call(a.admin, "PUT", "/api/v1/config/hosts/web02?dry_run=1", host)
	if code != 200 || r["changed"] != true || fileExists(objFile) {
		t.Fatalf("dry run: %d %v (file written: %v)", code, r, fileExists(objFile))
	}
	code, r = a.call(a.admin, "PUT", "/api/v1/config/hosts/web02", host)
	if code != 200 || r["changed"] != true || r["created"] != true || !strings.Contains(r["diff"].(map[string]any)["after"].(string), "address: 192.0.2.20") {
		t.Fatalf("add: %d %v", code, r)
	}
	if code, r = a.call(a.admin, "PUT", "/api/v1/config/hosts/web02", host); r["changed"] != false {
		t.Errorf("repeat: %d %v", code, r)
	}
	if a.s.Engine.Model().Hosts["web02"] == nil {
		t.Error("web02 not loaded")
	}
	if b, _ := os.ReadFile(a.cfgPath); !bytes.Equal(b, a.original) {
		t.Error("the user's config was written")
	}

	// Refusals.
	if code, r = a.call(a.admin, "PUT", "/api/v1/config/hosts/web03", map[string]any{"adress": "x"}); code != 400 || !strings.Contains(r["error"].(string), `unknown field "adress"`) {
		t.Errorf("unknown field: %d %v", code, r)
	}
	if code, r = a.call(a.admin, "PUT", "/api/v1/config/services/bad", map[string]any{"hosts": []string{"web02"}, "command": "no-such-thing"}); code != 422 || r["problems"] == nil {
		t.Errorf("invalid config: %d %v", code, r)
	}
	if code, r = a.call(a.admin, "PUT", "/api/v1/config/hosts/web01", host); code != 409 || !strings.Contains(r["error"].(string), "iann.yaml") {
		t.Errorf("host from the user's file: %d %v", code, r)
	}
	if code, _ = a.call(a.admin, "PUT", "/api/v1/config/nonsense/x", host); code != 404 {
		t.Errorf("unknown kind: %d", code)
	}
	if code, _ = a.call(a.admin, "DELETE", "/api/v1/config/host_groups/core", nil); code != 409 {
		t.Errorf("delete from the user's file: %d", code)
	}
	if code, r = a.call(a.admin, "DELETE", "/api/v1/config/hosts/ghost", nil); code != 200 || r["changed"] != false {
		t.Errorf("delete absent: %d %v", code, r)
	}

	// Lists show both, with where they come from.
	_, r = a.call(a.admin, "GET", "/api/v1/config/hosts", nil)
	items := mustJSON(r)
	if !strings.Contains(items, `"managed":true,"name":"web02"`) && !strings.Contains(items, `"name":"web02"`) || !strings.Contains(items, "iann.yaml:4") {
		t.Errorf("list: %s", items)
	}

	// Secrets: never returned; sending the placeholder back keeps them.
	wh := map[string]any{"type": "slack", "url": "https://hooks.example.com/T000/SECRET"}
	if code, r = a.call(a.admin, "PUT", "/api/v1/config/webhooks/ops", wh); code != 200 || strings.Contains(mustJSON(r), "SECRET") {
		t.Fatalf("webhook: %d %s", code, mustJSON(r))
	}
	_, r = a.call(a.admin, "GET", "/api/v1/config/webhooks/ops", nil)
	got := r["object"].(map[string]any)
	if got["url"] != redacted {
		t.Errorf("url shown: %v", got)
	}
	got["timeout"] = "5s"
	a.call(a.admin, "PUT", "/api/v1/config/webhooks/ops", got)
	if b, _ := os.ReadFile(objFile); !strings.Contains(string(b), "T000/SECRET") || !strings.Contains(string(b), "timeout: 5s") {
		t.Errorf("secret lost on round trip:\n%s", b)
	}

	// Settings.
	code, r = a.call(a.admin, "PUT", "/api/v1/config/settings/defaults", map[string]any{"interval": "2m", "max_attempts": 4})
	if code != 200 || r["changed"] != true || a.s.Engine.Model().Cfg.Defaults.MaxAttempts != 4 {
		t.Fatalf("defaults: %d %v", code, r)
	}
	if code, r = a.call(a.admin, "PUT", "/api/v1/config/settings/server", map[string]any{"title": "x"}); code != 409 {
		t.Errorf("server is set in iann.yaml: %d %v", code, r)
	}
	if code, _ = a.call(a.admin, "PUT", "/api/v1/config/settings/smtp", map[string]any{"host": "smtp.example.com", "password": "hunter2-secret"}); code != 200 {
		t.Errorf("smtp: %d", code)
	}
	_, r = a.call(a.admin, "GET", "/api/v1/config/settings/smtp", nil)
	if strings.Contains(mustJSON(r), "hunter2") || r["effective"].(map[string]any)["password"] != redacted {
		t.Errorf("smtp password shown: %s", mustJSON(r))
	}

	// Delete, and a group delete drops references within the file.
	a.call(a.admin, "PUT", "/api/v1/config/host_groups/edge", map[string]any{"members": []string{"web02"}})
	a.call(a.admin, "PUT", "/api/v1/config/services/ping", map[string]any{"host_groups": []string{"edge", "core"}, "command": "ping"})
	if code, r = a.call(a.admin, "DELETE", "/api/v1/config/host_groups/edge", nil); code != 200 || r["changed"] != true {
		t.Fatalf("delete group: %d %v", code, r)
	}
	_, r = a.call(a.admin, "GET", "/api/v1/config/services/ping", nil)
	if hg := mustJSON(r["object"]); strings.Contains(hg, "edge") || !strings.Contains(hg, "core") {
		t.Errorf("reference not dropped: %s", hg)
	}

	// Events name the token.
	found := false
	for _, ev := range a.s.Engine.Events(1000, "") {
		found = found || strings.Contains(ev.Message, "host web02 added through the API (token ansible)")
	}
	if !found {
		t.Error("no event for the API change")
	}

	// Tokens: created elsewhere (the CLI) work at once; revoked ones stop.
	other, _ := auth.Open(a.dataDir)
	secret, info, err := other.CreateToken("root", "cli-made", 0)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if code, _ = a.call(secret, "GET", "/api/v1/config", nil); code != 200 {
		t.Errorf("CLI token: %d", code)
	}
	if _, err := other.RevokeToken(info.ID, ""); err != nil {
		t.Fatal(err)
	}
	if code, _ = a.call(secret, "GET", "/api/v1/config", nil); code != 401 {
		t.Errorf("revoked token still works: %d", code)
	}
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestParseTTL(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 0, "never": 0, "90d": 90 * 24 * time.Hour, "1y": 365 * 24 * time.Hour, "12h": 12 * time.Hour} {
		if got, err := auth.ParseTTL(in); err != nil || got != want {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
	for _, bad := range []string{"-1d", "soon", "0d"} {
		if _, err := auth.ParseTTL(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
