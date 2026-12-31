// Package history keeps IANN's history in append-only JSON-lines files,
// one per stream and day: data/history/events-2026-12-31.jsonl. Old days
// are deleted after the retention period. Files are easy to read, grep and
// back up, and need no database.
package history

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Dir is the history folder in the data directory.
const Dir = "history"

// Streams in the history.
const (
	Events   = "events"   // engine.Event, as in the event log
	Downtime = "downtime" // per-object downtime starts and ends (Mark)
)

// Store appends to and reads the history. A nil *Store does nothing.
type Store struct {
	dir string
	mu  sync.Mutex
	f   map[string]*open // stream → today's file
}

type open struct {
	day string
	f   *os.File
}

// Open opens the history in dataDir/history.
func Open(dataDir string) (*Store, error) {
	dir := filepath.Join(dataDir, Dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{dir: dir, f: map[string]*open{}}, nil
}

func day(t time.Time) string { return t.UTC().Format("2006-01-02") }

func (s *Store) path(stream, d string) string {
	return filepath.Join(s.dir, stream+"-"+d+".jsonl")
}

// Append writes one JSON line to the stream's file for t's day (UTC).
func (s *Store) Append(stream string, t time.Time, line []byte) error {
	if s == nil {
		return nil
	}
	if bytes.ContainsRune(line, '\n') {
		return fmt.Errorf("history: a line must not contain a newline")
	}
	d := day(t)
	s.mu.Lock()
	defer s.mu.Unlock()
	if d != day(time.Now()) {
		// Another day (a migration, a clock change): open it just for this.
		f, err := os.OpenFile(s.path(stream, d), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = f.Write(append(line, '\n'))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}
	o := s.f[stream]
	if o == nil || o.day != d { // first write today: yesterday's file is done
		if o != nil {
			_ = o.f.Close()
		}
		f, err := os.OpenFile(s.path(stream, d), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			delete(s.f, stream)
			return err
		}
		o = &open{day: d, f: f}
		s.f[stream] = o
	}
	_, err := o.f.Write(append(line, '\n'))
	return err
}

// Days lists the days a stream has files for, oldest first.
func (s *Store) Days(stream string) []string {
	if s == nil {
		return nil
	}
	m, _ := filepath.Glob(filepath.Join(s.dir, stream+"-*.jsonl"))
	var out []string
	for _, p := range m {
		d := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), stream+"-"), ".jsonl")
		if _, err := time.Parse("2006-01-02", d); err == nil {
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out
}

// Scan calls fn with the lines of the stream from the days touching
// [from, to] (zero: no bound), oldest first or newest first, until fn
// returns false. Lines are whole days: callers check the times themselves.
func (s *Store) Scan(stream string, from, to time.Time, newestFirst bool, fn func(line []byte) bool) error {
	if s == nil {
		return nil
	}
	days := s.Days(stream)
	if newestFirst {
		for i, j := 0, len(days)-1; i < j; i, j = i+1, j-1 {
			days[i], days[j] = days[j], days[i]
		}
	}
	for _, d := range days {
		if !from.IsZero() && d < day(from) || !to.IsZero() && d > day(to) {
			continue
		}
		lines, err := s.readDay(stream, d)
		if err != nil {
			return err
		}
		if newestFirst {
			for i := len(lines) - 1; i >= 0; i-- {
				if !fn(lines[i]) {
					return nil
				}
			}
			continue
		}
		for _, l := range lines {
			if !fn(l) {
				return nil
			}
		}
	}
	return nil
}

func (s *Store) readDay(stream, d string) ([][]byte, error) {
	s.mu.Lock() // so a line being written is not read half-way
	b, err := os.ReadFile(s.path(stream, d))
	s.mu.Unlock()
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out [][]byte
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		if l := sc.Bytes(); len(l) > 0 {
			out = append(out, append([]byte(nil), l...))
		}
	}
	return out, sc.Err()
}

// Prune deletes the days older than retention; it returns how many files.
func (s *Store) Prune(retention time.Duration, now time.Time) int {
	if s == nil || retention <= 0 {
		return 0
	}
	cut := day(now.Add(-retention))
	m, _ := filepath.Glob(filepath.Join(s.dir, "*-*.jsonl"))
	n := 0
	for _, p := range m {
		base := strings.TrimSuffix(filepath.Base(p), ".jsonl")
		if len(base) < 10 {
			continue
		}
		d := base[len(base)-10:]
		if _, err := time.Parse("2006-01-02", d); err == nil && d < cut {
			if os.Remove(p) == nil {
				n++
			}
		}
	}
	return n
}

// Close closes the open files.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, o := range s.f {
		_ = o.f.Close()
		delete(s.f, k)
	}
	return nil
}
