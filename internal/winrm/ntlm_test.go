package winrm

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

// Test vectors from MS-NLMP 4.2.1 and 4.2.4 (NTLMv2 authentication).

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func specTargetInfo() []byte {
	av := func(id uint16, v []byte) []byte {
		b := make([]byte, 4)
		binary.LittleEndian.PutUint16(b, id)
		binary.LittleEndian.PutUint16(b[2:], uint16(len(v)))
		return append(b, v...)
	}
	var info []byte
	info = append(info, av(2, utf16le("Domain"))...) // MsvAvNbDomainName
	info = append(info, av(1, utf16le("Server"))...) // MsvAvNbComputerName
	return append(info, 0, 0, 0, 0)
}

func TestNTOWFv2(t *testing.T) {
	got := ntowfv2("Password", "User", "Domain")
	if want := unhex(t, "0c868a403bfd7a93a3001ef22ef02e3f"); !bytes.Equal(got, want) {
		t.Fatalf("NTOWFv2 = %x, want %x", got, want)
	}
}

func TestNTLMv2Response(t *testing.T) {
	key := ntowfv2("Password", "User", "Domain")
	server, client := unhex(t, "0123456789abcdef"), unhex(t, "aaaaaaaaaaaaaaaa")
	nt, lm, base := v2Response(key, server, client, make([]byte, 8), specTargetInfo())
	if want := unhex(t, "68cd0ab851e51c96aabc927bebef6a1c"); !bytes.Equal(nt[:16], want) {
		t.Errorf("NTProofStr = %x, want %x", nt[:16], want)
	}
	if want := unhex(t, "86c35097ac9cec102554764a57cccc19aaaaaaaaaaaaaaaa"); !bytes.Equal(lm, want) {
		t.Errorf("LMv2 = %x, want %x", lm, want)
	}
	if want := unhex(t, "8de40ccadbc14a82f15cb0ad0de95ca3"); !bytes.Equal(base, want) {
		t.Errorf("SessionBaseKey = %x, want %x", base, want)
	}
}

func TestNTLMv2Seal(t *testing.T) {
	s := newSession(negotiateFlags, unhex(t, "55555555555555555555555555555555"))
	sealed, sig := s.seal(utf16le("Plaintext"))
	if want := unhex(t, "54e50165bf1936dc996020c1811b0f06fb5f"); !bytes.Equal(sealed, want) {
		t.Errorf("sealed = %x, want %x", sealed, want)
	}
	if want := unhex(t, "010000007fb38ec5c55d497600000000"); !bytes.Equal(sig, want) {
		t.Errorf("signature = %x, want %x", sig, want)
	}
}

// TestAuthenticateMessage checks the AUTHENTICATE_MESSAGE layout and the
// encrypted session key of MS-NLMP 4.2.4.
func TestAuthenticateMessage(t *testing.T) {
	var server [8]byte
	copy(server[:], unhex(t, "0123456789abcdef"))
	c := &challenge{flags: 0xe28a8233, server: server, targetInfo: specTargetInfo()}
	msg, sess := authenticate(c, `Domain\User`, "Password", time.Unix(-11644473600, 0), unhex(t, "aaaaaaaaaaaaaaaa"), unhex(t, "55555555555555555555555555555555"))
	field := func(i int) []byte {
		p := 12 + 8*i
		n, off := binary.LittleEndian.Uint16(msg[p:]), binary.LittleEndian.Uint32(msg[p+4:])
		return msg[off : off+uint32(n)]
	}
	if !bytes.Equal(field(2), utf16le("Domain")) || !bytes.Equal(field(3), utf16le("User")) {
		t.Errorf("domain/user = %q/%q", field(2), field(3))
	}
	if want := unhex(t, "c5dad2544fc9799094ce1ce90bc9d03e"); !bytes.Equal(field(5), want) {
		t.Errorf("EncryptedRandomSessionKey = %x, want %x", field(5), want)
	}
	if want := unhex(t, "68cd0ab851e51c96aabc927bebef6a1c"); !bytes.Equal(field(1)[:16], want) {
		t.Errorf("NTProofStr in message = %x", field(1)[:16])
	}
	// The session it returns seals like the spec's.
	sealed, _ := sess.seal(utf16le("Plaintext"))
	if want := unhex(t, "54e50165bf1936dc996020c1811b0f06fb5f"); !bytes.Equal(sealed, want) {
		t.Errorf("sealed = %x, want %x", sealed, want)
	}
}

func TestParseChallengeAndTimestamp(t *testing.T) {
	info := append(append([]byte{7, 0, 8, 0}, 1, 2, 3, 4, 5, 6, 7, 8), 0, 0, 0, 0)
	b := make([]byte, 48)
	copy(b, ntlmSig)
	binary.LittleEndian.PutUint32(b[8:], 2)
	binary.LittleEndian.PutUint32(b[20:], negotiateFlags)
	copy(b[24:], "CHALLENG")
	binary.LittleEndian.PutUint16(b[40:], uint16(len(info)))
	binary.LittleEndian.PutUint32(b[44:], 48)
	b = append(b, info...)
	c, err := parseChallenge(b)
	if err != nil {
		t.Fatal(err)
	}
	if string(c.server[:]) != "CHALLENG" || !bytes.Equal(c.targetInfo, info) {
		t.Fatalf("parsed %+v", c)
	}
	ts, ok := avTimestampOf(c.targetInfo)
	if !ok || !bytes.Equal(ts, []byte{1, 2, 3, 4, 5, 6, 7, 8}) {
		t.Fatalf("timestamp %x %v", ts, ok)
	}
	if _, err := parseChallenge(b[:20]); err == nil {
		t.Fatal("short challenge accepted")
	}
}

func TestSealRoundTrip(t *testing.T) {
	key := unhex(t, "00112233445566778899aabbccddeeff")
	client, server := newSession(negotiateFlags, key), newSession(negotiateFlags, key)
	// The server side seals with the server keys: swap them.
	server.clientSign, server.serverSign = server.serverSign, server.clientSign
	server.clientSeal, server.serverSeal = server.serverSeal, server.clientSeal
	for _, m := range []string{"first", "second message", ""} {
		sealed, sig := server.seal([]byte(m))
		got, err := client.unseal(sealed, sig)
		if err != nil || string(got) != m {
			t.Fatalf("unseal(%q) = %q, %v", m, got, err)
		}
	}
	sealed, sig := server.seal([]byte("tampered"))
	sealed[0] ^= 1
	if _, err := client.unseal(sealed, sig); err == nil {
		t.Fatal("tampered message accepted")
	}
}
