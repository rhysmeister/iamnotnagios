package web

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/sshx"
)

// fakeIdP is a minimal OpenID provider: discovery, keys, token endpoint.
type fakeIdP struct {
	*httptest.Server
	key, otherKey *rsa.PrivateKey
	mu            sync.Mutex
	codes         map[string]map[string]string // code → challenge, redirect, nonce
	claims        map[string]any               // the next ID token's claims
	signWithOther bool                         // sign with a key that isn't published
	nonceOverride string
}

func newFakeIdP(t *testing.T) *fakeIdP {
	k1, _ := rsa.GenerateKey(rand.Reader, 2048)
	k2, _ := rsa.GenerateKey(rand.Reader, 2048)
	f := &fakeIdP{key: k1, otherKey: k2, codes: map[string]map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"issuer": f.URL, "authorization_endpoint": f.URL + "/authorize",
			"token_endpoint": f.URL + "/token", "jwks_uri": f.URL + "/jwks", "userinfo_endpoint": f.URL + "/userinfo"})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		b64 := base64.RawURLEncoding.EncodeToString
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kty": "RSA", "kid": "k1", "use": "sig", "alg": "RS256",
			"n": b64(f.key.N.Bytes()), "e": b64(big.NewInt(int64(f.key.E)).Bytes())}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		id, secret, ok := r.BasicAuth()
		if !ok || id != "iann" || secret != "s3cret" {
			w.WriteHeader(401)
			json.NewEncoder(w).Encode(map[string]string{"error": "invalid_client"})
			return
		}
		r.ParseForm()
		f.mu.Lock()
		c := f.codes[r.Form.Get("code")]
		delete(f.codes, r.Form.Get("code"))
		claims := f.claims
		f.mu.Unlock()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if c == nil || c["challenge"] != base64.RawURLEncoding.EncodeToString(sum[:]) || c["redirect"] != r.Form.Get("redirect_uri") {
			w.WriteHeader(400)
			json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant", "error_description": "bad code, verifier or redirect_uri"})
			return
		}
		cl := map[string]any{"iss": f.URL, "aud": "iann", "nonce": c["nonce"], "exp": time.Now().Add(5 * time.Minute).Unix(), "iat": time.Now().Unix()}
		if f.nonceOverride != "" {
			cl["nonce"] = f.nonceOverride
		}
		for k, v := range claims {
			cl[k] = v
		}
		key := f.key
		if f.signWithOther {
			key = f.otherKey
		}
		json.NewEncoder(w).Encode(map[string]string{"id_token": signRS256(key, "k1", cl), "access_token": "at", "token_type": "Bearer"})
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func signRS256(k *rsa.PrivateKey, kid string, claims map[string]any) string {
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	in := enc(map[string]string{"alg": "RS256", "kid": kid, "typ": "JWT"}) + "." + enc(claims)
	h := sha256.Sum256([]byte(in))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, h[:])
	return in + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func newOIDCServer(t *testing.T, idp *fakeIdP) (*httptest.Server, *Server) {
	t.Helper()
	dir := t.TempDir()
	cfg := `
auth:
  oidc:
    issuer: ` + idp.URL + `
    client_id: iann
    client_secret_env: IANN_TEST_OIDC_SECRET
    roles:
      admin: [iann-admins]
      operator: [ops]
hosts:
  - { name: web01, address: 127.0.0.1, check: none }
`
	t.Setenv("IANN_TEST_OIDC_SECRET", "s3cret")
	cfgPath := filepath.Join(dir, "iann.yaml")
	os.WriteFile(cfgPath, []byte(cfg), 0o644)
	data := filepath.Join(dir, "data")
	sm, err := sshx.New(data)
	if err != nil {
		t.Fatal(err)
	}
	e := engine.New(cfgPath, data, sm)
	if p := e.Reload("test"); p.HasErrors() {
		t.Fatal(p)
	}
	users, err := auth.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	users.TTL = time.Hour
	if err := users.Create(auth.User{Username: "root", Email: "root@example.com", Role: auth.RoleAdmin}, "a-long-password-1"); err != nil {
		t.Fatal(err)
	}
	if err := users.Create(auth.User{Username: "carol", Email: "carol@example.com", Role: auth.RoleViewer}, "a-long-password-2"); err != nil {
		t.Fatal(err)
	}
	s := &Server{Engine: e, Users: users, SSH: sm}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts, s
}

var refreshRe = regexp.MustCompile(`url=([^"]+)"`)

// ssoLogin plays the browser: start, "log in" at the IdP, come back.
// It returns where the finishing page sends the browser, and the client.
func ssoLogin(t *testing.T, ts *httptest.Server, idp *fakeIdP, claims map[string]any, tamper func(q url.Values)) (string, *http.Client) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(ts.URL + "/api/oidc/login")
	if err != nil || resp.StatusCode != http.StatusFound {
		t.Fatalf("login: %v %v", err, resp)
	}
	loc, _ := url.Parse(resp.Header.Get("Location"))
	q := loc.Query()
	if !strings.HasPrefix(loc.String(), idp.URL+"/authorize?") || q.Get("code_challenge_method") != "S256" || q.Get("client_id") != "iann" || !strings.Contains(q.Get("scope"), "openid") {
		t.Fatalf("authorize URL: %s", loc)
	}
	code := randToken()
	idp.mu.Lock()
	idp.codes[code] = map[string]string{"challenge": q.Get("code_challenge"), "redirect": q.Get("redirect_uri"), "nonce": q.Get("nonce")}
	idp.claims = claims
	idp.mu.Unlock()
	back := url.Values{"code": {code}, "state": {q.Get("state")}}
	if tamper != nil {
		tamper(back)
	}
	cb, _ := url.Parse(q.Get("redirect_uri"))
	if cb.Path != "/api/oidc/callback" {
		t.Fatalf("redirect_uri %s", cb)
	}
	resp, err = c.Get(ts.URL + "/api/oidc/callback?" + back.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b := new(strings.Builder)
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	m := refreshRe.FindStringSubmatch(b.String())
	if m == nil {
		t.Fatalf("callback page: %d %s", resp.StatusCode, b)
	}
	to, _ := url.QueryUnescape(strings.ReplaceAll(m[1], "&amp;", "&"))
	return to, c
}

func meOf(t *testing.T, ts *httptest.Server, c *http.Client) (int, map[string]any) {
	resp, err := c.Get(ts.URL + "/api/me")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var me map[string]any
	json.NewDecoder(resp.Body).Decode(&me)
	return resp.StatusCode, me
}

func TestOIDCSignIn(t *testing.T) {
	idp := newFakeIdP(t)
	ts, s := newOIDCServer(t, idp)

	// The sign-in page learns about SSO; password sign-in stays.
	resp, _ := http.Get(ts.URL + "/api/auth/methods")
	var methods map[string]any
	json.NewDecoder(resp.Body).Decode(&methods)
	if methods["password"] != true || methods["oidc"].(map[string]any)["label"] != "Sign in with SSO" {
		t.Fatalf("methods: %v", methods)
	}

	alice := map[string]any{"sub": "u-1", "preferred_username": "alice", "name": "Alice A", "email": "alice@example.com", "groups": []string{"staff", "iann-admins"}}
	to, c := ssoLogin(t, ts, idp, alice, nil)
	if to != "/" {
		t.Fatalf("sent to %s", to)
	}
	code, me := meOf(t, ts, c)
	user, _ := me["user"].(map[string]any)
	if code != 200 || user["username"] != "alice" || user["role"] != "admin" || user["source"] != "oidc" || user["email"] != "alice@example.com" {
		t.Fatalf("me: %d %v", code, me)
	}

	// Groups changed at the IdP: the role follows at the next sign-in.
	alice["groups"] = []string{"ops"}
	ssoLogin(t, ts, idp, alice, nil)
	if u, _ := s.Users.Get("alice"); u.Role != auth.RoleOperator {
		t.Errorf("role after group change: %s", u.Role)
	}
	// The same person under a new username is still the same account.
	alice["preferred_username"] = "alice.renamed"
	ssoLogin(t, ts, idp, alice, nil)
	if _, ok := s.Users.Get("alice.renamed"); ok {
		t.Error("an account is linked by issuer+subject, not username")
	}

	// SSO accounts have no password.
	if _, err := s.Users.Authenticate("alice", ""); err == nil {
		t.Error("empty password accepted for an SSO account")
	}
	if err := s.Users.SetPassword("alice", "another-long-password", false); err == nil {
		t.Error("SetPassword on an SSO account")
	}

	refused := func(name string, claims map[string]any, tamper func(url.Values), want string) {
		t.Helper()
		to, c := ssoLogin(t, ts, idp, claims, tamper)
		if !strings.HasPrefix(to, "/?sso_error=") || !strings.Contains(to, want) {
			t.Errorf("%s: sent to %q, want an error containing %q", name, to, want)
		}
		if code, _ := meOf(t, ts, c); code != 401 {
			t.Errorf("%s: signed in anyway (%d)", name, code)
		}
	}
	refused("no group", map[string]any{"sub": "u-2", "preferred_username": "bob", "groups": []string{"staff"}}, nil, "none of the groups")
	if _, ok := s.Users.Get("bob"); ok {
		t.Error("bob was created without a role")
	}
	refused("local account", map[string]any{"sub": "u-3", "preferred_username": "carol", "groups": []string{"ops"}}, nil, "local IANN account")
	refused("bad state", alice, func(q url.Values) { q.Set("state", "forged") }, "expired")
	refused("IdP error", alice, func(q url.Values) { q.Set("error", "access_denied") }, "access_denied")
	idp.nonceOverride = "replayed"
	refused("nonce", alice, nil, "nonce")
	idp.nonceOverride = ""
	idp.signWithOther = true
	refused("signature", alice, nil, "signature")
	idp.signWithOther = false
	refused("audience", map[string]any{"sub": "u-1", "aud": "someone-else", "groups": []string{"ops"}}, nil, "not client")
	refused("expired", map[string]any{"sub": "u-1", "exp": time.Now().Add(-time.Hour).Unix(), "groups": []string{"ops"}}, nil, "expired")

	// A disabled SSO account can't sign in.
	s.Users.Update("alice", func(u *auth.User) error { u.Disabled = true; return nil })
	alice["groups"] = []string{"ops"}
	refused("disabled", alice, nil, "disabled")
}

func TestOIDCVerifyES256AndClaimPaths(t *testing.T) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	b64 := base64.RawURLEncoding.EncodeToString
	pt, _ := k.PublicKey.Bytes()
	j := jwk{Kty: "EC", Crv: "P-256", X: b64(pt[1:33]), Y: b64(pt[33:])}
	pub, err := j.publicKey()
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte("header.payload")
	h := sha256.Sum256(msg)
	r, s, _ := ecdsa.Sign(rand.Reader, k, h[:])
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	if err := verifySig("ES256", pub, msg, sig); err != nil {
		t.Fatal(err)
	}
	if verifySig("ES256", pub, []byte("header.other"), sig) == nil {
		t.Fatal("a changed message verified")
	}
	if verifySig("HS256", pub, msg, sig) == nil || verifySig("none", pub, msg, nil) == nil {
		t.Fatal("symmetric or unsigned tokens must never verify")
	}
	c := map[string]any{"realm_access": map[string]any{"roles": []any{"iann-admins", "x"}}, "groups": "solo"}
	if got := claimStrings(claimPath(c, "realm_access.roles")); strings.Join(got, ",") != "iann-admins,x" {
		t.Errorf("nested: %v", got)
	}
	if got := claimStrings(claimPath(c, "groups")); strings.Join(got, ",") != "solo" {
		t.Errorf("single string: %v", got)
	}
	for in, want := range map[string]string{"Alice Smith": "Alice-Smith", "bob@example.com": "bob@example.com", "  ": "", "ü": ""} {
		if got := auth.SafeUsername(in); got != want {
			t.Errorf("SafeUsername(%q) = %q, want %q", in, got, want)
		}
	}
}
