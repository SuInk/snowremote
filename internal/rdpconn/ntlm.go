package rdpconn

// NTLMv2 for CredSSP, written from [MS-NLMP]: the three messages, the NTLMv2 response, the MIC, and
// sealing (RC4 with HMAC-MD5 signatures, extended session security, 128-bit, key exchange).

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

	"golang.org/x/crypto/md4"
)

const (
	ntlmNegotiateUnicode        = 0x00000001
	ntlmRequestTarget           = 0x00000004
	ntlmNegotiateSign           = 0x00000010
	ntlmNegotiateSeal           = 0x00000020
	ntlmNegotiateNTLM           = 0x00000200
	ntlmNegotiateAlwaysSign     = 0x00008000
	ntlmNegotiateExtendedSecure = 0x00080000
	ntlmNegotiateTargetInfo     = 0x00800000
	ntlmNegotiateVersion        = 0x02000000
	ntlmNegotiate128            = 0x20000000
	ntlmNegotiateKeyExch        = 0x40000000
	ntlmNegotiate56             = 0x80000000

	ntlmFlags = ntlmNegotiateUnicode | ntlmRequestTarget | ntlmNegotiateSign | ntlmNegotiateSeal |
		ntlmNegotiateNTLM | ntlmNegotiateAlwaysSign | ntlmNegotiateExtendedSecure | ntlmNegotiateTargetInfo |
		ntlmNegotiateVersion | ntlmNegotiate128 | ntlmNegotiateKeyExch | ntlmNegotiate56
)

// AV pair ids.
const (
	avEOL       = 0
	avFlags     = 6
	avTimestamp = 7
)

var ntlmSignature = []byte("NTLMSSP\x00")

// version: Windows 10, build 19041, NTLM revision 15.
var ntlmVersion = []byte{10, 0, 0x61, 0x4a, 0, 0, 0, 15}

func utf16le(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return b
}

func hmacMD5(key []byte, parts ...[]byte) []byte {
	h := hmac.New(md5.New, key)
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}

// ntowfv2 is NTOWFv2: HMAC-MD5 over the upper-cased user and the domain, keyed with MD4 of the
// password.
func ntowfv2(password, user, domain string) []byte {
	h := md4.New()
	h.Write(utf16le(password))
	return hmacMD5(h.Sum(nil), utf16le(strings.ToUpper(user)+domain))
}

// ntlmClient is one NTLM exchange, and afterwards the sealing it set up.
type ntlmClient struct {
	user, domain, password string

	negotiate []byte
	challenge []byte
	exported  []byte // the exported session key

	sendSeal, recvSeal *rc4.Cipher
	sendSign, recvSign []byte
	sendSeq, recvSeq   uint32
}

func (n *ntlmClient) negotiateMessage() []byte {
	b := append([]byte{}, ntlmSignature...)
	b = binary.LittleEndian.AppendUint32(b, 1)
	b = binary.LittleEndian.AppendUint32(b, ntlmFlags)
	b = append(b, make([]byte, 16)...) // no domain, no workstation
	b = append(b, ntlmVersion...)
	n.negotiate = b
	return b
}

type ntlmChallenge struct {
	flags      uint32
	challenge  [8]byte
	targetInfo []byte
}

func field(msg []byte, at int) ([]byte, error) {
	if len(msg) < at+8 {
		return nil, errors.New("rdpconn: short NTLM message")
	}
	l := int(binary.LittleEndian.Uint16(msg[at:]))
	off := int(binary.LittleEndian.Uint32(msg[at+4:]))
	if off+l > len(msg) || off < 0 {
		return nil, errors.New("rdpconn: bad NTLM field")
	}
	return msg[off : off+l], nil
}

func parseChallenge(msg []byte) (*ntlmChallenge, error) {
	if len(msg) < 48 || !bytes.Equal(msg[:8], ntlmSignature) || binary.LittleEndian.Uint32(msg[8:]) != 2 {
		return nil, errors.New("rdpconn: not an NTLM challenge")
	}
	c := &ntlmChallenge{flags: binary.LittleEndian.Uint32(msg[20:])}
	copy(c.challenge[:], msg[24:32])
	ti, err := field(msg, 40)
	if err != nil {
		return nil, err
	}
	c.targetInfo = ti
	return c, nil
}

// avPairs splits target info into id → value, in order.
func avPairs(ti []byte) (ids []uint16, vals [][]byte) {
	for len(ti) >= 4 {
		id := binary.LittleEndian.Uint16(ti)
		l := int(binary.LittleEndian.Uint16(ti[2:]))
		if id == avEOL || len(ti) < 4+l {
			break
		}
		ids = append(ids, id)
		vals = append(vals, ti[4:4+l])
		ti = ti[4+l:]
	}
	return
}

func appendAV(b []byte, id uint16, v []byte) []byte {
	b = binary.LittleEndian.AppendUint16(b, id)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(v)))
	return append(b, v...)
}

// filetime is t as Windows FILETIME (100 ns since 1601).
func filetime(t time.Time) []byte {
	return binary.LittleEndian.AppendUint64(nil, uint64(t.UnixNano()/100+116444736000000000))
}

// ntlmv2Response is NTProofStr followed by the client's blob, and the session base key.
func ntlmv2Response(respKey []byte, serverChallenge, clientChallenge [8]byte, timestamp, targetInfo []byte) (resp, sessionBaseKey []byte) {
	temp := []byte{1, 1, 0, 0, 0, 0, 0, 0}
	temp = append(temp, timestamp...)
	temp = append(temp, clientChallenge[:]...)
	temp = append(temp, 0, 0, 0, 0)
	temp = append(temp, targetInfo...)
	temp = append(temp, 0, 0, 0, 0)
	proof := hmacMD5(respKey, serverChallenge[:], temp)
	return append(proof, temp...), hmacMD5(respKey, proof)
}

func (n *ntlmClient) authenticateMessage(challengeMsg []byte) ([]byte, error) {
	ch, err := parseChallenge(challengeMsg)
	if err != nil {
		return nil, err
	}
	n.challenge = challengeMsg
	// Target info as the server sent it, with MsvAvFlags saying a MIC follows.
	ids, vals := avPairs(ch.targetInfo)
	var ti []byte
	timestamp := filetime(time.Now())
	for i, id := range ids {
		switch id {
		case avFlags:
			continue
		case avTimestamp:
			timestamp = vals[i]
		}
		ti = appendAV(ti, id, vals[i])
	}
	ti = appendAV(ti, avFlags, binary.LittleEndian.AppendUint32(nil, 2))
	ti = appendAV(ti, avEOL, nil)

	var cc [8]byte
	_, _ = rand.Read(cc[:])
	respKey := ntowfv2(n.password, n.user, n.domain)
	nt, baseKey := ntlmv2Response(respKey, ch.challenge, cc, timestamp, ti)
	lm := make([]byte, 24) // zero: the response has a timestamp
	n.exported = make([]byte, 16)
	_, _ = rand.Read(n.exported)
	encKey := make([]byte, 16)
	rc, _ := rc4.NewCipher(baseKey)
	rc.XORKeyStream(encKey, n.exported)

	domain, user, ws := utf16le(n.domain), utf16le(n.user), utf16le("")
	const head = 88
	payload := [][]byte{lm, nt, domain, user, ws, encKey}
	msg := append([]byte{}, ntlmSignature...)
	msg = binary.LittleEndian.AppendUint32(msg, 3)
	off := head
	for _, p := range payload {
		msg = binary.LittleEndian.AppendUint16(msg, uint16(len(p)))
		msg = binary.LittleEndian.AppendUint16(msg, uint16(len(p)))
		msg = binary.LittleEndian.AppendUint32(msg, uint32(off))
		off += len(p)
	}
	msg = binary.LittleEndian.AppendUint32(msg, ntlmFlags)
	msg = append(msg, ntlmVersion...)
	micAt := len(msg)
	msg = append(msg, make([]byte, 16)...)
	for _, p := range payload {
		msg = append(msg, p...)
	}
	copy(msg[micAt:], hmacMD5(n.exported, n.negotiate, n.challenge, msg))
	n.setupKeys(true)
	return msg, nil
}

func sealKey(key []byte, magic string) []byte {
	h := md5.New()
	h.Write(key)
	h.Write([]byte(magic))
	return h.Sum(nil)
}

const (
	magicClientSign = "session key to client-to-server signing key magic constant\x00"
	magicServerSign = "session key to server-to-client signing key magic constant\x00"
	magicClientSeal = "session key to client-to-server sealing key magic constant\x00"
	magicServerSeal = "session key to server-to-client sealing key magic constant\x00"
)

// setupKeys derives the signing and sealing keys from the exported session key; client is which
// side this is.
func (n *ntlmClient) setupKeys(client bool) {
	cs, ss := sealKey(n.exported, magicClientSign), sealKey(n.exported, magicServerSign)
	ce, se := sealKey(n.exported, magicClientSeal), sealKey(n.exported, magicServerSeal)
	if !client {
		cs, ss, ce, se = ss, cs, se, ce
	}
	n.sendSign, n.recvSign = cs, ss
	n.sendSeal, _ = rc4.NewCipher(ce)
	n.recvSeal, _ = rc4.NewCipher(se)
}

// seal encrypts msg and puts its 16-byte signature first, as CredSSP sends it.
func (n *ntlmClient) seal(msg []byte) []byte {
	out := make([]byte, 16+len(msg))
	n.sendSeal.XORKeyStream(out[16:], msg)
	seq := binary.LittleEndian.AppendUint32(nil, n.sendSeq)
	sum := hmacMD5(n.sendSign, seq, msg)[:8]
	n.sendSeal.XORKeyStream(sum, sum)
	binary.LittleEndian.PutUint32(out, 1)
	copy(out[4:12], sum)
	copy(out[12:16], seq)
	n.sendSeq++
	return out
}

// unseal checks and decrypts what the other side sealed.
func (n *ntlmClient) unseal(b []byte) ([]byte, error) {
	if len(b) < 16 {
		return nil, errors.New("rdpconn: short sealed message")
	}
	msg := make([]byte, len(b)-16)
	n.recvSeal.XORKeyStream(msg, b[16:])
	seq := binary.LittleEndian.AppendUint32(nil, n.recvSeq)
	sum := hmacMD5(n.recvSign, seq, msg)[:8]
	n.recvSeal.XORKeyStream(sum, sum)
	n.recvSeq++
	if !hmac.Equal(sum, b[4:12]) || !bytes.Equal(seq, b[12:16]) {
		return nil, errors.New("rdpconn: bad signature from the server")
	}
	return msg, nil
}
