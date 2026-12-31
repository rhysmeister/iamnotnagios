package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/iann/iann/internal/backup"
	"github.com/iann/iann/internal/config"
)

// referencedFiles lists the files the configuration names besides its YAML:
// a theme stylesheet, SSH keys, CA files, Kubernetes tokens and kubeconfigs.
func referencedFiles(c *config.Config) []string {
	out := []string{c.Server.ThemeCSS, c.SSH.KeyFile, c.WinRM.CAFile}
	for _, h := range c.Hosts {
		if h.SSH != nil {
			out = append(out, h.SSH.KeyFile)
		}
	}
	for _, k := range c.Kubernetes {
		out = append(out, k.TokenFile, k.CAFile, k.Kubeconfig)
	}
	var files []string
	for _, f := range out {
		if f != "" && !strings.HasPrefix(f, "~") {
			files = append(files, f)
		}
	}
	return files
}

func cmdBackup(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	cfg := configFlag(fs)
	out := fs.String("o", "", "output file (default iann-backup-HOST-YYYYMMDD-HHMMSS.tar.gz; - for stdout)")
	noHistory := fs.Bool("no-history", false, "leave out data/history (the event log)")
	parseFlags(fs, args)
	m, probs := loadModel(*cfg)
	if m == nil {
		printProblems(probs)
		return errors.New("cannot load configuration")
	}
	if *out == "" {
		host, _ := os.Hostname()
		*out = fmt.Sprintf("iann-backup-%s-%s.tar.gz", host, time.Now().Format("20060102-150405"))
	}
	w := os.Stdout
	if *out != "-" {
		f, err := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // it holds password hashes and IANN's SSH key
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	man, err := backup.Create(w, backup.Options{ConfigPath: *cfg, ConfigFiles: m.Files, Referenced: referencedFiles(m.Cfg),
		DataDir: dataDir(*cfg, m), DataDirConf: m.Cfg.Server.DataDir, History: !*noHistory, Version: version})
	if err != nil {
		if *out != "-" {
			os.Remove(*out)
		}
		return err
	}
	if *out != "-" {
		if err := w.Sync(); err != nil {
			return err
		}
	}
	fmt.Fprintf(os.Stderr, "✔ backup written to %s: %d configuration files, %d data files%s\n", *out, len(man.Config), len(man.Data),
		map[bool]string{true: "", false: " (without the history)"}[man.History])
	if len(man.Outside) > 0 {
		fmt.Fprintf(os.Stderr, "  not included, outside the configuration directory (copy them yourself):\n")
		for _, f := range man.Outside {
			fmt.Fprintf(os.Stderr, "    %s\n", f)
		}
	}
	fmt.Fprintln(os.Stderr, "  It holds password hashes, API token hashes and IANN's SSH private key: keep it safe.")
	return nil
}

func cmdRestore(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	to := fs.String("to", ".", "directory for the configuration files")
	data := fs.String("data", "", "data directory (default: server.data_dir from the backup, relative to -to)")
	force := fs.Bool("force", false, "overwrite existing files (stop IANN first)")
	list := fs.Bool("list", false, "only show what the backup holds")
	pos := parseFlags(fs, args)
	if len(pos) != 1 {
		return errors.New("usage: iann restore [-to DIR] [-data DIR] [-force] [-list] BACKUP.tar.gz")
	}
	f, err := os.Open(pos[0])
	if err != nil {
		return err
	}
	defer f.Close()
	if *list {
		m, err := backup.ReadManifest(f)
		if err != nil {
			return err
		}
		fmt.Printf("IANN %s backup of %s, %s\n", m.IANNVersion, m.Host, m.Created.Local().Format("2006-01-02 15:04:05"))
		fmt.Printf("configuration (%d):\n", len(m.Config))
		for _, c := range m.Config {
			fmt.Println("  " + c)
		}
		fmt.Printf("data, server.data_dir %q (%d):\n", m.DataDir, len(m.Data))
		for _, d := range m.Data {
			fmt.Println("  " + d)
		}
		for _, o := range m.Outside {
			fmt.Println("not included: " + o)
		}
		return nil
	}
	m, err := backup.Restore(f, backup.RestoreOptions{ConfigDir: *to, DataDir: *data, Force: *force})
	if err != nil {
		return err
	}
	cfgPath := *to
	if m.MainConfig != "" {
		cfgPath = filepath.Join(*to, m.MainConfig)
	}
	fmt.Printf("✔ restored %d configuration files to %s and %d data files\n", len(m.Config), *to, len(m.Data))
	for _, o := range m.Outside {
		fmt.Println("  not in the backup, copy it yourself: " + o)
	}
	if *data != "" && m.DataDir != "" && *data != m.DataDir {
		fmt.Printf("  the data went to %s: set server.data_dir or IANN_DATA_DIR to match\n", *data)
	}
	fmt.Printf("  check it with: iann validate -c %s\n", cfgPath)
	return nil
}
