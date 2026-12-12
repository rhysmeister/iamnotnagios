package status

import "testing"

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
