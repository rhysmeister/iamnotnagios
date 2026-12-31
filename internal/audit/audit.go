// Package audit keeps an append-only record of who did what: logins,
// configuration changes, acknowledgements, downtimes, rechecks, user and
// token changes and SSH host-key decisions. It is a JSON-lines file in the
// data directory, rotated by size.
package audit

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// File is the audit log's name in the data directory.
const File = "audit.log"

// Entry is one audited action.
type Entry struct {
	Time   time.Time `json:"time"`
	User   string    `json:"user,omitempty"`   // empty when the request wasn't signed in
	Auth   string    `json:"auth,omitempty"`   // password, oidc, session or token:NAME
	IP     string    `json:"ip,omitempty"`     // the client's address
	Action string    `json:"action"`           // e.g. login, ack, config.put, user.update
	Target string    `json:"target,omitempty"` // what it was done to
	Detail string    `json:"detail,omitempty"` // a summary: what changed, how many objects…
	Status int       `json:"status,omitempty"` // the HTTP status of the request
	OK     bool      `json:"ok"`
}

// Log is the audit log. A nil *Log records nothing.
type Log struct {
	path    string
	MaxSize int64 // rotate when the file passes this size; default 10 MiB
	Keep    int   // rotated files kept (audit.log.1 … .N); default 5

	mu sync.Mutex
	f  *os.File
}

// Open opens (or creates) the audit log in dataDir.
func Open(dataDir string) (*Log, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	l := &Log{path: filepath.Join(dataDir, File), MaxSize: 10 << 20, Keep: 5}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	l.f = f
	return l, nil
}

// Path is the file the log writes to.
func (l *Log) Path() string { return l.path }

// Write appends an entry, rotating first when the file is full.
func (l *Log) Write(e Entry) error {
	if l == nil {
		return nil
	}
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	e.Time = e.Time.UTC().Truncate(time.Millisecond)
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	if fi, err := l.f.Stat(); err == nil && fi.Size() > 0 && fi.Size()+int64(len(b)) > l.MaxSize {
		if err := l.rotateLocked(); err != nil {
			return err
		}
	}
	_, err = l.f.Write(b)
	return err
}

func (l *Log) rotateLocked() error {
	_ = l.f.Close()
	_ = os.Remove(fmt.Sprintf("%s.%d", l.path, l.Keep))
	for i := l.Keep - 1; i >= 1; i-- {
		_ = os.Rename(fmt.Sprintf("%s.%d", l.path, i), fmt.Sprintf("%s.%d", l.path, i+1))
	}
	if l.Keep > 0 {
		_ = os.Rename(l.path, l.path+".1")
	} else {
		_ = os.Remove(l.path)
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	l.f = f
	return nil
}

// Close closes the file.
func (l *Log) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f.Close()
}

// Query selects entries. Zero fields match everything.
type Query struct {
	User   string    // exact
	Action string    // exact, or a prefix ending in "." (config.)
	Text   string    // anywhere in the entry, case ignored
	Since  time.Time //
	Until  time.Time //
	Failed bool      // only entries that failed
	Limit  int       // newest first; default 200, at most 5000
}

func (q Query) match(e Entry, raw string) bool {
	switch {
	case q.User != "" && e.User != q.User:
		return false
	case q.Action != "" && e.Action != q.Action && !(strings.HasSuffix(q.Action, ".") && strings.HasPrefix(e.Action, q.Action)):
		return false
	case !q.Since.IsZero() && e.Time.Before(q.Since):
		return false
	case !q.Until.IsZero() && e.Time.After(q.Until):
		return false
	case q.Failed && e.OK:
		return false
	case q.Text != "" && !strings.Contains(strings.ToLower(raw), strings.ToLower(q.Text)):
		return false
	}
	return true
}

// Read returns the newest entries matching q, newest first, from the
// current file and then the rotated ones.
func (l *Log) Read(q Query) ([]Entry, error) {
	if l == nil {
		return nil, nil
	}
	if q.Limit <= 0 {
		q.Limit = 200
	}
	q.Limit = min(q.Limit, 5000)
	l.mu.Lock()
	keep := l.Keep
	l.mu.Unlock()
	var out []Entry
	for i := 0; i <= keep && len(out) < q.Limit; i++ {
		p := l.path
		if i > 0 {
			p = fmt.Sprintf("%s.%d", l.path, i)
		}
		f, err := os.Open(p)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return out, err
		}
		var file []Entry
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			var e Entry
			if json.Unmarshal(sc.Bytes(), &e) == nil && q.match(e, sc.Text()) {
				file = append(file, e)
			}
		}
		_ = f.Close()
		for j := len(file) - 1; j >= 0 && len(out) < q.Limit; j-- {
			out = append(out, file[j])
		}
	}
	return out, nil
}
