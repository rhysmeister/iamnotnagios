package auth

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

// ResetTTL is how long a password reset link works.
const ResetTTL = 30 * time.Minute

// resetCooldown is the least time between two reset emails to one account.
const resetCooldown = time.Minute

// ErrResetTooSoon: a reset link went to this account less than a minute ago.
var ErrResetTooSoon = errors.New("a reset link was sent less than a minute ago")

// ErrResetInvalid: the reset link is unknown, used, expired or out of date.
var ErrResetInvalid = errors.New("this reset link is invalid or has expired: ask for a new one")

// resetToken is an outstanding password reset, keyed by sha256(secret). It
// is kept in memory only: a restart invalidates every link.
type resetToken struct {
	username string
	pwHash   string // the password hash when issued: any password change voids the link
	issued   time.Time
	expires  time.Time
}

// ResetTarget finds the account a reset request names: a username, or else
// an email address that belongs to exactly one account (case ignored). Only
// enabled local accounts with an email address qualify.
func (s *Store) ResetTarget(login string) (User, bool) {
	login = strings.TrimSpace(login)
	if login == "" {
		return User{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[login]
	if !ok {
		for _, x := range s.users {
			if x.Email != "" && strings.EqualFold(x.Email, login) {
				if u != nil {
					return User{}, false // shared address: ambiguous
				}
				u = x
			}
		}
	}
	if u == nil || u.Disabled || u.Source == SourceOIDC || u.Email == "" || u.PasswordHash == "" {
		return User{}, false
	}
	return *u, true
}

// NewResetToken issues a reset secret for username, replacing any earlier
// one. It returns ErrResetTooSoon within a minute of the last one.
func (s *Store) NewResetToken(username string) (string, error) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[username]
	if !ok {
		return "", errors.New("no such user")
	}
	if s.resets == nil {
		s.resets = map[string]*resetToken{}
	}
	for k, r := range s.resets {
		switch {
		case now.After(r.expires):
			delete(s.resets, k)
		case r.username == username:
			if now.Sub(r.issued) < resetCooldown {
				return "", ErrResetTooSoon
			}
			delete(s.resets, k)
		}
	}
	s.resets[hashToken(tok)] = &resetToken{username: username, pwHash: u.PasswordHash, issued: now, expires: now.Add(ResetTTL)}
	return tok, nil
}

// ResetPassword sets a new password with a reset secret. The secret works
// once, and not after the account's password changed in another way. Like
// SetPassword, it ends the account's sessions.
func (s *Store) ResetPassword(tok, password string) (User, error) {
	if err := ValidatePassword(password); err != nil {
		return User{}, err // keep the link: the person can try again
	}
	k := hashToken(tok)
	s.mu.Lock()
	r, ok := s.resets[k]
	if ok {
		delete(s.resets, k)
	}
	var u *User
	if ok {
		u = s.users[r.username]
	}
	valid := ok && time.Now().Before(r.expires) && u != nil && !u.Disabled && u.PasswordHash == r.pwHash
	s.mu.Unlock()
	if !valid {
		return User{}, ErrResetInvalid
	}
	if err := s.SetPassword(r.username, password, false); err != nil {
		return User{}, err
	}
	cp, _ := s.Get(r.username)
	return cp, nil
}
