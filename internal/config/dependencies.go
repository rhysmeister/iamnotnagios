package config

import (
	"sort"
	"strings"
)

// dependencies resolves host parents (hosts[].parents, host_groups[].parents)
// and service dependencies (services[].depends_on), and rejects unknown
// names and cycles.
func (r *resolver) dependencies() {
	m := r.m
	m.Parents, m.Children, m.Dependents = map[string][]string{}, map[string][]string{}, map[string][]string{}
	groupParents := map[string][]string{} // host → parents from its host groups
	for _, g := range r.cfg.HostGroups {
		if g == nil || len(g.Parents) == 0 {
			continue
		}
		for _, p := range g.Parents {
			if m.Hosts[p] == nil {
				r.errf(g.Src, "host group "+g.Name, r.suggest(p, m.HostOrder), "unknown parent host %q", p)
			}
		}
		if rg := m.HostGroups[g.Name]; rg != nil {
			for _, h := range rg.Members {
				groupParents[h] = append(groupParents[h], g.Parents...)
			}
		}
	}
	for _, name := range m.HostOrder {
		h := m.Hosts[name]
		var ps []string
		for _, p := range h.Parents {
			if m.Hosts[p] == nil {
				r.errf(h.Src, "host "+name, r.suggest(p, m.HostOrder), "unknown parent host %q", p)
				continue
			}
			if p == name {
				r.errf(h.Src, "host "+name, "", "a host can't be its own parent")
				continue
			}
			ps = appendUnique(ps, p)
		}
		for _, p := range groupParents[name] {
			if p != name && m.Hosts[p] != nil {
				ps = appendUnique(ps, p)
			}
		}
		if len(ps) > 0 {
			m.Parents[name] = ps
			for _, p := range ps {
				m.Children[p] = append(m.Children[p], name)
			}
		}
	}
	if cyc := findCycle(m.Parents); len(cyc) > 0 {
		h := m.Hosts[cyc[0]]
		r.errf(h.Src, "host "+cyc[0], "remove one of these parents", "parent loop: %s", strings.Join(cyc, " → "))
		m.Parents, m.Children = map[string][]string{}, map[string][]string{}
	}

	deps := map[string][]string{}
	for _, o := range m.Objects {
		if len(o.dependsRaw) == 0 {
			continue
		}
		obj := o.Kind + " " + o.Key
		for _, d := range o.dependsRaw {
			key := ""
			switch {
			case strings.Contains(d, "/"):
				if m.ObjByKey[d] != nil {
					key = d
				}
			case o.Host != "" && m.ObjByKey[o.Host+"/"+d] != nil:
				key = o.Host + "/" + d // a service on the same host
			case m.ObjByKey[d] != nil:
				key = d // a host's own check, or a standalone service
			}
			if key == "" {
				r.errf(o.Src, obj, "use \"service\" (on the same host), \"host/service\", or a host name", "depends_on: %q is not a known service or host check", d)
				continue
			}
			if key == o.Key {
				r.errf(o.Src, obj, "", "a service can't depend on itself")
				continue
			}
			o.DependsOn = appendUnique(o.DependsOn, key)
		}
		if len(o.DependsOn) > 0 {
			deps[o.Key] = o.DependsOn
			for _, k := range o.DependsOn {
				m.Dependents[k] = append(m.Dependents[k], o.Key)
			}
		}
	}
	if cyc := findCycle(deps); len(cyc) > 0 {
		o := m.ObjByKey[cyc[0]]
		r.errf(o.Src, o.Kind+" "+o.Key, "remove one of these dependencies", "dependency loop: %s", strings.Join(cyc, " → "))
		for _, k := range cyc {
			if o := m.ObjByKey[k]; o != nil {
				o.DependsOn = nil
			}
		}
		m.Dependents = map[string][]string{}
	}
}

// findCycle returns one cycle in a graph (first node repeated at the end), or nil.
func findCycle(g map[string][]string) []string {
	const (
		white = iota
		grey
		black
	)
	color := map[string]int{}
	var stack []string
	var cycle []string
	var visit func(n string) bool
	visit = func(n string) bool {
		color[n] = grey
		stack = append(stack, n)
		for _, x := range g[n] {
			switch color[x] {
			case grey:
				for i, s := range stack {
					if s == x {
						cycle = append(append([]string{}, stack[i:]...), x)
						return true
					}
				}
			case white:
				if visit(x) {
					return true
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[n] = black
		return false
	}
	nodes := make([]string, 0, len(g))
	for n := range g {
		nodes = append(nodes, n)
	}
	sort.Strings(nodes)
	for _, n := range nodes {
		if color[n] == white && visit(n) {
			return cycle
		}
	}
	return nil
}
