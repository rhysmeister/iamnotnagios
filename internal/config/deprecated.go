package config

import "fmt"

// Deprecation is a configuration field that still works but will go. The
// policy (docs: Compatibility): a field is deprecated in a minor release,
// iann validate warns about it from then on, and it is removed only in the
// next major release.
type Deprecation struct {
	Field  string // as written in YAML, e.g. ssh.enable_for_all_hosts
	Since  string // the release that deprecated it
	Remove string // the release that removes it (a major)
	Use    string // what to write instead
}

// Deprecations lists every deprecated field. The docs' Compatibility
// section lists the same (a test checks).
var Deprecations = []Deprecation{
	{Field: "ssh.enable_for_all_hosts", Since: "1.0", Remove: "2.0", Use: "defaults: { connection: ssh }"},
	{Field: "server.tls_cert", Since: "1.0", Remove: "2.0", Use: "server.tls_cert_file"},
	{Field: "server.tls_key", Since: "1.0", Remove: "2.0", Use: "server.tls_key_file"},
	{Field: "notifications.smtp.username", Since: "1.0", Remove: "2.0", Use: "notifications.smtp.user"},
	{Field: "notifications.smtp.password", Since: "1.0", Remove: "2.0", Use: "notifications.smtp.password_env"},
	{Field: "notifications.smtp.insecure_skip_verify", Since: "1.0", Remove: "2.0", Use: "notifications.smtp.insecure"},
}

// renamed moves a deprecated field's value to its new name and warns. Both
// set to different values is an error; the new name wins.
func renamed[T comparable](r *resolver, field string, old, cur *T) {
	var zero T
	if *old == zero {
		return
	}
	r.deprecated(Source{}, field)
	switch {
	case *cur == zero:
		*cur = *old
	case *cur != *old:
		for _, d := range Deprecations {
			if d.Field == field {
				r.errf(Source{}, field, "remove "+field, "%s and %s are both set, to different values", field, d.Use)
			}
		}
	}
	*old = zero
}

// resolveRenamed applies the 1.0 field renames.
func (r *resolver) resolveRenamed() {
	s, m := &r.cfg.Server, &r.cfg.Notifications.SMTP
	renamed(r, "server.tls_cert", &s.TLSCert, &s.TLSCertFile)
	renamed(r, "server.tls_key", &s.TLSKey, &s.TLSKeyFile)
	renamed(r, "notifications.smtp.username", &m.Username, &m.User)
	renamed(r, "notifications.smtp.insecure_skip_verify", &m.InsecureSkipVerify, &m.Insecure)
	if m.Password != "" {
		// Still used (Password is kept), but a secret in the file is warned about.
		r.deprecated(Source{}, "notifications.smtp.password")
	}
}

// deprecated warns that field is in use. It panics for a field missing from
// Deprecations, so a new deprecation cannot skip the table.
func (r *resolver) deprecated(src Source, field string) {
	for _, d := range Deprecations {
		if d.Field == field {
			r.warnf(src, field, "use "+d.Use, "%s", fmt.Sprintf("%s is deprecated since %s and will be removed in %s", d.Field, d.Since, d.Remove))
			return
		}
	}
	panic("config: " + field + " is not in Deprecations")
}
