package rdpconn

// A small RDP server for tests (this package's and mobilecore's): it checks the NLA sign-in the way
// a Windows server does, then shows a desktop of one colour with a red square, and records input.

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rc4"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"net"
	"strconv"
	"sync"
	"time"
)

// TestServer listens on 127.0.0.1.
type TestServer struct {
	Addr string
	Port int

	l              net.Listener
	user, password string
	w, h           int
	cfg            *tls.Config

	mu     sync.Mutex
	events [][]byte // fast-path input events received, each with its header byte
	user2  string   // the user name in the client info packet
}

// StartTestServer serves a w×h desktop for user and password.
func StartTestServer(user, password string, w, h int) (*TestServer, error) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "rdptest"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &TestServer{l: l, user: user, password: password, w: w, h: h,
		cfg: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}}
	host, port, _ := net.SplitHostPort(l.Addr().String())
	s.Addr = host
	s.Port, _ = strconv.Atoi(port)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _ = s.serve(c); _ = c.Close() }()
		}
	}()
	return s, nil
}

// Close stops listening.
func (s *TestServer) Close() error { return s.l.Close() }

// Events are the fast-path input events received.
func (s *TestServer) Events() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]byte(nil), s.events...)
}

// InfoUser is the user name the client sent in its info packet.
func (s *TestServer) InfoUser() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.user2
}

func (s *TestServer) serve(raw net.Conn) error {
	_ = raw.SetDeadline(time.Now().Add(30 * time.Second))
	cr, err := readTPKT(raw)
	if err != nil {
		return err
	}
	i := bytes.Index(cr, []byte{1, 0, 8, 0})
	if i < 0 || binary.LittleEndian.Uint32(cr[i+4:])&protoHybrid == 0 {
		return errors.New("no NLA asked for")
	}
	cc := []byte{0x0e, 0xd0, 0, 0, 0x12, 0x34, 0, 2, 0, 8, 0}
	cc = binary.LittleEndian.AppendUint32(cc, protoHybrid)
	if _, err := raw.Write(tpkt(cc)); err != nil {
		return err
	}
	tc := tls.Server(raw, s.cfg)
	if err := tc.Handshake(); err != nil {
		return err
	}
	if err := s.nla(tc); err != nil {
		return err
	}
	c := &Conn{c: tc, r: &bufioReader{r: tc}, userID: 1007, ioChannel: 1003, shareID: 0x103ea}
	// MCS.
	if _, err := c.readX224(); err != nil { // connect initial
		return err
	}
	sc := func(typ uint16, body []byte) []byte { return capSet(typ, body) }
	blocks := append(append(sc(0x0c01, binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, 0x00080004), protoHybrid)),
		sc(0x0c02, make([]byte, 8))...), sc(0x0c03, []byte{0xeb, 0x03, 0, 0})...)
	ud := append([]byte{0x00, 0x05, 0x00, 0x14, 0x7c, 0x00, 0x01, 0x2a, 0x14, 0x76, 0x0a, 0x01, 0x01, 0x00, 0x01, 0xc0, 0x00, 0x4d, 0x63, 0x44, 0x6e}, perLen(len(blocks))...)
	ud = append(ud, blocks...)
	resp := []byte{0x0a, 0x01, 0x00, 0x02, 0x01, 0x00}
	resp = append(resp, domainParams(34, 3, 0, 1, 0, 1, 0xfff8, 2)...)
	resp = append(resp, berTLV([]byte{4}, ud)...)
	if err := c.write(x224Data(berTLV([]byte{0x7f, 0x66}, resp))); err != nil {
		return err
	}
	for i := 0; i < 2; i++ { // erect domain, attach user
		if _, err := c.readX224(); err != nil {
			return err
		}
	}
	if err := c.write(x224Data([]byte{0x2e, 0, 0, 6})); err != nil {
		return err
	}
	for i := 0; i < 2; i++ {
		p, err := c.readX224()
		if err != nil {
			return err
		}
		if len(p) < 5 || p[0]>>2 != 14 {
			return errors.New("not a channel join")
		}
		if err := c.write(x224Data(append([]byte{0x3e, 0, 0, 6}, p[3], p[4], p[3], p[4]))); err != nil {
			return err
		}
	}
	// Client info.
	info, err := s.readData(c)
	if err != nil {
		return err
	}
	if len(info) > 18 {
		cbD := int(binary.LittleEndian.Uint16(info[12:]))
		cbU := int(binary.LittleEndian.Uint16(info[14:]))
		if 22+cbD+2+cbU <= len(info) {
			u := info[22+cbD+2 : 22+cbD+2+cbU]
			s.mu.Lock()
			s.user2 = fromUTF16(u)
			s.mu.Unlock()
		}
	}
	// Licence: valid client.
	lic := []byte{0x80, 0, 0, 0, 0xff, 0x03, 0x10, 0x00, 7, 0, 0, 0, 2, 0, 0, 0, 4, 0, 0, 0}
	if err := s.sendData(c, lic); err != nil {
		return err
	}
	// Demand Active with the desktop size.
	bm := make([]byte, 24)
	binary.LittleEndian.PutUint16(bm[0:], 32)
	binary.LittleEndian.PutUint16(bm[8:], uint16(s.w))
	binary.LittleEndian.PutUint16(bm[10:], uint16(s.h))
	// Include the order capability so the Demand Active length has bit 0x80
	// set, as on Windows. This must not be mistaken for SEC_LICENSE_PKT.
	caps := append(capSet(2, bm), capSet(3, make([]byte, 84))...)
	da := binary.LittleEndian.AppendUint32(nil, c.shareID)
	da = binary.LittleEndian.AppendUint16(da, 4)
	da = binary.LittleEndian.AppendUint16(da, uint16(4+len(caps)))
	da = append(da, "RDP\x00"...)
	da = binary.LittleEndian.AppendUint16(da, 2)
	da = binary.LittleEndian.AppendUint16(da, 0)
	da = append(da, caps...)
	da = binary.LittleEndian.AppendUint32(da, 0)
	if err := s.sendData(c, c.shareControlPDU(pduDemandActive, da)); err != nil {
		return err
	}
	for i := 0; i < 5; i++ { // confirm active, synchronize, cooperate, request control, font list
		if _, err := s.readData(c); err != nil {
			return err
		}
	}
	// The desktop: grey, raw over the slow path in 64×64 tiles, as servers send it.
	for ty := 0; ty < s.h; ty += 64 {
		for tx := 0; tx < s.w; tx += 64 {
			tw, th := min(64, s.w-tx), min(64, s.h-ty)
			grey := bytes.Repeat([]byte{0x40, 0x40, 0x40, 0}, tw*th)
			if err := s.sendData(c, c.dataPDU(0x02, bitmapUpdateData(tx, ty, tw, th, 0, grey))); err != nil {
				return err
			}
		}
	}
	// A red 8×8 square at (8, 8), planar over the fast path, in two fragments.
	red := []byte{planarRLE | planarNoAlpha}
	for _, v := range []byte{0xff, 0, 0} {
		red = append(red, 0x17, v) // first row: the value, then a run of seven
		for row := 1; row < 8; row++ {
			red = append(red, 0x17, 0) // then rows the same: delta 0
		}
	}
	up := bitmapUpdateData(8, 8, 8, 8, 0x401, red)
	half := len(up) / 2
	fp := func(frag byte, b []byte) []byte {
		u := append([]byte{0x01 | frag<<4}, binary.LittleEndian.AppendUint16(nil, uint16(len(b)))...)
		return append(u, b...)
	}
	for _, part := range [][]byte{fp(2, up[:half]), fp(1, up[half:])} {
		total := 3 + len(part)
		if _, err := tc.Write(append([]byte{0, 0x80 | byte(total>>8), byte(total)}, part...)); err != nil {
			return err
		}
	}
	// Input until the client goes.
	_ = raw.SetDeadline(time.Time{})
	for {
		var h [2]byte
		if _, err := io.ReadFull(c.r, h[:1]); err != nil {
			return err
		}
		if h[0] == 3 {
			c.r.buf = append([]byte{3}, c.r.buf...)
			if _, err := c.readX224(); err != nil {
				return err
			}
			continue
		}
		if _, err := io.ReadFull(c.r, h[1:]); err != nil {
			return err
		}
		n := int(h[1])
		hl := 2
		if n&0x80 != 0 {
			var b [1]byte
			if _, err := io.ReadFull(c.r, b[:]); err != nil {
				return err
			}
			n, hl = (n&0x7f)<<8|int(b[0]), 3
		}
		body := make([]byte, n-hl)
		if _, err := io.ReadFull(c.r, body); err != nil {
			return err
		}
		for k := 0; k < int(h[0]>>2); k++ {
			size := map[byte]int{evScancode: 2, evMouse: 7, evUnicode: 3}[body[0]>>5]
			if size == 0 || size > len(body) {
				return errors.New("bad input event")
			}
			s.mu.Lock()
			s.events = append(s.events, append([]byte(nil), body[:size]...))
			s.mu.Unlock()
			body = body[size:]
		}
	}
}

func bitmapUpdateData(x, y, w, h int, flags uint16, data []byte) []byte {
	b := binary.LittleEndian.AppendUint16(nil, 1)
	b = binary.LittleEndian.AppendUint16(b, 1)
	for _, v := range []int{x, y, x + w - 1, y + h - 1, w, h, 32, int(flags), len(data)} {
		b = binary.LittleEndian.AppendUint16(b, uint16(v))
	}
	return append(b, data...)
}

func fromUTF16(b []byte) string {
	r := make([]rune, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		r = append(r, rune(binary.LittleEndian.Uint16(b[i:])))
	}
	return string(r)
}

func (s *TestServer) sendData(c *Conn, payload []byte) error {
	b := []byte{0x68, 0, 6, 0x03, 0xeb, 0x70}
	b = append(b, perLen(len(payload))...)
	return c.write(x224Data(append(b, payload...)))
}

// readData reads the next send data request from the client: its payload.
func (s *TestServer) readData(c *Conn) ([]byte, error) {
	p, err := c.readX224()
	if err != nil {
		return nil, err
	}
	if len(p) < 7 || p[0]>>2 != 25 {
		return nil, errors.New("not a send data request")
	}
	d := p[6:]
	if d[0]&0x80 != 0 {
		return d[2:], nil
	}
	return d[1:], nil
}

// nla is the server's side of CredSSP with NTLMv2.
func (s *TestServer) nla(tc *tls.Conn) error {
	recv := func() (tsRequest, error) {
		b, err := readDER(tc)
		if err != nil {
			return tsRequest{}, err
		}
		return parseTSRequest(b)
	}
	send := func(r tsRequest) error { r.version = 6; _, err := tc.Write(r.marshal()); return err }
	refuse := func() error {
		_, _ = tc.Write(der(0x30, ctx(0, derInt(6)), ctx(4, derInt(-1073741715)))) // STATUS_LOGON_FAILURE
		return ErrAuth
	}
	neg, err := recv()
	if err != nil {
		return err
	}
	var challenge [8]byte
	_, _ = rand.Read(challenge[:])
	var ti []byte
	ti = appendAV(ti, 2, utf16le("TEST"))
	ti = appendAV(ti, 1, utf16le("RDPTEST"))
	ti = appendAV(ti, avTimestamp, filetime(time.Now()))
	ti = appendAV(ti, avEOL, nil)
	ch := append([]byte{}, ntlmSignature...)
	ch = binary.LittleEndian.AppendUint32(ch, 2)
	ch = append(ch, 0, 0, 0, 0, 56, 0, 0, 0)
	ch = binary.LittleEndian.AppendUint32(ch, ntlmFlags)
	ch = append(ch, challenge[:]...)
	ch = append(ch, make([]byte, 8)...)
	ch = binary.LittleEndian.AppendUint16(ch, uint16(len(ti)))
	ch = binary.LittleEndian.AppendUint16(ch, uint16(len(ti)))
	ch = binary.LittleEndian.AppendUint32(ch, 56)
	ch = append(ch, ntlmVersion...)
	ch = append(ch, ti...)
	if err := send(tsRequest{negoToken: ch}); err != nil {
		return err
	}
	a, err := recv()
	if err != nil {
		return err
	}
	auth := a.negoToken
	nt, err1 := field(auth, 20)
	dom, err2 := field(auth, 28)
	usr, err3 := field(auth, 36)
	ek, err4 := field(auth, 52)
	if err := errors.Join(err1, err2, err3, err4); err != nil || len(nt) < 16 || len(auth) < 88 {
		return refuse()
	}
	if fromUTF16(usr) != s.user {
		return refuse()
	}
	key := ntowfv2(s.password, fromUTF16(usr), fromUTF16(dom))
	proof := hmacMD5(key, challenge[:], nt[16:])
	if !hmac.Equal(proof, nt[:16]) {
		return refuse()
	}
	base := hmacMD5(key, proof)
	n := &ntlmClient{exported: make([]byte, 16)}
	rc, _ := rc4.NewCipher(base)
	rc.XORKeyStream(n.exported, ek)
	mic := append([]byte{}, auth[72:88]...)
	zeroed := append([]byte{}, auth...)
	copy(zeroed[72:88], make([]byte, 16))
	if !hmac.Equal(mic, hmacMD5(n.exported, neg.negoToken, ch, zeroed)) {
		return errors.New("bad MIC")
	}
	n.setupKeys(false)
	cert, _ := x509.ParseCertificate(s.cfg.Certificates[0].Certificate[0])
	pk, _ := subjectPublicKey(cert)
	got, err := n.unseal(a.pubKeyAuth)
	if err != nil || !bytes.Equal(got, bindingHash(clientServerMagic, a.nonce, pk)) {
		return errors.New("bad public key binding")
	}
	if err := send(tsRequest{pubKeyAuth: n.seal(bindingHash(serverClientMagic, a.nonce, pk))}); err != nil {
		return err
	}
	ai, err := recv()
	if err != nil {
		return err
	}
	creds, err := n.unseal(ai.authInfo)
	if err != nil || !bytes.Contains(creds, utf16le(s.password)) {
		return errors.New("bad credentials")
	}
	return nil
}
