package auth

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/iann/iann/internal/datadir"
)

// TokenPrefix starts every API token, so they are easy to recognise (and to
// find with secret scanners).
const TokenPrefix = "iann_"

// Token is an API token. It acts as its user, with the user's role and
// environments as they are when it is used: no more than that user may do.
// Only a hash of the secret is stored.
type Token struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Username string    `json:"username"`
	Hash     string    `json:"hash,omitempty"`
	Created  time.Time `json:"created"`
	Expires  time.Time `json:"expires,omitzero"` // zero: never
	LastUsed time.Time `json:"last_used,omitzero"`
	// Scopes limit the token (see Allows); empty: all its user may do.
	Scopes []string `json:"scopes,omitempty"`
}

// Public is the token without its hash.
func (t Token) Public() Token { t.Hash = ""; return t }

func (s *Store) tokensPath() string { return filepath.Join(s.dir, datadir.Tokens.Name) }

// loadTokensLocked (re)reads tokens.json when it changed on disk, so
// tokens created or revoked with the CLI apply to a running server.
func (s *Store) loadTokensLocked() {
	var mod time.Time
	if fi, err := os.Stat(s.tokensPath()); err == nil {
		mod = fi.ModTime()
	}
	if s.tokens != nil && mod.Equal(s.tokensMod) {
		return
	}
	s.tokens, s.tokensMod = map[string]*Token{}, mod
	if b, err := datadir.Read(s.dir, datadir.Tokens); err == nil {
		var list []*Token
		if json.Unmarshal(b, &list) == nil {
			for _, t := range list {
				s.tokens[t.Hash] = t
			}
		}
	}
}

func (s *Store) saveTokensLocked() error {
	list := make([]*Token, 0, len(s.tokens))
	for _, t := range s.tokens {
		list = append(list, t)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Created.Before(list[j].Created) })
	if err := datadir.Write(s.dir, datadir.Tokens, list); err != nil {
		return err
	}
	if fi, err := os.Stat(s.tokensPath()); err == nil {
		s.tokensMod = fi.ModTime()
	}
	return nil
}

// ParseTTL reads a token lifetime: "90d", "12h", "1y", or "" / "never".
func ParseTTL(v string) (time.Duration, error) {
	v = strings.TrimSpace(strings.ToLower(v))
	day := 24 * time.Hour
	switch {
	case v == "" || v == "never" || v == "0":
		return 0, nil
	case strings.HasSuffix(v, "d") || strings.HasSuffix(v, "y"):
		if n, err := strconv.Atoi(v[:len(v)-1]); err == nil && n > 0 {
			if strings.HasSuffix(v, "y") {
				return time.Duration(n) * 365 * day, nil
			}
			return time.Duration(n) * day, nil
		}
	default:
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d, nil
		}
	}
	return 0, fmt.Errorf("invalid expiry %q (use e.g. 30d, 90d, 1y, 12h, or never)", v)
}

// CreateToken makes a token for username; ttl 0 never expires. The secret
// is returned once and never stored.
func (s *Store) CreateToken(username, name string, ttl time.Duration) (string, Token, error) {
	return s.CreateScopedToken(username, name, ttl, nil)
}

// CreateScopedToken makes a token limited to scopes (see ParseScopes);
// none means unscoped.
func (s *Store) CreateScopedToken(username, name string, ttl time.Duration, scopes []string) (string, Token, error) {
	scopes, err := ParseScopes(scopes)
	if err != nil {
		return "", Token{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 {
		return "", Token{}, errors.New("give the token a name of up to 64 characters (what uses it, e.g. ansible)")
	}
	if ttl < 0 {
		return "", Token{}, errors.New("expiry cannot be negative")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[username]
	if !ok {
		return "", Token{}, fmt.Errorf("no such user %q", username)
	}
	if u.Disabled {
		return "", Token{}, fmt.Errorf("user %q is disabled", username)
	}
	s.loadTokensLocked()
	for _, t := range s.tokens {
		if t.Username == username && t.Name == name {
			return "", Token{}, fmt.Errorf("%s already has a token called %q: revoke it first, or choose another name", username, name)
		}
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	secret := TokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	id := make([]byte, 6)
	_, _ = rand.Read(id)
	t := &Token{ID: hex.EncodeToString(id), Name: name, Username: username, Hash: hashToken(secret), Created: time.Now(), Scopes: scopes}
	if ttl > 0 {
		t.Expires = t.Created.Add(ttl)
	}
	s.tokens[t.Hash] = t
	if err := s.saveTokensLocked(); err != nil {
		delete(s.tokens, t.Hash)
		return "", Token{}, err
	}
	return secret, t.Public(), nil
}

// LookupToken resolves an API token to its user.
func (s *Store) LookupToken(secret string) (User, Token, bool) {
	if !strings.HasPrefix(secret, TokenPrefix) {
		return User{}, Token{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadTokensLocked()
	t, ok := s.tokens[hashToken(secret)]
	if !ok || (!t.Expires.IsZero() && time.Now().After(t.Expires)) {
		return User{}, Token{}, false
	}
	u, ok := s.users[t.Username]
	if !ok || u.Disabled {
		return User{}, Token{}, false
	}
	if time.Since(t.LastUsed) > 5*time.Minute { // don't write on every request
		t.LastUsed = time.Now()
		_ = s.saveTokensLocked()
	}
	return *u, t.Public(), true
}

// Tokens lists tokens, newest first: username's, or everyone's for "".
func (s *Store) Tokens(username string) []Token {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadTokensLocked()
	out := []Token{}
	for _, t := range s.tokens {
		if username == "" || t.Username == username {
			out = append(out, t.Public())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out
}

// RevokeToken deletes a token by ID; with username set, only that user's.
func (s *Store) RevokeToken(id, username string) (Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadTokensLocked()
	for h, t := range s.tokens {
		if t.ID == id && (username == "" || t.Username == username) {
			delete(s.tokens, h)
			return t.Public(), s.saveTokensLocked()
		}
	}
	return Token{}, fmt.Errorf("no token %q", id)
}

// dropTokensLocked deletes a user's tokens (the user is being deleted).
func (s *Store) dropTokensLocked(username string) {
	s.loadTokensLocked()
	n := len(s.tokens)
	for h, t := range s.tokens {
		if t.Username == username {
			delete(s.tokens, h)
		}
	}
	if len(s.tokens) != n {
		_ = s.saveTokensLocked()
	}
}
