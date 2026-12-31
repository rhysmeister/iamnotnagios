package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/datadir"
	"github.com/iann/iann/internal/downtime"
	"github.com/iann/iann/internal/engine"
)

func cmdDowntime(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: iann downtime add|list|remove ...")
	}
	sub, args := args[0], args[1:]
	fs := flag.NewFlagSet("downtime", flag.ExitOnError)
	cfg := configFlag(fs)
	dur := fs.String("for", "", "how long: 30m, 2h, 1d")
	until := fs.String("until", "", `end time: "2006-01-02 15:04" (local time) or RFC 3339`)
	start := fs.String("start", "", "start time (default now)")
	comment := fs.String("comment", "", "why, shown in the UI and the event log")
	noSvc := fs.Bool("no-services", false, "a host key covers only the host check, not its services")
	pos := parseFlags(fs, args)
	m, _ := loadModel(*cfg)
	dir := dataDir(*cfg, m)
	if err := datadir.Migrate(dir); err != nil {
		return err
	}
	store := downtime.Open(dir)
	switch sub {
	case "add":
		if len(pos) == 0 || (*dur == "") == (*until == "") {
			return errors.New(`usage: iann downtime add KEY... -for 2h | -until "2027-01-05 02:00" [-comment C]`)
		}
		if m != nil {
			for _, k := range pos {
				if m.ObjByKey[k] == nil && m.Hosts[k] == nil {
					return fmt.Errorf("unknown host or service %q", k)
				}
			}
		}
		en := downtime.Entry{Keys: pos, Comment: *comment, Author: cliUser(), IncludeServices: !*noSvc, Start: time.Now()}
		var err error
		if *start != "" {
			if en.Start, err = config.ParseLocalTime(*start, time.Local); err != nil {
				return err
			}
		}
		if *dur != "" {
			d, err := downtime.ParseFor(*dur)
			if err != nil {
				return err
			}
			en.End = en.Start.Add(d)
		} else if en.End, err = config.ParseLocalTime(*until, time.Local); err != nil {
			return err
		}
		en, err = store.Add(en)
		if err != nil {
			return err
		}
		fmt.Printf("downtime %s: %s from %s to %s (a running IANN applies it within seconds)\n", en.ID, strings.Join(en.Keys, ", "),
			en.Start.Format("2006-01-02 15:04"), en.End.Format("2006-01-02 15:04"))
		return nil
	case "list", "ls":
		e := engine.New(*cfg, dir, nil)
		if m != nil {
			e.SetModel(m)
		}
		list := e.ListDowntimes(time.Now())
		if len(list) == 0 {
			fmt.Println("no downtimes")
		}
		for _, d := range list {
			state := "upcoming"
			if d.Active {
				state = "ACTIVE"
			}
			what := strings.Join(d.Keys, ",")
			if d.Source == "config" {
				what = fmt.Sprintf("%d object(s)", d.Objects)
			}
			id := d.ID
			fmt.Printf("%-22s %-8s %s → %s  %-16s %s %s\n", id, state, d.Start.Local().Format("2006-01-02 15:04"), d.End.Local().Format("2006-01-02 15:04"), d.Name, what, d.Comment)
		}
		return nil
	case "remove", "rm", "delete":
		if len(pos) != 1 {
			return errors.New("usage: iann downtime remove ID")
		}
		if strings.HasPrefix(pos[0], "config:") {
			return errors.New("this downtime is in the configuration: delete it there")
		}
		en, err := store.Remove(pos[0])
		if err != nil {
			return err
		}
		fmt.Printf("removed downtime %s (%s)\n", en.ID, strings.Join(en.Keys, ", "))
		return nil
	}
	return fmt.Errorf("unknown downtime command %q", sub)
}

// cliUser names whoever runs the CLI, for the event log.
func cliUser() string {
	if u := os.Getenv("USER"); u != "" {
		return u + " (cli)"
	}
	return "cli"
}
