package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every command main dispatches on (by its first name) is in the docs' CLI
// reference.
func TestDocsCLIReference(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../../internal/web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	docs := string(b)
	docs = docs[strings.Index(docs, "id: 'cli'"):]
	sw := string(src)
	sw = sw[strings.Index(sw, "switch cmd {"):]
	sw = sw[:strings.Index(sw, "\n\t}\n")]
	n := 0
	for _, m := range regexp.MustCompile(`\n\tcase "([a-z0-9-]+)"`).FindAllStringSubmatch(sw, -1) {
		n++
		if !strings.Contains(docs, "<code>iann "+m[1]) {
			t.Errorf("iann %s is not in the CLI reference", m[1])
		}
	}
	if n < 10 {
		t.Fatalf("found only %d commands", n)
	}
}
