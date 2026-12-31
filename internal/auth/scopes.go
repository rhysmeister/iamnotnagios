package auth

import (
	"fmt"
	"slices"
	"strings"
)

// Token scopes limit what an API token may do, below what its user may do.
// A token without scopes may do everything its user may (tokens made
// before scopes existed keep working).
const (
	ScopeRead    = "read"          // GET requests: states, events, configuration, /metrics
	ScopeResults = "results:write" // submit passive check results, nothing else (not even read)
	ScopeActions = "actions:write" // acknowledge, comment, recheck, downtimes (and read)
	ScopeConfig  = "config:write"  // change and reload the configuration (and read)
	ScopeAdmin   = "admin"         // everything its user may do
)

// Scopes are the valid scopes, in the order they are shown.
var Scopes = []string{ScopeRead, ScopeResults, ScopeActions, ScopeConfig, ScopeAdmin}

// ParseScopes checks and normalises a list of scopes ("read,results:write"
// or a slice): sorted in Scopes order, without duplicates. Empty means
// unscoped.
func ParseScopes(list []string) ([]string, error) {
	var out []string
	for _, s := range list {
		for _, p := range strings.Split(s, ",") {
			p = strings.TrimSpace(strings.ToLower(p))
			if p == "" {
				continue
			}
			if !slices.Contains(Scopes, p) {
				return nil, fmt.Errorf("unknown scope %q: use %s", p, strings.Join(Scopes, ", "))
			}
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	slices.SortFunc(out, func(a, b string) int { return slices.Index(Scopes, a) - slices.Index(Scopes, b) })
	return out, nil
}

// Allows reports whether the token's scopes cover a request needing scope.
// Writing configuration or acting on checks includes reading; submitting
// results doesn't, so a cron job's token reveals nothing.
func (t Token) Allows(scope string) bool {
	if len(t.Scopes) == 0 || slices.Contains(t.Scopes, ScopeAdmin) || slices.Contains(t.Scopes, scope) {
		return true
	}
	if scope == ScopeRead {
		return slices.Contains(t.Scopes, ScopeConfig) || slices.Contains(t.Scopes, ScopeActions)
	}
	return false
}
