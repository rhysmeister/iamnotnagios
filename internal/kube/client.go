package kube

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/status"
)

const inClusterDir = "/var/run/secrets/kubernetes.io/serviceaccount"

// Client is a minimal read-only Kubernetes API client.
type Client struct {
	Server   string
	Context  string
	http     *http.Client
	auth     *authSource
	maxPages int

	certMu         sync.Mutex
	serverCertEnds time.Time
}

// CertExpiry returns when the API server's and the client's certificates
// expire (zero if unknown or not used).
func (c *Client) CertExpiry() (server, client time.Time) {
	c.certMu.Lock()
	server = c.serverCertEnds
	c.certMu.Unlock()
	c.auth.mu.Lock()
	defer c.auth.mu.Unlock()
	if c.auth.cert != nil && len(c.auth.cert.Certificate) > 0 {
		if x, err := x509.ParseCertificate(c.auth.cert.Certificate[0]); err == nil {
			client = x.NotAfter
		}
	}
	return
}

// APIError is a non-2xx answer from the API server.
type APIError struct {
	Code    int
	Path    string
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("%s: HTTP %d: %s", e.Path, e.Code, e.Message)
	}
	return fmt.Sprintf("%s: HTTP %d", e.Path, e.Code)
}

// IsNotFound reports an HTTP 404 (e.g. metrics-server not installed).
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Code == http.StatusNotFound
}

// IsForbidden reports an HTTP 403 (RBAC).
func IsForbidden(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Code == http.StatusForbidden
}

// authSource supplies credentials, refreshing exec plugin output and token
// files when they expire.
type authSource struct {
	mu        sync.Mutex
	token     string
	tokenFile string
	basicUser string
	basicPass string
	exec      *ExecConfig
	execDir   string
	cert      *tls.Certificate
	expires   time.Time
	fileRead  time.Time
}

// NewClient builds a client for a configured cluster.
func NewClient(c *config.KubeCluster, baseDir string) (*Client, error) {
	switch {
	case c.InCluster:
		return inClusterClient()
	case c.Server != "":
		return directClient(c, baseDir)
	}
	paths := DefaultKubeconfigPaths()
	if c.Kubeconfig != "" {
		p := expandHome(c.Kubeconfig)
		if !filepath.IsAbs(p) && baseDir != "" {
			p = filepath.Join(baseDir, p)
		}
		paths = []string{p}
	}
	kc, err := LoadKubeconfig(paths...)
	if err != nil {
		return nil, err
	}
	return FromKubeconfig(kc, c.Context)
}

// FromKubeconfig builds a client for a kubeconfig context.
func FromKubeconfig(kc *Kubeconfig, context string) (*Client, error) {
	ctxName, ci, ui, cfile, ufile, err := kc.Resolve(context)
	if err != nil {
		return nil, err
	}
	if ci.Server == "" {
		return nil, fmt.Errorf("context %q: cluster has no server URL", ctxName)
	}
	rel := func(p, file string) string {
		p = expandHome(p)
		if p != "" && !filepath.IsAbs(p) && file != "" {
			return filepath.Join(filepath.Dir(file), p)
		}
		return p
	}
	tc := &tls.Config{InsecureSkipVerify: ci.InsecureSkipTLSVerify, ServerName: ci.TLSServerName, MinVersion: tls.VersionTLS12}
	if err := loadCA(tc, ci.CertificateAuthorityData, rel(ci.CertificateAuthority, cfile)); err != nil {
		return nil, fmt.Errorf("context %q: %v", ctxName, err)
	}
	a := &authSource{token: ui.Token, tokenFile: rel(ui.TokenFile, ufile), basicUser: ui.Username, basicPass: ui.Password}
	if ui.AuthProvider != nil {
		return nil, fmt.Errorf("context %q uses the deprecated auth-provider %q, which IANN does not support; switch to the exec plugin (for GKE: gke-gcloud-auth-plugin, for AKS: kubelogin)", ctxName, ui.AuthProvider.Name)
	}
	if ui.Exec != nil {
		a.exec, a.execDir = ui.Exec, filepath.Dir(ufile)
	}
	certPEM, err := dataOrFile(ui.ClientCertificateData, rel(ui.ClientCertificate, ufile))
	if err != nil {
		return nil, fmt.Errorf("client certificate: %v", err)
	}
	keyPEM, err := dataOrFile(ui.ClientKeyData, rel(ui.ClientKey, ufile))
	if err != nil {
		return nil, fmt.Errorf("client key: %v", err)
	}
	if len(certPEM) > 0 {
		cert, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return nil, fmt.Errorf("client certificate: %v", err)
		}
		a.cert = &cert
	}
	var proxy func(*http.Request) (*url.URL, error) = http.ProxyFromEnvironment
	if ci.ProxyURL != "" {
		u, err := url.Parse(ci.ProxyURL)
		if err != nil {
			return nil, fmt.Errorf("proxy-url: %v", err)
		}
		proxy = http.ProxyURL(u)
	}
	return newClient(ci.Server, ctxName, tc, a, proxy), nil
}

func directClient(c *config.KubeCluster, baseDir string) (*Client, error) {
	tc := &tls.Config{InsecureSkipVerify: c.Insecure, MinVersion: tls.VersionTLS12}
	ca := c.CAFile
	if ca != "" && !filepath.IsAbs(ca) && baseDir != "" {
		ca = filepath.Join(baseDir, ca)
	}
	if err := loadCA(tc, "", ca); err != nil {
		return nil, err
	}
	a := &authSource{}
	switch {
	case c.TokenEnv != "":
		a.token = os.Getenv(c.TokenEnv)
		if a.token == "" {
			return nil, fmt.Errorf("environment variable %s (token_env) is empty or not set for the IANN process", c.TokenEnv)
		}
	case c.TokenFile != "":
		a.tokenFile = c.TokenFile
		if !filepath.IsAbs(a.tokenFile) && baseDir != "" {
			a.tokenFile = filepath.Join(baseDir, a.tokenFile)
		}
	}
	return newClient(c.Server, "", tc, a, http.ProxyFromEnvironment), nil
}

func inClusterClient() (*Client, error) {
	host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
	if host == "" {
		return nil, errors.New("in_cluster is set but IANN is not running inside a Kubernetes pod (KUBERNETES_SERVICE_HOST is not set)")
	}
	if port == "" {
		port = "443"
	}
	tc := &tls.Config{MinVersion: tls.VersionTLS12}
	if err := loadCA(tc, "", filepath.Join(inClusterDir, "ca.crt")); err != nil {
		return nil, err
	}
	a := &authSource{tokenFile: filepath.Join(inClusterDir, "token")}
	return newClient("https://"+net.JoinHostPort(host, port), "in-cluster", tc, a, nil), nil
}

func newClient(server, ctx string, tc *tls.Config, a *authSource, proxy func(*http.Request) (*url.URL, error)) *Client {
	if a.cert != nil || a.exec != nil {
		tc.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.cert != nil {
				return a.cert, nil
			}
			return &tls.Certificate{}, nil
		}
	}
	tr := &http.Transport{Proxy: proxy, TLSClientConfig: tc, MaxIdleConnsPerHost: 4, IdleConnTimeout: 90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second, DialContext: (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext}
	return &Client{Server: strings.TrimRight(server, "/"), Context: ctx, http: &http.Client{Transport: tr, Timeout: 45 * time.Second}, auth: a, maxPages: 40}
}

func loadCA(tc *tls.Config, data, file string) error {
	pem, err := dataOrFile(data, file)
	if err != nil {
		return fmt.Errorf("certificate authority: %v", err)
	}
	if len(pem) == 0 {
		return nil
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return errors.New("certificate authority: no PEM certificates found")
	}
	tc.RootCAs = pool
	return nil
}

func dataOrFile(data, file string) ([]byte, error) {
	if data != "" {
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(data))
		if err != nil {
			return nil, fmt.Errorf("invalid base64: %v", err)
		}
		return b, nil
	}
	if file != "" {
		return os.ReadFile(file)
	}
	return nil, nil
}

// header returns the Authorization header value, running the exec plugin
// or re-reading the token file when needed.
func (a *authSource) header(ctx context.Context, force bool) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.exec != nil {
		if force || a.expires.IsZero() || time.Now().After(a.expires) {
			if err := a.runExec(ctx); err != nil {
				return "", err
			}
		}
	}
	if a.tokenFile != "" && (force || a.token == "" || time.Since(a.fileRead) > time.Minute) {
		b, err := os.ReadFile(a.tokenFile)
		if err != nil {
			return "", fmt.Errorf("token file: %v", err)
		}
		a.token, a.fileRead = strings.TrimSpace(string(b)), time.Now()
	}
	switch {
	case a.token != "":
		return "Bearer " + a.token, nil
	case a.basicUser != "":
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(a.basicUser+":"+a.basicPass)), nil
	}
	return "", nil
}

type execCredential struct {
	Status struct {
		Token                 string     `json:"token"`
		ClientCertificateData string     `json:"clientCertificateData"`
		ClientKeyData         string     `json:"clientKeyData"`
		ExpirationTimestamp   *time.Time `json:"expirationTimestamp"`
	} `json:"status"`
}

// ExecError is a failing credential plugin; Hint explains the usual fixes.
type ExecError struct {
	Command string
	Err     string
	Hint    string
}

func (e *ExecError) Error() string {
	return fmt.Sprintf("credential plugin %q failed: %s", e.Command, e.Err)
}

func (a *authSource) runExec(ctx context.Context) error {
	ec := a.exec
	apiVersion := ec.APIVersion
	if apiVersion == "" {
		apiVersion = "client.authentication.k8s.io/v1beta1"
	}
	cmdPath := ec.Command
	if strings.Contains(cmdPath, "/") && !filepath.IsAbs(cmdPath) {
		cmdPath = filepath.Join(a.execDir, cmdPath)
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cmdPath, ec.Args...)
	cmd.Env = os.Environ()
	for _, e := range ec.Env {
		cmd.Env = append(cmd.Env, e.Name+"="+e.Value)
	}
	info := fmt.Sprintf(`{"apiVersion":%q,"kind":"ExecCredential","spec":{"interactive":false}}`, apiVersion)
	cmd.Env = append(cmd.Env, "KUBERNETES_EXEC_INFO="+info)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	base := filepath.Base(ec.Command)
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if len(msg) > 400 {
			msg = msg[:400] + "…"
		}
		hint := "Run the same command as the user IANN runs as, and check it works without a terminal."
		var ee *exec.Error
		if errors.As(err, &ee) {
			hint = fmt.Sprintf("'%s' is not installed or not on the PATH of the IANN process. ", base)
			if ec.InstallHint != "" {
				hint += strings.TrimSpace(ec.InstallHint)
			}
		} else if base == "aws" {
			hint = "The AWS CLI could not get a token. Make sure the IANN process has AWS credentials (AWS_PROFILE, an instance role or ~/.aws/credentials for its user)."
		} else if strings.Contains(base, "gcloud") {
			hint = "gcloud could not get a token. Run 'gcloud auth login' (or use a service account) as the user IANN runs as."
		} else if base == "kubelogin" {
			hint = "kubelogin needs non-interactive login for a server process: use 'kubelogin convert-kubeconfig -l azurecli' or a service principal (-l spn)."
		}
		return &ExecError{Command: base, Err: msg, Hint: hint}
	}
	var cred execCredential
	if err := json.Unmarshal(stdout.Bytes(), &cred); err != nil {
		return &ExecError{Command: base, Err: "output is not an ExecCredential: " + err.Error()}
	}
	a.token = cred.Status.Token
	if cred.Status.ClientCertificateData != "" {
		cert, err := tls.X509KeyPair([]byte(cred.Status.ClientCertificateData), []byte(cred.Status.ClientKeyData))
		if err != nil {
			return &ExecError{Command: base, Err: "client certificate: " + err.Error()}
		}
		a.cert = &cert
	}
	if cred.Status.ExpirationTimestamp != nil {
		a.expires = cred.Status.ExpirationTimestamp.Add(-time.Minute)
	} else {
		a.expires = time.Now().Add(10 * time.Minute)
	}
	return nil
}

// Get fetches path and decodes JSON into out.
func (c *Client) Get(ctx context.Context, path string, out any) error {
	b, err := c.raw(ctx, path, false)
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) && ae.Code == http.StatusUnauthorized && (c.auth.exec != nil || c.auth.tokenFile != "") {
			b, err = c.raw(ctx, path, true) // refresh credentials once
		}
		if err != nil {
			return err
		}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%s: cannot decode response: %v", path, err)
	}
	return nil
}

func (c *Client) raw(ctx context.Context, path string, force bool) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Server+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "iann-monitor")
	h, err := c.auth.header(ctx, force)
	if err != nil {
		return nil, err
	}
	if h != "" {
		req.Header.Set("Authorization", h)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		c.certMu.Lock()
		c.serverCertEnds = resp.TLS.PeerCertificates[0].NotAfter
		c.certMu.Unlock()
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		ae := &APIError{Code: resp.StatusCode, Path: path}
		var st struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(b, &st) == nil && st.Message != "" {
			ae.Message = st.Message
		} else if len(b) > 0 {
			ae.Message = strings.TrimSpace(string(b))
			if len(ae.Message) > 2000 {
				ae.Message = ae.Message[:2000]
			}
		}
		return nil, ae
	}
	return b, nil
}

// List fetches every page of a list endpoint.
func List[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	var all []T
	cont := ""
	for page := 0; page < c.maxPages; page++ {
		p := path
		sep := "?"
		if strings.Contains(p, "?") {
			sep = "&"
		}
		p += sep + "limit=500"
		if cont != "" {
			p += "&continue=" + url.QueryEscape(cont)
		}
		var resp struct {
			Metadata struct {
				Continue string `json:"continue"`
			} `json:"metadata"`
			Items []T `json:"items"`
		}
		if err := c.Get(ctx, p, &resp); err != nil {
			return all, err
		}
		all = append(all, resp.Items...)
		cont = resp.Metadata.Continue
		if cont == "" {
			break
		}
	}
	return all, nil
}

// Classify turns a connection/API error into an error kind and a hint.
func Classify(err error) (kind, hint string) {
	var ae *APIError
	var ee *ExecError
	var ue x509.UnknownAuthorityError
	var he x509.HostnameError
	var dnsErr *net.DNSError
	msg := err.Error()
	switch {
	case errors.As(err, &ee):
		return status.ErrK8sAuth, ee.Hint
	case errors.As(err, &ae) && ae.Code == http.StatusUnauthorized:
		return status.ErrK8sAuth, "The API server rejected IANN's credentials (HTTP 401). The token may have expired or been revoked; create a new one (iann k8s rbac shows how) or check the kubeconfig user."
	case errors.As(err, &ae) && ae.Code == http.StatusForbidden:
		return status.ErrK8sRBAC, "IANN is logged in but RBAC does not allow this read. Apply IANN's read-only ClusterRole: iann k8s rbac | kubectl apply -f -"
	case errors.As(err, &ae):
		return status.ErrK8sAPI, "The API server answered with an error. If it persists, check the control plane (kubectl get --raw='/readyz?verbose')."
	case errors.As(err, &ue) || strings.Contains(msg, "certificate signed by unknown authority"):
		return status.ErrK8sAuth, "The API server's TLS certificate is not trusted. Check certificate-authority-data in the kubeconfig (or ca_file); insecure: true skips the check for labs only."
	case errors.As(err, &he) || strings.Contains(msg, "certificate is valid for"):
		return status.ErrK8sAuth, "The API server's certificate does not match the server address. Use the address in the certificate, or set tls-server-name in the kubeconfig."
	case errors.As(err, &dnsErr):
		return status.ErrNetwork, "The API server name does not resolve from the IANN server. Check DNS, VPN, or whether the cluster still exists."
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline exceeded"):
		return status.ErrTimeout, "The API server did not answer in time. Private clusters are only reachable from inside their network: check VPN, firewall, security groups or the authorized networks of the API endpoint."
	case strings.Contains(msg, "connection refused"):
		return status.ErrNetwork, "Nothing is listening at the API server address. For local clusters (kind, minikube, Docker Desktop) check the cluster is running."
	case strings.Contains(msg, "no route to host") || strings.Contains(msg, "network is unreachable"):
		return status.ErrNetwork, "The IANN server has no route to the API server. Check VPN or firewall."
	case strings.Contains(msg, "kubeconfig") || strings.Contains(msg, "context"):
		return status.ErrConfig, "Run 'iann k8s contexts' on the IANN server to see the contexts it can use."
	}
	return status.ErrK8sAPI, ""
}
