// Package themes holds IANN's built-in UI themes and reads theme definitions
// from CSS, so the server and `iann validate` know which themes exist.
//
// A theme is a CSS block `[data-theme="ID"] { … }` that sets the colour
// variables the UI uses. Operators add their own in the file named by
// server.theme_css, in the same format as themes.css.
package themes

import (
	_ "embed"
	"regexp"
	"strings"
)

// CSS is the stylesheet with the built-in themes, served at /themes.css.
//
//go:embed themes.css
var CSS []byte

// System is the theme choice that follows the operating system's light or
// dark preference, using the built-in "light" and "dark" themes.
const System = "system"

// BaseVars are the colour variables every theme must set; app.css derives
// the rest from them.
var BaseVars = []string{"--bg", "--bg2", "--panel", "--panel-solid", "--panel2", "--border", "--border2",
	"--text", "--text2", "--text3", "--hover", "--shadow", "--glow",
	"--accent", "--accent2", "--ok", "--warn", "--crit", "--unk", "--pend"}

// Theme describes one theme found in a stylesheet.
type Theme struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Scheme string `json:"scheme"` // "dark" or "light"
	Custom bool   `json:"custom,omitempty"`

	hasLabel, hasScheme bool // set explicitly in the block
}

var (
	blockRe  = regexp.MustCompile(`\[data-theme\s*=\s*["']?([A-Za-z0-9_-]+)["']?\s*\]\s*\{([^}]*)\}`)
	labelRe  = regexp.MustCompile(`--theme-label\s*:\s*["']([^"']*)["']`)
	schemeRe = regexp.MustCompile(`(?:^|[;\s{])color-scheme\s*:\s*(dark|light)`)
	cmtRe    = regexp.MustCompile(`(?s)/\*.*?\*/`)
)

// Parse lists the themes defined in css, in the order they first appear.
// Only top-level blocks whose selector is exactly [data-theme="ID"] count as
// definitions; rules such as [data-theme="x"] .card { … } are ignored.
func Parse(css []byte) []Theme {
	src := cmtRe.ReplaceAllString(string(css), "")
	var out []Theme
	idx := map[string]int{}
	for _, m := range blockRe.FindAllStringSubmatchIndex(src, -1) {
		// The selector must start a rule: preceded only by whitespace, '}' or start of file.
		pre := strings.TrimRight(src[:m[0]], " \t\r\n")
		if pre != "" && !strings.HasSuffix(pre, "}") {
			continue
		}
		id, body := src[m[2]:m[3]], src[m[4]:m[5]]
		t := Theme{ID: id, Label: id, Scheme: "dark"}
		if l := labelRe.FindStringSubmatch(body); l != nil && strings.TrimSpace(l[1]) != "" {
			t.Label, t.hasLabel = strings.TrimSpace(l[1]), true
		}
		if s := schemeRe.FindStringSubmatch(body); s != nil {
			t.Scheme, t.hasScheme = s[1], true
		}
		if i, ok := idx[id]; ok {
			out[i] = t
			continue
		}
		idx[id] = len(out)
		out = append(out, t)
	}
	return out
}

// Missing lists the base variables that theme id in css does not set.
func Missing(css []byte, id string) []string {
	src := cmtRe.ReplaceAllString(string(css), "")
	set := map[string]bool{}
	for _, m := range blockRe.FindAllStringSubmatch(src, -1) {
		if m[1] != id {
			continue
		}
		for _, d := range strings.Split(m[2], ";") {
			if k, _, ok := strings.Cut(d, ":"); ok {
				set[strings.TrimSpace(k)] = true
			}
		}
	}
	var out []string
	for _, v := range BaseVars {
		if !set[v] {
			out = append(out, v)
		}
	}
	return out
}

// Builtin lists the built-in themes.
func Builtin() []Theme { return Parse(CSS) }

// Merge returns the built-in themes followed by custom ones. A custom block
// with a built-in ID takes that theme's place in the list (its CSS is layered
// over the built-in one, so it may set only what it changes).
func Merge(custom []Theme) []Theme {
	out := Builtin()
	idx := map[string]int{}
	for i, t := range out {
		idx[t.ID] = i
	}
	for _, t := range custom {
		t.Custom = true
		if i, ok := idx[t.ID]; ok {
			if !t.hasLabel {
				t.Label = out[i].Label
			}
			if !t.hasScheme {
				t.Scheme = out[i].Scheme
			}
			out[i] = t
			continue
		}
		idx[t.ID] = len(out)
		out = append(out, t)
	}
	return out
}
