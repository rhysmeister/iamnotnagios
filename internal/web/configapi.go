package web

// The configuration API (/api/v1/config): every kind of object and every
// global section, for scripts and configuration management (the iann.iann
// Ansible collection). Like the UI it writes only data/objects.yaml, and
// every change is checked against the whole configuration first. Writes are
// idempotent upserts that say whether anything changed, with a dry run
// (?dry_run=1) and a before/after diff, for check and diff modes.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/objects"
	"gopkg.in/yaml.v3"
)

type routeFn = func(pattern string, act auth.Action, fn func(http.ResponseWriter, *http.Request, *auth.User))

func (s *Server) configAPI(h routeFn) {
	h("GET /api/v1/config", auth.ActViewConfig, s.apiConfigIndex)
	h("GET /api/v1/config/schema", auth.ActViewConfig, s.apiConfigSchema)
	h("GET /api/v1/config/settings/{section}", auth.ActViewConfig, s.apiSectionGet)
	h("PUT /api/v1/config/settings/{section}", auth.ActEditConfig, s.apiSectionPut)
	h("DELETE /api/v1/config/settings/{section}", auth.ActEditConfig, s.apiSectionDelete)
	h("GET /api/v1/config/{kind}", auth.ActViewConfig, s.apiKindList)
	h("GET /api/v1/config/{kind}/{name}", auth.ActViewConfig, s.apiObjectGet)
	h("PUT /api/v1/config/{kind}/{name}", auth.ActEditConfig, s.apiObjectPut)
	h("DELETE /api/v1/config/{kind}/{name}", auth.ActEditConfig, s.apiObjectDelete)
}

// ── secrets

const redacted = "********"

// secretFields are the fields that hold secrets, per kind or section, as
// dotted paths. They are never returned; sending redacted back keeps them.
var secretFields = map[string][]string{
	"webhooks": {"url", "headers"},
	"smtp":     {"password"},
	"auth":     {"oidc.client_secret"},
}

// redactObj returns a copy of o with its secrets replaced.
func redactObj(kind string, o objects.Object) objects.Object {
	if o == nil {
		return nil
	}
	cp := deepCopy(o).(map[string]any)
	for _, path := range secretFields[kind] {
		parts := strings.Split(path, ".")
		m := cp
		for _, p := range parts[:len(parts)-1] {
			next, ok := m[p].(map[string]any)
			if !ok {
				m = nil
				break
			}
			m = next
		}
		if m == nil {
			continue
		}
		last := parts[len(parts)-1]
		switch v := m[last].(type) {
		case nil:
		case map[string]any:
			for k := range v {
				v[k] = redacted
			}
		default:
			m[last] = redacted
		}
	}
	return cp
}

// keepSecrets puts the stored secret back where the client sent the
// redacted placeholder (it read the object and sent it back).
func keepSecrets(kind string, in, stored objects.Object) {
	for _, path := range secretFields[kind] {
		parts := strings.Split(path, ".")
		a, b := in, stored
		for _, p := range parts[:len(parts)-1] {
			na, _ := a[p].(map[string]any)
			nb, _ := b[p].(map[string]any)
			if na == nil || nb == nil {
				a = nil
				break
			}
			a, b = na, nb
		}
		if a == nil {
			continue
		}
		last := parts[len(parts)-1]
		switch v := a[last].(type) {
		case string:
			if v == redacted {
				a[last] = b[last]
			}
		case map[string]any:
			old, _ := b[last].(map[string]any)
			for k, x := range v {
				if x == redacted && old != nil {
					v[k] = old[k]
				}
			}
		}
	}
}

func deepCopy(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = deepCopy(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = deepCopy(e)
		}
		return out
	}
	return v
}

// redactYAML hides the secrets in a rendering of data/objects.yaml.
func redactYAML(y string) string {
	d, err := objects.Parse([]byte(y))
	if err != nil {
		return redact(y)
	}
	for kind := range secretFields {
		if k := objects.KindByName(kind); k != nil {
			for _, o := range d.List(kind) {
				for f, v := range redactObj(kind, o) {
					o[f] = v
				}
			}
		} else if o := d.Section(kind); o != nil {
			for f, v := range redactObj(kind, o) {
				o[f] = v
			}
		}
	}
	b, err := d.Bytes()
	if err != nil {
		return redact(y)
	}
	return redact(string(b))
}

// ── what the configuration holds

// entry is an object as loaded, from any file.
type entry struct {
	Name string
	Src  config.Source
	Obj  objects.Object
}

// configEntries lists the loaded objects of a kind, from every file.
func configEntries(m *config.Model, kind string) []entry {
	if m == nil {
		return nil
	}
	c := m.Cfg
	var out []entry
	add := func(name string, src config.Source, v any) {
		o := objects.FromConfig(v)
		if o == nil {
			o = objects.Object{}
		}
		if _, ok := o["name"]; !ok && name != "" && !objects.KindByName(kind).Keyed {
			o["name"] = name
		}
		out = append(out, entry{Name: name, Src: src, Obj: o})
	}
	switch kind {
	case "environments":
		for _, e := range c.Environments {
			add(e.Name, e.Src, e)
		}
	case "commands":
		for n, x := range c.Commands {
			add(n, x.Src, x)
		}
	case "checks":
		for n, x := range c.Checks {
			add(n, x.Src, x)
		}
	case "profiles":
		for n, x := range c.Profiles {
			add(n, x.Src, x)
		}
	case "hosts":
		for _, h := range c.Hosts {
			if h.Kube == "" {
				add(h.Name, h.Src, h)
			}
		}
	case "host_groups":
		for _, g := range c.HostGroups {
			add(g.Name, g.Src, g)
		}
	case "services":
		for _, sv := range c.Services {
			add(sv.Name, sv.Src, sv)
		}
	case "service_groups":
		for _, g := range c.ServiceGroups {
			add(g.Name, g.Src, g)
		}
	case "kubernetes":
		for _, k := range c.Kubernetes {
			add(k.Name, k.Src, k)
		}
	case "webhooks":
		for _, wh := range c.Notifications.Webhooks {
			add(wh.Name, wh.Src, wh)
		}
	case "subscriptions":
		for _, sb := range c.Notifications.Subscriptions {
			add(sb.Name, sb.Src, sb)
		}
	}
	slices.SortStableFunc(out, func(a, b entry) int { return strings.Compare(a.Name, b.Name) })
	return out
}

type apiItem struct {
	Name    string         `json:"name"`
	Managed bool           `json:"managed"` // in data/objects.yaml: the API can change it
	Src     string         `json:"src,omitempty"`
	Object  objects.Object `json:"object"`
}

// elsewhere returns the objects of kind called name outside objects.yaml.
func (s *Server) elsewhere(kind, name string) []entry {
	file := s.Engine.ObjectsFile()
	var out []entry
	for _, e := range configEntries(s.Engine.Model(), kind) {
		if e.Name == name && e.Src.File != file {
			out = append(out, e)
		}
	}
	return out
}

func (s *Server) apiKind(w http.ResponseWriter, r *http.Request) *objects.Kind {
	k := objects.KindByName(r.PathValue("kind"))
	if k == nil || r.PathValue("kind") != k.Name {
		var names []string
		for _, k := range objects.Kinds {
			names = append(names, k.Name)
		}
		httpErr(w, http.StatusNotFound, fmt.Sprintf("unknown kind %q (kinds: %s; settings: /api/v1/config/settings/SECTION)", r.PathValue("kind"), strings.Join(names, ", ")))
		return nil
	}
	return k
}

func (s *Server) apiConfigIndex(w http.ResponseWriter, r *http.Request, u *auth.User) {
	doc, _, err := objects.Load(s.Engine.ObjectsFile())
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	m := s.Engine.Model()
	var kinds []map[string]any
	for _, k := range objects.Kinds {
		kinds = append(kinds, map[string]any{"name": k.Name, "label": k.Label, "keyed": k.Keyed, "managed": len(doc.List(k.Name)), "total": len(configEntries(m, k.Name))})
	}
	var secs []map[string]any
	for _, sec := range objects.Sections {
		src, _ := s.sectionSource(sec)
		secs = append(secs, map[string]any{"name": sec.Name, "label": sec.Label, "managed": doc.Section(sec.Name) != nil, "defined_in": src})
	}
	writeJSON(w, map[string]any{"file": s.Engine.ObjectsFile(), "kinds": kinds, "sections": secs})
}

func (s *Server) apiConfigSchema(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var kinds, secs []map[string]any
	for _, k := range objects.Kinds {
		kinds = append(kinds, map[string]any{"name": k.Name, "label": k.Label, "keyed": k.Keyed, "unique": k.Unique, "path": k.Path, "fields": objects.Schema(k.Type), "secrets": secretFields[k.Name]})
	}
	for _, sec := range objects.Sections {
		secs = append(secs, map[string]any{"name": sec.Name, "label": sec.Label, "path": sec.Path, "fields": objects.Schema(sec.Type), "fixed": sec.Fixed, "secrets": secretFields[sec.Name]})
	}
	writeJSON(w, map[string]any{"kinds": kinds, "sections": secs})
}

func (s *Server) apiKindList(w http.ResponseWriter, r *http.Request, u *auth.User) {
	k := s.apiKind(w, r)
	if k == nil {
		return
	}
	doc, _, err := objects.Load(s.Engine.ObjectsFile())
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	items := []apiItem{}
	for _, o := range doc.List(k.Name) {
		items = append(items, apiItem{Name: fmt.Sprint(o["name"]), Managed: true, Object: redactObj(k.Name, o)})
	}
	file := s.Engine.ObjectsFile()
	for _, e := range configEntries(s.Engine.Model(), k.Name) {
		if e.Src.File != file {
			items = append(items, apiItem{Name: e.Name, Src: e.Src.String(), Object: redactObj(k.Name, e.Obj)})
		}
	}
	writeJSON(w, map[string]any{"kind": k.Name, "items": items})
}

func (s *Server) apiObjectGet(w http.ResponseWriter, r *http.Request, u *auth.User) {
	k := s.apiKind(w, r)
	if k == nil {
		return
	}
	name := r.PathValue("name")
	doc, _, err := objects.Load(s.Engine.ObjectsFile())
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := map[string]any{"kind": k.Name, "name": name, "managed": false}
	var else_ []apiItem
	for _, e := range s.elsewhere(k.Name, name) {
		else_ = append(else_, apiItem{Name: e.Name, Src: e.Src.String(), Object: redactObj(k.Name, e.Obj)})
	}
	if o, ok := doc.Get(k.Name, name); ok {
		out["managed"], out["object"] = true, redactObj(k.Name, o)
	} else if len(else_) == 0 {
		httpErr(w, http.StatusNotFound, fmt.Sprintf("no %s called %q", k.Label, name))
		return
	} else {
		out["object"], out["src"] = else_[0].Object, else_[0].Src
	}
	if len(else_) > 0 {
		out["elsewhere"] = else_
	}
	writeJSON(w, out)
}

// readObject reads a JSON object from the request body.
func readObject(r *http.Request) (objects.Object, error) {
	var o objects.Object
	if err := json.NewDecoder(r.Body).Decode(&o); err != nil {
		return nil, fmt.Errorf("the body must be a JSON object: %v", err)
	}
	if o == nil {
		o = objects.Object{}
	}
	return o, nil
}

func dryRun(r *http.Request) bool {
	v := r.URL.Query().Get("dry_run")
	return v == "1" || v == "true"
}

// actor names who made a change, for Events.
func actor(r *http.Request) string {
	if t, ok := viaToken(r); ok {
		return fmt.Sprintf("through the API (token %s)", t.Name)
	}
	return "through the API"
}

func (s *Server) apiObjectPut(w http.ResponseWriter, r *http.Request, u *auth.User) {
	k := s.apiKind(w, r)
	if k == nil {
		return
	}
	name := r.PathValue("name")
	obj, err := readObject(r)
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if k.Unique {
		for _, e := range s.elsewhere(k.Name, name) {
			if e.Src.File == "" { // built-in: a definition of the same name replaces it (thresholds…)
				continue
			}
			if g, ok := e.Obj["extend"].(bool); ok && g {
				continue
			}
			httpErr(w, http.StatusConflict, fmt.Sprintf("%s %q is defined in %s: the API can only change what it manages; change it there, or remove it there to manage it here", k.Label, name, e.Src))
			return
		}
	}
	s.objectsMu.Lock()
	defer s.objectsMu.Unlock()
	doc, prev, err := objects.Load(s.Engine.ObjectsFile())
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	before, _ := doc.Get(k.Name, name)
	before = deepCopy(before).(map[string]any)
	if before != nil {
		keepSecrets(k.Name, obj, before)
	}
	changed, created, err := doc.Upsert(k.Name, name, obj)
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	after, _ := doc.Get(k.Name, name)
	summary := changedFields(asMap(before), asMap(after))
	if created {
		summary = "created"
	}
	auditAs(r, "", k.Name+"/"+name, summary+dryRunNote(r))
	resp := map[string]any{"changed": changed, "created": created, "kind": k.Name, "name": name, "object": redactObj(k.Name, after),
		"diff": map[string]string{"before": objects.YAML(redactObj(k.Name, before), k.Type), "after": objects.YAML(redactObj(k.Name, after), k.Type)}}
	if !changed {
		writeJSON(w, resp)
		return
	}
	verb := "changed"
	if created {
		verb = "added"
	}
	res, fail := s.saveObjects(u, doc, prev, dryRun(r), fmt.Sprintf("%s %s %s %s", k.Label, name, verb, actor(r)))
	if fail != nil {
		fail.write(w)
		return
	}
	resp["warnings"] = res.Warnings
	writeJSON(w, resp)
}

func (s *Server) apiObjectDelete(w http.ResponseWriter, r *http.Request, u *auth.User) {
	k := s.apiKind(w, r)
	if k == nil {
		return
	}
	name := r.PathValue("name")
	s.objectsMu.Lock()
	defer s.objectsMu.Unlock()
	doc, prev, err := objects.Load(s.Engine.ObjectsFile())
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	before, ok := doc.Get(k.Name, name)
	if !ok {
		for _, e := range s.elsewhere(k.Name, name) {
			if e.Src.File != "" {
				httpErr(w, http.StatusConflict, fmt.Sprintf("%s %q is defined in %s, which the API doesn't change: delete it there", k.Label, name, e.Src))
				return
			}
		}
		writeJSON(w, map[string]any{"changed": false, "kind": k.Name, "name": name}) // already absent
		return
	}
	before = deepCopy(before).(map[string]any)
	_ = doc.Remove(k.Name, name)
	doc.RenameRefs(k.Name, name, "")
	res, fail := s.saveObjects(u, doc, prev, dryRun(r), fmt.Sprintf("%s %s deleted %s", k.Label, name, actor(r)))
	if fail != nil {
		fail.write(w)
		return
	}
	writeJSON(w, map[string]any{"changed": true, "kind": k.Name, "name": name, "warnings": res.Warnings,
		"diff": map[string]string{"before": objects.YAML(redactObj(k.Name, before), k.Type), "after": ""}})
}

// ── settings sections

// sectionSource returns where the user's own files set a section ("" if
// they don't): the API then can't set it, as the files would clash.
func (s *Server) sectionSource(sec *objects.Section) (string, bool) {
	m := s.Engine.Model()
	if m == nil {
		return "", false
	}
	managed := map[string]bool{}
	for _, f := range s.Engine.ManagedFiles() {
		managed[f] = true
	}
	paths := [][]string{sec.Path}
	if sec.Name == "notifications" {
		paths = [][]string{{"notifications", "default_rollup"}, {"notifications", "default_renotify"}}
	}
	for _, f := range m.Files {
		if managed[f] {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var root yaml.Node
		if yaml.Unmarshal(b, &root) != nil || len(root.Content) == 0 {
			continue
		}
		for _, path := range paths {
			if line := yamlLine(root.Content[0], path); line > 0 {
				return fmt.Sprintf("%s:%d", f, line), true
			}
		}
	}
	return "", false
}

// effectiveSection is a section as IANN runs with it, wherever it is set.
func effectiveSection(m *config.Model, name string) objects.Object {
	if m == nil {
		return nil
	}
	var v any
	switch name {
	case "server":
		v = m.Cfg.Server
	case "auth":
		v = m.Cfg.Auth
	case "defaults":
		v = m.Cfg.Defaults
	case "ssh":
		v = m.Cfg.SSH
	case "docker":
		v = m.Cfg.Docker
	case "kubectl":
		v = m.Cfg.Kubectl
	case "winrm":
		v = m.Cfg.WinRM
	case "smtp":
		v = m.Cfg.Notifications.SMTP
	case "notifications":
		v = objects.NotificationSettings{DefaultRollup: m.Cfg.Notifications.DefaultRollup, DefaultRenotify: m.Cfg.Notifications.DefaultRenotify}
	}
	return objects.FromConfig(v)
}

func (s *Server) apiSection(w http.ResponseWriter, r *http.Request) *objects.Section {
	sec := objects.SectionByName(r.PathValue("section"))
	if sec == nil {
		var names []string
		for _, s := range objects.Sections {
			names = append(names, s.Name)
		}
		httpErr(w, http.StatusNotFound, fmt.Sprintf("unknown section %q (sections: %s)", r.PathValue("section"), strings.Join(names, ", ")))
	}
	return sec
}

func (s *Server) apiSectionGet(w http.ResponseWriter, r *http.Request, u *auth.User) {
	sec := s.apiSection(w, r)
	if sec == nil {
		return
	}
	doc, _, err := objects.Load(s.Engine.ObjectsFile())
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	src, _ := s.sectionSource(sec)
	o := doc.Section(sec.Name)
	writeJSON(w, map[string]any{"section": sec.Name, "managed": o != nil, "defined_in": src, "object": redactObj(sec.Name, o),
		"effective": redactObj(sec.Name, effectiveSection(s.Engine.Model(), sec.Name))})
}

func (s *Server) apiSectionPut(w http.ResponseWriter, r *http.Request, u *auth.User) {
	sec := s.apiSection(w, r)
	if sec == nil {
		return
	}
	obj, err := readObject(r)
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.sectionWrite(w, r, u, sec, obj)
}

func (s *Server) apiSectionDelete(w http.ResponseWriter, r *http.Request, u *auth.User) {
	sec := s.apiSection(w, r)
	if sec == nil {
		return
	}
	s.sectionWrite(w, r, u, sec, objects.Object{})
}

func (s *Server) sectionWrite(w http.ResponseWriter, r *http.Request, u *auth.User, sec *objects.Section, obj objects.Object) {
	if src, ok := s.sectionSource(sec); ok && len(obj) > 0 {
		httpErr(w, http.StatusConflict, fmt.Sprintf("%s settings are set in %s: the API can't set them as well. Remove them there to manage them here", sec.Label, src))
		return
	}
	s.objectsMu.Lock()
	defer s.objectsMu.Unlock()
	doc, prev, err := objects.Load(s.Engine.ObjectsFile())
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	before := deepCopy(doc.Section(sec.Name))
	bo, _ := before.(map[string]any)
	if bo != nil {
		keepSecrets(sec.Name, obj, bo)
	}
	changed, err := doc.SetSection(sec.Name, obj)
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	after := doc.Section(sec.Name)
	if bo == nil && len(obj) == 0 {
		auditAs(r, "", "settings/"+sec.Name, "unchanged"+dryRunNote(r))
	} else {
		auditAs(r, "", "settings/"+sec.Name, changedFields(orEmpty(bo), asMap(after))+dryRunNote(r))
	}
	resp := map[string]any{"changed": changed, "section": sec.Name, "object": redactObj(sec.Name, after),
		"diff": map[string]string{"before": objects.YAML(redactObj(sec.Name, bo), sec.Type), "after": objects.YAML(redactObj(sec.Name, after), sec.Type)}}
	if !changed {
		writeJSON(w, resp)
		return
	}
	verb := "changed"
	if len(obj) == 0 {
		verb = "cleared"
	}
	res, fail := s.saveObjects(u, doc, prev, dryRun(r), fmt.Sprintf("%s settings %s %s", sec.Label, verb, actor(r)))
	if fail != nil {
		fail.write(w)
		return
	}
	resp["warnings"] = res.Warnings
	writeJSON(w, resp)
}

// yamlLine is the line of the key at path in a YAML mapping, or 0.
func yamlLine(n *yaml.Node, path []string) int {
	line := 0
	for _, p := range path {
		var next *yaml.Node
		if n.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(n.Content); i += 2 {
				if n.Content[i].Value == p {
					next, line = n.Content[i+1], n.Content[i].Line
					break
				}
			}
		}
		if next == nil {
			return 0
		}
		n = next
	}
	return line
}
