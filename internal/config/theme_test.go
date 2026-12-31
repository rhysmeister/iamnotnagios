package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iann/iann/internal/themes"
)

// docsThemeExample returns the custom theme example from docs.js.
func docsThemeExample(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "${css(`\n[data-theme=\"acme\"]")
	if i < 0 {
		t.Fatal("theme example not found in docs.js")
	}
	src = src[i+len("${css(`\n"):]
	return src[:strings.Index(src, "`)}")]
}

func themeProblems(m *Model) []string {
	var out []string
	for _, p := range m.Problems {
		if p.Object == "server" {
			out = append(out, p.Severity+": "+p.Message+" ("+p.Hint+")")
		}
	}
	return out
}

func TestThemeDefaultsToSystem(t *testing.T) {
	m := load(t, "server: { listen: \":8080\" }\n")
	if m.Cfg.Server.Theme != "system" {
		t.Fatalf("theme = %q, want system", m.Cfg.Server.Theme)
	}
	if p := themeProblems(m); len(p) != 0 {
		t.Fatal(p)
	}
}

func TestThemeBuiltin(t *testing.T) {
	for _, id := range []string{"dark", "light", "fjord", "sand", "phosphor", "contrast", "system"} {
		m := load(t, "server: { theme: "+id+" }\n")
		if p := themeProblems(m); len(p) != 0 {
			t.Errorf("%s: %v", id, p)
		}
	}
}

func TestThemeUnknown(t *testing.T) {
	m := load(t, "server: { theme: fjrod }\n")
	p := themeProblems(m)
	if len(p) != 1 || !strings.Contains(p[0], `unknown theme "fjrod"`) || !strings.Contains(p[0], `did you mean "fjord"?`) {
		t.Fatalf("problems = %v", p)
	}
	if m.Cfg.Server.Theme != "system" {
		t.Errorf("an unknown theme should fall back to system, got %q", m.Cfg.Server.Theme)
	}
}

// The custom-theme example in the docs (Documentation → Themes) must work.
func TestThemeCustomCSS(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "themes"), 0o755); err != nil {
		t.Fatal(err)
	}
	css := docsThemeExample(t)
	if m := themes.Missing([]byte(css), "acme"); len(m) != 0 {
		t.Fatalf("the docs theme example does not set %v", m)
	}
	if err := os.WriteFile(filepath.Join(dir, "themes", "acme.css"), []byte(css), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(p, []byte("server:\n  theme: acme\n  theme_css: themes/acme.css\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, files, probs := Load(p)
	m := Resolve(cfg, files)
	m.Problems = append(probs, m.Problems...)
	if pr := themeProblems(m); len(pr) != 0 {
		t.Fatal(pr)
	}
	if want := filepath.Join(dir, "themes", "acme.css"); m.Cfg.Server.ThemeCSS != want {
		t.Errorf("theme_css = %q, want %q (resolved relative to the config file)", m.Cfg.Server.ThemeCSS, want)
	}
}

func TestThemeCustomCSSMissing(t *testing.T) {
	m := load(t, "server: { theme_css: nope.css }\n")
	p := themeProblems(m)
	if len(p) != 1 || !strings.Contains(p[0], "cannot read theme_css") {
		t.Fatalf("problems = %v", p)
	}
}

func TestThemeCustomIncomplete(t *testing.T) {
	dir := t.TempDir()
	css := `[data-theme="dark"] { --accent: #f0f; }
[data-theme="half"] { --theme-label: "Half"; --bg: #000; --text: #fff; }`
	if err := os.WriteFile(filepath.Join(dir, "t.css"), []byte(css), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(p, []byte("server: { theme: half, theme_css: t.css }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, files, probs := Load(p)
	m := Resolve(cfg, files)
	m.Problems = append(probs, m.Problems...)
	pr := themeProblems(m)
	// Adjusting the built-in dark theme is fine; the new "half" theme is incomplete.
	if len(pr) != 1 || !strings.HasPrefix(pr[0], "warning: ") || !strings.Contains(pr[0], `theme "half"`) || !strings.Contains(pr[0], "--panel") {
		t.Fatalf("problems = %v", pr)
	}
}
