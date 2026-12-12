package config

import (
	"regexp"
	"strings"
	"sync"
)

var globCache sync.Map // pattern -> *regexp.Regexp

// Glob matches s against a shell-style pattern in which '*' also matches
// '/', so "deploy:payments/*" and "*/disk" both work as people expect.
// '?' matches one character and [...] a character class.
func Glob(pattern, s string) bool {
	if !strings.ContainsAny(pattern, "*?[") {
		return pattern == s
	}
	if re, ok := globCache.Load(pattern); ok {
		return re.(*regexp.Regexp).MatchString(s)
	}
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		case '[':
			j := strings.IndexByte(pattern[i:], ']')
			if j < 0 {
				b.WriteString(`\[`)
				continue
			}
			class := pattern[i+1 : i+j]
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			}
			b.WriteString("[" + strings.ReplaceAll(class, `\`, `\\`) + "]")
			i += j
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return false
	}
	globCache.Store(pattern, re)
	return re.MatchString(s)
}

// GlobAny reports whether any value matches any pattern.
func GlobAny(patterns []string, vals ...string) bool {
	for _, p := range patterns {
		for _, v := range vals {
			if Glob(p, v) {
				return true
			}
		}
	}
	return false
}

// WithDynamic returns a copy of the model that also contains objects
// discovered at run time (Kubernetes nodes, workloads and services).
// The receiver is not modified. Service-group patterns from the
// configuration are applied to the new objects too.
func (m *Model) WithDynamic(dyn []*Object) *Model {
	if len(dyn) == 0 {
		return m
	}
	c := *m
	c.Objects = make([]*Object, 0, len(m.Objects)+len(dyn))
	c.Objects = append(c.Objects, m.Objects...)
	c.ObjByKey = make(map[string]*Object, len(m.ObjByKey)+len(dyn))
	for k, v := range m.ObjByKey {
		c.ObjByKey[k] = v
	}
	c.ServiceGroups = make(map[string]*Group, len(m.ServiceGroups))
	for k, g := range m.ServiceGroups {
		cp := *g
		cp.Members = append([]string(nil), g.Members...)
		c.ServiceGroups[k] = &cp
	}
	for _, o := range dyn {
		if _, dup := c.ObjByKey[o.Key]; dup {
			continue
		}
		c.ObjByKey[o.Key] = o
		c.Objects = append(c.Objects, o)
		if m.Cfg != nil {
			for _, g := range m.Cfg.ServiceGroups {
				if g == nil || g.Name == "" {
					continue
				}
				for _, pat := range g.Members {
					target := o.Name
					if strings.Contains(pat, "/") && !strings.Contains(o.Name, "/") {
						target = o.Key
					}
					if Glob(pat, target) || Glob(pat, o.Key) {
						o.Groups = appendUnique(o.Groups, g.Name)
					}
				}
			}
		}
		for _, gn := range o.Groups {
			grp, ok := c.ServiceGroups[gn]
			if !ok {
				grp = &Group{Name: gn}
				c.ServiceGroups[gn] = grp
			}
			grp.Members = appendUnique(grp.Members, o.Key)
		}
	}
	return &c
}
