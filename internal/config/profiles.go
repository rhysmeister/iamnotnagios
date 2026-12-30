package config

import (
	"fmt"
	"path"
	"strings"

	"gopkg.in/yaml.v3"
)

// BuiltinProfilesYAML defines the profiles and checks that ship with IANN.
// It uses the normal configuration language, so it doubles as an example:
// copy a check into your own config under the same name to change its
// thresholds for every host, or define your own profile called "linux" (or
// "windows") to replace it entirely.
//
// Keep this in step with the "Host profiles" section of docs.js.
const BuiltinProfilesYAML = `
checks:
  linux-cpu:
    command: cpu
    description: CPU busy %, iowait and steal (sampled over 1s)
  linux-load:
    command: load
    description: Load average per CPU
  linux-memory:
    command: memory
    description: Memory used (MemTotal - MemAvailable)
  linux-swap:
    command: swap
    description: Swap used and swap-in/out activity
  linux-disk:
    command: disk
    args: { path: all }
    description: Space used on every local filesystem
  linux-inodes:
    command: inodes
    args: { path: all }
    description: Inodes used on every local filesystem
  linux-disk-io:
    command: diskio
    description: Per-disk utilisation, throughput and latency (sampled over 1s)
  linux-processes:
    command: procs
    description: Process and thread counts, zombies, blocked (D) processes, PID usage
  linux-uptime:
    command: uptime
    interval: 5m
    description: Warns for 10 minutes after a reboot
  linux-clock:
    command: clock
    interval: 5m
    description: Clock offset from the IANN server
  linux-systemd:
    command: systemd
    interval: 2m
    description: Failed systemd units
  windows-cpu:
    command: win_cpu
    description: CPU busy % (sampled over 1s)
  windows-memory:
    command: win_memory
    description: Physical memory used, and the commit charge
  windows-disk:
    command: win_disk
    args: { drive: all }
    description: Space used on every fixed drive
  windows-uptime:
    command: win_uptime
    interval: 5m
    description: Warns for 10 minutes after a reboot
  windows-services:
    command: win_service
    interval: 2m
    description: Automatic services that are not running

profiles:
  linux:
    description: Essential Linux host health (CPU, memory, swap, disks, processes, clock, systemd)
    services:
      - { name: cpu,       check: linux-cpu,       groups: [system] }
      - { name: load,      check: linux-load,      groups: [system] }
      - { name: memory,    check: linux-memory,    groups: [system] }
      - { name: swap,      check: linux-swap,      groups: [system] }
      - { name: disk,      check: linux-disk,      groups: [system, capacity] }
      - { name: inodes,    check: linux-inodes,    groups: [system, capacity] }
      - { name: disk-io,   check: linux-disk-io,   groups: [system] }
      - { name: processes, check: linux-processes, groups: [system] }
      - { name: uptime,    check: linux-uptime,    groups: [system] }
      - { name: clock,     check: linux-clock,     groups: [system] }
      - { name: systemd,   check: linux-systemd,   groups: [system] }
  windows:
    description: Essential Windows host health (CPU, memory, disks, uptime, automatic services), over a winrm connection
    services:
      - { name: cpu,      check: windows-cpu,      groups: [system] }
      - { name: memory,   check: windows-memory,   groups: [system] }
      - { name: disk,     check: windows-disk,     groups: [system, capacity] }
      - { name: uptime,   check: windows-uptime,   groups: [system] }
      - { name: services, check: windows-services, groups: [system] }
`

// builtinProfiles parses BuiltinProfilesYAML. It is parsed afresh for every
// Resolve because the resolver mutates what it is given.
func builtinProfiles() *Config {
	c := &Config{}
	if err := yaml.Unmarshal([]byte(BuiltinProfilesYAML), c); err != nil {
		panic("built-in profiles: " + err.Error())
	}
	for n, ch := range c.Checks {
		ch.Name = n
	}
	for n, p := range c.Profiles {
		p.Name = n
	}
	return c
}

// addBuiltinProfiles adds the built-in checks and profiles that the user has
// not defined themselves (a user definition with the same name wins).
func (r *resolver) addBuiltinProfiles() {
	b := builtinProfiles()
	for n, c := range b.Checks {
		if _, ok := r.cfg.Checks[n]; !ok {
			r.cfg.Checks[n] = c
		}
	}
	if r.cfg.Profiles == nil {
		r.cfg.Profiles = map[string]*Profile{}
	}
	for n, p := range b.Profiles {
		if _, ok := r.cfg.Profiles[n]; !ok {
			r.cfg.Profiles[n] = p
		}
	}
}

func (r *resolver) profileNames() []string {
	var n []string
	for k := range r.cfg.Profiles {
		n = append(n, k)
	}
	return n
}

// checkProfiles validates every profile once, so that errors are reported
// once and not for every host the profile is applied to. Invalid services
// are removed.
func (r *resolver) checkProfiles() {
	for name, p := range r.cfg.Profiles {
		p.Name = name
		obj := "profile " + name
		if !nameRe.MatchString(name) {
			r.errf(p.Src, obj, "use letters, digits, '.', '-', '_'", "invalid profile name %q", name)
		}
		for _, inc := range p.Include {
			if _, ok := r.cfg.Profiles[inc]; !ok {
				r.errf(p.Src, obj, r.suggest(inc, r.profileNames()), "include: unknown profile %q", inc)
			}
		}
		if len(p.Services) == 0 && len(p.Include) == 0 {
			r.warnf(p.Src, obj, "add 'services:' or 'include: [linux]'", "profile has no services")
		}
		var good []*Service
		seen := map[string]bool{}
		for _, s := range p.Services {
			if s == nil {
				continue
			}
			src := s.Src
			if src.File == "" {
				src = p.Src
			}
			sobj := obj + " service " + s.Name
			switch {
			case s.Name == "":
				r.errf(src, obj, "", "profile service needs a name")
				continue
			case !nameRe.MatchString(s.Name):
				r.errf(src, sobj, "use letters, digits, '.', '-', '_' (no spaces or '/')", "invalid service name %q", s.Name)
				continue
			case seen[s.Name]:
				r.errf(src, sobj, "", "duplicate service %q in profile", s.Name)
				continue
			case len(s.Hosts) > 0 || len(s.HostGroups) > 0:
				r.errf(src, sobj, "a profile is applied with 'profiles: ["+name+"]' on hosts or host groups", "profile services cannot list hosts or host_groups")
				continue
			case s.Environment != "":
				r.errf(src, sobj, "profile services take the environment of the host they are applied to", "profile services cannot set environment")
				continue
			case s.Check != "" && s.Command != "":
				r.errf(src, sobj, "", "service cannot have both 'check' and 'command'")
				continue
			case s.Check == "" && s.Command == "":
				r.errf(src, sobj, "add 'check: <name>' or 'command: <name>'", "service has no check or command")
				continue
			case !validRunOn(s.RunOn):
				r.errf(src, sobj, "use auto, local or remote", "invalid run_on %q", s.RunOn)
				continue
			}
			ref := s.Check + s.Command
			_, isCheck := r.cfg.Checks[ref]
			_, isCmd := r.cfg.Commands[ref]
			if !isCheck && !isCmd {
				r.errf(src, sobj, r.suggest(ref, r.checkOrCommandNames()), "unknown check or command %q", ref)
				continue
			}
			seen[s.Name] = true
			s.Src = src
			good = append(good, s)
		}
		p.Services = good
	}
}

// expandProfile returns the services of a profile: those of its includes
// first, then its own (which replace included ones of the same name), minus
// its excludes.
func (r *resolver) expandProfile(name string, stack []string) ([]*Service, error) {
	for _, s := range stack {
		if s == name {
			return nil, fmt.Errorf("profile include cycle: %s → %s", strings.Join(stack, " → "), name)
		}
	}
	p := r.cfg.Profiles[name]
	if p == nil {
		return nil, nil
	}
	stack = append(stack, name)
	var out []*Service
	idx := map[string]int{}
	add := func(s *Service) {
		if i, ok := idx[s.Name]; ok {
			out[i] = s
			return
		}
		idx[s.Name] = len(out)
		out = append(out, s)
	}
	for _, inc := range p.Include {
		svcs, err := r.expandProfile(inc, stack)
		if err != nil {
			return nil, err
		}
		for _, s := range svcs {
			add(s)
		}
	}
	for _, s := range p.Services {
		add(s)
	}
	if len(p.Exclude) == 0 {
		return out, nil
	}
	var kept []*Service
	for _, s := range out {
		drop := false
		for _, pat := range p.Exclude {
			if ok, _ := path.Match(pat, s.Name); ok {
				drop = true
			}
		}
		if !drop {
			kept = append(kept, s)
		}
	}
	return kept, nil
}

// ProfileServices returns the services a profile adds to a host (includes
// and excludes applied), for a resolved model. Unknown or cyclic profiles
// return nil.
func (m *Model) ProfileServices(name string) []*Service {
	if m == nil || m.Cfg == nil {
		return nil
	}
	r := &resolver{cfg: m.Cfg}
	svcs, err := r.expandProfile(name, nil)
	if err != nil {
		return nil
	}
	return svcs
}

// applyProfiles creates the services of every profile applied to a host,
// directly or through a host group. A service defined explicitly for the
// same host and name wins over the profile's, so you can override one
// check on one host without touching the profile.
func (r *resolver) applyProfiles() {
	r.checkProfiles()
	cyclic := map[string]bool{}
	for name, p := range r.cfg.Profiles {
		if _, err := r.expandProfile(name, nil); err != nil {
			r.errf(p.Src, "profile "+name, "remove one of the includes", "%v", err)
			cyclic[name] = true
		}
	}
	// Profiles from declared host groups, in declaration order.
	type ref struct {
		name string
		src  Source
		obj  string
	}
	groupProfiles := map[string][]ref{}
	for _, g := range r.cfg.HostGroups {
		if g == nil || g.Name == "" {
			continue
		}
		for _, p := range g.Profiles {
			groupProfiles[g.Name] = append(groupProfiles[g.Name], ref{p, g.Src, "host_group " + g.Name})
		}
	}
	reported := map[string]bool{}
	for _, hn := range r.m.HostOrder {
		h := r.m.Hosts[hn]
		if h.Kube != "" {
			continue
		}
		var refs []ref
		for _, p := range h.Profiles {
			refs = append(refs, ref{p, h.Src, "host " + hn})
		}
		for _, g := range r.cfg.HostGroups {
			if g == nil || len(groupProfiles[g.Name]) == 0 {
				continue
			}
			if grp := r.m.HostGroups[g.Name]; grp != nil && contains(grp.Members, hn) {
				refs = append(refs, groupProfiles[g.Name]...)
			}
		}
		if len(refs) == 0 {
			continue
		}
		applied := map[string]bool{}
		done := map[string]bool{}
		for _, pr := range refs {
			if applied[pr.name] {
				continue
			}
			applied[pr.name] = true
			if _, ok := r.cfg.Profiles[pr.name]; !ok {
				if k := pr.obj + "|" + pr.name; !reported[k] {
					reported[k] = true
					r.errf(pr.src, pr.obj, r.suggest(pr.name, r.profileNames())+" (built-in: linux)", "unknown profile %q", pr.name)
				}
				continue
			}
			if cyclic[pr.name] {
				continue
			}
			svcs, _ := r.expandProfile(pr.name, nil)
			for _, s := range svcs {
				key := hn + "/" + s.Name
				if done[s.Name] || r.m.ObjByKey[key] != nil {
					continue // an explicit service (or an earlier profile) wins
				}
				done[s.Name] = true
				r.serviceOnHost(s, s.Check+s.Command, h, pr.name)
			}
		}
		if _, hasConn := r.m.HostConn[hn]; !hasConn && !h.connSet && !isLoopback(h) {
			r.warnf(h.Src, "host "+hn, "give the host a connection: an 'ssh:' block (then: iann ssh-install "+hn+"), or set defaults.connection; or connection: local if that is intended",
				"host has profiles but no connection, so their checks run on the IANN server and report its CPU, disks and memory, not %s's", hn)
		}
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func isLoopback(h *Host) bool {
	switch strings.ToLower(h.Address) {
	case "localhost", "127.0.0.1", "::1", "[::1]":
		return true
	}
	return strings.HasPrefix(h.Address, "127.")
}

// ProfileOS says which hosts a profile is for: "windows" when its checks
// use the win_* builtins, "linux" when they use the Linux host builtins or
// shell commands that run on the host, "" when it fits either (only network
// checks).
func (m *Model) ProfileOS(name string) string {
	os := ""
	for _, sv := range m.ProfileServices(name) {
		cmd, runOn := sv.Command, sv.RunOn
		if cmd == "" {
			cmd = sv.Check
			if ck := m.Cfg.Checks[sv.Check]; ck != nil {
				cmd = ck.Command
				if runOn == "" {
					runOn = ck.RunOn
				}
			}
		}
		b := ""
		if c := m.Cfg.Commands[cmd]; c != nil {
			b = c.Builtin
			if runOn == "" {
				runOn = c.RunOn
			}
			if b == "" && runOn == "local" {
				continue // a plugin on the IANN server
			}
		} else if _, ok := Builtins[cmd]; ok {
			b = cmd
		}
		switch {
		case WindowsBuiltins[b]:
			return "windows"
		case NetworkBuiltins[b]:
		default:
			os = "linux"
		}
	}
	return os
}
