package config

import "testing"

// Keeps the macro example in the documentation (internal/web/static/docs.js) honest.
func TestDocsMacroExample(t *testing.T) {
	out, unk := Expand("curl -fsS https://$HOSTADDRESS$:$PORT$/$PATH$", map[string]string{"HOSTADDRESS": "10.0.1.11", "PORT": "8443", "PATH": "health"})
	if out != "curl -fsS https://10.0.1.11:8443/health" || len(unk) != 0 {
		t.Fatalf("got %q %v", out, unk)
	}
}
