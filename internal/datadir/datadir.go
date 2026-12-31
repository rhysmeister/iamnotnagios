// Package datadir reads and writes the versioned JSON files in IANN's data
// directory (users, sessions, API tokens, state).
//
// Each file is stored as {"version": N, "data": …}. Files written before
// versioning (no envelope) are version 0. When IANN opens a file at an older
// version it copies it to NAME.vN.bak, upgrades it step by step and writes it
// back. A file at a newer version than this IANN understands is refused, so an
// older binary never overwrites data it cannot read.
package datadir

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// File describes one versioned file in the data directory.
type File struct {
	Name   string // file name in the data directory, e.g. users.json
	Pretty bool   // indent the JSON (small files that people may read)
	// Upgrades[i] turns the data of version i+1 into version i+2. Version 0
	// to 1 only adds the envelope, so it has no entry. The current version is
	// 1 + len(Upgrades): add a function here when the format changes.
	Upgrades []func(json.RawMessage) (json.RawMessage, error)
}

// The files IANN keeps in its data directory.
var (
	Users     = &File{Name: "users.json", Pretty: true}
	Sessions  = &File{Name: "sessions.json"}
	Tokens    = &File{Name: "tokens.json", Pretty: true}
	State     = &File{Name: "state.json"}
	Downtimes = &File{Name: "downtimes.json", Pretty: true}
	Pings     = &File{Name: "pings.json", Pretty: true}
)

// Files lists every versioned file, for Migrate.
var Files = []*File{Users, Sessions, Tokens, State, Downtimes, Pings}

// Version is the format version this IANN writes.
func (f *File) Version() int { return 1 + len(f.Upgrades) }

// NewerError reports a file written by a newer IANN.
type NewerError struct {
	Path            string
	Version, Newest int
}

func (e *NewerError) Error() string {
	return fmt.Sprintf("%s was written by a newer IANN (format version %d; this IANN reads up to %d): upgrade IANN, or restore the file from a backup",
		e.Path, e.Version, e.Newest)
}

// ErrCorrupt is returned for a file that is not valid JSON. Readers decide
// what that means: users.json refuses to start, state.json starts fresh.
var ErrCorrupt = errors.New("not valid JSON")

type envelope struct {
	Version *int            `json:"version"`
	Data    json.RawMessage `json:"data"`
}

// decode splits a file's bytes into its version and data. A file without an
// envelope is version 0 and all of it is the data.
func decode(b []byte) (int, json.RawMessage, error) {
	if !json.Valid(b) {
		return 0, nil, ErrCorrupt
	}
	t := bytes.TrimSpace(b)
	if len(t) > 0 && t[0] == '{' {
		var env envelope
		if err := json.Unmarshal(t, &env); err == nil && env.Version != nil {
			var keys map[string]json.RawMessage
			_ = json.Unmarshal(t, &keys)
			if _, ok := keys["data"]; ok && len(keys) == 2 {
				return *env.Version, env.Data, nil
			}
		}
	}
	return 0, json.RawMessage(t), nil
}

// Read returns the data of f in dir at the current version, upgrading the
// file on disk first if it is older. A missing file returns os.ErrNotExist
// (test it with errors.Is).
// FileVersion reports the format version of the file at p.
func FileVersion(p string) (int, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return 0, err
	}
	v, _, err := decode(b)
	return v, err
}

func Read(dir string, f *File) (json.RawMessage, error) {
	path := filepath.Join(dir, f.Name)
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	v, data, err := decode(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	cur := f.Version()
	switch {
	case v == cur:
		return data, nil
	case v > cur:
		return nil, &NewerError{Path: path, Version: v, Newest: cur}
	case v < 0:
		return nil, fmt.Errorf("%s: invalid format version %d", path, v)
	}
	// Older: keep a copy, upgrade step by step, write it back.
	if err := os.WriteFile(fmt.Sprintf("%s.v%d.bak", path, v), b, 0o600); err != nil {
		return nil, fmt.Errorf("back up %s before upgrading it: %w", path, err)
	}
	for from := max(v, 1); from < cur; from++ {
		if data, err = f.Upgrades[from-1](data); err != nil {
			return nil, fmt.Errorf("upgrade %s from format version %d to %d: %w", path, from, from+1, err)
		}
	}
	if err := writeRaw(path, cur, data, f.Pretty); err != nil {
		return nil, err
	}
	return data, nil
}

// Write stores v as the data of f in dir at the current version, atomically.
func Write(dir string, f *File, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeRaw(filepath.Join(dir, f.Name), f.Version(), data, f.Pretty)
}

func writeRaw(path string, version int, data json.RawMessage, pretty bool) error {
	var b []byte
	var err error
	env := struct {
		Version int             `json:"version"`
		Data    json.RawMessage `json:"data"`
	}{version, data}
	if pretty {
		b, err = json.MarshalIndent(env, "", "  ")
	} else {
		b, err = json.Marshal(env)
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Migrate brings every file in dir to the current version and fails on the
// first one written by a newer IANN or that cannot be upgraded. Missing and
// corrupt files are left to their readers. Run it when IANN starts, before
// anything reads the data directory.
func Migrate(dir string) error {
	for _, f := range Files {
		if _, err := Read(dir, f); err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, ErrCorrupt) {
			return err
		}
	}
	return nil
}
