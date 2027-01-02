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
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/datadir"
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
	ActManageHosts Action = "manage_hosts" // host wizard: discover, register, remove
	ActEditConfig  Action = "edit_config"  // add, change and delete host groups, services and service groups (data/objects.yaml)
	ActDowntime    Action = "downtime"     // schedule and remove ad-hoc downtimes
)

var rolePerms = map[Role]map[Action]bool{
	RoleViewer:   {ActView: true},
	RoleOperator: {ActView: true, ActAck: true, ActRecheck: true, ActTestSSH: true, ActViewConfig: true, ActDowntime: true},
	RoleAdmin:    {ActView: true, ActAck: true, ActRecheck: true, ActDowntime: true, ActTestSSH: true, ActManageSSH: true, ActManageUsers: true, ActReload: true, ActViewConfig: true, ActTestEmail: true, ActManageK8s: true, ActManageHosts: true, ActEditConfig: true},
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
	// Source is "oidc" for an account created by single sign-on (no
	// password; it signs in only through the identity provider), empty for
	// a local account. OIDCIssuer and OIDCSubject link it to the identity.
	Source      string `json:"source,omitempty"`
	OIDCIssuer  string `json:"oidc_issuer,omitempty"`
	OIDCSubject string `json:"oidc_subject,omitempty"`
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
	dir       string
	mu        sync.Mutex
	users     map[string]*User
	sessions  map[string]*Session // keyed by sha256(token)
	tokens    map[string]*Token   // API tokens, keyed by sha256(secret); loaded on first use
	tokensMod time.Time           // tokens.json's mtime when read
	TTL       time.Duration
}

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._@-]{0,63}$`)

// Open loads the store from dataDir.
func Open(dataDir string) (*Store, error) {
	s := &Store{dir: dataDir, users: map[string]*User{}, sessions: map[string]*Session{}, TTL: 12 * time.Hour}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	if err := datadir.Migrate(dataDir); err != nil {
		return nil, err
	}
	b, err := datadir.Read(dataDir, datadir.Users)
	switch {
	case err == nil:
		var list []*User
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, fmt.Errorf("parse %s: %w", filepath.Join(dataDir, datadir.Users.Name), err)
		}
		for _, u := range list {
			s.users[u.Username] = u
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}
	if b, err := datadir.Read(dataDir, datadir.Sessions); err == nil {
		_ = json.Unmarshal(b, &s.sessions)
	}
	return s, nil
}

func (s *Store) saveUsersLocked() error {
	list := make([]*User, 0, len(s.users))
	for _, u := range s.users {
		list = append(list, u)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Username < list[j].Username })
	return datadir.Write(s.dir, datadir.Users, list)
}

func (s *Store) saveSessionsLocked() {
	now := time.Now()
	for k, v := range s.sessions {
		if now.After(v.Expires) {
			delete(s.sessions, k)
		}
	}
	_ = datadir.Write(s.dir, datadir.Sessions, s.sessions)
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

// ErrEmailRequired is returned when a user is saved without an email.
var ErrEmailRequired = errors.New("an email address is required: IANN sends alerts and password resets to it")

// ValidateEmail checks a user's email address and returns it trimmed. An
// empty address is ErrEmailRequired.
func ValidateEmail(email string) (string, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return "", ErrEmailRequired
	}
	a, err := mail.ParseAddress(email)
	if err != nil || a.Address != email || a.Name != "" {
		return "", fmt.Errorf("%q is not an email address (like alice@example.com)", email)
	}
	return email, nil
}

// Create adds a new user. It needs an email address.
func (s *Store) Create(u User, password string) error {
	e, err := ValidateEmail(u.Email)
	if err != nil {
		return err
	}
	u.Email = e
	return s.create(u, password)
}

// CreateFirstAdmin creates the admin account IANN makes on its first
// start, when nobody is there to give an email address: email may be
// empty (the Users page asks for one).
func (s *Store) CreateFirstAdmin(u User, password string) error {
	if u.Email != "" {
		e, err := ValidateEmail(u.Email)
		if err != nil {
			return err
		}
		u.Email = e
	}
	return s.create(u, password)
}

func (s *Store) create(u User, password string) error {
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
	if u.Source == SourceOIDC {
		return fmt.Errorf("%s signs in with single sign-on and has no IANN password", username)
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
	s.dropTokensLocked(username)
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
	if ok && u.PasswordHash != "" {
		hash = []byte(u.PasswordHash)
	} else {
		hash, ok = dummyHash, false // unknown, or an SSO account: same timing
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

// SourceOIDC marks accounts created by single sign-on.
const SourceOIDC = "oidc"

// External is an identity confirmed by an OIDC identity provider.
type External struct {
	Issuer, Subject string
	Username        string // from username_claim; made safe by SafeUsername
	Name, Email     string
}

// ExternalLogin signs in an SSO identity: the account linked to its issuer
// and subject, or a new one. role is from the group mapping; empty means no
// access. With syncRole, an existing account's role follows role (the
// identity provider decides); otherwise it keeps the role an admin gave it.
// A local account with the same username is never taken over.
func (s *Store) ExternalLogin(e External, role Role, syncRole bool) (User, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var u *User
	for _, x := range s.users {
		if x.Source == SourceOIDC && x.OIDCIssuer == e.Issuer && x.OIDCSubject == e.Subject {
			u = x
			break
		}
	}
	created := false
	if u == nil {
		if role == "" {
			return User{}, false, errors.New("your account has no access to IANN: you are in none of the groups that get a role")
		}
		name := SafeUsername(e.Username)
		if name == "" {
			name = SafeUsername(e.Email)
		}
		if name == "" {
			return User{}, false, errors.New("the identity provider sent no usable username: set auth.oidc.username_claim (e.g. email)")
		}
		if x, taken := s.users[name]; taken {
			if x.Source != SourceOIDC {
				return User{}, false, fmt.Errorf("a local IANN account named %q already exists; an admin must delete or rename it before %s can sign in with SSO", name, name)
			}
			return User{}, false, fmt.Errorf("the username %q belongs to another SSO identity; an admin must delete that account first", name)
		}
		u = &User{Username: name, Role: role, Source: SourceOIDC, OIDCIssuer: e.Issuer, OIDCSubject: e.Subject, Created: time.Now()}
		s.users[name] = u
		created = true
	}
	if u.Disabled {
		return User{}, false, errors.New("account disabled")
	}
	if syncRole && !created && u.Role != role {
		if role == "" {
			return User{}, false, errors.New("your account has no access to IANN any more: you are in none of the groups that get a role")
		}
		// Never lock everyone out: the last active admin stays admin.
		if lastAdmin := u.Role == RoleAdmin && s.adminCountLocked() <= 1; !lastAdmin {
			u.Role = role
		}
	}
	if e.Name != "" {
		u.Name = e.Name
	}
	if e.Email != "" {
		u.Email = e.Email
	}
	u.LastLogin = time.Now()
	if err := s.saveUsersLocked(); err != nil {
		return User{}, false, err
	}
	return *u, created, nil
}

// SafeUsername turns a claim into an IANN username: invalid characters
// become '-', at most 64 characters. Empty if nothing usable is left.
func SafeUsername(v string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(v) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '@', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	n := strings.Trim(b.String(), "-._@")
	if len(n) > 64 {
		n = n[:64]
	}
	if !usernameRe.MatchString(n) {
		return ""
	}
	return n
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
			c.Webhooks = nil // users subscribe by email; webhooks are routed in the configuration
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
