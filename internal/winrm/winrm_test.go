package winrm

import (
	"bytes"
	"context"
	"crypto/rc4"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/iann/iann/internal/status"
)

// fakeWinRM is a WinRM service: NTLM (with message encryption over HTTP)
// or Basic, and enough of the shell protocol to run commands. Its NTLM side
// is written from MS-NLMP independently of the client's message building.
type fakeWinRM struct {
	user, domain, password string
	basic                  bool
	mu                     sync.Mutex
	logins                 int
	scripts                []string
	timedOut               map[string]bool // command IDs that got one receive timeout
}

type connState struct {
	challenge [8]byte
	sess      *session // server's view: its "client" keys are the server's
	authed    bool
}

type ctxKey struct{}

func (f *fakeWinRM) start(t *testing.T) (*httptest.Server, Target) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(f.serve))
	srv.Config.ConnContext = func(ctx context.Context, _ net.Conn) context.Context {
		return context.WithValue(ctx, ctxKey{}, &connState{})
	}
	srv.Start()
	t.Cleanup(srv.Close)
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	p, _ := strconv.Atoi(port)
	user := f.domain + `\` + f.user
	auth := "ntlm"
	if f.basic {
		user, auth = f.user, "basic"
	}
	return srv, Target{Address: host, Port: p, User: user, Password: f.password, PasswordEnv: "WINRM_PW", Auth: auth, ConnectTimeout: 5 * time.Second}
}

func (f *fakeWinRM) serve(w http.ResponseWriter, r *http.Request) {
	cs := r.Context().Value(ctxKey{}).(*connState)
	body, _ := io.ReadAll(r.Body)
	if f.basic {
		if r.Header.Get("Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte(f.user+":"+f.password)) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.soap(w, body, nil)
		return
	}
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Negotiate ") {
		tok, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(a, "Negotiate "))
		switch binary.LittleEndian.Uint32(tok[8:]) {
		case 1:
			copy(cs.challenge[:], random(8))
			w.Header().Set("WWW-Authenticate", "Negotiate "+base64.StdEncoding.EncodeToString(f.challengeMsg(cs.challenge)))
			w.WriteHeader(http.StatusUnauthorized)
		case 3:
			if !f.verify(cs, tok) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			f.mu.Lock()
			f.logins++
			f.mu.Unlock()
		}
		return
	}
	if !cs.authed {
		w.Header().Set("WWW-Authenticate", "Negotiate")
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	// Encrypted SOAP.
	marker := []byte("\tContent-Type: application/octet-stream\r\n")
	i := bytes.Index(body, marker)
	p := body[i+len(marker):]
	p = p[:bytes.LastIndex(p, []byte("--"+boundary+"--"))]
	msg, err := cs.sess.unseal(p[20:], p[4:20])
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.soap(w, msg, cs.sess)
}

func (f *fakeWinRM) challengeMsg(chal [8]byte) []byte {
	info := []byte{2, 0, byte(2 * len(f.domain)), 0}
	info = append(info, utf16le(f.domain)...)
	info = append(info, 7, 0, 8, 0) // MsvAvTimestamp
	info = append(info, filetime(time.Now())...)
	info = append(info, 0, 0, 0, 0)
	b := make([]byte, 48)
	copy(b, "NTLMSSP\x00")
	binary.LittleEndian.PutUint32(b[8:], 2)
	binary.LittleEndian.PutUint32(b[20:], negotiateFlags)
	copy(b[24:], chal[:])
	binary.LittleEndian.PutUint16(b[40:], uint16(len(info)))
	binary.LittleEndian.PutUint16(b[42:], uint16(len(info)))
	binary.LittleEndian.PutUint32(b[44:], 48)
	return append(b, info...)
}

func (f *fakeWinRM) verify(cs *connState, msg []byte) bool {
	field := func(i int) []byte {
		p := 12 + 8*i
		n, off := binary.LittleEndian.Uint16(msg[p:]), binary.LittleEndian.Uint32(msg[p+4:])
		return msg[off : off+uint32(n)]
	}
	fromUTF16 := func(b []byte) string {
		u := make([]uint16, len(b)/2)
		for i := range u {
			u[i] = binary.LittleEndian.Uint16(b[2*i:])
		}
		return string(utf16.Decode(u))
	}
	nt, domain, user, encKey := field(1), fromUTF16(field(2)), fromUTF16(field(3)), field(5)
	if !strings.EqualFold(user, f.user) || !strings.EqualFold(domain, f.domain) || len(nt) < 16 {
		return false
	}
	key := ntowfv2(f.password, user, domain)
	proof := hmacMD5(key, cs.challenge[:], nt[16:])
	if !bytes.Equal(proof, nt[:16]) {
		return false
	}
	base := hmacMD5(key, proof)
	exported := make([]byte, 16)
	r, _ := rc4.NewCipher(base)
	r.XORKeyStream(exported, encKey)
	s := newSession(binary.LittleEndian.Uint32(msg[60:]), exported)
	s.clientSign, s.serverSign = s.serverSign, s.clientSign
	s.clientSeal, s.serverSeal = s.serverSeal, s.clientSeal
	cs.sess, cs.authed = s, true
	return true
}

var (
	reAction = regexp.MustCompile(`<a:Action[^>]*>([^<]+)</a:Action>`)
	reArgs   = regexp.MustCompile(`-EncodedCommand ([A-Za-z0-9+/=]+)`)
	reCmdID  = regexp.MustCompile(`CommandId="([^"]+)"`)
)

func (f *fakeWinRM) soap(w http.ResponseWriter, msg []byte, sess *session) {
	reply := func(code int, s string) {
		b := []byte(`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:rsp="` + nsShell + `" xmlns:w="http://schemas.dmtf.org/wbem/wsman/1/wsman.xsd"><s:Body>` + s + `</s:Body></s:Envelope>`)
		if sess != nil {
			sealed, sig := sess.seal(b)
			var out bytes.Buffer
			out.WriteString("--" + boundary + "\r\n\tContent-Type: application/HTTP-SPNEGO-session-encrypted\r\n")
			fmt.Fprintf(&out, "\tOriginalContent: type=application/soap+xml;charset=UTF-8;Length=%d\r\n", len(b))
			out.WriteString("--" + boundary + "\r\n\tContent-Type: application/octet-stream\r\n")
			_ = binary.Write(&out, binary.LittleEndian, uint32(16))
			out.Write(sig)
			out.Write(sealed)
			out.WriteString("--" + boundary + "--\r\n")
			w.Header().Set("Content-Type", `multipart/encrypted;protocol="application/HTTP-SPNEGO-session-encrypted";boundary="Encrypted Boundary"`)
			w.WriteHeader(code)
			_, _ = w.Write(out.Bytes())
			return
		}
		w.Header().Set("Content-Type", "application/soap+xml;charset=UTF-8")
		w.WriteHeader(code)
		_, _ = w.Write(b)
	}
	m := reAction.FindSubmatch(msg)
	if m == nil {
		reply(400, "")
		return
	}
	switch string(m[1]) {
	case actCreate:
		reply(200, `<rsp:Shell><rsp:ShellId>SHELL-1</rsp:ShellId></rsp:Shell>`)
	case actCommand:
		enc := reArgs.FindSubmatch(msg)
		raw, _ := base64.StdEncoding.DecodeString(string(enc[1]))
		u := make([]uint16, len(raw)/2)
		for i := range u {
			u[i] = binary.LittleEndian.Uint16(raw[2*i:])
		}
		f.mu.Lock()
		f.scripts = append(f.scripts, string(utf16.Decode(u)))
		id := fmt.Sprintf("CMD-%d", len(f.scripts))
		f.mu.Unlock()
		reply(200, `<rsp:CommandResponse><rsp:CommandId>`+id+`</rsp:CommandId></rsp:CommandResponse>`)
	case actReceive:
		id := string(reCmdID.FindSubmatch(msg)[1])
		f.mu.Lock()
		first := !f.timedOut[id]
		f.timedOut[id] = true
		script := f.scripts[len(f.scripts)-1]
		f.mu.Unlock()
		if first {
			reply(500, `<s:Fault><s:Detail><w:WSManFault Code="2150858793"><w:Message>The WS-Management service cannot complete the operation within the time specified in OperationTimeout.</w:Message></w:WSManFault></s:Detail></s:Fault>`)
			return
		}
		out, code := "IANN_OK\r\n", 0
		if strings.Contains(script, "exit 3") {
			out, code = "", 3
		}
		stderr := base64.StdEncoding.EncodeToString([]byte(`#< CLIXML
<Objs Version="1.1.0.1" xmlns="http://schemas.microsoft.com/powershell/2004/04"><S S="Error">something failed_x000D__x000A_</S></Objs>`))
		reply(200, `<rsp:ReceiveResponse><rsp:Stream Name="stdout" CommandId="`+id+`">`+base64.StdEncoding.EncodeToString([]byte(out))+`</rsp:Stream>`+
			`<rsp:Stream Name="stderr" CommandId="`+id+`">`+stderr+`</rsp:Stream>`+
			`<rsp:CommandState CommandId="`+id+`" State="`+stateDone+`"><rsp:ExitCode>`+strconv.Itoa(code)+`</rsp:ExitCode></rsp:CommandState></rsp:ReceiveResponse>`)
	case actSignal, actDelete:
		reply(200, "")
	default:
		reply(400, "")
	}
}

func TestRunNTLMEncrypted(t *testing.T) {
	f := &fakeWinRM{user: "Monitor", domain: "LAB", password: "s3cret!", timedOut: map[string]bool{}}
	_, tgt := f.start(t)
	p := NewPool()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, err := p.Run(ctx, tgt, "echo IANN_OK")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(r.Stdout) != "IANN_OK" || r.ExitCode != 0 || r.Stderr != "something failed" {
		t.Fatalf("got %+v", r)
	}
	if !strings.Contains(f.scripts[0], "echo IANN_OK") || !strings.Contains(f.scripts[0], "exit $LASTEXITCODE") {
		t.Fatalf("script sent: %q", f.scripts[0])
	}
	// The exit code comes through.
	if r, err := p.Run(ctx, tgt, "exit 3"); err != nil || r.ExitCode != 3 {
		t.Fatalf("exit 3: %+v %v", r, err)
	}
	if f.logins != 1 {
		t.Fatalf("logged in %d times on one connection, want 1", f.logins)
	}
	// A new TCP connection is unauthenticated: the client logs in again.
	c, _ := p.client(tgt)
	c.http.CloseIdleConnections()
	if _, err := p.Run(ctx, tgt, "echo IANN_OK"); err != nil {
		t.Fatal(err)
	}
	if f.logins != 2 {
		t.Fatalf("logins after reconnect = %d, want 2", f.logins)
	}
	steps := p.Diagnose(ctx, tgt)
	for _, s := range steps {
		if !s.OK {
			t.Fatalf("diagnose: %+v", steps)
		}
	}
}

func TestWrongPassword(t *testing.T) {
	f := &fakeWinRM{user: "Monitor", domain: "LAB", password: "s3cret!", timedOut: map[string]bool{}}
	_, tgt := f.start(t)
	tgt.Password = "wrong"
	_, err := NewPool().Run(context.Background(), tgt, "echo IANN_OK")
	e, ok := err.(*status.ExecError)
	if !ok || e.Kind != status.ErrConnAuth || !strings.Contains(e.Hint, "WINRM_PW") {
		t.Fatalf("got %#v", err)
	}
}

func TestRunBasic(t *testing.T) {
	f := &fakeWinRM{user: "monitor", password: "pw", basic: true, timedOut: map[string]bool{}}
	_, tgt := f.start(t)
	r, err := NewPool().Run(context.Background(), tgt, "echo IANN_OK")
	if err != nil || strings.TrimSpace(r.Stdout) != "IANN_OK" {
		t.Fatalf("%+v %v", r, err)
	}
	tgt.Password = "nope"
	if _, err := NewPool().Run(context.Background(), tgt, "echo IANN_OK"); err == nil {
		t.Fatal("wrong basic password accepted")
	}
}

func TestRefusedAndNoPassword(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	tgt := Target{Address: "127.0.0.1", Port: port, User: "u", Password: "p", Auth: "ntlm", ConnectTimeout: time.Second}
	_, err := NewPool().Run(context.Background(), tgt, "echo")
	if e, ok := err.(*status.ExecError); !ok || e.Kind != status.ErrConnDial || !strings.Contains(e.Hint, "winrm quickconfig") {
		t.Fatalf("refused: %#v", err)
	}
	tgt.Password, tgt.PasswordEnv = "", "WIN_PW"
	if _, err := NewPool().Run(context.Background(), tgt, "echo"); err == nil || !strings.Contains(err.Error(), "WIN_PW") {
		t.Fatalf("no password: %v", err)
	}
}

func TestCleanCLIXML(t *testing.T) {
	in := `#< CLIXML
<Objs Version="1.1.0.1"><S S="Error">Get-Item : Cannot find path_x000D__x000A_</S><S S="Error">  &lt;C:\x&gt;_x000D__x000A_</S><S S="progress">x</S></Objs>`
	if got := CleanCLIXML(in); got != "Get-Item : Cannot find path\n  <C:\\x>" {
		t.Fatalf("%q", got)
	}
	if CleanCLIXML("plain") != "plain" {
		t.Fatal("plain text changed")
	}
}
