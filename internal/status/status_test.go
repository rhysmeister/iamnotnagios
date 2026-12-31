package status

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestParsePluginOutput(t *testing.T) {
	short, long, perf := ParsePluginOutput("DISK OK - free 10% | /=90%;80;90\nline two\nline three | extra=1\nmore=2\n")
	if short != "DISK OK - free 10%" || long != "line two\nline three" || perf != "/=90%;80;90 extra=1 more=2" {
		t.Fatalf("got %q / %q / %q", short, long, perf)
	}
}

func TestParsePerfdata(t *testing.T) {
	p := ParsePerfdata("'root fs'=81.5%;80;90;0;100 time=0.02s")
	if len(p) != 2 || p[0].Label != "root fs" || p[0].Value != 81.5 || p[0].UOM != "%" || *p[0].Max != 100 || p[1].UOM != "s" {
		t.Fatalf("bad perf %+v", p)
	}
}

func TestWorst(t *testing.T) {
	if Worst(Warning, Critical) != Critical || Worst(Unknown, Warning) != Unknown || Worst(OK, Pending) != Pending {
		t.Fatal("severity order wrong")
	}
}

// Every error kind is in the docs' Troubleshooting table.
func TestErrorKindsDocumented(t *testing.T) {
	src, err := os.ReadFile("status.go")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	kinds := regexp.MustCompile(`Err[A-Z]\w*\s*=\s*"([a-z0-9_-]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(kinds) < 10 {
		t.Fatalf("found only %d error kinds", len(kinds))
	}
	for _, k := range kinds {
		if !strings.Contains(string(b), `<span class="tag err">`+k[1]+`</span>`) {
			t.Errorf("error kind %s is not in the Troubleshooting table", k[1])
		}
	}
}
