// Package downtime keeps the downtimes scheduled at runtime, from the UI, the
// API or "iann downtime", in data/downtimes.json. Downtimes in the
// configuration (config.Downtime) are recurring or planned; these are the
// ad-hoc ones: "silence web01 for two hours". The file is re-read when it
// changes on disk, so the CLI and a running server see each other's changes.
package downtime

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iann/iann/internal/datadir"
)

// Entry is one ad-hoc downtime.
type Entry struct {
	ID   string   `json:"id"`
	Keys []string `json:"keys"` // host names and "host/service" keys
	// IncludeServices: a host key also covers the host's services.
	IncludeServices bool      `json:"include_services"`
	Start           time.Time `json:"start"`
	End             time.Time `json:"end"`
	Comment         string    `json:"comment,omitempty"`
	Author          string    `json:"author,omitempty"`
	Created         time.Time `json:"created"`
}

// Active reports whether the entry covers t.
func (e *Entry) Active(t time.Time) bool { return !t.Before(e.Start) && t.Before(e.End) }

// Covers reports whether the entry names key, or its host when it includes services.
func (e *Entry) Covers(key, host string) bool {
	for _, k := range e.Keys {
		if k == key || (e.IncludeServices && host != "" && k == host) {
			return true
		}
	}
	return false
}

// ParseFor parses a downtime length: a Go duration ("90m", "2h30m") or days ("2d").
func ParseFor(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if n, ok := strings.CutSuffix(s, "d"); ok {
		if d, err := strconv.Atoi(n); err == nil && d > 0 {
			return time.Duration(d) * 24 * time.Hour, nil
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid duration %q (use 30m, 2h or 1d)", s)
	}
	return d, nil
}

// Store is data/downtimes.json.
type Store struct {
	dir  string
	mu   sync.Mutex
	list []*Entry
	mod  time.Time
	read bool
}

// Open returns the store for a data directory. Nothing is read until used.
func Open(dir string) *Store { return &Store{dir: dir} }

func (s *Store) path() string { return filepath.Join(s.dir, datadir.Downtimes.Name) }

func (s *Store) loadLocked() error {
	var mod time.Time
	if fi, err := os.Stat(s.path()); err == nil {
		mod = fi.ModTime()
	}
	if s.read && mod.Equal(s.mod) {
		return nil
	}
	b, err := datadir.Read(s.dir, datadir.Downtimes)
	if errors.Is(err, os.ErrNotExist) {
		s.list, s.mod, s.read = nil, mod, true
		return nil
	}
	if err != nil {
		return err
	}
	var list []*Entry
	if err := json.Unmarshal(b, &list); err != nil {
		return fmt.Errorf("parse %s: %w", s.path(), err)
	}
	if fi, err := os.Stat(s.path()); err == nil {
		mod = fi.ModTime()
	}
	s.list, s.mod, s.read = list, mod, true
	return nil
}

func (s *Store) saveLocked() error {
	now := time.Now()
	keep := s.list[:0]
	for _, e := range s.list {
		if e.End.After(now) {
			keep = append(keep, e)
		}
	}
	s.list = keep
	if s.list == nil {
		s.list = []*Entry{}
	}
	if err := datadir.Write(s.dir, datadir.Downtimes, s.list); err != nil {
		return err
	}
	if fi, err := os.Stat(s.path()); err == nil {
		s.mod = fi.ModTime()
	}
	return nil
}

// List returns the entries that have not ended, by start time.
func (s *Store) List() ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return nil, err
	}
	now := time.Now()
	var out []Entry
	for _, e := range s.list {
		if e.End.After(now) {
			out = append(out, *e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

// Add stores a new entry and returns it with its ID.
func (s *Store) Add(e Entry) (Entry, error) {
	if len(e.Keys) == 0 {
		return e, errors.New("a downtime needs at least one host or service")
	}
	if e.Start.IsZero() {
		e.Start = time.Now()
	}
	if !e.End.After(e.Start) {
		return e, errors.New("the end must be after the start")
	}
	if !e.End.After(time.Now()) {
		return e, errors.New("the end is in the past")
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	e.ID, e.Created = hex.EncodeToString(b), time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return e, err
	}
	s.list = append(s.list, &e)
	return e, s.saveLocked()
}

// Remove deletes an entry (ending it now) and returns it.
func (s *Store) Remove(id string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return Entry{}, err
	}
	for i, e := range s.list {
		if e.ID == id {
			s.list = append(s.list[:i], s.list[i+1:]...)
			return *e, s.saveLocked()
		}
	}
	return Entry{}, fmt.Errorf("no downtime with ID %q", id)
}
