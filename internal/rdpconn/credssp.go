package rdpconn

// CredSSP (Network Level Authentication), written from [MS-CSSP]: TSRequest messages carrying NTLM,
// the server's TLS key bound to the exchange, then the user's password sent sealed.

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"fmt"
	"io"
)

const credsspVersion = 6

// DER, as much as TSRequest needs.

func derLen(n int) []byte {
	switch {
	case n < 0x80:
		return []byte{byte(n)}
	case n < 0x100:
		return []byte{0x81, byte(n)}
	case n < 0x10000:
		return []byte{0x82, byte(n >> 8), byte(n)}
	}
	return []byte{0x83, byte(n >> 16), byte(n >> 8), byte(n)}
}

func der(tag byte, body ...[]byte) []byte {
	var b []byte
	for _, p := range body {
		b = append(b, p...)
	}
	return append(append([]byte{tag}, derLen(len(b))...), b...)
}

func derInt(v int) []byte {
	b := []byte{}
	for {
		b = append([]byte{byte(v)}, b...)
		v >>= 8
		if v == 0 && b[0] < 0x80 {
			break
		}
		if v == -1 && b[0] >= 0x80 {
			break
		}
	}
	return der(0x02, b)
}

func ctx(n int, body ...[]byte) []byte { return der(byte(0xa0+n), body...) }

// derElems splits a constructed value's body into its elements: tag and body each.
func derElems(b []byte) (tags []byte, bodies [][]byte, err error) {
	for len(b) > 0 {
		if len(b) < 2 {
			return nil, nil, errors.New("rdpconn: bad DER")
		}
		tag := b[0]
		l, hl := int(b[1]), 2
		if l >= 0x80 {
			n := l & 0x7f
			if n == 0 || n > 3 || len(b) < 2+n {
				return nil, nil, errors.New("rdpconn: bad DER length")
			}
			l = 0
			for _, c := range b[2 : 2+n] {
				l = l<<8 | int(c)
			}
			hl = 2 + n
		}
		if len(b) < hl+l {
			return nil, nil, errors.New("rdpconn: short DER")
		}
		tags = append(tags, tag)
		bodies = append(bodies, b[hl:hl+l])
		b = b[hl+l:]
	}
	return
}

// derOne is the body of the single element in b with tag.
func derOne(b []byte, tag byte) ([]byte, error) {
	tags, bodies, err := derElems(b)
	if err != nil {
		return nil, err
	}
	if len(tags) != 1 || tags[0] != tag {
		return nil, errors.New("rdpconn: unexpected DER")
	}
	return bodies[0], nil
}

type tsRequest struct {
	version    int
	negoToken  []byte
	authInfo   []byte
	pubKeyAuth []byte
	errorCode  uint32
	nonce      []byte
}

func (r tsRequest) marshal() []byte {
	body := ctx(0, derInt(r.version))
	if r.negoToken != nil {
		body = append(body, ctx(1, der(0x30, der(0x30, ctx(0, der(0x04, r.negoToken)))))...)
	}
	if r.authInfo != nil {
		body = append(body, ctx(2, der(0x04, r.authInfo))...)
	}
	if r.pubKeyAuth != nil {
		body = append(body, ctx(3, der(0x04, r.pubKeyAuth))...)
	}
	if r.nonce != nil {
		body = append(body, ctx(5, der(0x04, r.nonce))...)
	}
	return der(0x30, body)
}

func derIntValue(b []byte) (int, error) {
	v, err := derOne(b, 0x02)
	if err != nil || len(v) == 0 || len(v) > 5 {
		return 0, errors.New("rdpconn: bad integer")
	}
	n := 0
	if v[0]&0x80 != 0 {
		n = -1
	}
	for _, c := range v {
		n = n<<8 | int(c)
	}
	return n, nil
}

func parseTSRequest(b []byte) (tsRequest, error) {
	var r tsRequest
	seq, err := derOne(b, 0x30)
	if err != nil {
		return r, err
	}
	tags, bodies, err := derElems(seq)
	if err != nil {
		return r, err
	}
	for i, t := range tags {
		switch t {
		case 0xa0:
			r.version, err = derIntValue(bodies[i])
		case 0xa1:
			var s1, s2, s3 []byte
			if s1, err = derOne(bodies[i], 0x30); err == nil {
				// The first token only.
				var tt []byte
				var bb [][]byte
				if tt, bb, err = derElems(s1); err == nil && len(tt) > 0 {
					s2 = bb[0]
					if s3, err = derOne(s2, 0xa0); err == nil {
						r.negoToken, err = derOne(s3, 0x04)
					}
				}
			}
		case 0xa2:
			r.authInfo, err = derOne(bodies[i], 0x04)
		case 0xa3:
			r.pubKeyAuth, err = derOne(bodies[i], 0x04)
		case 0xa4:
			var v int
			v, err = derIntValue(bodies[i])
			r.errorCode = uint32(v)
		case 0xa5:
			r.nonce, err = derOne(bodies[i], 0x04)
		}
		if err != nil {
			return r, err
		}
	}
	return r, nil
}

// readDER reads one whole DER element from r.
func readDER(r io.Reader) ([]byte, error) {
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return nil, err
	}
	l := int(hdr[1])
	if l >= 0x80 {
		n := l & 0x7f
		if n == 0 || n > 3 {
			return nil, errors.New("rdpconn: bad DER length")
		}
		ext := make([]byte, n)
		if _, err := io.ReadFull(r, ext); err != nil {
			return nil, err
		}
		hdr = append(hdr, ext...)
		l = 0
		for _, c := range ext {
			l = l<<8 | int(c)
		}
	}
	if l > 1<<20 {
		return nil, errors.New("rdpconn: DER too long")
	}
	body := make([]byte, l)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return append(hdr, body...), nil
}

// subjectPublicKey is the public key bits of a certificate, as CredSSP binds them.
func subjectPublicKey(cert *x509.Certificate) ([]byte, error) {
	var spki struct {
		Algorithm asn1.RawValue
		PublicKey asn1.BitString
	}
	if _, err := asn1.Unmarshal(cert.RawSubjectPublicKeyInfo, &spki); err != nil {
		return nil, err
	}
	return spki.PublicKey.Bytes, nil
}

const (
	clientServerMagic = "CredSSP Client-To-Server Binding Hash\x00"
	serverClientMagic = "CredSSP Server-To-Client Binding Hash\x00"
)

func bindingHash(magic string, nonce, pubKey []byte) []byte {
	h := sha256.New()
	h.Write([]byte(magic))
	h.Write(nonce)
	h.Write(pubKey)
	return h.Sum(nil)
}

// NTSTATUS codes the server gives for a refused sign-in.
func authStatus(code uint32) error {
	switch code {
	case 0xC000006D, 0xC000006A, 0xC0000064, 0xC0000072, 0xC000006F, 0xC0000070, 0xC0000071, 0xC0000193, 0xC0000224, 0xC0000234:
		return ErrAuth
	}
	return fmt.Errorf("rdpconn: the server refused NLA (0x%08X)", code)
}

// credSSP signs in over rw (the TLS connection) with NLA. pubKey is the server certificate's key.
func credSSP(rw io.ReadWriter, user, domain, password string, pubKey []byte) error {
	n := &ntlmClient{user: user, domain: domain, password: password}
	send := func(r tsRequest) error {
		r.version = credsspVersion
		_, err := rw.Write(r.marshal())
		return err
	}
	recv := func() (tsRequest, error) {
		b, err := readDER(rw)
		if err != nil {
			return tsRequest{}, err
		}
		r, err := parseTSRequest(b)
		if err == nil && r.errorCode != 0 {
			return r, authStatus(r.errorCode)
		}
		return r, err
	}
	if err := send(tsRequest{negoToken: n.negotiateMessage()}); err != nil {
		return err
	}
	ch, err := recv()
	if err != nil {
		return err
	}
	if ch.negoToken == nil {
		return errors.New("rdpconn: no NTLM challenge from the server")
	}
	auth, err := n.authenticateMessage(ch.negoToken)
	if err != nil {
		return err
	}
	peer := ch.version
	nonce := make([]byte, 32)
	_, _ = rand.Read(nonce)
	var pka []byte
	if peer >= 5 {
		pka = n.seal(bindingHash(clientServerMagic, nonce, pubKey))
	} else {
		nonce = nil
		pka = n.seal(pubKey)
	}
	if err := send(tsRequest{negoToken: auth, pubKeyAuth: pka, nonce: nonce}); err != nil {
		return err
	}
	resp, err := recv()
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return ErrAuth // a server that drops the connection here took neither name nor password
		}
		return err
	}
	got, err := n.unseal(resp.pubKeyAuth)
	if err != nil {
		return err
	}
	want := bindingHash(serverClientMagic, nonce, pubKey)
	if peer < 5 {
		want = append([]byte{}, pubKey...)
		if len(want) > 0 {
			want[0]++
		}
	}
	if string(got) != string(want) {
		return errors.New("rdpconn: the server's key doesn't match its TLS certificate")
	}
	creds := der(0x30,
		ctx(0, der(0x04, utf16le(domain))),
		ctx(1, der(0x04, utf16le(user))),
		ctx(2, der(0x04, utf16le(password))))
	ts := der(0x30, ctx(0, derInt(1)), ctx(1, der(0x04, creds)))
	return send(tsRequest{authInfo: n.seal(ts)})
}
