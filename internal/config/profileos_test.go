package config

import "testing"

func TestProfileOS(t *testing.T) {
	m := Resolve(&Config{}, nil)
	for name, want := range map[string]string{"linux": "linux", "windows": "windows"} {
		if got := m.ProfileOS(name); got != want {
			t.Errorf("ProfileOS(%s) = %q, want %q", name, got, want)
		}
	}
}
