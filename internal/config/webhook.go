package config

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"text/template"
	"unicode/utf8"
)

var envRefRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// ExpandEnvRefs replaces ${NAME} with the value of environment variable NAME
// and lists the names that are not set. A bare $ is left alone.
func ExpandEnvRefs(s string) (string, []string) {
	var missing []string
	out := envRefRe.ReplaceAllStringFunc(s, func(m string) string {
		name := m[2 : len(m)-1]
		v, ok := os.LookupEnv(name)
		if !ok {
			missing = append(missing, name)
		}
		return v
	})
	return out, missing
}

// TargetURL returns the webhook's URL, from url_env if set.
func (w *Webhook) TargetURL() (string, error) {
	if w.URLEnv != "" {
		v := strings.TrimSpace(os.Getenv(w.URLEnv))
		if v == "" {
			return "", fmt.Errorf("environment variable %s (url_env) is not set", w.URLEnv)
		}
		return v, nil
	}
	if w.URL == "" {
		return "", fmt.Errorf("no url")
	}
	return w.URL, nil
}

// TemplateFuncs are available in a generic webhook's body template.
var TemplateFuncs = template.FuncMap{
	// json encodes a value as JSON: {{json .Title}} gives a quoted, escaped string.
	"json": func(v any) (string, error) {
		b, err := json.Marshal(v)
		return string(b), err
	},
	// env reads an environment variable, to keep secrets such as API keys out of the config.
	"env":   os.Getenv,
	"upper": strings.ToUpper,
	"lower": strings.ToLower,
	// truncate shortens a string to n characters, adding "…".
	"truncate": func(n int, s string) string {
		if utf8.RuneCountInString(s) <= n {
			return s
		}
		r := []rune(s)
		return string(r[:n]) + "…"
	},
}

// ParseWebhookBody parses a generic webhook's body template.
func ParseWebhookBody(name, body string) (*template.Template, error) {
	return template.New(name).Funcs(TemplateFuncs).Option("missingkey=error").Parse(body)
}
