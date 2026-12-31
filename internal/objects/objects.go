// Package objects keeps the configuration added in the web UI and through
// the configuration API, in data/objects.yaml. IANN loads that file
// together with the user's configuration (like data/hosts.yaml); the user's
// own files are never written. Whether a change is valid is decided by
// loading the whole configuration with the new file (see web/objects.go):
// this package checks each object on its own, against IANN's config types.
//
// Objects are kept as generic maps, so every field of every kind can be
// set, and the file is written in a stable order: sections first, then the
// kinds, each object's fields in the order the config types declare them.
package objects

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/iann/iann/internal/config"
	"gopkg.in/yaml.v3"
)

// Object is one configuration object, as its YAML would decode.
type Object = map[string]any

// Kind is a kind of named object in the configuration.
type Kind struct {
	Name   string       `json:"name"`  // API name and YAML key: hosts, host_groups…
	Label  string       `json:"label"` // "host group"
	Path   []string     `json:"path"`  // where it lives in the YAML
	Keyed  bool         `json:"keyed"` // a map keyed by name (commands, checks, profiles), not a list
	Unique bool         `json:"unique"`
	Type   reflect.Type `json:"-"`
}

// Kinds, in the order they are written.
var Kinds = []*Kind{
	{Name: "environments", Label: "environment", Path: []string{"environments"}, Unique: true, Type: reflect.TypeFor[config.Environment]()},
	{Name: "commands", Label: "command", Path: []string{"commands"}, Keyed: true, Unique: true, Type: reflect.TypeFor[config.Command]()},
	{Name: "checks", Label: "check", Path: []string{"checks"}, Keyed: true, Unique: true, Type: reflect.TypeFor[config.Check]()},
	{Name: "profiles", Label: "profile", Path: []string{"profiles"}, Keyed: true, Unique: true, Type: reflect.TypeFor[config.Profile]()},
	{Name: "hosts", Label: "host", Path: []string{"hosts"}, Unique: true, Type: reflect.TypeFor[config.Host]()},
	{Name: "host_groups", Label: "host group", Path: []string{"host_groups"}, Unique: true, Type: reflect.TypeFor[config.HostGroup]()},
	{Name: "services", Label: "service", Path: []string{"services"}, Type: reflect.TypeFor[config.Service]()},
	{Name: "service_groups", Label: "service group", Path: []string{"service_groups"}, Unique: true, Type: reflect.TypeFor[config.ServiceGroup]()},
	{Name: "kubernetes", Label: "Kubernetes cluster", Path: []string{"kubernetes"}, Unique: true, Type: reflect.TypeFor[config.KubeCluster]()},
	{Name: "downtimes", Label: "downtime", Path: []string{"downtimes"}, Unique: true, Type: reflect.TypeFor[config.Downtime]()},
	{Name: "time_periods", Label: "time period", Path: []string{"time_periods"}, Unique: true, Type: reflect.TypeFor[config.TimePeriod]()},
	{Name: "webhooks", Label: "webhook", Path: []string{"notifications", "webhooks"}, Unique: true, Type: reflect.TypeFor[config.Webhook]()},
	{Name: "subscriptions", Label: "subscription", Path: []string{"notifications", "subscriptions"}, Type: reflect.TypeFor[config.Subscription]()},
}

// Section is a global settings block.
type Section struct {
	Name  string       `json:"name"`
	Label string       `json:"label"`
	Path  []string     `json:"path"`
	Type  reflect.Type `json:"-"`
	// Fixed lists fields IANN reads only at start-up, which the API refuses.
	Fixed []string `json:"fixed,omitempty"`
}

// NotificationSettings is the part of notifications that is a setting.
type NotificationSettings struct {
	DefaultRollup   config.Duration `yaml:"default_rollup"`
	DefaultRenotify config.Duration `yaml:"default_renotify"`
}

// Sections, in the order they are written.
var Sections = []*Section{
	{Name: "server", Label: "server", Path: []string{"server"}, Type: reflect.TypeFor[config.Server](), Fixed: []string{"listen", "data_dir", "tls_cert_file", "tls_key_file", "tls_cert", "tls_key"}},
	{Name: "auth", Label: "sign-in", Path: []string{"auth"}, Type: reflect.TypeFor[config.Auth]()},
	{Name: "defaults", Label: "defaults", Path: []string{"defaults"}, Type: reflect.TypeFor[config.Defaults]()},
	{Name: "ssh", Label: "SSH", Path: []string{"ssh"}, Type: reflect.TypeFor[config.SSHGlobal]()},
	{Name: "docker", Label: "Docker connections", Path: []string{"docker"}, Type: reflect.TypeFor[config.DockerGlobal]()},
	{Name: "kubectl", Label: "kubectl connections", Path: []string{"kubectl"}, Type: reflect.TypeFor[config.KubectlGlobal]()},
	{Name: "winrm", Label: "WinRM connections", Path: []string{"winrm"}, Type: reflect.TypeFor[config.WinRMGlobal]()},
	{Name: "smtp", Label: "email server", Path: []string{"notifications", "smtp"}, Type: reflect.TypeFor[config.SMTP]()},
	{Name: "notifications", Label: "notification settings", Path: []string{"notifications"}, Type: reflect.TypeFor[NotificationSettings]()},
}

// Kinds the web UI's forms use (their old API names).
const (
	KindHostGroup    = "hostgroup"
	KindService      = "service"
	KindServiceGroup = "servicegroup"
)

var uiKinds = map[string]string{KindHostGroup: "host_groups", KindService: "services", KindServiceGroup: "service_groups"}

// KindByName finds a kind by its API name (or a UI form's name).
func KindByName(n string) *Kind {
	if k, ok := uiKinds[n]; ok {
		n = k
	}
	for _, k := range Kinds {
		if k.Name == n {
			return k
		}
	}
	return nil
}

// SectionByName finds a settings section.
func SectionByName(n string) *Section {
	for _, s := range Sections {
		if s.Name == n {
			return s
		}
	}
	return nil
}

// Doc is data/objects.yaml.
type Doc struct {
	objs     map[string][]Object // kind → objects, each with "name"
	sections map[string]Object
	extra    map[string]any // top-level keys this package doesn't manage (kept)
}

const header = `# Configuration added in the IANN web UI and through its API.
# IANN loads this file together with your configuration and rewrites it when
# something is added, changed or deleted there. It is plain IANN YAML: safe
# to edit, or move entries into your own config files (then delete them here).
`

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@:-]*$`)

// ErrNotFound is returned when an object to change or delete is not in the file.
var ErrNotFound = errors.New("not found")

func newDoc() *Doc {
	return &Doc{objs: map[string][]Object{}, sections: map[string]Object{}, extra: map[string]any{}}
}

// Load reads path; a missing file is an empty document. It also returns the
// file's bytes (nil if missing), to restore it if a change must be undone.
func Load(path string) (*Doc, []byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return newDoc(), nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	d, err := Parse(b)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %v", path, err)
	}
	return d, b, nil
}

// Parse reads a document from YAML.
func Parse(b []byte) (*Doc, error) {
	d := newDoc()
	var root map[string]any
	if err := yaml.Unmarshal(b, &root); err != nil {
		return nil, err
	}
	take := func(path []string) (any, bool) {
		var cur any = root
		for i, p := range path {
			m, ok := cur.(map[string]any)
			if !ok {
				return nil, false
			}
			v, ok := m[p]
			if !ok {
				return nil, false
			}
			if i == len(path)-1 {
				delete(m, p)
				return v, true
			}
			cur = v
		}
		return nil, false
	}
	for _, k := range Kinds {
		v, ok := take(k.Path)
		if !ok || v == nil {
			continue
		}
		if k.Keyed {
			m, ok := v.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s must be a mapping of name: definition", strings.Join(k.Path, "."))
			}
			names := make([]string, 0, len(m))
			for n := range m {
				names = append(names, n)
			}
			sort.Strings(names)
			for _, n := range names {
				o, _ := m[n].(map[string]any)
				if o == nil {
					o = Object{}
				}
				o["name"] = n
				d.objs[k.Name] = append(d.objs[k.Name], o)
			}
			continue
		}
		list, ok := v.([]any)
		if !ok {
			return nil, fmt.Errorf("%s must be a list", strings.Join(k.Path, "."))
		}
		for _, it := range list {
			if o, ok := it.(map[string]any); ok {
				d.objs[k.Name] = append(d.objs[k.Name], o)
			}
		}
	}
	// In order: smtp comes out of notifications before the rest of
	// notifications becomes its settings section.
	for _, s := range Sections {
		if v, ok := take(s.Path); ok {
			if o, ok := v.(map[string]any); ok && len(o) > 0 {
				d.sections[s.Name] = o
			}
		}
	}
	for k, v := range root {
		d.extra[k] = v
	}
	return d, nil
}

// Empty reports whether there is nothing in the document.
func (d *Doc) Empty() bool {
	for _, l := range d.objs {
		if len(l) > 0 {
			return false
		}
	}
	return len(d.sections) == 0 && len(d.extra) == 0
}

// Bytes renders the file with its header; nil when there is nothing in it.
func (d *Doc) Bytes() ([]byte, error) {
	if d.Empty() {
		return nil, nil
	}
	root := &yaml.Node{Kind: yaml.MappingNode}
	get := func(parent *yaml.Node, key string) *yaml.Node {
		for i := 0; i+1 < len(parent.Content); i += 2 {
			if parent.Content[i].Value == key {
				return parent.Content[i+1]
			}
		}
		n := &yaml.Node{Kind: yaml.MappingNode}
		parent.Content = append(parent.Content, scalar(key), n)
		return n
	}
	set := func(path []string, v *yaml.Node) {
		parent := root
		for _, p := range path[:len(path)-1] {
			parent = get(parent, p)
		}
		if path[len(path)-1] == "notifications" && len(path) == 1 { // merge into the existing mapping
			n := get(root, "notifications")
			n.Content = append(v.Content, n.Content...)
			return
		}
		parent.Content = append(parent.Content, scalar(path[len(path)-1]), v)
	}
	for _, s := range Sections {
		if o := d.sections[s.Name]; len(o) > 0 {
			set(s.Path, orderedNode(o, s.Type))
		}
	}
	for _, k := range Kinds {
		list := d.objs[k.Name]
		if len(list) == 0 {
			continue
		}
		if k.Keyed {
			m := &yaml.Node{Kind: yaml.MappingNode}
			for _, o := range list {
				body := Object{}
				for f, v := range o {
					if f != "name" {
						body[f] = v
					}
				}
				m.Content = append(m.Content, scalar(fmt.Sprint(o["name"])), orderedNode(body, k.Type))
			}
			set(k.Path, m)
			continue
		}
		seq := &yaml.Node{Kind: yaml.SequenceNode}
		for _, o := range list {
			seq.Content = append(seq.Content, orderedNode(o, k.Type))
		}
		set(k.Path, seq)
	}
	keys := make([]string, 0, len(d.extra))
	for k := range d.extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		root.Content = append(root.Content, scalar(k), orderedNode(d.extra[k], nil))
	}
	var buf bytes.Buffer
	buf.WriteString(header)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func scalar(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s} }

// orderedNode renders v, ordering mapping keys by the fields of t (a config
// type) and then alphabetically.
func orderedNode(v any, t reflect.Type) *yaml.Node {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch x := v.(type) {
	case map[string]any:
		n := &yaml.Node{Kind: yaml.MappingNode}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		order := map[string]int{}
		if t != nil && t.Kind() == reflect.Struct {
			for i, f := range yamlFields(t) {
				order[f.Name] = i
			}
		}
		sort.SliceStable(keys, func(i, j int) bool {
			oi, iok := order[keys[i]]
			oj, jok := order[keys[j]]
			switch {
			case iok && jok:
				return oi < oj
			case iok != jok:
				return iok
			}
			return keys[i] < keys[j]
		})
		for _, k := range keys {
			n.Content = append(n.Content, scalar(k), orderedNode(x[k], fieldType(t, k)))
		}
		return n
	case []any:
		n := &yaml.Node{Kind: yaml.SequenceNode}
		var et reflect.Type
		if t != nil && (t.Kind() == reflect.Slice || t.Kind() == reflect.Array) {
			et = t.Elem()
		}
		for _, e := range x {
			n.Content = append(n.Content, orderedNode(e, et))
		}
		return n
	}
	n := &yaml.Node{}
	if err := n.Encode(v); err != nil {
		return scalar(fmt.Sprint(v))
	}
	return n
}

// Field describes a configuration field, for the schema.
type Field struct {
	Name   string  `json:"name"`
	Type   string  `json:"type"` // string int bool duration list map object args
	Fields []Field `json:"fields,omitempty"`
	goType reflect.Type
}

// yamlFields lists the settable fields of a config struct type.
func yamlFields(t reflect.Type) []Field {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	var out []Field
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := strings.Split(f.Tag.Get("yaml"), ",")[0]
		if tag == "-" || !f.IsExported() {
			continue
		}
		if tag == "" {
			tag = strings.ToLower(f.Name)
		}
		out = append(out, Field{Name: tag, Type: typeName(f.Type), goType: f.Type})
	}
	return out
}

var (
	durationType   = reflect.TypeFor[config.Duration]()
	argsType       = reflect.TypeFor[config.Args]()
	stringListType = reflect.TypeFor[config.StringList]()
)

func typeName(t reflect.Type) string {
	switch t {
	case durationType:
		return "duration"
	case argsType:
		return "args"
	case stringListType:
		return "list"
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Int, reflect.Int64:
		return "int"
	case reflect.Bool:
		return "bool"
	case reflect.Slice:
		if t.Elem().Kind() == reflect.String {
			return "list"
		}
		return "list of objects"
	case reflect.Map:
		return "map"
	case reflect.Struct:
		return "object"
	}
	return t.Kind().String()
}

// Schema lists the fields of a type, nested objects included.
func Schema(t reflect.Type) []Field {
	fs := yamlFields(t)
	for i := range fs {
		gt := fs[i].goType
		for gt.Kind() == reflect.Pointer || gt.Kind() == reflect.Slice {
			gt = gt.Elem()
		}
		if gt.Kind() == reflect.Struct && gt != durationType && gt != argsType {
			fs[i].Fields = Schema(gt)
		}
	}
	return fs
}

func fieldType(t reflect.Type, name string) reflect.Type {
	if t == nil {
		return nil
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Struct:
		for _, f := range yamlFields(t) {
			if f.Name == name {
				return f.goType
			}
		}
	case reflect.Map:
		return t.Elem()
	}
	return nil
}

// WriteFile writes b to path atomically (0600); nil removes the file.
func WriteFile(path string, b []byte) error {
	if b == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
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

// ── objects

// List returns the objects of a kind, in file order.
func (d *Doc) List(kind string) []Object {
	k := KindByName(kind)
	if k == nil {
		return nil
	}
	return d.objs[k.Name]
}

func (d *Doc) find(k *Kind, name string) int {
	for i, o := range d.objs[k.Name] {
		if o["name"] == name {
			return i
		}
	}
	return -1
}

// Has reports whether the file defines an object of kind called name.
func (d *Doc) Has(kind, name string) bool {
	k := KindByName(kind)
	return k != nil && d.find(k, name) >= 0
}

// Get returns the object of kind called name.
func (d *Doc) Get(kind, name string) (Object, bool) {
	k := KindByName(kind)
	if k == nil {
		return nil, false
	}
	if i := d.find(k, name); i >= 0 {
		return d.objs[k.Name][i], true
	}
	return nil, false
}

// Put adds obj, or replaces the object called original ("" adds). obj must
// have a name; it is cleaned and checked against the kind's config type.
func (d *Doc) Put(kind, original string, obj Object) error {
	k := KindByName(kind)
	if k == nil {
		return fmt.Errorf("unknown kind %q", kind)
	}
	obj, err := Prepare(k, obj)
	if err != nil {
		return err
	}
	name := obj["name"].(string)
	if original == "" {
		if d.find(k, name) >= 0 {
			return fmt.Errorf("a %s called %q is already in IANN's file: change that one", k.Label, name)
		}
		d.objs[k.Name] = append(d.objs[k.Name], obj)
		return nil
	}
	i := d.find(k, original)
	if i < 0 {
		return fmt.Errorf("%s %q: %w in IANN's file", k.Label, original, ErrNotFound)
	}
	if name != original && d.find(k, name) >= 0 {
		return fmt.Errorf("a %s called %q is already in IANN's file", k.Label, name)
	}
	d.objs[k.Name][i] = obj
	return nil
}

// Upsert sets the object called name, adding it if needed. It reports
// whether anything changed and whether the object is new.
func (d *Doc) Upsert(kind, name string, obj Object) (changed, created bool, err error) {
	k := KindByName(kind)
	if k == nil {
		return false, false, fmt.Errorf("unknown kind %q", kind)
	}
	if n, ok := obj["name"]; ok && n != name {
		return false, false, fmt.Errorf("the object's name %v does not match %q in the URL", n, name)
	}
	cp := Object{}
	for f, v := range obj {
		cp[f] = v
	}
	cp["name"] = name
	cp, err = Prepare(k, cp)
	if err != nil {
		return false, false, err
	}
	if i := d.find(k, name); i >= 0 {
		if Equal(d.objs[k.Name][i], cp) {
			return false, false, nil
		}
		d.objs[k.Name][i] = cp
		return true, false, nil
	}
	d.objs[k.Name] = append(d.objs[k.Name], cp)
	return true, true, nil
}

// Remove deletes the object of kind called name.
func (d *Doc) Remove(kind, name string) error {
	k := KindByName(kind)
	if k == nil {
		return fmt.Errorf("unknown kind %q", kind)
	}
	i := d.find(k, name)
	if i < 0 {
		return fmt.Errorf("%s %q: %w in IANN's file", k.Label, name, ErrNotFound)
	}
	d.objs[k.Name] = slices.Delete(d.objs[k.Name], i, i+1)
	return nil
}

// refFields says which list fields of which kinds name a host group or a
// service group, to follow a rename (or a delete) within the file.
var refFields = map[string][][2]string{
	"host_groups":    {{"services", "host_groups"}, {"hosts", "groups"}, {"subscriptions", "host_groups"}, {"downtimes", "host_groups"}},
	"service_groups": {{"services", "groups"}, {"subscriptions", "service_groups"}, {"kubernetes", "groups"}, {"downtimes", "service_groups"}},
}

// RenameRefs replaces references to a group within the file; new "" drops them.
func (d *Doc) RenameRefs(kind, old, new string) {
	k := KindByName(kind)
	if k == nil {
		return
	}
	for _, rf := range refFields[k.Name] {
		for _, o := range d.objs[rf[0]] {
			l, ok := o[rf[1]].([]any)
			if !ok {
				continue
			}
			var out []any
			for _, v := range l {
				if v == old {
					if new == "" {
						continue
					}
					v = new
				}
				out = append(out, v)
			}
			if len(out) == 0 {
				delete(o, rf[1])
			} else {
				o[rf[1]] = out
			}
		}
	}
}

// UIView is the document as the web UI's forms read it.
func (d *Doc) UIView() map[string][]Object {
	out := map[string][]Object{}
	for _, kn := range uiKinds {
		out[kn] = append([]Object{}, d.objs[kn]...)
	}
	return out
}

// Names returns the sorted names of the objects of the UI's kinds.
func (d *Doc) Names() map[string][]string {
	out := map[string][]string{}
	for ui, kn := range uiKinds {
		out[ui] = []string{}
		for _, o := range d.objs[kn] {
			out[ui] = append(out[ui], fmt.Sprint(o["name"]))
		}
		sort.Strings(out[ui])
	}
	return out
}

// ── sections

// Section returns a settings section (nil if not set here).
func (d *Doc) Section(name string) Object { return d.sections[name] }

// SetSection replaces a settings section; it reports whether it changed.
func (d *Doc) SetSection(name string, obj Object) (bool, error) {
	s := SectionByName(name)
	if s == nil {
		return false, fmt.Errorf("unknown section %q", name)
	}
	obj, _ = Clean(obj).(map[string]any) // nil when empty: clears the section
	if obj == nil {
		obj = Object{}
	}
	for _, f := range s.Fixed {
		if _, ok := obj[f]; ok {
			return false, fmt.Errorf("server.%s is read when IANN starts: set it in your own configuration file", f)
		}
	}
	if err := Validate(s.Type, s.Label, obj); err != nil {
		return false, err
	}
	if len(obj) == 0 {
		_, had := d.sections[name]
		delete(d.sections, name)
		return had, nil
	}
	if Equal(d.sections[name], obj) {
		return false, nil
	}
	d.sections[name] = obj
	return true, nil
}

// ── checking

// Prepare cleans obj and checks it against the kind's config type.
func Prepare(k *Kind, obj Object) (Object, error) {
	c, _ := Clean(obj).(map[string]any)
	if c == nil {
		c = Object{}
	}
	name, _ := c["name"].(string)
	name = strings.TrimSpace(name)
	if !nameRe.MatchString(name) {
		return nil, fmt.Errorf("invalid %s name %q: use letters, digits, '.', '-', '_', '@', ':'", k.Label, name)
	}
	c["name"] = name
	check := c
	if k.Keyed { // the name is the key, not a field
		check = Object{}
		for f, v := range c {
			if f != "name" {
				check[f] = v
			}
		}
	}
	if err := Validate(k.Type, k.Label+" "+name, check); err != nil {
		return nil, err
	}
	return c, nil
}

var unknownFieldRe = regexp.MustCompile(`field (\S+) not found in type (\S+)`)

// Validate decodes obj strictly into a value of type t, so unknown fields
// and wrong types are refused with the field's name.
func Validate(t reflect.Type, what string, obj Object) error {
	b, err := yaml.Marshal(obj)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	v := reflect.New(t).Interface()
	if err := dec.Decode(v); err != nil && err.Error() != "EOF" {
		msg := err.Error()
		if m := unknownFieldRe.FindStringSubmatch(msg); m != nil {
			var names []string
			ft := t
			if strings.TrimPrefix(m[2], "config.") != t.Name() {
				ft = nestedType(t, m[2])
			}
			if ft != nil {
				for _, f := range yamlFields(ft) {
					names = append(names, f.Name)
				}
			}
			return fmt.Errorf("%s: unknown field %q (fields: %s)", what, m[1], strings.Join(names, ", "))
		}
		msg = strings.TrimPrefix(msg, "yaml: unmarshal errors:\n")
		msg = regexp.MustCompile(`line \d+: `).ReplaceAllString(strings.TrimSpace(msg), "")
		msg = strings.ReplaceAll(msg, "cannot unmarshal !!", "expected another type, not ")
		return fmt.Errorf("%s: %s", what, msg)
	}
	return nil
}

// nestedType finds the struct type called name ("config.HostSSH") inside t.
func nestedType(t reflect.Type, name string) reflect.Type {
	seen := map[reflect.Type]bool{}
	var walk func(t reflect.Type) reflect.Type
	walk = func(t reflect.Type) reflect.Type {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || seen[t] {
			return nil
		}
		seen[t] = true
		if t.String() == name {
			return t
		}
		for _, f := range yamlFields(t) {
			if r := walk(f.goType); r != nil {
				return r
			}
		}
		return nil
	}
	return walk(t)
}

// Clean drops unset values (nil, "", empty lists and maps), and turns
// whole-number floats (from JSON) into integers. false and 0 are kept:
// they can be meaningful (use_agent: false).
func Clean(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			if c := Clean(e); c != nil {
				out[k] = c
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		var out []any
		for _, e := range x {
			if c := Clean(e); c != nil {
				out = append(out, c)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []string:
		var out []any
		for _, e := range x {
			out = append(out, e)
		}
		return Clean(out)
	case map[string]string:
		out := map[string]any{}
		for k, e := range x {
			out[k] = e
		}
		return Clean(out)
	case string:
		if x == "" {
			return nil
		}
		return x
	case float64:
		if x == float64(int64(x)) {
			return int64(x)
		}
		return x
	case int:
		return int64(x)
	}
	return v
}

// Equal compares two objects as they would be written.
func Equal(a, b Object) bool {
	if a == nil || b == nil {
		return len(a) == len(b)
	}
	return bytes.Equal(canon(a), canon(b))
}

func canon(o Object) []byte {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	_ = enc.Encode(orderedNode(Clean(o), nil))
	return buf.Bytes()
}

// YAML renders one object as it appears in the file (nil: empty).
func YAML(o Object, t reflect.Type) string {
	if len(o) == 0 {
		return ""
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	_ = enc.Encode(orderedNode(o, t))
	return buf.String()
}

// FromConfig turns a config value (a host from the user's files…) into an
// object, without its unset fields.
func FromConfig(v any) Object {
	b, err := yaml.Marshal(v)
	if err != nil {
		return nil
	}
	var o map[string]any
	if err := yaml.Unmarshal(b, &o); err != nil {
		return nil
	}
	c, _ := dropZero(o).(map[string]any)
	return c
}

// dropZero is Clean that also drops false and 0: for showing a decoded
// config value, where they are the type's zero rather than a choice.
func dropZero(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			if c := dropZero(e); c != nil {
				out[k] = c
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		var out []any
		for _, e := range x {
			if c := dropZero(e); c != nil {
				out = append(out, c)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case bool:
		if !x {
			return nil
		}
	case int:
		if x == 0 {
			return nil
		}
	case string:
		if x == "" || x == "0s" {
			return nil
		}
	}
	return v
}
