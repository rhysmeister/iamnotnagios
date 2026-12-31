package web

// Host groups, services and service groups added in the web UI. They are
// kept in data/objects.yaml (internal/objects); the user's own files are
// never written. A change is checked by loading the whole configuration
// with the new file before anything is saved: it is refused if the
// configuration would have errors.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/objects"
)

// objectRef names an object defined anywhere, and where.
type objectRef struct {
	Name string        `json:"name"`
	Src  config.Source `json:"src"`
	UI   bool          `json:"ui"` // defined in data/objects.yaml: editable here
}

type builtinInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Args        []string `json:"args"`
	Network     bool     `json:"network"` // always runs from the IANN server
}

// objectsList returns what the UI added (editable) and what exists
// elsewhere (for the forms' dropdowns and conflict warnings).
func (s *Server) objectsList(w http.ResponseWriter, r *http.Request, u *auth.User) {
	doc, _, err := objects.Load(s.Engine.ObjectsFile())
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	file := s.Engine.ObjectsFile()
	out := map[string]any{"file": file, "objects": doc.UIView()}
	m := s.Engine.Model()
	opts := map[string]any{}
	out["options"] = opts
	var bis []builtinInfo
	for n, d := range config.Builtins {
		bis = append(bis, builtinInfo{Name: n, Description: d, Args: builtinArgs(d), Network: config.NetworkBuiltins[n]})
	}
	sort.Slice(bis, func(i, j int) bool { return bis[i].Name < bis[j].Name })
	opts["builtins"] = bis
	if m == nil {
		writeJSON(w, out)
		return
	}
	hosts := append([]string{}, m.HostOrder...)
	sort.Strings(hosts)
	opts["hosts"] = hosts
	refs := func(gs map[string]*config.Group) []objectRef {
		out := []objectRef{}
		for n, g := range gs {
			out = append(out, objectRef{Name: n, Src: g.Src, UI: g.Src.File == file})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		return out
	}
	opts["host_groups"], opts["service_groups"] = refs(m.HostGroups), refs(m.ServiceGroups)
	var svcs []objectRef
	seenSvc := map[string]bool{}
	for _, sv := range m.Cfg.Services {
		if !seenSvc[sv.Name] {
			seenSvc[sv.Name] = true
			svcs = append(svcs, objectRef{Name: sv.Name, Src: sv.Src, UI: sv.Src.File == file})
		}
	}
	sort.Slice(svcs, func(i, j int) bool { return svcs[i].Name < svcs[j].Name })
	opts["services"] = svcs
	var keys []string
	for _, o := range m.Objects {
		if o.Kind == "service" {
			keys = append(keys, o.Key)
		}
	}
	sort.Strings(keys)
	opts["object_keys"] = keys
	var profs, cmds, chks []string
	for n := range m.Cfg.Profiles {
		profs = append(profs, n)
	}
	for n := range m.Cfg.Commands {
		cmds = append(cmds, n)
	}
	for n := range m.Cfg.Checks {
		chks = append(chks, n)
	}
	sort.Strings(profs)
	sort.Strings(cmds)
	sort.Strings(chks)
	opts["profiles"], opts["commands"], opts["checks"] = profs, cmds, chks
	opts["environments"] = sortedEnvNames(m)
	opts["default_environment"] = m.Cfg.Defaults.Environment
	writeJSON(w, out)
}

// builtinArgs pulls the argument names out of a built-in's description:
// "TCP connect (args: host, port, warn_ms)" → [host port warn_ms].
// Notes in brackets and quotes are skipped: "path ('all' = every local
// filesystem), exclude" → [path exclude]; "crit as 'l1,l5,l15'" → [crit].
func builtinArgs(desc string) []string {
	i := strings.Index(desc, "(args: ")
	if i < 0 {
		return []string{}
	}
	// Keep the top level of the bracket only, without quoted text.
	var b strings.Builder
	depth, quoted := 0, false
	for _, c := range desc[i+len("(args: "):] {
		switch {
		case c == '\'':
			quoted = !quoted
			continue
		case quoted:
			continue
		case c == '(':
			depth++
			continue
		case c == ')':
			if depth == 0 {
				goto done
			}
			depth--
			continue
		}
		if depth == 0 {
			b.WriteRune(c)
		}
	}
done:
	out := []string{}
	seen := map[string]bool{}
	for _, f := range strings.Split(b.String(), ",") {
		f = strings.TrimSpace(f)
		if k := strings.IndexAny(f, " :"); k >= 0 { // "crit as …", "per_cpu: true"
			f = f[:k]
		}
		if argNameRe.MatchString(f) && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

var argNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

type objectPutReq struct {
	Original string          `json:"original"` // the name of the object to change; empty adds one
	Object   json.RawMessage `json:"object"`
	DryRun   bool            `json:"dry_run"` // validate and return the YAML; write nothing
}

// objectProblem is a configuration problem, and whether this change caused it.
type objectProblem struct {
	config.Problem
	New bool `json:"new"`
}

func (s *Server) objectsPut(w http.ResponseWriter, r *http.Request, u *auth.User) {
	kind := r.PathValue("kind")
	var q objectPutReq
	if err := readJSON(r, &q); err != nil || len(q.Object) == 0 {
		httpErr(w, http.StatusBadRequest, "bad request")
		return
	}
	q.Original = strings.TrimSpace(q.Original)
	s.objectsMu.Lock()
	defer s.objectsMu.Unlock()
	doc, prev, err := objects.Load(s.Engine.ObjectsFile())
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var name, verb string
	k := objects.KindByName(kind)
	if k == nil || (kind != objects.KindHostGroup && kind != objects.KindService && kind != objects.KindServiceGroup) {
		httpErr(w, http.StatusNotFound, "unknown kind "+kind)
		return
	}
	var obj objects.Object
	if err = json.Unmarshal(q.Object, &obj); err == nil {
		err = uiClean(kind, obj)
	}
	if err == nil {
		name, _ = obj["name"].(string)
		name = strings.TrimSpace(name)
		if err = doc.Put(kind, q.Original, obj); err == nil && q.Original != "" && q.Original != name {
			doc.RenameRefs(kind, q.Original, name) // keep the file's own references
		}
	}
	if errors.Is(err, objects.ErrNotFound) {
		httpErr(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		httpErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if q.Original == "" || q.Original != name {
		if where := s.declaredOutsideUI(kind, name); where != "" {
			httpErr(w, http.StatusConflict, fmt.Sprintf("%s %q is already defined in %s: choose another name, or change it there", kindLabel(kind), name, where))
			return
		}
	}
	switch {
	case q.Original == "":
		verb = "added"
	case q.Original != name:
		verb = "renamed from " + q.Original
	default:
		verb = "changed"
	}
	note := ""
	if q.DryRun {
		note = " (dry run)"
	}
	auditAs(r, "", kind+"/"+name, verb+note)
	s.applyObjects(w, u, doc, prev, q.DryRun, fmt.Sprintf("%s %s %s in the web UI", kindLabel(kind), name, verb))
}

func (s *Server) objectsDelete(w http.ResponseWriter, r *http.Request, u *auth.User) {
	kind, name := r.PathValue("kind"), r.PathValue("name")
	if kind != objects.KindHostGroup && kind != objects.KindService && kind != objects.KindServiceGroup {
		httpErr(w, http.StatusNotFound, "unknown kind "+kind)
		return
	}
	s.objectsMu.Lock()
	defer s.objectsMu.Unlock()
	doc, prev, err := objects.Load(s.Engine.ObjectsFile())
	if err != nil {
		httpErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := doc.Remove(kind, name); err != nil {
		if where := s.declaredOutsideUI(kind, name); where != "" {
			httpErr(w, http.StatusBadRequest, fmt.Sprintf("%s %q is defined in %s, not in the web UI: delete it there", kindLabel(kind), name, where))
			return
		}
		httpErr(w, http.StatusNotFound, err.Error())
		return
	}
	doc.RenameRefs(kind, name, "") // the file's own references to a deleted group go with it
	s.applyObjects(w, u, doc, prev, r.URL.Query().Get("dry_run") == "1", fmt.Sprintf("%s %s deleted in the web UI", kindLabel(kind), name))
}

// applyObjects validates doc against the whole configuration and, unless
// dryRun, saves it and reloads. It answers in the UI's format.
func (s *Server) applyObjects(w http.ResponseWriter, u *auth.User, doc *objects.Doc, prev []byte, dryRun bool, msg string) {
	res, fail := s.saveObjects(u, doc, prev, dryRun, msg)
	if fail != nil {
		fail.write(w)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "yaml": res.YAML, "warnings": res.Warnings, "file": res.File})
}

type saveResult struct {
	YAML     string
	File     string
	Warnings []objectProblem
}

// saveFailure is why a change was not saved, as an HTTP answer.
type saveFailure struct {
	Code int
	Body map[string]any
}

func (f *saveFailure) write(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(f.Code)
	_ = json.NewEncoder(w).Encode(f.Body)
}

func failure(code int, msg string) *saveFailure {
	return &saveFailure{Code: code, Body: map[string]any{"error": msg}}
}

// saveObjects checks doc against the whole configuration (problems that
// were already there are told apart from new ones) and, unless dryRun,
// writes it, reloads, and records msg in Events.
func (s *Server) saveObjects(u *auth.User, doc *objects.Doc, prev []byte, dryRun bool, msg string) (saveResult, *saveFailure) {
	file := s.Engine.ObjectsFile()
	b, err := doc.Bytes()
	if err != nil {
		return saveResult{}, failure(http.StatusInternalServerError, err.Error())
	}
	after, err := s.Engine.TryManaged(file, b)
	if err != nil {
		return saveResult{}, failure(http.StatusInternalServerError, err.Error())
	}
	before, err := s.Engine.TryManaged(file, prev)
	if err != nil {
		return saveResult{}, failure(http.StatusInternalServerError, err.Error())
	}
	had := map[string]bool{}
	for _, p := range before {
		had[problemKey(p)] = true
	}
	var errs, warns []objectProblem
	for _, p := range after {
		op := objectProblem{Problem: p, New: !had[problemKey(p)]}
		switch {
		case p.Severity == "error":
			errs = append(errs, op)
		case op.New:
			warns = append(warns, op)
		}
	}
	if len(errs) > 0 {
		n := 0
		for _, p := range errs {
			if p.New {
				n++
			}
		}
		msg := "this change would make the configuration invalid"
		if n == 0 {
			msg = "the configuration already has errors elsewhere; fix them first (IANN only applies a configuration without errors)"
		}
		return saveResult{}, &saveFailure{Code: http.StatusUnprocessableEntity, Body: map[string]any{"error": msg, "problems": errs, "yaml": redactYAML(string(b)), "file": file}}
	}
	res := saveResult{YAML: redactYAML(string(b)), File: file, Warnings: warns}
	if dryRun {
		return res, nil
	}
	if err := objects.WriteFile(file, b); err != nil {
		return saveResult{}, failure(http.StatusInternalServerError, err.Error())
	}
	if probs := s.Engine.Reload(u.Username); probs.HasErrors() {
		// Something else changed on disk since the check: undo.
		_ = objects.WriteFile(file, prev)
		s.Engine.Reload(u.Username)
		return saveResult{}, failure(http.StatusConflict, "the configuration changed while saving and now has errors; nothing was changed")
	}
	s.Engine.AddEvent(engine.Event{Type: "config", User: u.Username, Message: msg})
	return res, nil
}

// declaredOutsideUI returns where an object of kind called name is declared
// in the user's own files ("" if nowhere, or only by IANN's managed files).
// Services may share a name across files (on different hosts), so for them
// it is left to the configuration check.
func (s *Server) declaredOutsideUI(kind, name string) string {
	m := s.Engine.Model()
	if m == nil {
		return ""
	}
	managed := map[string]bool{}
	for _, f := range s.Engine.ManagedFiles() {
		managed[f] = true
	}
	switch kind {
	case objects.KindHostGroup:
		for _, g := range m.Cfg.HostGroups {
			if g.Name == name && !managed[g.Src.File] {
				return g.Src.String()
			}
		}
	case objects.KindServiceGroup:
		for _, g := range m.Cfg.ServiceGroups {
			if g.Name == name && !g.Extend && !managed[g.Src.File] {
				return g.Src.String()
			}
		}
	}
	return ""
}

func problemKey(p config.Problem) string {
	return p.Severity + "\x00" + p.Object + "\x00" + p.Message
}

func kindLabel(kind string) string {
	switch kind {
	case objects.KindHostGroup:
		return "host group"
	case objects.KindServiceGroup:
		return "service group"
	}
	return "service"
}

// uiClean tidies what the UI's forms send: names and lists trimmed and
// without repeats, and the rules a form must follow.
func uiClean(kind string, o objects.Object) error {
	for f, v := range o {
		switch x := v.(type) {
		case string:
			o[f] = strings.TrimSpace(x)
		case []any:
			var out []any
			seen := map[string]bool{}
			for _, e := range x {
				if s, ok := e.(string); ok {
					if s = strings.TrimSpace(s); s != "" && !seen[s] {
						seen[s] = true
						out = append(out, s)
					}
				}
			}
			o[f] = out
		}
	}
	if kind != objects.KindService {
		return nil
	}
	name, _ := o["name"].(string)
	check, _ := o["check"].(string)
	command, _ := o["command"].(string)
	if (check == "") == (command == "") {
		return fmt.Errorf("service %s: choose either a check or a command", name)
	}
	if args, ok := o["args"].(map[string]any); ok {
		clean := map[string]any{}
		for k, v := range args {
			if k = strings.TrimSpace(k); k != "" {
				clean[k] = v
			}
		}
		o["args"] = clean
	}
	if n, ok := o["max_attempts"].(float64); ok && n < 0 {
		return fmt.Errorf("service %s: max_attempts cannot be negative", name)
	}
	switch o["run_on"] {
	case nil, "", "local", "remote":
	case "auto":
		delete(o, "run_on")
	default:
		return fmt.Errorf("service %s: run_on must be auto, local or remote", name)
	}
	return nil
}
