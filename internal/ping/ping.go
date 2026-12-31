// Package ping keeps the secret ping URLs of passive services: a cron job
// reports with a plain GET to /api/v1/ping/SECRET, no token needed. Only a
// hash of each secret is stored, like API tokens.
package ping

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/iann/iann/internal/datadir"
)

// URL is one ping URL. Its secret is shown once, when it is made.
type URL struct {
	ID        string    `json:"id"`  // public: names it in lists and for removal
	Key       string    `json:"key"` // the passive service it reports for
	Hash      string    `json:"hash,omitempty"`
	Created   time.Time `json:"created"`
	CreatedBy string    `json:"created_by"`
	LastUsed  time.Time `json:"last_used,omitzero"`
}

// Store is the ping URLs in data/pings.json.
type Store struct {
	dir  string
	mu   sync.Mutex
	urls map[string]*URL // by hash
}

// Open reads the ping URLs in dataDir.
func Open(dataDir string) *Store {
	s := &Store{dir: dataDir, urls: map[string]*URL{}}
	if b, err := datadir.Read(dataDir, datadir.Pings); err == nil {
		var list []*URL
		if json.Unmarshal(b, &list) == nil {
			for _, u := range list {
				s.urls[u.Hash] = u
			}
		}
	}
	return s
}

func hash(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

func (s *Store) saveLocked() error {
	list := make([]*URL, 0, len(s.urls))
	for _, u := range s.urls {
		list = append(list, u)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Created.Before(list[j].Created) })
	return datadir.Write(s.dir, datadir.Pings, list)
}

// Create makes a ping URL for key, replacing any it had (so it is also how
// a leaked one is rotated). It returns the secret, which is not kept.
func (s *Store) Create(key, by string) (string, URL, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", URL{}, err
	}
	secret := base64.RawURLEncoding.EncodeToString(b)
	id := make([]byte, 6)
	_, _ = rand.Read(id)
	u := &URL{ID: hex.EncodeToString(id), Key: key, Hash: hash(secret), Created: time.Now().UTC(), CreatedBy: by}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := map[string]*URL{}
	for h, x := range s.urls {
		if x.Key == key {
			old[h] = x
			delete(s.urls, h)
		}
	}
	s.urls[u.Hash] = u
	if err := s.saveLocked(); err != nil {
		delete(s.urls, u.Hash)
		for h, x := range old {
			s.urls[h] = x
		}
		return "", URL{}, err
	}
	return secret, u.public(), nil
}

func (u URL) public() URL { u.Hash = ""; return u }

// Lookup finds the URL for a secret and notes that it was used.
func (s *Store) Lookup(secret string) (URL, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.urls[hash(secret)]
	if !ok {
		return URL{}, false
	}
	if time.Since(u.LastUsed) > time.Minute { // don't write on every ping
		u.LastUsed = time.Now().UTC()
		_ = s.saveLocked()
	}
	return u.public(), true
}

// For lists the ping URLs of key ("" for all).
func (s *Store) For(key string) []URL {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []URL{}
	for _, u := range s.urls {
		if key == "" || u.Key == key {
			out = append(out, u.public())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

// ErrNotFound is returned for an unknown ID.
var ErrNotFound = errors.New("no such ping URL")

// Remove deletes a ping URL by its ID.
func (s *Store) Remove(id string) (URL, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for h, u := range s.urls {
		if u.ID == id {
			delete(s.urls, h)
			if err := s.saveLocked(); err != nil {
				s.urls[h] = u
				return URL{}, err
			}
			return u.public(), nil
		}
	}
	return URL{}, ErrNotFound
}
