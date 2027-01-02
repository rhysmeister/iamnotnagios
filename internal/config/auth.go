package config

import (
	"net"
	"net/url"
	"os"
	"slices"
	"strings"
)

// Auth configures how people sign in. Local accounts (users.json, managed
// on the Users page) always work; oidc adds single sign-on with an
// external identity provider.
type Auth struct {
	OIDC *OIDC `yaml:"oidc"`
	// PasswordReset lets people with a local account and an email address
	// reset a forgotten password by email. Default true; it works only
	// with notifications.smtp and server.base_url set.
	PasswordReset *bool  `yaml:"password_reset"`
	Src           Source `yaml:"-"`
}

// PasswordResetOn reports whether "Forgot password?" works: on (the
// default), with email to send the link and base_url to build it.
func (c *Config) PasswordResetOn() bool {
	if c.Auth.PasswordReset != nil && !*c.Auth.PasswordReset {
		return false
	}
	return c.Notifications.SMTP.Host != "" && c.Server.BaseURL != ""
}

// OIDC is an OpenID Connect identity provider (Keycloak, Entra ID, Okta,
// Google, Authentik, Dex, GitLab…). People who sign in with it get an IANN
// account on first sign-in, with a role from their groups.
type OIDC struct {
	Issuer          string              `yaml:"issuer"`
	ClientID        string              `yaml:"client_id"`
	ClientSecret    string              `yaml:"client_secret"`
	ClientSecretEnv string              `yaml:"client_secret_env"`
	RedirectURL     string              `yaml:"redirect_url"` // default: server.base_url + /api/oidc/callback
	Scopes          []string            `yaml:"scopes"`       // default: openid profile email
	Label           string              `yaml:"label"`        // sign-in button text
	UsernameClaim   string              `yaml:"username_claim"`
	GroupsClaim     string              `yaml:"groups_claim"` // a dotted path such as realm_access.roles works
	Roles           map[string][]string `yaml:"roles"`        // admin/operator/viewer → groups
	DefaultRole     string              `yaml:"default_role"` // for someone in none of them; empty refuses them
	Src             Source              `yaml:"-"`
	Secret          string              `yaml:"-"` // resolved client secret
	SyncRole        bool                `yaml:"-"` // roles is set: the role follows the groups at every sign-in
	CallbackPath    string              `yaml:"-"`
	DefaultRedirect string              `yaml:"-"` // from server.base_url, when redirect_url is not set
}

// OIDCCallbackPath is where the identity provider sends people back.
const OIDCCallbackPath = "/api/oidc/callback"

// OIDCRoles are the roles an OIDC user can get, lowest first.
var OIDCRoles = []string{"viewer", "operator", "admin"}

// RoleFor returns the role for someone in groups: the highest role whose
// groups include one of theirs, or default_role. Empty means no access.
func (o *OIDC) RoleFor(groups []string) string {
	for i := len(OIDCRoles) - 1; i >= 0; i-- {
		for _, g := range o.Roles[OIDCRoles[i]] {
			if g == "*" || slices.Contains(groups, g) {
				return OIDCRoles[i]
			}
		}
	}
	return o.DefaultRole
}

func (r *resolver) auth() {
	if p := r.cfg.Auth.PasswordReset; p != nil && *p {
		switch {
		case r.cfg.Notifications.SMTP.Host == "":
			r.warnf(r.cfg.Auth.Src, "auth", "configure notifications.smtp: the reset link is sent by email", "password_reset is on but no SMTP server is configured: nobody can reset a password")
		case r.cfg.Server.BaseURL == "":
			r.warnf(r.cfg.Auth.Src, "auth", "set server.base_url to the address people open IANN at: the reset link is built from it, never from the request", "password_reset is on but server.base_url is not set: nobody can reset a password")
		}
	}
	o := r.cfg.Auth.OIDC
	if o == nil {
		return
	}
	obj := "auth.oidc"
	src := o.Src
	o.Issuer = strings.TrimSpace(o.Issuer)
	if o.Issuer == "" {
		r.errf(src, obj, "the URL of your identity provider, e.g. https://sso.example.com/realms/ops (IANN reads ISSUER/.well-known/openid-configuration)", "oidc needs an issuer")
	} else if u, err := url.Parse(o.Issuer); err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && loopbackHost(u.Hostname()))) {
		r.errf(src, obj, "use https:// (http:// only for localhost while testing)", "issuer %q is not an https URL", o.Issuer)
	}
	if strings.TrimSpace(o.ClientID) == "" {
		r.errf(src, obj, "register IANN as a client (application) with your identity provider and copy its client ID", "oidc needs a client_id")
	}
	switch {
	case o.ClientSecret != "" && o.ClientSecretEnv != "":
		r.errf(src, obj, "keep the secret out of the file: client_secret_env: IANN_OIDC_SECRET", "set client_secret or client_secret_env, not both")
	case o.ClientSecretEnv != "":
		o.Secret = os.Getenv(o.ClientSecretEnv)
		if o.Secret == "" {
			r.warnf(src, obj, "export "+o.ClientSecretEnv+" for the IANN server; without it the identity provider will refuse IANN, unless the client is public (PKCE only)", "environment variable %s is not set", o.ClientSecretEnv)
		}
	default:
		o.Secret = o.ClientSecret
	}
	if !slices.Contains(o.Scopes, "openid") {
		o.Scopes = append([]string{"openid"}, o.Scopes...)
	}
	if len(o.Scopes) == 1 {
		o.Scopes = append(o.Scopes, "profile", "email")
	}
	if o.Label == "" {
		o.Label = "Sign in with SSO"
	}
	if o.UsernameClaim == "" {
		o.UsernameClaim = "preferred_username"
	}
	if o.GroupsClaim == "" {
		o.GroupsClaim = "groups"
	}
	o.CallbackPath = OIDCCallbackPath
	if o.RedirectURL != "" {
		if u, err := url.Parse(o.RedirectURL); err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			r.errf(src, obj, "the full URL, e.g. https://iann.example.com"+OIDCCallbackPath, "redirect_url %q is not an absolute URL", o.RedirectURL)
		} else {
			o.CallbackPath = u.Path
		}
	} else if b := strings.TrimRight(r.cfg.Server.BaseURL, "/"); b != "" {
		o.DefaultRedirect = b + OIDCCallbackPath
	} else {
		r.warnf(src, obj, "set server.base_url (or auth.oidc.redirect_url) so the callback URL doesn't depend on the address people use to reach IANN", "no redirect_url: IANN will use the address in the browser + %s", OIDCCallbackPath)
	}
	if o.CallbackPath != OIDCCallbackPath {
		r.errf(src, obj, "keep the path "+OIDCCallbackPath+"; only the scheme and host can change (e.g. behind a proxy)", "redirect_url must end in %s", OIDCCallbackPath)
	}
	for role, groups := range o.Roles {
		if !slices.Contains(OIDCRoles, role) {
			r.errf(src, obj, "use admin, operator or viewer", "unknown role %q in roles", role)
		}
		if len(groups) == 0 {
			r.warnf(src, obj, "list the identity provider groups that get this role", "role %q has no groups", role)
		}
	}
	o.SyncRole = len(o.Roles) > 0
	if o.DefaultRole != "" && !slices.Contains(OIDCRoles, o.DefaultRole) {
		r.errf(src, obj, "use admin, operator or viewer, or leave it out to refuse people in none of the groups", "unknown default_role %q", o.DefaultRole)
	}
	if len(o.Roles) == 0 && o.DefaultRole == "" {
		r.warnf(src, obj, "map groups to roles (roles: { admin: [iann-admins] }) or set default_role: viewer", "nobody can sign in with SSO: no roles and no default_role")
	}
}

func loopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
