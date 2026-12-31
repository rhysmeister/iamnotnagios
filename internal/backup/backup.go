// Package backup writes and restores an IANN backup: one .tar.gz holding a
// manifest, the configuration files and the data directory (users, tokens,
// state, history, SSH trust, audit log …).
//
// The archive is laid out as
//
//	manifest.json
//	config/<path relative to the configuration directory>
//	data/<path relative to the data directory>
//
// The manifest comes first, so a restore can check versions and targets
// before it writes anything.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/iann/iann/internal/datadir"
)

// Format is the archive layout version.
const Format = 1

// Manifest describes a backup.
type Manifest struct {
	Format      int            `json:"format"`
	IANNVersion string         `json:"iann_version"`
	Created     time.Time      `json:"created"`
	Host        string         `json:"host,omitempty"`
	MainConfig  string         `json:"main_config"` // relative to the configuration directory; empty when the configuration is a directory
	DataDir     string         `json:"data_dir"`    // server.data_dir as configured
	History     bool           `json:"history"`     // data/history is included
	Formats     map[string]int `json:"data_formats"`
	Config      []string       `json:"config_files"`
	Data        []string       `json:"data_files"`
	// Outside lists files the configuration refers to that live outside
	// the configuration directory: they are not in the backup.
	Outside []string `json:"outside,omitempty"`
}

// Options says what to back up.
type Options struct {
	ConfigPath  string   // the main configuration file or directory
	ConfigFiles []string // the YAML files the configuration loaded
	Referenced  []string // other files the configuration names (themes, keys, CA files)
	DataDir     string   // the resolved data directory
	DataDirConf string   // server.data_dir as written in the configuration
	History     bool     // include data/history
	Version     string
}

// skipData reports data-directory files a backup leaves out: sessions
// (everyone signs in again), upgrade copies and temporary files.
func skipData(rel string, history bool) bool {
	base := path.Base(rel)
	switch {
	case rel == datadir.Sessions.Name:
		return true
	case strings.HasSuffix(base, ".bak") || strings.HasSuffix(base, ".tmp") || strings.HasPrefix(base, ".tmp"):
		return true
	case !history && (rel == "history" || strings.HasPrefix(rel, "history/")):
		return true
	}
	return false
}

// Create writes a backup of o to w.
func Create(w io.Writer, o Options) (*Manifest, error) {
	cfgDir := o.ConfigPath
	main := ""
	if fi, err := os.Stat(o.ConfigPath); err != nil {
		return nil, err
	} else if !fi.IsDir() {
		cfgDir, main = filepath.Dir(o.ConfigPath), filepath.Base(o.ConfigPath)
	}
	cfgDir, _ = filepath.Abs(cfgDir)
	dataDir, _ := filepath.Abs(o.DataDir)
	host, _ := os.Hostname()
	m := &Manifest{Format: Format, IANNVersion: o.Version, Created: time.Now().UTC(), Host: host, MainConfig: main,
		DataDir: o.DataDirConf, History: o.History, Formats: map[string]int{}}

	// Configuration: the loaded YAML and the referenced files inside the
	// configuration directory, but nothing from the data directory.
	cfg := map[string]string{} // archive name → path
	for _, f := range append(append([]string{}, o.ConfigFiles...), o.Referenced...) {
		if f == "" {
			continue
		}
		if !filepath.IsAbs(f) {
			f = filepath.Join(cfgDir, f)
		}
		abs, _ := filepath.Abs(f)
		if within(abs, dataDir) {
			continue
		}
		rel, err := filepath.Rel(cfgDir, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			m.Outside = append(m.Outside, abs)
			continue
		}
		if _, err := os.Stat(abs); err == nil {
			cfg[filepath.ToSlash(rel)] = abs
		}
	}
	for rel := range cfg {
		m.Config = append(m.Config, rel)
	}
	sort.Strings(m.Config)
	sort.Strings(m.Outside)

	// Data directory.
	data := map[string]string{}
	err := filepath.WalkDir(dataDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dataDir && errors.Is(err, fs.ErrNotExist) {
				return filepath.SkipDir
			}
			return err
		}
		rel, _ := filepath.Rel(dataDir, p)
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if skipData(rel, o.History) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			data[rel] = p
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for rel := range data {
		m.Data = append(m.Data, rel)
	}
	sort.Strings(m.Data)
	for _, f := range datadir.Files {
		if v, err := datadir.FileVersion(filepath.Join(dataDir, f.Name)); err == nil {
			m.Formats[f.Name] = v
		}
	}

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	mb, _ := json.MarshalIndent(m, "", "  ")
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(mb)), ModTime: m.Created, Typeflag: tar.TypeReg}); err != nil {
		return nil, err
	}
	if _, err := tw.Write(mb); err != nil {
		return nil, err
	}
	for _, rel := range m.Config {
		if err := addFile(tw, "config/"+rel, cfg[rel]); err != nil {
			return nil, err
		}
	}
	for _, rel := range m.Data {
		if err := addFile(tw, "data/"+rel, data[rel]); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return m, gz.Close()
}

func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// addFile copies a file into the archive. A file that grows while it is
// read (the history, the audit log) is cut at the size it had when opened.
func addFile(tw *tar.Writer, name, p string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: int64(fi.Mode().Perm()), Size: fi.Size(), ModTime: fi.ModTime(), Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	_, err = io.CopyN(tw, f, fi.Size())
	return err
}

// RestoreOptions says where to restore.
type RestoreOptions struct {
	ConfigDir string // where the configuration files go
	// DataDir is where the data goes. Empty: server.data_dir from the
	// manifest, relative to ConfigDir.
	DataDir string
	Force   bool // overwrite existing files
	// Check is called with the manifest before anything is written; an
	// error stops the restore.
	Check func(*Manifest) error
}

// ReadManifest reads only the manifest of a backup.
func ReadManifest(r io.Reader) (*Manifest, error) {
	m, _, err := open(r)
	return m, err
}

// open reads the manifest, the archive's first entry, and leaves the tar
// reader at the next.
func open(r io.Reader) (*Manifest, *tar.Reader, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, nil, fmt.Errorf("not an IANN backup: %w", err)
	}
	tr := tar.NewReader(gz)
	h, err := tr.Next()
	if err != nil || h.Name != "manifest.json" {
		return nil, nil, errors.New("not an IANN backup: manifest.json is not the first entry")
	}
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(tr, 16<<20)).Decode(&m); err != nil {
		return nil, nil, fmt.Errorf("not an IANN backup: %w", err)
	}
	if m.Format > Format {
		return nil, nil, fmt.Errorf("the backup was written by a newer IANN (layout %d; this IANN reads up to %d)", m.Format, Format)
	}
	return &m, tr, nil
}

// Restore extracts a backup. It checks the manifest, the data formats and
// the targets first, and writes nothing if any check fails.
func Restore(r io.Reader, o RestoreOptions) (*Manifest, error) {
	mp, tr, err := open(r)
	if err != nil {
		return nil, err
	}
	m := *mp
	for _, f := range datadir.Files {
		if v, ok := m.Formats[f.Name]; ok && v > f.Version() {
			return nil, fmt.Errorf("%s in the backup is format version %d; this IANN reads up to %d: restore with IANN %s or newer", f.Name, v, f.Version(), m.IANNVersion)
		}
	}
	if o.Check != nil {
		if err := o.Check(&m); err != nil {
			return nil, err
		}
	}
	cfgDir, _ := filepath.Abs(o.ConfigDir)
	dataDir := o.DataDir
	if dataDir == "" {
		dataDir = m.DataDir
		if dataDir == "" {
			dataDir = "./data"
		}
		if !filepath.IsAbs(dataDir) {
			dataDir = filepath.Join(cfgDir, dataDir)
		}
	}
	dataDir, _ = filepath.Abs(dataDir)
	if !o.Force {
		var exist []string
		for _, rel := range m.Config {
			if _, err := os.Stat(filepath.Join(cfgDir, filepath.FromSlash(rel))); err == nil {
				exist = append(exist, filepath.Join(cfgDir, filepath.FromSlash(rel)))
			}
		}
		for _, rel := range m.Data {
			if _, err := os.Stat(filepath.Join(dataDir, filepath.FromSlash(rel))); err == nil {
				exist = append(exist, filepath.Join(dataDir, filepath.FromSlash(rel)))
			}
		}
		if len(exist) > 0 {
			more := ""
			if len(exist) > 5 {
				more = fmt.Sprintf(" and %d more", len(exist)-5)
				exist = exist[:5]
			}
			return nil, fmt.Errorf("these files exist already: %s%s (stop IANN and pass -force to overwrite them)", strings.Join(exist, ", "), more)
		}
	}
	want := map[string]bool{}
	for _, rel := range m.Config {
		want["config/"+rel] = true
	}
	for _, rel := range m.Data {
		want["data/"+rel] = true
	}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return &m, err
		}
		if h.Typeflag != tar.TypeReg || !want[h.Name] {
			continue // only the files the manifest lists, and only plain files
		}
		var base, rel string
		if r, ok := strings.CutPrefix(h.Name, "config/"); ok {
			base, rel = cfgDir, r
		} else {
			base, rel = dataDir, strings.TrimPrefix(h.Name, "data/")
		}
		clean := path.Clean(rel)
		if clean == "." || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
			return &m, fmt.Errorf("unsafe path in the backup: %s", h.Name)
		}
		dst := filepath.Join(base, filepath.FromSlash(clean))
		if err := writeFile(dst, tr, fs.FileMode(h.Mode).Perm()); err != nil {
			return &m, err
		}
	}
	return &m, nil
}

func writeFile(dst string, r io.Reader, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-restore-*")
	if err != nil {
		return err
	}
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), dst)
}
