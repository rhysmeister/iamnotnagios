package winrm

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/rc4"
	"encoding/binary"
	"errors"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/crypto/md4" //nolint:staticcheck // NTLM is defined with MD4
)

// NTLMv2 (MS-NLMP), client side: the three messages of the handshake, and
// sealing (encryption and signing) of the messages that follow, which WinRM
// requires over HTTP.

const (
	flagUnicode     = 0x00000001
	flagRequestTgt  = 0x00000004
	flagSign        = 0x00000010
	flagSeal        = 0x00000020
	flagNTLM        = 0x00000200
	flagAlwaysSign  = 0x00008000
	flagExtSecurity = 0x00080000
	flagTargetInfo  = 0x00800000
	flagVersion     = 0x02000000
	flag128         = 0x20000000
	flagKeyExch     = 0x40000000
	flag56          = 0x80000000

	negotiateFlags = flagUnicode | flagRequestTgt | flagSign | flagSeal | flagNTLM | flagAlwaysSign | flagExtSecurity |
		flagTargetInfo | flagVersion | flag128 | flagKeyExch | flag56

	avEOL       = 0
	avTimestamp = 7
)

var ntlmSig = []byte("NTLMSSP\x00")

// version is the VERSION structure sent in messages: Windows 10, NTLM revision 15.
var version = []byte{10, 0, 0x61, 0x4a, 0, 0, 0, 15}

func utf16le(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return b
}

func hmacMD5(key []byte, data ...[]byte) []byte {
	h := hmac.New(md5.New, key)
	for _, d := range data {
		h.Write(d)
	}
	return h.Sum(nil)
}

// ntowfv2 is NTOWFv2 = HMAC_MD5(MD4(UNICODE(password)), UNICODE(UPPER(user) + domain)).
func ntowfv2(password, user, domain string) []byte {
	h := md4.New()
	h.Write(utf16le(password))
	return hmacMD5(h.Sum(nil), utf16le(strings.ToUpper(user)+domain))
}

// splitUser accepts DOMAIN\user, user@domain and user.
func splitUser(u string) (user, domain string) {
	if d, n, ok := strings.Cut(u, `\`); ok {
		return n, d
	}
	return u, "" // user@domain goes as is: Windows accepts a UPN as the user name
}

// negotiateMessage is NEGOTIATE_MESSAGE (type 1).
func negotiateMessage() []byte {
	b := make([]byte, 40)
	copy(b, ntlmSig)
	binary.LittleEndian.PutUint32(b[8:], 1)
	binary.LittleEndian.PutUint32(b[12:], negotiateFlags)
	// DomainNameFields and WorkstationFields stay empty (offset 40).
	binary.LittleEndian.PutUint32(b[20:], 40)
	binary.LittleEndian.PutUint32(b[28:], 40)
	copy(b[32:], version)
	return b
}

// challenge is the part of CHALLENGE_MESSAGE (type 2) a client needs.
type challenge struct {
	flags      uint32
	server     [8]byte
	targetInfo []byte
}

var errBadChallenge = errors.New("the server's NTLM challenge is malformed")

func parseChallenge(b []byte) (*challenge, error) {
	if len(b) < 48 || !bytes.Equal(b[:8], ntlmSig) || binary.LittleEndian.Uint32(b[8:]) != 2 {
		return nil, errBadChallenge
	}
	c := &challenge{flags: binary.LittleEndian.Uint32(b[20:])}
	copy(c.server[:], b[24:32])
	n, off := int(binary.LittleEndian.Uint16(b[40:])), int(binary.LittleEndian.Uint32(b[44:]))
	if off+n > len(b) {
		return nil, errBadChallenge
	}
	c.targetInfo = b[off : off+n]
	return c, nil
}

// avTimestampOf returns the server's MsvAvTimestamp, if it sent one.
func avTimestampOf(info []byte) ([]byte, bool) {
	for len(info) >= 4 {
		id, n := binary.LittleEndian.Uint16(info), int(binary.LittleEndian.Uint16(info[2:]))
		if id == avEOL || 4+n > len(info) {
			break
		}
		if id == avTimestamp && n == 8 {
			return info[4:12], true
		}
		info = info[4+n:]
	}
	return nil, false
}

// filetime is a Windows FILETIME: 100ns intervals since 1601.
func filetime(t time.Time) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, uint64(t.Unix()*1e7+int64(t.Nanosecond()/100)+116444736000000000))
	return b
}

// session is an authenticated NTLM security context.
type session struct {
	flags                  uint32
	clientSign, serverSign []byte
	clientSeal, serverSeal *rc4.Cipher
	seqOut, seqIn          uint32
}

// v2Response computes the NTLMv2 responses and the session base key.
func v2Response(respKey []byte, serverChal, clientChal, timestamp, targetInfo []byte) (nt, lm, sessionBaseKey []byte) {
	temp := []byte{1, 1, 0, 0, 0, 0, 0, 0}
	temp = append(temp, timestamp...)
	temp = append(temp, clientChal...)
	temp = append(temp, 0, 0, 0, 0)
	temp = append(temp, targetInfo...)
	temp = append(temp, 0, 0, 0, 0)
	proof := hmacMD5(respKey, serverChal, temp)
	nt = append(append([]byte{}, proof...), temp...)
	lm = append(hmacMD5(respKey, serverChal, clientChal), clientChal...)
	return nt, lm, hmacMD5(respKey, proof)
}

// authenticate builds AUTHENTICATE_MESSAGE (type 3) and the session.
// clientChal and sessionKey are random except in tests.
func authenticate(c *challenge, user, password string, now time.Time, clientChal, sessionKey []byte) ([]byte, *session) {
	name, domain := splitUser(user)
	respKey := ntowfv2(password, name, domain)
	ts, hasTS := avTimestampOf(c.targetInfo)
	if !hasTS {
		ts = filetime(now)
	}
	nt, lm, baseKey := v2Response(respKey, c.server[:], clientChal, ts, c.targetInfo)
	if hasTS {
		lm = make([]byte, 24) // MS-NLMP 3.1.5.1.2: with a server timestamp, LM is zeros
	}
	flags := c.flags & negotiateFlags
	exported, encKey := baseKey, []byte{}
	if flags&flagKeyExch != 0 {
		exported = sessionKey
		encKey = make([]byte, 16)
		r, _ := rc4.NewCipher(baseKey)
		r.XORKeyStream(encKey, sessionKey)
	}
	fields := [][]byte{lm, nt, utf16le(domain), utf16le(name), nil, encKey}
	const hdr = 72 // 64 + VERSION; no MIC
	b := make([]byte, hdr)
	copy(b, ntlmSig)
	binary.LittleEndian.PutUint32(b[8:], 3)
	off := hdr
	for i, f := range fields {
		p := 12 + 8*i
		binary.LittleEndian.PutUint16(b[p:], uint16(len(f)))
		binary.LittleEndian.PutUint16(b[p+2:], uint16(len(f)))
		binary.LittleEndian.PutUint32(b[p+4:], uint32(off))
		off += len(f)
	}
	binary.LittleEndian.PutUint32(b[60:], flags)
	copy(b[64:], version)
	for _, f := range fields {
		b = append(b, f...)
	}
	return b, newSession(flags, exported)
}

func newSession(flags uint32, key []byte) *session {
	derive := func(magic string) []byte {
		h := md5.New()
		h.Write(key)
		h.Write([]byte(magic + "\x00"))
		return h.Sum(nil)
	}
	s := &session{flags: flags,
		clientSign: derive("session key to client-to-server signing key magic constant"),
		serverSign: derive("session key to server-to-client signing key magic constant")}
	s.clientSeal, _ = rc4.NewCipher(derive("session key to client-to-server sealing key magic constant"))
	s.serverSeal, _ = rc4.NewCipher(derive("session key to server-to-client sealing key magic constant"))
	return s
}

// seal encrypts msg and returns it with its 16-byte signature.
func (s *session) seal(msg []byte) (sealed, sig []byte) {
	sealed = make([]byte, len(msg))
	s.clientSeal.XORKeyStream(sealed, msg)
	sig = s.signature(s.clientSign, s.clientSeal, s.seqOut, msg)
	s.seqOut++
	return sealed, sig
}

// unseal decrypts a message from the server and checks its signature.
func (s *session) unseal(sealed, sig []byte) ([]byte, error) {
	msg := make([]byte, len(sealed))
	s.serverSeal.XORKeyStream(msg, sealed)
	want := s.signature(s.serverSign, s.serverSeal, s.seqIn, msg)
	s.seqIn++
	if !hmac.Equal(want, sig) {
		return nil, errors.New("the server's message signature is wrong")
	}
	return msg, nil
}

// signature is the NTLMSSP_MESSAGE_SIGNATURE of msg (extended session security).
func (s *session) signature(signKey []byte, seal *rc4.Cipher, seq uint32, msg []byte) []byte {
	var sb [4]byte
	binary.LittleEndian.PutUint32(sb[:], seq)
	sum := hmacMD5(signKey, sb[:], msg)[:8]
	if s.flags&flagKeyExch != 0 {
		seal.XORKeyStream(sum, sum)
	}
	out := make([]byte, 16)
	binary.LittleEndian.PutUint32(out, 1)
	copy(out[4:], sum)
	copy(out[12:], sb[:])
	return out
}

func random(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}
