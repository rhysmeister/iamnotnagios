package web

// Single sign-on with OpenID Connect: the authorization code flow with
// PKCE, state and nonce, verifying the ID token's signature against the
// provider's published keys. Local accounts keep working beside it.

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	_ "crypto/sha512" // SHA-384 and SHA-512 for RS/PS/ES384 and 512
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/iann/iann/internal/audit"
	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
)

const (
	oidcStateCookie = "iann_oidc"
	oidcFlowTTL     = 10 * time.Minute
	oidcLeeway      = 2 * time.Minute
)

// oidcState is what the server needs to finish one sign-in.
type oidcState struct {
	nonce, verifier, redirect string
	expires                   time.Time
}

type oidcMeta struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
}

// oidcProvider caches one identity provider's metadata and signing keys.
type oidcProvider struct {
	issuer string
	mu     sync.Mutex
	meta   *oidcMeta
	metaAt time.Time
	keys   []oidcKey
	keysAt time.Time
}

type oidcKey struct {
	kid string
	key crypto.PublicKey
}

type oidcAuth struct {
	mu      sync.Mutex
	prov    *oidcProvider
	pending map[string]oidcState
	client  *http.Client
}

func (s *Server) oidc() *oidcAuth {
	s.oidcOnce.Do(func() {
		s.oidcState = &oidcAuth{pending: map[string]oidcState{}, client: s.OIDCClient}
		if s.oidcState.client == nil {
			s.oidcState.client = &http.Client{Timeout: 10 * time.Second}
		}
	})
	return s.oidcState
}

// oidcConfig returns the configured identity provider, or nil.
func (s *Server) oidcConfig() *config.OIDC {
	if m := s.Engine.Model(); m != nil {
		return m.Cfg.Auth.OIDC
	}
	return nil
}

func (a *oidcAuth) provider(issuer string) *oidcProvider {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.prov == nil || a.prov.issuer != issuer {
		a.prov = &oidcProvider{issuer: issuer}
	}
	return a.prov
}

// authMethods tells the sign-in page which ways to sign in exist. No login.
func (s *Server) authMethods(w http.ResponseWriter, r *http.Request) {
	_, reset := s.passwordResetOn()
	doc := map[string]any{"password": true, "password_reset": reset, "oidc": nil}
	if o := s.oidcConfig(); o != nil {
		doc["oidc"] = map[string]string{"label": o.Label}
	}
	writeJSON(w, doc)
}

// oidcLogin starts a sign-in: off to the identity provider.
func (s *Server) oidcLogin(w http.ResponseWriter, r *http.Request) {
	o := s.oidcConfig()
	if o == nil {
		s.oidcFail(w, r, "single sign-on is not configured")
		return
	}
	a := s.oidc()
	meta, err := a.provider(o.Issuer).discover(r.Context(), a.client)
	if err != nil {
		log.Printf("oidc: %v", err)
		s.oidcFail(w, r, "the identity provider can't be reached: "+err.Error())
		return
	}
	st := oidcState{nonce: randToken(), verifier: randToken(), redirect: s.oidcRedirect(o, r), expires: time.Now().Add(oidcFlowTTL)}
	state := randToken()
	a.mu.Lock()
	now := time.Now()
	for k, v := range a.pending {
		if now.After(v.expires) {
			delete(a.pending, k)
		}
	}
	if len(a.pending) > 10000 { // someone is hammering the endpoint
		a.pending = map[string]oidcState{}
	}
	a.pending[state] = st
	a.mu.Unlock()
	// Lax, not Strict: the browser must send it when the identity provider
	// sends it back. It binds the sign-in to this browser (no login CSRF).
	http.SetCookie(w, &http.Cookie{Name: oidcStateCookie, Value: state, Path: "/api/oidc/", HttpOnly: true, Secure: s.Secure,
		SameSite: http.SameSiteLaxMode, MaxAge: int(oidcFlowTTL.Seconds())})
	ch := sha256.Sum256([]byte(st.verifier))
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {o.ClientID},
		"redirect_uri":          {st.redirect},
		"scope":                 {strings.Join(o.Scopes, " ")},
		"state":                 {state},
		"nonce":                 {st.nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(ch[:])},
		"code_challenge_method": {"S256"},
	}
	sep := "?"
	if strings.Contains(meta.AuthorizationEndpoint, "?") {
		sep = "&"
	}
	http.Redirect(w, r, meta.AuthorizationEndpoint+sep+q.Encode(), http.StatusFound)
}

// oidcRedirect is the callback URL the identity provider sends people to.
func (s *Server) oidcRedirect(o *config.OIDC, r *http.Request) string {
	if o.RedirectURL != "" {
		return o.RedirectURL
	}
	if o.DefaultRedirect != "" {
		return o.DefaultRedirect
	}
	scheme := "http"
	if r.TLS != nil || s.Secure {
		scheme = "https"
	}
	return scheme + "://" + r.Host + config.OIDCCallbackPath
}

// oidcCallback finishes a sign-in.
func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	o := s.oidcConfig()
	if o == nil {
		s.oidcFail(w, r, "single sign-on is not configured")
		return
	}
	a := s.oidc()
	q := r.URL.Query()
	c, err := r.Cookie(oidcStateCookie)
	state := q.Get("state")
	http.SetCookie(w, &http.Cookie{Name: oidcStateCookie, Value: "", Path: "/api/oidc/", MaxAge: -1, HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteLaxMode})
	a.mu.Lock()
	st, ok := a.pending[state]
	delete(a.pending, state)
	a.mu.Unlock()
	if err != nil || state == "" || c.Value != state || !ok || time.Now().After(st.expires) {
		s.oidcFail(w, r, "the sign-in expired or was started in another browser: try again")
		return
	}
	if e := q.Get("error"); e != "" {
		msg := e
		if d := q.Get("error_description"); d != "" {
			msg += ": " + d
		}
		s.oidcFail(w, r, "the identity provider refused the sign-in ("+msg+")")
		return
	}
	ip := s.clientIP(r)
	ext, groups, err := s.oidcExchange(r.Context(), o, st, q.Get("code"))
	if err != nil {
		log.Printf("oidc: sign-in from %s failed: %v", ip, err)
		s.oidcFail(w, r, "single sign-on failed: "+err.Error())
		return
	}
	role := auth.Role(o.RoleFor(groups))
	u, created, err := s.Users.ExternalLogin(ext, role, o.SyncRole)
	if err != nil {
		log.Printf("oidc: refused %q (groups %v) from %s: %v", ext.Username, groups, ip, err)
		s.Engine.AddEvent(engine.Event{Type: "system", User: ext.Username, Message: "SSO sign-in refused: " + err.Error()})
		s.oidcFail(w, r, err.Error(), ext.Username)
		return
	}
	if created {
		s.Engine.AddEvent(engine.Event{Type: "system", User: u.Username, Message: fmt.Sprintf("account created by single sign-on (%s)", u.Role)})
	}
	tok := s.Users.NewSession(u.Username, ip)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", HttpOnly: true, Secure: s.Secure,
		SameSite: http.SameSiteStrictMode, MaxAge: int(s.Users.TTL.Seconds())})
	s.Engine.AddEvent(engine.Event{Type: "system", User: u.Username, Message: "logged in with SSO from " + ip})
	detail := ""
	if created {
		detail = "account created (" + string(u.Role) + ")"
	}
	s.audit(audit.Entry{User: u.Username, Auth: "oidc", IP: ip, Action: "login", Detail: detail, Status: http.StatusOK, OK: true})
	s.oidcFinish(w, "/")
}

// oidcFinish sends the browser on with a page of its own rather than a
// redirect: the hop then starts from IANN, so the SameSite=Strict session
// cookie is sent (it isn't on a redirect chain begun by another site).
func (s *Server) oidcFinish(w http.ResponseWriter, to string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	t := html.EscapeString(to)
	fmt.Fprintf(w, `<!DOCTYPE html><html><head><meta charset="utf-8"><meta http-equiv="refresh" content="0;url=%s"><title>Signing in…</title></head><body><p>Signing in… <a href="%s">Continue</a></p></body></html>`, t, t)
}

// oidcFail records a failed single sign-on and returns to the sign-in page,
// which shows msg.
func (s *Server) oidcFail(w http.ResponseWriter, r *http.Request, msg string, user ...string) {
	e := audit.Entry{Auth: "oidc", IP: s.clientIP(r), Action: "login", Detail: msg, Status: http.StatusUnauthorized}
	if len(user) > 0 {
		e.User = user[0]
	}
	s.audit(e)
	s.oidcFinish(w, "/?sso_error="+url.QueryEscape(msg))
}

// oidcExchange trades the code for tokens and returns the verified identity.
func (s *Server) oidcExchange(ctx context.Context, o *config.OIDC, st oidcState, code string) (auth.External, []string, error) {
	a := s.oidc()
	p := a.provider(o.Issuer)
	meta, err := p.discover(ctx, a.client)
	if err != nil {
		return auth.External{}, nil, err
	}
	if code == "" {
		return auth.External{}, nil, errors.New("no authorization code in the callback")
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {st.redirect}, "code_verifier": {st.verifier}}
	if o.Secret == "" {
		form.Set("client_id", o.ClientID) // public client: PKCE only
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, meta.TokenEndpoint, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if o.Secret != "" {
		req.SetBasicAuth(url.QueryEscape(o.ClientID), url.QueryEscape(o.Secret))
	}
	var tr struct {
		IDToken     string `json:"id_token"`
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	status, err := getJSON(a.client, req, &tr)
	if err != nil {
		return auth.External{}, nil, fmt.Errorf("token endpoint: %w", err)
	}
	if status != http.StatusOK || tr.IDToken == "" {
		msg := tr.Error
		if tr.Description != "" {
			msg += ": " + tr.Description
		}
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d without an id_token", status)
		}
		if tr.Error == "invalid_client" || tr.Error == "unauthorized_client" {
			msg += " (check client_id and the client secret)"
		}
		return auth.External{}, nil, fmt.Errorf("token endpoint refused the code: %s", msg)
	}
	claims, err := p.verify(ctx, a.client, tr.IDToken, meta.Issuer, o.ClientID, st.nonce)
	if err != nil {
		return auth.External{}, nil, fmt.Errorf("ID token: %w", err)
	}
	// Groups are often only in the userinfo response.
	if claimPath(claims, o.GroupsClaim) == nil && meta.UserinfoEndpoint != "" && tr.AccessToken != "" {
		if ui, err := p.userinfo(ctx, a.client, meta.UserinfoEndpoint, tr.AccessToken); err != nil {
			log.Printf("oidc: userinfo: %v", err)
		} else if ui["sub"] == claims["sub"] {
			for k, v := range ui {
				if _, have := claims[k]; !have {
					claims[k] = v
				}
			}
		}
	}
	ext := auth.External{Issuer: meta.Issuer, Subject: claimString(claims, "sub"), Username: claimString(claims, o.UsernameClaim),
		Name: claimString(claims, "name"), Email: claimString(claims, "email")}
	if v, ok := claims["email_verified"].(bool); ok && !v {
		ext.Email = ""
	}
	return ext, claimStrings(claimPath(claims, o.GroupsClaim)), nil
}

func getJSON(c *http.Client, req *http.Request, v any) (int, error) {
	resp, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return resp.StatusCode, fmt.Errorf("HTTP %d, not JSON", resp.StatusCode)
	}
	return resp.StatusCode, nil
}

// discover reads ISSUER/.well-known/openid-configuration, cached for an hour.
func (p *oidcProvider) discover(ctx context.Context, c *http.Client) (*oidcMeta, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.meta != nil && time.Since(p.metaAt) < time.Hour {
		return p.meta, nil
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(p.issuer, "/")+"/.well-known/openid-configuration", nil)
	var m oidcMeta
	status, err := getJSON(c, req, &m)
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("HTTP %d", status)
	}
	if err == nil && (m.AuthorizationEndpoint == "" || m.TokenEndpoint == "" || m.JWKSURI == "") {
		err = errors.New("the discovery document lacks authorization_endpoint, token_endpoint or jwks_uri")
	}
	if err == nil && strings.TrimRight(m.Issuer, "/") != strings.TrimRight(p.issuer, "/") {
		err = fmt.Errorf("the provider calls itself %q, not %q: set issuer to exactly that", m.Issuer, p.issuer)
	}
	if err != nil {
		if p.meta != nil {
			return p.meta, nil // keep working on the last good copy
		}
		return nil, fmt.Errorf("discovery at %s: %w", p.issuer, err)
	}
	p.meta, p.metaAt = &m, time.Now()
	return p.meta, nil
}

// signingKeys returns the provider's keys, fetching them when they are
// older than an hour or, at most once a minute, when kid is unknown
// (the provider rotated its keys).
func (p *oidcProvider) signingKeys(ctx context.Context, c *http.Client, jwksURI, kid string) ([]oidcKey, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	known := kid == "" && len(p.keys) > 0
	for _, k := range p.keys {
		known = known || k.kid == kid
	}
	age := time.Since(p.keysAt)
	if p.keys != nil && age < time.Hour && (known || age < time.Minute) {
		return p.keys, nil
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	var set struct {
		Keys []jwk `json:"keys"`
	}
	status, err := getJSON(c, req, &set)
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("HTTP %d", status)
	}
	if err != nil {
		if p.keys != nil {
			return p.keys, nil
		}
		return nil, fmt.Errorf("signing keys from %s: %w", jwksURI, err)
	}
	var keys []oidcKey
	for _, j := range set.Keys {
		if j.Use != "" && j.Use != "sig" {
			continue
		}
		if k, err := j.publicKey(); err == nil {
			keys = append(keys, oidcKey{kid: j.Kid, key: k})
		}
	}
	p.keys, p.keysAt = keys, time.Now()
	return keys, nil
}

func (p *oidcProvider) userinfo(ctx context.Context, c *http.Client, endpoint, access string) (map[string]any, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Accept", "application/json")
	var m map[string]any
	status, err := getJSON(c, req, &m)
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("HTTP %d", status)
	}
	return m, err
}

// verify checks an ID token's signature and claims and returns the claims.
func (p *oidcProvider) verify(ctx context.Context, c *http.Client, raw, issuer, clientID, nonce string) (map[string]any, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return nil, errors.New("not a signed JWT")
	}
	var hdr struct{ Alg, Kid string }
	if err := decodeSegment(parts[0], &hdr); err != nil {
		return nil, fmt.Errorf("header: %w", err)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("bad signature encoding")
	}
	p.mu.Lock()
	jwks := ""
	if p.meta != nil {
		jwks = p.meta.JWKSURI
	}
	p.mu.Unlock()
	keys, err := p.signingKeys(ctx, c, jwks, hdr.Kid)
	if err != nil {
		return nil, err
	}
	signed := []byte(parts[0] + "." + parts[1])
	ok := false
	for _, k := range keys {
		if hdr.Kid != "" && k.kid != "" && k.kid != hdr.Kid {
			continue
		}
		if verifySig(hdr.Alg, k.key, signed, sig) == nil {
			ok = true
			break
		}
	}
	if !ok {
		return nil, fmt.Errorf("signature does not verify (alg %s, kid %q) with the provider's keys", hdr.Alg, hdr.Kid)
	}
	var claims map[string]any
	if err := decodeSegment(parts[1], &claims); err != nil {
		return nil, fmt.Errorf("claims: %w", err)
	}
	if claimString(claims, "iss") != issuer {
		return nil, fmt.Errorf("issued by %q, not %q", claimString(claims, "iss"), issuer)
	}
	aud := claimStrings(claims["aud"])
	if !slices.Contains(aud, clientID) {
		return nil, fmt.Errorf("issued for %v, not client %q", aud, clientID)
	}
	if azp := claimString(claims, "azp"); azp != "" && azp != clientID {
		return nil, fmt.Errorf("authorized party %q, not %q", azp, clientID)
	}
	now := time.Now()
	exp, ok := claims["exp"].(float64)
	if !ok || now.After(time.Unix(int64(exp), 0).Add(oidcLeeway)) {
		return nil, errors.New("expired (check the IANN server's clock)")
	}
	if nbf, ok := claims["nbf"].(float64); ok && now.Add(oidcLeeway).Before(time.Unix(int64(nbf), 0)) {
		return nil, errors.New("not valid yet (check the IANN server's clock)")
	}
	if claimString(claims, "nonce") != nonce {
		return nil, errors.New("nonce does not match this sign-in")
	}
	if claimString(claims, "sub") == "" {
		return nil, errors.New("no subject (sub)")
	}
	return claims, nil
}

func decodeSegment(seg string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(seg, "="))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// verifySig checks a JWS signature. Only asymmetric algorithms: never
// "none", and no HS256 (that would make the public key a shared secret).
func verifySig(alg string, key crypto.PublicKey, signed, sig []byte) error {
	var h crypto.Hash
	switch alg[len(alg)-3:] {
	case "256":
		h = crypto.SHA256
	case "384":
		h = crypto.SHA384
	case "512":
		h = crypto.SHA512
	}
	digest := func() []byte { d := h.New(); d.Write(signed); return d.Sum(nil) }
	switch {
	case alg == "EdDSA":
		k, ok := key.(ed25519.PublicKey)
		if !ok || !ed25519.Verify(k, signed, sig) {
			return errors.New("bad signature")
		}
		return nil
	case h == 0:
		return fmt.Errorf("unsupported alg %q", alg)
	case strings.HasPrefix(alg, "RS"), strings.HasPrefix(alg, "PS"):
		k, ok := key.(*rsa.PublicKey)
		if !ok || k.N.BitLen() < 2048 {
			return errors.New("no RSA key of 2048 bits or more")
		}
		if alg[0] == 'R' {
			return rsa.VerifyPKCS1v15(k, h, digest(), sig)
		}
		return rsa.VerifyPSS(k, h, digest(), sig, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
	case strings.HasPrefix(alg, "ES"):
		k, ok := key.(*ecdsa.PublicKey)
		if !ok || len(sig)%2 != 0 {
			return errors.New("bad ECDSA key or signature")
		}
		n := len(sig) / 2
		r, s := new(big.Int).SetBytes(sig[:n]), new(big.Int).SetBytes(sig[n:])
		if !ecdsa.Verify(k, digest(), r, s) {
			return errors.New("bad signature")
		}
		return nil
	}
	return fmt.Errorf("unsupported alg %q", alg)
}

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (j jwk) publicKey() (crypto.PublicKey, error) {
	b := func(s string) []byte { v, _ := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "=")); return v }
	switch j.Kty {
	case "RSA":
		n, e := b(j.N), b(j.E)
		if len(n) == 0 || len(e) == 0 || len(e) > 4 {
			return nil, errors.New("bad RSA key")
		}
		return &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}, nil
	case "EC":
		var curve elliptic.Curve
		switch j.Crv {
		case "P-256":
			curve = elliptic.P256()
		case "P-384":
			curve = elliptic.P384()
		case "P-521":
			curve = elliptic.P521()
		default:
			return nil, fmt.Errorf("curve %q", j.Crv)
		}
		size := (curve.Params().BitSize + 7) / 8
		x, y := b(j.X), b(j.Y)
		if len(x) > size || len(y) > size {
			return nil, errors.New("bad EC key")
		}
		pt := make([]byte, 1+2*size)
		pt[0] = 4
		copy(pt[1+size-len(x):], x)
		copy(pt[1+2*size-len(y):], y)
		return ecdsa.ParseUncompressedPublicKey(curve, pt)
	case "OKP":
		if x := b(j.X); j.Crv == "Ed25519" && len(x) == ed25519.PublicKeySize {
			return ed25519.PublicKey(x), nil
		}
	}
	return nil, fmt.Errorf("unsupported key type %q", j.Kty)
}

// claimPath finds a claim by name, or by a dotted path into nested
// objects (realm_access.roles for Keycloak's realm roles).
func claimPath(c map[string]any, path string) any {
	if v, ok := c[path]; ok {
		return v
	}
	var cur any = c
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		if cur, ok = m[part]; !ok {
			return nil
		}
	}
	return cur
}

func claimString(c map[string]any, name string) string {
	switch v := claimPath(c, name).(type) {
	case string:
		return v
	case float64:
		return fmt.Sprint(v)
	}
	return ""
}

// claimStrings reads a list claim; a single string counts as one entry.
func claimStrings(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		var out []string
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func randToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
