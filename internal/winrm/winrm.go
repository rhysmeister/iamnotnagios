// Package winrm runs PowerShell on Windows hosts over WinRM (WS-Management):
// NTLMv2 or Basic authentication, over HTTP (with NTLM message encryption,
// as Windows requires by default) or HTTPS. It is a small client written
// for IANN, with no dependencies beyond x/crypto; Kerberos and CredSSP are
// not supported.
package winrm

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iann/iann/internal/status"
)

// Target is a Windows host to run commands on.
type Target struct {
	Address        string
	Port           int
	User           string // user, DOMAIN\user or user@domain
	Password       string
	PasswordEnv    string // for messages only
	HTTPS          bool
	Insecure       bool
	CAFile         string
	Auth           string // ntlm | basic
	ConnectTimeout time.Duration
}

func (t Target) endpoint() string {
	scheme := "http"
	if t.HTTPS {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s/wsman", scheme, net.JoinHostPort(t.Address, strconv.Itoa(t.Port)))
}

func (t Target) key() string {
	return fmt.Sprintf("%s|%s|%s|%v|%s", t.User, t.endpoint(), t.Auth, t.Insecure, t.Password)
}

// Pool keeps one authenticated client per target. A client sends one
// request at a time: NTLM authenticates the TCP connection, and sealed
// messages must stay in order.
type Pool struct {
	mu      sync.Mutex
	clients map[string]*client
}

// NewPool returns an empty pool.
func NewPool() *Pool { return &Pool{clients: map[string]*client{}} }

func (p *Pool) client(t Target) (*client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c, ok := p.clients[t.key()]; ok {
		return c, nil
	}
	c, err := newClient(t)
	if err != nil {
		return nil, err
	}
	p.clients[t.key()] = c
	return c, nil
}

// Run runs a PowerShell script and returns its output and exit code.
func (p *Pool) Run(ctx context.Context, t Target, script string) (status.ExecResult, error) {
	if t.Password == "" {
		return status.ExecResult{}, &status.ExecError{Kind: status.ErrConfig, Msg: "no WinRM password: environment variable " + t.PasswordEnv + " is empty",
			Hint: "Export " + t.PasswordEnv + " in IANN's environment (e.g. Environment= in the systemd unit)."}
	}
	c, err := p.client(t)
	if err != nil {
		return status.ExecResult{}, err
	}
	return c.run(ctx, script)
}

// Diagnose tests the connection step by step.
func (p *Pool) Diagnose(ctx context.Context, t Target) []status.DiagStep {
	var steps []status.DiagStep
	addrs, err := net.DefaultResolver.LookupHost(ctx, t.Address)
	if err != nil {
		return append(steps, status.DiagStep{Step: "DNS lookup " + t.Address, Detail: err.Error(), Hint: "check the host's 'address'"})
	}
	steps = append(steps, status.DiagStep{Step: "DNS lookup " + t.Address, OK: true, Detail: strings.Join(addrs, ", ")})
	hp := net.JoinHostPort(t.Address, strconv.Itoa(t.Port))
	d := net.Dialer{Timeout: 5 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", hp)
	if err != nil {
		e := dialErr(t, err)
		return append(steps, status.DiagStep{Step: "TCP connect " + hp, Detail: err.Error(), Hint: e.Hint})
	}
	conn.Close()
	steps = append(steps, status.DiagStep{Step: "TCP connect " + hp, OK: true, Detail: "connected"})
	if t.Password == "" {
		return append(steps, status.DiagStep{Step: "Password", Detail: "environment variable " + t.PasswordEnv + " is empty", Hint: "export it in IANN's environment"})
	}
	c, err := newClient(t)
	if err != nil {
		return append(steps, status.DiagStep{Step: "Client", Detail: err.Error()})
	}
	name := fmt.Sprintf("Log in as %s (%s)", t.User, t.Auth)
	if err := c.login(ctx); err != nil {
		s := status.DiagStep{Step: name, Detail: err.Error()}
		var ee *status.ExecError
		if errors.As(err, &ee) {
			s.Hint = ee.Hint
		}
		return append(steps, s)
	}
	steps = append(steps, status.DiagStep{Step: name, OK: true, Detail: "authenticated"})
	r, err := c.run(ctx, "echo IANN_OK")
	s := status.DiagStep{Step: "Run PowerShell"}
	switch {
	case err != nil:
		s.Detail = err.Error()
		var ee *status.ExecError
		if errors.As(err, &ee) {
			s.Hint = ee.Hint
		}
	case strings.Contains(r.Stdout, "IANN_OK"):
		s.OK, s.Detail = true, "IANN_OK"
	default:
		s.Detail = fmt.Sprintf("printed %q, exit code %d: %s", strings.TrimSpace(r.Stdout), r.ExitCode, strings.TrimSpace(r.Stderr))
	}
	return append(steps, s)
}

type client struct {
	t    Target
	http *http.Client
	mu   sync.Mutex
	sess *session // NTLM: the authenticated connection's security context
	ok   bool     // authenticated (NTLM) or Basic
}

func newClient(t Target) (*client, error) {
	if t.ConnectTimeout == 0 {
		t.ConnectTimeout = 10 * time.Second
	}
	tr := &http.Transport{MaxConnsPerHost: 1, MaxIdleConnsPerHost: 1, IdleConnTimeout: 90 * time.Second,
		DialContext: (&net.Dialer{Timeout: t.ConnectTimeout}).DialContext, TLSHandshakeTimeout: t.ConnectTimeout}
	if t.HTTPS {
		tc := &tls.Config{InsecureSkipVerify: t.Insecure, ServerName: t.Address} //nolint:gosec // insecure is the operator's choice
		if t.CAFile != "" {
			pem, err := os.ReadFile(t.CAFile)
			if err != nil {
				return nil, &status.ExecError{Kind: status.ErrConfig, Msg: "winrm.ca_file: " + err.Error()}
			}
			tc.RootCAs = x509.NewCertPool()
			if !tc.RootCAs.AppendCertsFromPEM(pem) {
				return nil, &status.ExecError{Kind: status.ErrConfig, Msg: "winrm.ca_file " + t.CAFile + " holds no PEM certificate"}
			}
		}
		tr.TLSClientConfig = tc
	}
	return &client{t: t, http: &http.Client{Transport: tr}}, nil
}

func (c *client) encrypted() bool { return c.t.Auth == "ntlm" && !c.t.HTTPS }

func dialErr(t Target, err error) *status.ExecError {
	msg := err.Error()
	e := &status.ExecError{Kind: status.ErrConnDial, Msg: fmt.Sprintf("cannot connect to WinRM at %s: %v", t.endpoint(), err)}
	switch {
	case strings.Contains(msg, "refused"):
		e.Hint = fmt.Sprintf("Nothing is listening on port %d. On the host, run 'winrm quickconfig' (HTTP, 5985), or set up an HTTPS listener (5986) and winrm.https: true; check the firewall.", t.Port)
	case strings.Contains(msg, "no such host"):
		e.Hint = fmt.Sprintf("DNS lookup failed for %q. Check the host's address.", t.Address)
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline"):
		e.Hint = "Connection timed out: the host may be down, or Windows Firewall drops WinRM (allow 'Windows Remote Management')."
	case strings.Contains(msg, "certificate"):
		e.Hint = "The HTTPS certificate is not trusted: set winrm.ca_file, or winrm.insecure: true for a self-signed certificate."
	}
	return e
}

// post sends one HTTP request on the client's connection.
func (c *client) post(ctx context.Context, body []byte, hdr map[string]string) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", c.t.endpoint(), bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	req.ContentLength = int64(len(body))
	req.Header.Set("User-Agent", "IANN")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, &status.ExecError{Kind: status.ErrTimeout, Msg: "WinRM request timed out"}
		}
		return nil, nil, dialErr(c.t, err)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	resp.Body.Close()
	if err != nil {
		return nil, nil, dialErr(c.t, err)
	}
	return resp, b, nil
}

func (c *client) authErr() error {
	who := c.t.User
	return &status.ExecError{Kind: status.ErrConnAuth, Msg: fmt.Sprintf("WinRM authentication failed for %s at %s", who, c.t.endpoint()),
		Hint: "Check the user and the password in " + c.t.PasswordEnv + ". Domain accounts: DOMAIN\\user or user@domain. A local account other than the built-in Administrator needs " +
			"LocalAccountTokenFilterPolicy=1 (or membership of Remote Management Users). For auth: basic, enable Basic in the WinRM service."}
}

// login authenticates the connection (NTLM) with an empty request.
func (c *client) login(ctx context.Context) error {
	if c.t.Auth == "basic" {
		c.ok = true
		return nil
	}
	resp, b, err := c.post(ctx, nil, map[string]string{"Authorization": "Negotiate " + base64.StdEncoding.EncodeToString(negotiateMessage())})
	if err != nil {
		return err
	}
	tok := ""
	for _, v := range resp.Header.Values("WWW-Authenticate") {
		if s, ok := strings.CutPrefix(v, "Negotiate "); ok {
			tok = s
		}
	}
	if resp.StatusCode != http.StatusUnauthorized || tok == "" {
		if resp.StatusCode == http.StatusUnauthorized {
			return &status.ExecError{Kind: status.ErrConnAuth, Msg: "the WinRM service does not offer Negotiate (NTLM) authentication: " + strings.Join(resp.Header.Values("WWW-Authenticate"), ", "),
				Hint: "Enable Negotiate in the WinRM service (winrm get winrm/config/service/auth), or use auth: basic over HTTPS."}
		}
		return &status.ExecError{Kind: status.ErrConnDial, Msg: fmt.Sprintf("unexpected WinRM answer to NTLM negotiation: HTTP %d %s", resp.StatusCode, firstLine(string(b))),
			Hint: "Is this a WinRM endpoint? It is http(s)://HOST:5985/wsman (5986 with HTTPS)."}
	}
	raw, err := base64.StdEncoding.DecodeString(tok)
	if err != nil {
		return &status.ExecError{Kind: status.ErrConnAuth, Msg: "bad NTLM challenge from the WinRM service"}
	}
	ch, err := parseChallenge(raw)
	if err != nil {
		return &status.ExecError{Kind: status.ErrConnAuth, Msg: err.Error(), Hint: "The service may require Kerberos, which IANN doesn't support. Use auth: basic over HTTPS, or allow NTLM."}
	}
	if c.encrypted() && ch.flags&flagSeal == 0 {
		return &status.ExecError{Kind: status.ErrConnAuth, Msg: "the WinRM service did not agree to NTLM message encryption", Hint: "Use HTTPS (winrm.https: true)."}
	}
	msg, sess := authenticate(ch, c.t.User, c.t.Password, time.Now(), random(8), random(16))
	resp, b, err = c.post(ctx, nil, map[string]string{"Authorization": "Negotiate " + base64.StdEncoding.EncodeToString(msg)})
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return c.authErr()
	}
	// An empty request is answered with 200 or, by some versions, 400: either
	// way the connection is authenticated.
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusBadRequest {
		return &status.ExecError{Kind: status.ErrConnDial, Msg: fmt.Sprintf("WinRM login: HTTP %d %s", resp.StatusCode, firstLine(string(b)))}
	}
	c.sess, c.ok = sess, true
	return nil
}

const boundary = "Encrypted Boundary"

// wrap seals a SOAP message for WinRM over HTTP (MS-WSMV 2.2.9.1).
func (c *client) wrap(msg []byte) ([]byte, string) {
	sealed, sig := c.sess.seal(msg)
	var b bytes.Buffer
	b.WriteString("--" + boundary + "\r\n\tContent-Type: application/HTTP-SPNEGO-session-encrypted\r\n")
	fmt.Fprintf(&b, "\tOriginalContent: type=application/soap+xml;charset=UTF-8;Length=%d\r\n", len(msg))
	b.WriteString("--" + boundary + "\r\n\tContent-Type: application/octet-stream\r\n")
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(sig)))
	b.Write(sig)
	b.Write(sealed)
	b.WriteString("--" + boundary + "--\r\n")
	return b.Bytes(), `multipart/encrypted;protocol="application/HTTP-SPNEGO-session-encrypted";boundary="` + boundary + `"`
}

func (c *client) unwrap(body []byte) ([]byte, error) {
	marker := []byte("\tContent-Type: application/octet-stream\r\n")
	i := bytes.Index(body, marker)
	if i < 0 {
		return nil, errors.New("encrypted WinRM answer without a payload")
	}
	p := body[i+len(marker):]
	if j := bytes.LastIndex(p, []byte("--"+boundary+"--")); j >= 0 {
		p = p[:j]
	}
	if len(p) < 4 {
		return nil, errors.New("short encrypted WinRM answer")
	}
	n := int(binary.LittleEndian.Uint32(p))
	if n != 16 || len(p) < 4+n {
		return nil, errors.New("bad signature in encrypted WinRM answer")
	}
	return c.sess.unseal(p[4+n:], p[4:4+n])
}

// send posts a SOAP message and returns the SOAP answer, logging in first
// (again, if the connection was dropped) when needed.
func (c *client) send(ctx context.Context, msg []byte) ([]byte, error) {
	for attempt := 0; ; attempt++ {
		if !c.ok {
			if err := c.login(ctx); err != nil {
				return nil, err
			}
		}
		hdr := map[string]string{"Content-Type": "application/soap+xml;charset=UTF-8"}
		body := msg
		if c.t.Auth == "basic" {
			hdr["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(c.t.User+":"+c.t.Password))
		}
		if c.encrypted() {
			body, hdr["Content-Type"] = c.wrap(msg)
		}
		resp, b, err := c.post(ctx, body, hdr)
		if err != nil {
			c.ok = false
			return nil, err
		}
		if resp.StatusCode == http.StatusUnauthorized {
			c.ok = false
			if attempt == 0 && c.t.Auth == "ntlm" {
				continue // a new connection: authenticate it
			}
			return nil, c.authErr()
		}
		if c.encrypted() && strings.HasPrefix(resp.Header.Get("Content-Type"), "multipart/encrypted") {
			if b, err = c.unwrap(b); err != nil {
				c.ok = false
				return nil, &status.ExecError{Kind: status.ErrExec, Msg: "WinRM: " + err.Error()}
			}
		}
		if resp.StatusCode != http.StatusOK {
			return b, soapFault(resp.StatusCode, b)
		}
		return b, nil
	}
}

// ---------------------------------------------------------------- SOAP

const (
	nsShell      = "http://schemas.microsoft.com/wbem/wsman/1/windows/shell"
	resourceCmd  = nsShell + "/cmd"
	actCreate    = "http://schemas.xmlsoap.org/ws/2004/09/transfer/Create"
	actDelete    = "http://schemas.xmlsoap.org/ws/2004/09/transfer/Delete"
	actCommand   = nsShell + "/Command"
	actReceive   = nsShell + "/Receive"
	actSignal    = nsShell + "/Signal"
	stateDone    = nsShell + "/CommandState/Done"
	sigTerminate = nsShell + "/signal/terminate"
	faultTimeout = "2150858793" // ERROR_WSMAN_OPERATION_TIMEDOUT: no output yet, receive again
)

func envelope(endpoint, action, shellID, options, body string) []byte {
	sel := ""
	if shellID != "" {
		sel = `<w:SelectorSet><w:Selector Name="ShellId">` + html.EscapeString(shellID) + `</w:Selector></w:SelectorSet>`
	}
	id := random(16)
	uuid := fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
	return []byte(`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:a="http://schemas.xmlsoap.org/ws/2004/08/addressing" ` +
		`xmlns:w="http://schemas.dmtf.org/wbem/wsman/1/wsman.xsd" xmlns:p="http://schemas.microsoft.com/wbem/wsman/1/wsman.xsd" xmlns:rsp="` + nsShell + `">` +
		`<s:Header><a:To>` + html.EscapeString(endpoint) + `</a:To>` +
		`<a:ReplyTo><a:Address s:mustUnderstand="true">http://schemas.xmlsoap.org/ws/2004/08/addressing/role/anonymous</a:Address></a:ReplyTo>` +
		`<w:MaxEnvelopeSize s:mustUnderstand="true">512000</w:MaxEnvelopeSize><a:MessageID>uuid:` + uuid + `</a:MessageID>` +
		`<w:Locale xml:lang="en-US" s:mustUnderstand="false"/><p:DataLocale xml:lang="en-US" s:mustUnderstand="false"/>` +
		`<w:OperationTimeout>PT20S</w:OperationTimeout><w:ResourceURI s:mustUnderstand="true">` + resourceCmd + `</w:ResourceURI>` +
		`<a:Action s:mustUnderstand="true">` + action + `</a:Action>` + sel + options +
		`</s:Header><s:Body>` + body + `</s:Body></s:Envelope>`)
}

// element is a parsed XML element: local name, attributes and text.
type element struct {
	name  string
	attrs map[string]string
	text  string
}

// elements lists every element of a SOAP answer, in order.
func elements(b []byte) []element {
	var out []element
	var stack []int
	d := xml.NewDecoder(bytes.NewReader(b))
	for {
		tok, err := d.Token()
		if err != nil {
			return out
		}
		switch t := tok.(type) {
		case xml.StartElement:
			e := element{name: t.Name.Local, attrs: map[string]string{}}
			for _, a := range t.Attr {
				e.attrs[a.Name.Local] = a.Value
			}
			out = append(out, e)
			stack = append(stack, len(out)-1)
		case xml.CharData:
			if len(stack) > 0 {
				out[stack[len(stack)-1]].text += string(t)
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
}

func find(es []element, name string) (element, bool) {
	for _, e := range es {
		if e.name == name {
			return e, true
		}
	}
	return element{}, false
}

// faultErr is a SOAP fault from the WinRM service.
type faultErr struct {
	code, msg string
}

func (f *faultErr) Error() string { return f.msg }

func soapFault(httpCode int, b []byte) error {
	es := elements(b)
	f := &faultErr{}
	if e, ok := find(es, "WSManFault"); ok {
		f.code = e.attrs["Code"]
	}
	if e, ok := find(es, "Message"); ok && strings.TrimSpace(e.text) != "" {
		f.msg = strings.TrimSpace(e.text)
	} else if e, ok := find(es, "Text"); ok {
		f.msg = strings.TrimSpace(e.text)
	}
	if f.msg == "" {
		f.msg = fmt.Sprintf("HTTP %d %s", httpCode, firstLine(string(b)))
	}
	return f
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// run runs a PowerShell script in a new shell, and deletes the shell.
func (c *client) run(ctx context.Context, script string) (status.ExecResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ep := c.t.endpoint()
	b, err := c.send(ctx, envelope(ep, actCreate, "",
		`<w:OptionSet><w:Option Name="WINRS_NOPROFILE">TRUE</w:Option><w:Option Name="WINRS_CODEPAGE">65001</w:Option></w:OptionSet>`,
		`<rsp:Shell><rsp:InputStreams>stdin</rsp:InputStreams><rsp:OutputStreams>stdout stderr</rsp:OutputStreams></rsp:Shell>`))
	if err != nil {
		return status.ExecResult{}, execErr(err)
	}
	es := elements(b)
	shell, ok := find(es, "ShellId")
	if !ok {
		if sel, ok2 := find(es, "Selector"); ok2 {
			shell, ok = sel, true
		}
	}
	if !ok || strings.TrimSpace(shell.text) == "" {
		return status.ExecResult{}, &status.ExecError{Kind: status.ErrExec, Msg: "WinRM did not return a shell ID"}
	}
	id := strings.TrimSpace(shell.text)
	defer func() {
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		_, _ = c.send(dctx, envelope(ep, actDelete, id, "", ""))
		cancel()
	}()
	b, err = c.send(ctx, envelope(ep, actCommand, id,
		`<w:OptionSet><w:Option Name="WINRS_CONSOLEMODE_STDIN">TRUE</w:Option><w:Option Name="WINRS_SKIP_CMD_SHELL">TRUE</w:Option></w:OptionSet>`,
		`<rsp:CommandLine><rsp:Command>powershell.exe</rsp:Command><rsp:Arguments>-NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand `+
			EncodePowerShell(script)+`</rsp:Arguments></rsp:CommandLine>`))
	if err != nil {
		return status.ExecResult{}, execErr(err)
	}
	cmd, ok := find(elements(b), "CommandId")
	if !ok {
		return status.ExecResult{}, &status.ExecError{Kind: status.ErrExec, Msg: "WinRM did not return a command ID"}
	}
	cid := strings.TrimSpace(cmd.text)
	var stdout, stderr bytes.Buffer
	for {
		if ctx.Err() != nil {
			c.terminate(ctx, id, cid)
			return status.ExecResult{Stdout: stdout.String(), Stderr: stderr.String()}, &status.ExecError{Kind: status.ErrTimeout, Msg: "PowerShell command timed out"}
		}
		b, err := c.send(ctx, envelope(ep, actReceive, id, "",
			`<rsp:Receive><rsp:DesiredStream CommandId="`+html.EscapeString(cid)+`">stdout stderr</rsp:DesiredStream></rsp:Receive>`))
		if err != nil {
			var f *faultErr
			if errors.As(err, &f) && f.code == faultTimeout {
				continue
			}
			if ctx.Err() != nil {
				c.terminate(ctx, id, cid)
				return status.ExecResult{Stdout: stdout.String(), Stderr: stderr.String()}, &status.ExecError{Kind: status.ErrTimeout, Msg: "PowerShell command timed out"}
			}
			return status.ExecResult{}, execErr(err)
		}
		done, code := false, 0
		for _, e := range elements(b) {
			switch e.name {
			case "Stream":
				data, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(e.text))
				if e.attrs["Name"] == "stderr" {
					if stderr.Len() < 64<<10 {
						stderr.Write(data)
					}
				} else if stdout.Len() < 1<<20 {
					stdout.Write(data)
				}
			case "CommandState":
				done = e.attrs["State"] == stateDone
			case "ExitCode":
				code, _ = strconv.Atoi(strings.TrimSpace(e.text))
			}
		}
		if done {
			return status.ExecResult{Stdout: stdout.String(), Stderr: CleanCLIXML(stderr.String()), ExitCode: code}, nil
		}
	}
}

func (c *client) terminate(ctx context.Context, shell, cmd string) {
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = c.send(dctx, envelope(c.t.endpoint(), actSignal, shell, "",
		`<rsp:Signal CommandId="`+html.EscapeString(cmd)+`"><rsp:Code>`+sigTerminate+`</rsp:Code></rsp:Signal>`))
}

func execErr(err error) error {
	var f *faultErr
	if errors.As(err, &f) {
		e := &status.ExecError{Kind: status.ErrExec, Msg: "WinRM: " + f.msg}
		if strings.Contains(f.msg, "Access is denied") {
			e.Kind = status.ErrConnAuth
			e.Hint = "The user may log in but not use WinRM: add it to Administrators or Remote Management Users."
		}
		return e
	}
	return err
}

// EncodePowerShell is the argument of powershell -EncodedCommand: the
// script, wrapped so that its exit code is the process's, in UTF-16LE base64.
func EncodePowerShell(script string) string {
	full := "$ProgressPreference = 'SilentlyContinue'\n" + script + "\nif ($LASTEXITCODE) { exit $LASTEXITCODE }\n"
	return base64.StdEncoding.EncodeToString(utf16le(full))
}

var (
	clixmlErr = regexp.MustCompile(`(?s)<S S="Error">(.*?)</S>`)
	clixmlEsc = regexp.MustCompile(`_x([0-9A-Fa-f]{4})_`)
)

// CleanCLIXML turns PowerShell's serialized error stream ("#< CLIXML") into
// plain text.
func CleanCLIXML(s string) string {
	if !strings.HasPrefix(strings.TrimSpace(s), "#< CLIXML") {
		return s
	}
	var b strings.Builder
	for _, m := range clixmlErr.FindAllStringSubmatch(s, -1) {
		t := html.UnescapeString(m[1])
		t = clixmlEsc.ReplaceAllStringFunc(t, func(x string) string {
			n, _ := strconv.ParseUint(x[2:6], 16, 16)
			if n == '\r' {
				return ""
			}
			return string(rune(n))
		})
		b.WriteString(t)
	}
	return strings.TrimSpace(b.String())
}
