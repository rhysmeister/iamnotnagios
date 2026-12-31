package objects

// The iann.iann Ansible collection has one module per kind of object
// (ansible/ansible_collections/iann/iann/plugins/modules). They are
// generated from IANN's config types, with each option's description taken
// from the configuration reference in docs.js, so they cannot drift from
// what IANN accepts. This test fails when a module is out of date or a
// field has no description; regenerate with:
//
//	IANN_UPDATE_ANSIBLE=1 go test ./internal/objects -run Ansible

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/iann/iann/internal/config"
	"gopkg.in/yaml.v3"
)

const collectionDir = "../../ansible/ansible_collections/iann/iann"

// modules: kind → module name, short description and an example.
var ansibleModules = map[string]struct{ module, short, example string }{
	"environments": {"environment", "Manage IANN environments", `
- name: Production environment
  iann.iann.environment:
    name: prod
    description: Production
    color: "#d9534f"`},
	"commands": {"command", "Manage IANN commands (plugins and scripts)", `
- name: A Nagios plugin as a command
  iann.iann.command:
    name: check-ntp
    line: /usr/lib/nagios/plugins/check_ntp_time -H $HOSTADDRESS$ -w 0.5 -c 1
    run_on: local`},
	"checks": {"check", "Manage IANN named checks", `
- name: Stricter disk thresholds for every linux host
  iann.iann.check:
    name: linux-disk
    command: disk
    args:
      path: all
      warn: 85
      crit: 95`},
	"profiles": {"profile", "Manage IANN host profiles", `
- name: Web server profile
  iann.iann.profile:
    name: web
    include: [linux]
    services:
      - name: nginx
        command: procs
        args: { name: nginx }`},
	"hosts": {"host", "Manage IANN hosts", `
- name: Monitor a Linux host over SSH
  iann.iann.host:
    name: web01
    address: 10.0.0.11
    environment: prod
    groups: [web]
    profiles: [linux]
    ssh:
      user: iann

- name: Remove a host
  iann.iann.host:
    name: web99
    state: absent`},
	"host_groups": {"host_group", "Manage IANN host groups", `
- name: Web servers, now and later
  iann.iann.host_group:
    name: web
    description: Web servers
    members: ["web*"]
    profiles: [linux]`},
	"services": {"service", "Manage IANN services", `
- name: HTTPS on every web server
  iann.iann.service:
    name: https
    host_groups: [web]
    command: http
    args:
      url: https://$HOSTADDRESS$/
      expect_status: 200-399
    interval: 30s
    groups: [frontend]`},
	"service_groups": {"service_group", "Manage IANN service groups", `
- name: Everything the website needs
  iann.iann.service_group:
    name: frontend
    members: ["web*/https", "db*/postgres"]`},
	"kubernetes": {"kubernetes_cluster", "Manage IANN Kubernetes clusters", `
- name: Production cluster from a kubeconfig context
  iann.iann.kubernetes_cluster:
    name: prod
    kubeconfig: /etc/iann/kubeconfig
    context: prod-admin
    environment: prod`},
	"downtimes": {"downtime", "Manage IANN downtimes (maintenance windows)", `
- name: Silence the web servers while this playbook patches them
  iann.iann.downtime:
    name: patch-web
    hosts: ["web*"]
    start: "{{ now(utc=true).strftime('%Y-%m-%dT%H:%M:%SZ') }}"
    end: "{{ '%Y-%m-%dT%H:%M:%SZ' | strftime(now().timestamp() + 7200, utc=true) }}"
    comment: Patching with Ansible

- name: Every Tuesday night, in London time
  iann.iann.downtime:
    name: patch-tuesday
    host_groups: [linux]
    schedule: "tue 22:00-02:00"
    timezone: Europe/London`},
	"time_periods": {"time_period", "Manage IANN time periods (business hours, holidays)", `
- name: Office hours in London, without bank holidays
  iann.iann.time_period:
    name: business-hours
    schedule: "mon-fri 08:00-18:00"
    timezone: Europe/London
    exclude: [uk-bank-holidays]

- name: Bank holidays
  iann.iann.time_period:
    name: uk-bank-holidays
    dates: ["2026-12-25", "2026-12-26", "2027-01-01"]`},
	"webhooks": {"webhook", "Manage IANN webhooks (Slack, Teams, PagerDuty...)", `
- name: Slack channel, URL from the IANN server's environment
  iann.iann.webhook:
    name: ops-slack
    type: slack
    url_env: IANN_SLACK_OPS`},
	"subscriptions": {"subscription", "Manage IANN alert subscriptions", `
- name: Page on-call for production
  iann.iann.subscription:
    name: oncall
    environments: [prod]
    states: [CRITICAL, RECOVERY]
    webhooks: [ops-slack]
    to: [oncall@example.com]`},
}

// referenceHeadings says which reference tables in docs.js describe a kind
// (or a nested object type).
var referenceHeadings = map[string][]string{
	"environments":   {"environments[]"},
	"commands":       {"commands.NAME / checks.NAME"},
	"checks":         {"commands.NAME / checks.NAME"},
	"profiles":       {"profiles.NAME"},
	"hosts":          {"hosts[]"},
	"host_groups":    {"host_groups[] / service_groups[]"},
	"services":       {"services[]"},
	"service_groups": {"host_groups[] / service_groups[]"},
	"kubernetes":     {"kubernetes[]"},
	"downtimes":      {"downtimes[]"},
	"time_periods":   {"time_periods[]"},
	"webhooks":       {"notifications.webhooks[]"},
	"subscriptions":  {"notifications.subscriptions[]"},
	reflect.TypeFor[config.HostSSH]().String():        {"hosts[].ssh", "ssh"},
	reflect.TypeFor[config.HostDocker]().String():     {"hosts[].docker", "docker"},
	reflect.TypeFor[config.HostKubectl]().String():    {"hosts[].kubectl", "kubectl"},
	reflect.TypeFor[config.HostWinRM]().String():      {"hosts[].winrm", "winrm"},
	reflect.TypeFor[config.KubeThresholds]().String(): {"kubernetes[].thresholds"},
	reflect.TypeFor[config.Escalation]().String():     {"notifications.subscriptions[].escalate[]"},
}

type refRow struct{ def, desc string }

// referenceTables reads the ${ref([...])} tables of docs.js.
func referenceTables(t *testing.T) map[string]map[string]refRow {
	t.Helper()
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	out := map[string]map[string]refRow{}
	re := regexp.MustCompile(`<h3>([^<]+)</h3>\$\{ref\(\[`)
	for _, m := range re.FindAllStringSubmatchIndex(src, -1) {
		heading := src[m[2]:m[3]]
		rows := parseRefRows(src[m[1]:])
		tbl := map[string]refRow{}
		for _, r := range rows {
			if len(r) < 4 {
				continue
			}
			// One row can name several fields: "a / b", "a | b", "a, b".
			names := strings.NewReplacer(" / ", ",", " | ", ",").Replace(r[0])
			defs := strings.Split(r[2], ", ")
			fields := strings.Split(names, ",")
			for i, f := range fields {
				def := r[2]
				if len(defs) == len(fields) && len(fields) > 1 {
					def = defs[i] // "1m, 2" for "interval, max_attempts"
				}
				tbl[strings.TrimSpace(f)] = refRow{def: def, desc: r[3]}
			}
		}
		out[heading] = tbl
	}
	return out
}

// parseRefRows reads [['a', 'b', ...], [...]] up to the closing bracket.
func parseRefRows(s string) [][]string {
	var rows [][]string
	var row []string
	depth := 1
	for i := 0; i < len(s) && depth > 0; i++ {
		switch c := s[i]; c {
		case '\'':
			var b strings.Builder
			for i++; i < len(s) && s[i] != '\''; i++ {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				b.WriteByte(s[i])
			}
			if depth == 2 {
				row = append(row, b.String())
			}
		case '[':
			depth++
			if depth == 2 {
				row = nil
			}
		case ']':
			if depth == 2 {
				rows = append(rows, row)
			}
			depth--
		}
	}
	return rows
}

var (
	codeRe = regexp.MustCompile(`<code>(.*?)</code>`)
	tagRe  = regexp.MustCompile(`<[^>]+>`)
)

// ansibleText turns docs.js HTML into Ansible markup.
func ansibleText(s string) string {
	s = codeRe.ReplaceAllString(s, "C($1)")
	s = tagRe.ReplaceAllString(s, "")
	r := strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "’", "'", "…", "...", "→", "->", "·", "-", "–", "-")
	return strings.TrimSpace(r.Replace(s))
}

type optGen struct {
	tables  map[string]map[string]refRow
	missing []string
}

func (g *optGen) describe(headings []string, where, field string) (string, string) {
	for _, h := range headings {
		if r, ok := g.tables[h][field]; ok {
			d := ansibleText(r.desc)
			if d == "" {
				d = "IANN's C(" + field + ")."
			}
			return d, ansibleText(r.def)
		}
	}
	g.missing = append(g.missing, where+"."+field)
	return "", ""
}

// option renders one option's documentation and argument spec.
func (g *optGen) option(headings []string, where string, f Field, indent string) (doc, spec string) {
	desc, def := g.describe(headings, where, f.Name)
	var d strings.Builder
	fmt.Fprintf(&d, "%s%s:\n%s  description:\n%s    - %s\n", indent, f.Name, indent, indent, yamlQuote(desc, indent+"      "))
	if def != "" {
		fmt.Fprintf(&d, "%s    - %s\n", indent, yamlQuote("IANN's default: "+def+".", indent+"      "))
	}
	if f.Type == "duration" {
		fmt.Fprintf(&d, "%s    - \"A duration such as V(30s), V(5m) or V(1h).\"\n", indent)
	}
	ansType, elems := "str", ""
	switch f.Type {
	case "int":
		ansType = "int"
	case "bool":
		ansType = "bool"
	case "list":
		ansType, elems = "list", "str"
	case "list of objects":
		ansType, elems = "list", "dict"
	case "map":
		ansType = "dict"
	case "object":
		ansType = "dict"
	case "args":
		ansType = "raw"
		fmt.Fprintf(&d, "%s    - \"A mapping (C(port: 443)), a list, or a single string, as in IANN's YAML.\"\n", indent)
	}
	fmt.Fprintf(&d, "%s  type: %s\n", indent, ansType)
	sp := fmt.Sprintf("type=%q", ansType)
	if elems != "" {
		fmt.Fprintf(&d, "%s  elements: %s\n", indent, elems)
		sp += fmt.Sprintf(", elements=%q", elems)
	}
	secret := false
	for _, k := range strings.Split(where, ".")[:1] {
		for _, s := range secretFieldsForAnsible[k] {
			secret = secret || s == f.Name
		}
	}
	// *_env options name an environment variable on the IANN server, not a
	// secret, but they look like one to ansible-test: keep them out of logs.
	if secret || strings.HasSuffix(f.Name, "password_env") || strings.HasSuffix(f.Name, "token_env") {
		sp += ", no_log=True"
	}
	if f.Type == "object" && len(f.Fields) > 0 {
		sub := referenceHeadings[f.goTypeName()]
		fmt.Fprintf(&d, "%s  suboptions:\n", indent)
		var subSpecs []string
		for _, sf := range f.Fields {
			sd, ss := g.option(sub, where+"."+f.Name, sf, indent+"    ")
			d.WriteString(sd)
			subSpecs = append(subSpecs, fmt.Sprintf("%s=dict(%s),", sf.Name, ss))
		}
		// One option per line, indented under this one (pep8: lines <= 160).
		outer := strings.Repeat(" ", len(indent)+2)
		inner := outer + "    "
		sp += ", options=dict(\n" + inner + strings.Join(subSpecs, "\n"+inner) + "\n" + outer + ")"
	}
	return d.String(), sp
}

// yamlQuote double-quotes s for YAML, folded onto lines of about 100
// characters (a line break in a double-quoted scalar reads as a space).
func yamlQuote(s, cont string) string {
	q := strconv.Quote(s)
	var b strings.Builder
	for len(q) > 100 {
		i := strings.LastIndex(q[:100], " ")
		if i <= 0 {
			break
		}
		b.WriteString(q[:i] + "\n" + cont)
		q = q[i+1:]
	}
	b.WriteString(q)
	return b.String()
}

// secrets the modules mark no_log (the API never returns them).
var secretFieldsForAnsible = map[string][]string{"webhooks": {"url", "headers"}}

func (f Field) goTypeName() string {
	t := f.goType
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	return t.String()
}

func generateModule(g *optGen, k *Kind) string {
	m := ansibleModules[k.Name]
	var docs, specs []string
	for _, f := range Schema(k.Type) {
		if f.Name == "name" {
			continue
		}
		d, s := g.option(referenceHeadings[k.Name], k.Name, f, "  ")
		docs = append(docs, d)
		specs = append(specs, fmt.Sprintf("    %s=dict(%s),", f.Name, s))
	}
	keyNote := ""
	if k.Keyed {
		keyNote = fmt.Sprintf("\n  - In IANN's YAML this is the C(%s.NAME) entry.", strings.Join(k.Path, "."))
	}
	return fmt.Sprintf(`#!/usr/bin/python
# -*- coding: utf-8 -*-
# Copyright: IANN contributors
# GNU General Public License v3.0+ (see LICENSE or https://www.gnu.org/licenses/gpl-3.0.txt)
#
# GENERATED from IANN's configuration types and its documentation by
# internal/objects/ansible_test.go. Do not edit: run
#   IANN_UPDATE_ANSIBLE=1 go test ./internal/objects -run Ansible

from __future__ import absolute_import, division, print_function

__metaclass__ = type

DOCUMENTATION = r"""
module: %[1]s
short_description: %[2]s
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN %[3]s O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the %[3]s, so IANN's defaults apply; the task describes the whole %[3]s.%[6]s
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The %[3]s's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the %[3]s; V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
%[4]s"""

EXAMPLES = r"""%[5]s
"""

RETURN = r"""
object:
  description: The %[3]s as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the %[3]s was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
%[7]s
)


def main():
    run_object_module(%[8]q, FIELDS)


if __name__ == "__main__":
    main()
`, m.module, m.short, k.Label, strings.Join(docs, ""), m.example, keyNote, strings.Join(specs, "\n"), k.Name)
}

func TestAnsibleModules(t *testing.T) {
	g := &optGen{tables: referenceTables(t)}
	update := os.Getenv("IANN_UPDATE_ANSIBLE") == "1"
	dir := filepath.Join(collectionDir, "plugins", "modules")
	var stale []string
	for _, k := range Kinds {
		m, ok := ansibleModules[k.Name]
		if !ok {
			t.Errorf("kind %s has no Ansible module: add it to ansibleModules", k.Name)
			continue
		}
		want := generateModule(g, k)
		path := filepath.Join(dir, m.module+".py")
		if update {
			if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if got, _ := os.ReadFile(path); string(got) != want {
			stale = append(stale, path)
		}
	}
	if len(g.missing) > 0 {
		sort.Strings(g.missing)
		t.Errorf("fields without a description in the configuration reference (docs.js): %s", strings.Join(g.missing, ", "))
	}
	if len(stale) > 0 {
		t.Errorf("out of date (run IANN_UPDATE_ANSIBLE=1 go test ./internal/objects -run Ansible): %s", strings.Join(stale, ", "))
	}
	// The hand-written modules list the kinds and sections too.
	var kinds, secs []string
	for _, k := range Kinds {
		kinds = append(kinds, k.Name)
	}
	for _, s := range Sections {
		secs = append(secs, s.Name)
	}
	for _, f := range []string{"config_object.py", "config_info.py", "settings.py"} {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		if f != "settings.py" && !hasChoices(string(b), kinds) {
			t.Errorf("%s: kind choices must be [%s]", f, strings.Join(kinds, ", "))
		}
		if f != "config_object.py" && !hasChoices(string(b), secs) {
			t.Errorf("%s: section choices must be [%s]", f, strings.Join(secs, ", "))
		}
	}
}

// The Ansible and curl examples in the docs' API section must use modules
// and options that exist, with values IANN accepts.
func TestDocsAPIExamples(t *testing.T) {
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	block := func(start string) string {
		i := strings.Index(src, "${code(`\n"+start)
		if i < 0 {
			t.Fatalf("example starting %q not found in docs.js", start)
		}
		rest := src[i+len("${code(`\n"):]
		return strings.ReplaceAll(rest[:strings.Index(rest, "`)}")], `\\`, `\`)
	}
	conn := []string{"iann_url", "iann_token", "validate_certs", "iann_timeout"}
	options := map[string][]string{
		"settings":      {"section", "settings", "state"},
		"config_object": {"kind", "name", "definition", "state"},
		"config_info":   {"kind", "name", "section", "schema"},
		"user": {"name", "username", "full_name", "email", "role", "environments", "disabled",
			"password", "update_password", "must_change_password", "state"},
	}
	// The hand-written user module really has those options.
	um, err := os.ReadFile(filepath.Join(collectionDir, "plugins", "modules", "user.py"))
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range options["user"] {
		if o != "username" && !strings.Contains(string(um), "        "+o+"=dict(") {
			t.Errorf("user.py has no option %q", o)
		}
	}
	kindOf := map[string]*Kind{}
	for _, k := range Kinds {
		mod := ansibleModules[k.Name].module
		kindOf[mod] = k
		for _, f := range Schema(k.Type) {
			options[mod] = append(options[mod], f.Name)
		}
		options[mod] = append(options[mod], "state")
	}
	var plays []map[string]any
	if err := yaml.Unmarshal([]byte(block("- hosts: localhost")), &plays); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, p := range plays {
		if md, ok := p["module_defaults"].(map[string]any); ok {
			for _, v := range md {
				for opt := range v.(map[string]any) {
					if !slices.Contains(conn, opt) {
						t.Errorf("module_defaults: %q is not a connection option", opt)
					}
				}
			}
		}
		tasks, _ := p["tasks"].([]any)
		for _, tk := range tasks {
			for key, val := range tk.(map[string]any) {
				mod, ok := strings.CutPrefix(key, "iann.iann.")
				if !ok {
					continue
				}
				n++
				opts, known := options[mod]
				if !known {
					t.Errorf("no module iann.iann.%s", mod)
					continue
				}
				args := val.(map[string]any)
				for opt := range args {
					if !slices.Contains(opts, opt) && !slices.Contains(conn, opt) {
						t.Errorf("iann.iann.%s has no option %q", mod, opt)
					}
				}
				if k := kindOf[mod]; k != nil {
					obj := Object{}
					for f, v := range args {
						if f != "state" {
							obj[f] = v
						}
					}
					if n, _ := obj["name"].(string); strings.HasPrefix(n, "{{") {
						obj["name"] = "templated" // filled in by Ansible at run time
					}
					if _, err := Prepare(k, obj); err != nil {
						t.Errorf("iann.iann.%s: %v", mod, err)
					}
				}
				if mod == "user" {
					if r, _ := args["role"].(string); r != "" && !slices.Contains([]string{"admin", "operator", "viewer"}, r) {
						t.Errorf("iann.iann.user: role %q", r)
					}
					if pw, _ := args["password"].(string); pw != "" && !strings.HasPrefix(pw, "{{") {
						t.Errorf("iann.iann.user: the example's password must come from a variable (vault), not be written out")
					}
				}
				if mod == "settings" {
					d, _ := Parse(nil)
					if _, err := d.SetSection(args["section"].(string), args["settings"].(map[string]any)); err != nil {
						t.Errorf("iann.iann.settings: %v", err)
					}
				}
			}
		}
	}
	if n < 4 {
		t.Fatalf("only %d iann.iann tasks found in the example", n)
	}
	// The curl example's body is a valid host.
	curl := block("curl -X PUT")
	i := strings.Index(curl, "-d '")
	body := curl[i+4:]
	body = body[:strings.Index(body, "'")]
	var obj Object
	if err := json.Unmarshal([]byte(body), &obj); err != nil {
		t.Fatalf("curl body: %v", err)
	}
	obj["name"] = "web01"
	if _, err := Prepare(KindByName("hosts"), obj); err != nil {
		t.Errorf("curl example: %v", err)
	}
}

// hasChoices reports whether a module's documentation lists exactly these
// choices, inline ("choices: [a, b]") or as a YAML block list (needed once
// the line is too long for pep8).
func hasChoices(doc string, want []string) bool {
	if strings.Contains(doc, "choices: ["+strings.Join(want, ", ")+"]") {
		return true
	}
	lines := strings.Split(doc, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "choices:" {
			continue
		}
		var got []string
		for _, x := range lines[i+1:] {
			x = strings.TrimSpace(x)
			if !strings.HasPrefix(x, "- ") {
				break
			}
			got = append(got, strings.TrimPrefix(x, "- "))
		}
		if slices.Equal(got, want) {
			return true
		}
	}
	return false
}
