package themes

import (
	"strings"
	"testing"
)

func TestBuiltin(t *testing.T) {
	want := map[string]string{"dark": "dark", "light": "light", "fjord": "dark", "sand": "light", "phosphor": "dark", "contrast": "dark"}
	got := Builtin()
	if len(got) != len(want) {
		t.Fatalf("got %d built-in themes, want %d: %+v", len(got), len(want), got)
	}
	for _, th := range got {
		scheme, ok := want[th.ID]
		if !ok {
			t.Errorf("unexpected theme %q", th.ID)
			continue
		}
		if th.Scheme != scheme {
			t.Errorf("%s: scheme %q, want %q", th.ID, th.Scheme, scheme)
		}
		if th.Label == th.ID || th.Label == "" {
			t.Errorf("%s: missing --theme-label", th.ID)
		}
	}
}

// Every built-in theme must set every base colour the UI relies on.
func TestBuiltinComplete(t *testing.T) {
	for _, th := range Builtin() {
		if m := Missing(CSS, th.ID); len(m) != 0 {
			t.Errorf("theme %q does not set %v", th.ID, m)
		}
	}
}

func TestParse(t *testing.T) {
	css := `
/* [data-theme="commented"] { --theme-label: "No"; } */
[data-theme="acme"] { --theme-label: "Acme Corp"; color-scheme: light; --accent: #e11d48; }
[data-theme='bare'] { --accent: red; }
[data-theme="acme"] .card { border-radius: 0; }
.x [data-theme="nested"] { color: red; }
[data-theme="dark"] { --theme-label: "Our dark"; color-scheme: dark; }
`
	got := Parse([]byte(css))
	ids := []string{}
	for _, th := range got {
		ids = append(ids, th.ID)
	}
	if strings.Join(ids, ",") != "acme,bare,dark" {
		t.Fatalf("ids = %v", ids)
	}
	if got[0].Label != "Acme Corp" || got[0].Scheme != "light" {
		t.Errorf("acme = %+v", got[0])
	}
	if got[1].Label != "bare" || got[1].Scheme != "dark" {
		t.Errorf("bare = %+v", got[1])
	}

	all := Merge(got)
	if all[0].ID != "dark" || all[0].Label != "Our dark" || !all[0].Custom {
		t.Errorf("custom dark should replace the built-in in place: %+v", all[0])
	}
	if all := Merge(Parse([]byte(`[data-theme="light"] { --accent: red; }`))); all[1].Label != "Daylight" || all[1].Scheme != "light" {
		t.Errorf("a partial override should keep the built-in label and scheme: %+v", all[1])
	}
	if last := all[len(all)-1]; last.ID != "bare" || !last.Custom {
		t.Errorf("custom themes should follow the built-ins: %+v", last)
	}
}
