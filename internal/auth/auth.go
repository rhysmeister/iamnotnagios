// Package auth manages IANN users, roles, sessions and permissions.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/iann/iann/internal/config"
	"golang.org/x/crypto/bcrypt"
)

// Role controls what a user may do.
type Role string

const (
	RoleAdmin    Role = "admin"    // everything: users, config reload, SSH keys
	RoleOperator Role = "operator" // acknowledge, recheck, test connections
	RoleViewer   Role = "viewer"   // read only
)

// Action is a permission-checked operation.
type Action string

const (
	ActView        Action = "view"
	ActAck         Action = "ack"
	ActRecheck     Action = "recheck"
	ActTestSSH     Action = "test_ssh"
	ActManageSSH   Action = "manage_ssh"
	ActManageUsers Action = "manage_users"
	ActReload      Action = "reload"
	ActViewConfig  Action = "view_config"
	ActTestEmail   Action = "test_email"
	ActManageK8s   Action = "manage_k8s"
)

var rolePerms = map[Role]map[Action]bool{
	RoleViewer:   {ActView: true},
	RoleOperator: {ActView: true, ActAck: true, ActRecheck: true, ActTestSSH: true, ActViewConfig: true},
	RoleAdmin:    {ActView: true, ActAck: true, ActRecheck: true, ActTestSSH: true, ActManageSSH: true, ActManageUsers: true, ActReload: true, ActViewConfig: true, ActTestEmail: true, ActManageK8s: true},
}

// User is an IANN account.
type User struct {
	Username      string                 `json:"username"`
	Name          string                 `json:"name"`
	Email         string                 `json:"email"`
	Role          Role                   `json:"role"`
	Environments  []string               `json:"environments"` // empty = all
	PasswordHash  string                 `json:"password_hash,omitempty"`
	Disabled      bool                   `json:"disabled"`
	MustChangePW  bool                   `json:"must_change_password"`
	Created       time.Time              `json:"created"`
	LastLogin     time.Time              `json:"last_login,omitempty"`
	Subscriptions []*config.Subscription `json:"subscriptions"`
}

// Public returns a copy without secrets.
func (u User) Public() User {
	u.PasswordHash = ""
	return u
}

// Can reports whether the user's role permits an action.
func (u *User) Can(a Action) bool { return rolePerms[u.Role][a] }

// CanSeeEnv reports whether the user may see objects in an environment.
func (u *User) CanSeeEnv(env string) bool {
	if u.Role == RoleAdmin || len(u.Environments) == 0 {
		return true
	}
	for _, e := range u.Environments {
		if e == "*" || e == env {
			return true
		}
	}
	return false
}

// Session is a logged-in browser session.
type Session struct {
	Username string    `json:"username"`
	Created  time.Time `json:"created"`
	Expires  time.Time `json:"expires"`
	IP       string    `json:"ip"`
}

// Store persists users and sessions in the data directory.
type Store struct {
	dir      string
	mu       sync.Mutex
	users    map[string]*User
	sessions map[string]*Session // keyed by sha256(token)
	TTL      time.Duration
}

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._@-]{0,63}$`)

// Open loads the store from dataDir.
func Open(dataDir string) (*Store, error) {
	s := &Store{dir: dataDir, users: map[string]*User{}, sessions: map[string]*Session{}, TTL: 12 * time.Hour}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(s.usersPath()); err == nil {
		var list []*User
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, fmt.Errorf("parse %s: %w", s.usersPath(), err)
		}
		for _, u := range list {
			s.users[u.Username] = u
		}
	}
	if b, err := os.ReadFile(s.sessionsPath()); err == nil {
		_ = json.Unmarshal(b, &s.sessions)
	}
	return s, nil
}

func (s *Store) usersPath() string    { return filepath.Join(s.dir, "users.json") }
func (s *Store) sessionsPath() string { return filepath.Join(s.dir, "sessions.json") }

func (s *Store) saveUsersLocked() error {
	list := make([]*User, 0, len(s.users))
	for _, u := range s.users {
		list = append(list, u)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Username < list[j].Username })
	b, _ := json.MarshalIndent(list, "", "  ")
	tmp := s.usersPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.usersPath())
}

func (s *Store) saveSessionsLocked() {
	now := time.Now()
	for k, v := range s.sessions {
		if now.After(v.Expires) {
			delete(s.sessions, k)
		}
	}
	b, _ := json.Marshal(s.sessions)
	_ = os.WriteFile(s.sessionsPath(), b, 0o600)
}

// Count returns the number of users.
func (s *Store) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.users)
}

// RandomPassword generates a readable random password.
func RandomPassword() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return strings.NewReplacer("+", "x", "/", "y", "=", "").Replace(base64.StdEncoding.EncodeToString(b))
}

// ValidatePassword enforces a minimal password policy.
func ValidatePassword(pw string) error {
	if len(pw) < 10 {
		return errors.New("password must be at least 10 characters")
	}
	return nil
}

// Create adds a new user.
func (s *Store) Create(u User, password string) error {
	if !usernameRe.MatchString(u.Username) {
		return errors.New("username may contain letters, digits, '.', '_', '@', '-'")
	}
	switch u.Role {
	case RoleAdmin, RoleOperator, RoleViewer:
	case "":
		u.Role = RoleViewer
	default:
		return fmt.Errorf("invalid role %q (admin, operator, viewer)", u.Role)
	}
	if err := ValidatePassword(password); err != nil {
		return err
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.users[u.Username]; exists {
		return fmt.Errorf("user %q already exists", u.Username)
	}
	u.PasswordHash = string(h)
	u.Created = time.Now()
	s.users[u.Username] = &u
	return s.saveUsersLocked()
}

// Update modifies profile fields (not the password).
func (s *Store) Update(username string, fn func(u *User) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[username]
	if !ok {
		return fmt.Errorf("no such user %q", username)
	}
	cp := *u
	if err := fn(&cp); err != nil {
		return err
	}
	switch cp.Role {
	case RoleAdmin, RoleOperator, RoleViewer:
	default:
		return fmt.Errorf("invalid role %q", cp.Role)
	}
	if u.Role == RoleAdmin && (cp.Role != RoleAdmin || cp.Disabled) && s.adminCountLocked() <= 1 {
		return errors.New("cannot remove the last active admin")
	}
	cp.Username, cp.PasswordHash = u.Username, u.PasswordHash
	s.users[username] = &cp
	if cp.Disabled {
		s.dropSessionsLocked(username)
	}
	return s.saveUsersLocked()
}

func (s *Store) adminCountLocked() int {
	n := 0
	for _, u := range s.users {
		if u.Role == RoleAdmin && !u.Disabled {
			n++
		}
	}
	return n
}

// SetPassword changes a user's password and ends their other sessions.
func (s *Store) SetPassword(username, password string, mustChange bool) error {
	if err := ValidatePassword(password); err != nil {
		return err
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[username]
	if !ok {
		return fmt.Errorf("no such user %q", username)
	}
	u.PasswordHash = string(h)
	u.MustChangePW = mustChange
	s.dropSessionsLocked(username)
	return s.saveUsersLocked()
}

// Delete removes a user.
func (s *Store) Delete(username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[username]
	if !ok {
		return fmt.Errorf("no such user %q", username)
	}
	if u.Role == RoleAdmin && s.adminCountLocked() <= 1 {
		return errors.New("cannot delete the last admin")
	}
	delete(s.users, username)
	s.dropSessionsLocked(username)
	return s.saveUsersLocked()
}

func (s *Store) dropSessionsLocked(username string) {
	for k, v := range s.sessions {
		if v.Username == username {
			delete(s.sessions, k)
		}
	}
	s.saveSessionsLocked()
}

// Get returns a copy of a user.
func (s *Store) Get(username string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[username]
	if !ok {
		return User{}, false
	}
	return *u, true
}

// List returns all users (without password hashes).
func (s *Store) List() []User {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]User, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, u.Public())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out
}

// dummyHash keeps login timing constant for unknown users.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("iann-dummy-password"), 12)

// Authenticate verifies credentials.
func (s *Store) Authenticate(username, password string) (User, error) {
	s.mu.Lock()
	u, ok := s.users[username]
	var hash []byte
	if ok {
		hash = []byte(u.PasswordHash)
	} else {
		hash = dummyHash
	}
	s.mu.Unlock()
	if err := bcrypt.CompareHashAndPassword(hash, []byte(password)); err != nil || !ok {
		return User{}, errors.New("invalid username or password")
	}
	if u.Disabled {
		return User{}, errors.New("account disabled")
	}
	s.mu.Lock()
	u.LastLogin = time.Now()
	_ = s.saveUsersLocked()
	cp := *u
	s.mu.Unlock()
	return cp, nil
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// NewSession creates a session and returns its secret token.
func (s *Store) NewSession(username, ip string) string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	s.mu.Lock()
	s.sessions[hashToken(tok)] = &Session{Username: username, Created: time.Now(), Expires: time.Now().Add(s.TTL), IP: ip}
	s.saveSessionsLocked()
	s.mu.Unlock()
	return tok
}

// Lookup resolves a session token to its user.
func (s *Store) Lookup(tok string) (User, bool) {
	if tok == "" {
		return User{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[hashToken(tok)]
	if !ok || time.Now().After(sess.Expires) {
		return User{}, false
	}
	u, ok := s.users[sess.Username]
	if !ok || u.Disabled {
		return User{}, false
	}
	// sliding expiry
	if time.Until(sess.Expires) < s.TTL/2 {
		sess.Expires = time.Now().Add(s.TTL)
	}
	return *u, true
}

// EndSession logs a session out.
func (s *Store) EndSession(tok string) {
	s.mu.Lock()
	delete(s.sessions, hashToken(tok))
	s.saveSessionsLocked()
	s.mu.Unlock()
}

// AllSubscriptions returns user-defined subscriptions with the user's
// email as recipient and environment restrictions applied.
func (s *Store) AllSubscriptions() []*config.Subscription {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*config.Subscription
	for _, u := range s.users {
		if u.Disabled || u.Email == "" {
			continue
		}
		for _, sub := range u.Subscriptions {
			c := *sub
			c.Name = u.Username + ": " + sub.Name
			c.To = config.StringList{u.Email}
			if len(u.Environments) > 0 && u.Role != RoleAdmin {
				if len(c.Environments) == 0 {
					c.Environments = append([]string{}, u.Environments...)
				} else {
					var allowed []string
					for _, e := range c.Environments {
						if (&User{Role: u.Role, Environments: u.Environments}).CanSeeEnv(e) {
							allowed = append(allowed, e)
						}
					}
					if len(allowed) == 0 {
						continue
					}
					c.Environments = allowed
				}
			}
			out = append(out, &c)
		}
	}
	return out
}

// RateLimiter throttles failed logins per client.
type RateLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func NewRateLimiter() *RateLimiter { return &RateLimiter{hits: map[string][]time.Time{}} }

// Allow reports whether key may attempt another login (max 10 failures / 10 min).
func (r *RateLimiter) Allow(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	cut := time.Now().Add(-10 * time.Minute)
	var keep []time.Time
	for _, t := range r.hits[key] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	r.hits[key] = keep
	return len(keep) < 10
}

// Fail records a failed attempt.
func (r *RateLimiter) Fail(key string) {
	r.mu.Lock()
	r.hits[key] = append(r.hits[key], time.Now())
	r.mu.Unlock()
}

// Reset clears failures after a successful login.
func (r *RateLimiter) Reset(key string) {
	r.mu.Lock()
	delete(r.hits, key)
	r.mu.Unlock()
}
