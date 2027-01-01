// Package rdpconn is a small RDP client for showing a Windows computer that doesn't run SnowRemote,
// written from Microsoft's published protocol documents ([MS-RDPBCGR], [MS-CSSP], [MS-NLMP],
// [MS-RDPEGDI]).
//
// It does what a phone needs to see and use one desktop: TLS with Network Level Authentication
// (CredSSP over NTLMv2), or TLS with the password in the logon packet when the server doesn't ask
// for NLA; 32-bit colour bitmap updates, raw or RDP 6.0 planar compressed, slow- and fast-path; and
// fast-path keyboard (scan codes and Unicode) and mouse input. No drawing orders, bulk compression,
// RemoteFX, clipboard, sound, drives or the old RDP encryption.
package rdpconn

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

// Errors for the user to act on.
var (
	// ErrAuth: the server refused the user name or password.
	ErrAuth = errors.New("rdpconn: the server refused the sign-in")
	// ErrNeedPassword: no password was given.
	ErrNeedPassword = errors.New("rdpconn: a password is needed")
	// ErrOldSecurity: the server only speaks the old RDP encryption, without TLS.
	ErrOldSecurity = errors.New("rdpconn: the server doesn't offer TLS")
)

// Options are how to sign in and the desktop's size.
type Options struct {
	User     string // "name", "DOMAIN\name" or "name@domain"
	Password string
	Width    int // the desktop's size the server is asked for; 1280×800 when 0
	Height   int
	Name     string // this device, as the server lists it
}

// Protocols in the connection request.
const (
	protoRDP    = 0
	protoSSL    = 1
	protoHybrid = 2
)

// Conn is a signed-in RDP session.
type Conn struct {
	raw  net.Conn
	c    net.Conn // TLS over raw
	r    *bufioReader
	wmu  sync.Mutex
	Cert *x509.Certificate // the server's TLS certificate

	userID     uint16 // MCS user channel
	ioChannel  uint16
	dvcChannel uint16
	display    displayControl
	shareID    uint32
	selected   uint32
	o          Options

	mu   sync.Mutex
	fb   *image.RGBA
	frag []byte // a fast-path update arriving in pieces
}

type bufioReader struct {
	r   io.Reader
	buf []byte
}

func (b *bufioReader) Read(p []byte) (int, error) {
	if len(b.buf) > 0 {
		n := copy(p, b.buf)
		b.buf = b.buf[n:]
		return n, nil
	}
	return b.r.Read(p)
}

// Dial connects with dial (such as tailnet.Dial's) and signs in.
func Dial(ctx context.Context, dial func(ctx context.Context, network, addr string) (net.Conn, error), addr string, o Options) (*Conn, error) {
	if o.Password == "" {
		return nil, ErrNeedPassword
	}
	raw, err := dial(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(dl)
	}
	c, err := Handshake(raw, o)
	if err != nil {
		_ = raw.Close()
		return nil, err
	}
	_ = raw.SetDeadline(time.Time{})
	return c, nil
}

// splitUser is the domain and user name of "DOMAIN\user" or "user@domain".
func splitUser(s string) (domain, user string) {
	if d, u, ok := strings.Cut(s, `\`); ok {
		return d, u
	}
	if u, d, ok := strings.Cut(s, "@"); ok {
		return d, u
	}
	return "", s
}

// Handshake runs the connection sequence over raw: it returns once the desktop is up.
func Handshake(raw net.Conn, o Options) (*Conn, error) {
	if o.Width <= 0 || o.Height <= 0 {
		o.Width, o.Height = 1280, 800
	}
	o.Width &^= 3 // a multiple of 4
	if o.Name == "" {
		o.Name = "SnowRemote"
	}
	c := &Conn{raw: raw, o: o}
	if err := c.negotiate(); err != nil {
		return nil, err
	}
	tc := tls.Client(raw, &tls.Config{
		InsecureSkipVerify: true, // checked by fingerprint above us
		MinVersion:         tls.VersionTLS10,
		// Some Windows RDP servers abort TLS 1.3 before CredSSP unless the
		// ClientHello advertises ticket support. Scope the cache to this one
		// connection so separate logins never resume each other's TLS sessions.
		ClientSessionCache: tls.NewLRUClientSessionCache(1),
	})
	if err := tc.Handshake(); err != nil {
		return nil, fmt.Errorf("rdpconn: TLS: %w", err)
	}
	c.Cert = tc.ConnectionState().PeerCertificates[0]
	c.c = tc
	c.r = &bufioReader{r: tc}
	domain, user := splitUser(o.User)
	if c.selected&protoHybrid != 0 {
		pk, err := subjectPublicKey(c.Cert)
		if err != nil {
			return nil, err
		}
		if err := credSSP(tc, user, domain, o.Password, pk); err != nil {
			return nil, err
		}
	}
	if err := c.connectMCS(); err != nil {
		return nil, err
	}
	if err := c.sendInfo(domain, user, o.Password); err != nil {
		return nil, err
	}
	if err := c.activate(); err != nil {
		return nil, err
	}
	return c, nil
}

// X.224 and TPKT.

func tpkt(payload []byte) []byte {
	b := []byte{3, 0, 0, 0}
	binary.BigEndian.PutUint16(b[2:], uint16(4+len(payload)))
	return append(b, payload...)
}

func (c *Conn) negotiate() error {
	cookie := "Cookie: mstshash=" + strings.ReplaceAll(c.o.User, `\`, "") + "\r\n"
	if len(cookie) > 40 {
		cookie = ""
	}
	neg := []byte{1, 0, 8, 0}
	neg = binary.LittleEndian.AppendUint32(neg, protoSSL|protoHybrid)
	body := append([]byte{0xe0, 0, 0, 0, 0, 0}, cookie...)
	body = append(body, neg...)
	if _, err := c.raw.Write(tpkt(append([]byte{byte(len(body))}, body...))); err != nil {
		return err
	}
	p, err := readTPKT(c.raw)
	if err != nil {
		return err
	}
	if len(p) < 7 || p[1] != 0xd0 {
		return errors.New("rdpconn: not an RDP server")
	}
	rest := p[7:]
	if len(rest) < 8 {
		// No negotiation response: a server that only knows the old encryption.
		return ErrOldSecurity
	}
	switch rest[0] {
	case 2:
		c.selected = binary.LittleEndian.Uint32(rest[4:])
	case 3:
		code := binary.LittleEndian.Uint32(rest[4:])
		if code == 2 { // SSL_NOT_ALLOWED_BY_SERVER
			return ErrOldSecurity
		}
		return fmt.Errorf("rdpconn: the server refused the connection (code %d)", code)
	default:
		return errors.New("rdpconn: bad negotiation response")
	}
	if c.selected&(protoSSL|protoHybrid) == 0 {
		return ErrOldSecurity
	}
	return nil
}

func readTPKT(r io.Reader) ([]byte, error) {
	h := make([]byte, 4)
	if _, err := io.ReadFull(r, h); err != nil {
		return nil, err
	}
	if h[0] != 3 {
		return nil, errors.New("rdpconn: not a TPKT")
	}
	n := int(binary.BigEndian.Uint16(h[2:]))
	if n < 4 {
		return nil, errors.New("rdpconn: bad TPKT length")
	}
	p := make([]byte, n-4)
	_, err := io.ReadFull(r, p)
	return p, err
}

// x224Data wraps an MCS PDU.
func x224Data(mcs []byte) []byte { return tpkt(append([]byte{2, 0xf0, 0x80}, mcs...)) }

func (c *Conn) write(b []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err := c.c.Write(b)
	return err
}

// MCS: connect, erect domain, attach user, join channels.

func berLen(n int) []byte {
	if n < 0x80 {
		return []byte{byte(n)}
	}
	return []byte{0x82, byte(n >> 8), byte(n)}
}

func berTLV(tag []byte, body []byte) []byte {
	return append(append(append([]byte{}, tag...), berLen(len(body))...), body...)
}

func berInt(v int) []byte {
	switch {
	case v < 0x80:
		return []byte{2, 1, byte(v)}
	case v < 0x8000:
		return []byte{2, 2, byte(v >> 8), byte(v)}
	}
	return []byte{2, 3, byte(v >> 16), byte(v >> 8), byte(v)}
}

func domainParams(v ...int) []byte {
	var b []byte
	for _, x := range v {
		b = append(b, berInt(x)...)
	}
	return berTLV([]byte{0x30}, b)
}

func perLen(n int) []byte {
	if n < 0x80 {
		return []byte{byte(n)}
	}
	return []byte{0x80 | byte(n>>8), byte(n)}
}

func utf16Fixed(s string, n int) []byte {
	b := utf16le(s)
	if len(b) > n-2 {
		b = b[:n-2]
	}
	return append(b, make([]byte, n-len(b))...)
}

func (c *Conn) clientData() []byte {
	le16 := binary.LittleEndian.AppendUint16
	le32 := binary.LittleEndian.AppendUint32
	core := le32(nil, 0x00080004)
	core = le16(core, uint16(c.o.Width))
	core = le16(core, uint16(c.o.Height))
	core = le16(core, 0xca01) // 8 bpp; the real depth is below
	core = le16(core, 0xaa03)
	core = le32(core, 0x409) // US keyboard
	core = le32(core, 2600)
	core = append(core, utf16Fixed(c.o.Name, 32)...)
	core = le32(core, 4) // IBM enhanced keyboard
	core = le32(core, 0)
	core = le32(core, 12)
	core = append(core, make([]byte, 64)...)
	core = le16(core, 0xca01)
	core = le16(core, 1)
	core = le32(core, 0)
	core = le16(core, 24)     // highColorDepth
	core = le16(core, 0x000f) // 24, 16, 15 and 32 bpp supported
	core = le16(core, 0x0003) // error info PDU; want a 32 bpp session
	core = append(core, make([]byte, 64)...)
	core = append(core, 0, 0)
	core = le32(core, c.selected)
	block := func(typ uint16, body []byte) []byte {
		b := le16(nil, typ)
		b = le16(b, uint16(4+len(body)))
		return append(b, body...)
	}
	ud := block(0xc001, core)
	ud = append(ud, block(0xc002, make([]byte, 8))...) // security: none (TLS)
	// One static channel carries the display-control dynamic virtual channel.
	network := append(le32(nil, 1), []byte("drdynvc\x00")...)
	ud = append(ud, block(0xc003, le32(network, 0x80800000))...)
	ud = append(ud, block(0xc004, le32(le32(nil, 0x0d), 0))...) // cluster
	return ud
}

func (c *Conn) connectMCS() error {
	ud := c.clientData()
	gccInner := append([]byte{0x00, 0x08, 0x00, 0x10, 0x00, 0x01, 0xc0, 0x00, 'D', 'u', 'c', 'a'}, perLen(len(ud))...)
	gccInner = append(gccInner, ud...)
	gcc := append([]byte{0x00, 0x05, 0x00, 0x14, 0x7c, 0x00, 0x01}, perLen(len(gccInner))...)
	gcc = append(gcc, gccInner...)
	var ci []byte
	ci = append(ci, berTLV([]byte{4}, []byte{1})...)
	ci = append(ci, berTLV([]byte{4}, []byte{1})...)
	ci = append(ci, 1, 1, 0xff)
	ci = append(ci, domainParams(34, 2, 0, 1, 0, 1, 0xffff, 2)...)
	ci = append(ci, domainParams(1, 1, 1, 1, 0, 1, 0x420, 2)...)
	ci = append(ci, domainParams(0xffff, 0xfc17, 0xffff, 1, 0, 1, 0xffff, 2)...)
	ci = append(ci, berTLV([]byte{4}, gcc)...)
	if err := c.write(x224Data(berTLV([]byte{0x7f, 0x65}, ci))); err != nil {
		return err
	}
	resp, err := c.readX224()
	if err != nil {
		return err
	}
	if len(resp) < 2 || resp[0] != 0x7f || resp[1] != 0x66 {
		return errors.New("rdpconn: no MCS connect response")
	}
	c.ioChannel = 1003
	if io, dvc := serverChannels(resp); io != 0 {
		c.dvcChannel = dvc
		c.ioChannel = io
	}
	// Erect domain, attach user.
	if err := c.write(x224Data([]byte{0x04, 0x01, 0x00, 0x01, 0x00})); err != nil {
		return err
	}
	if err := c.write(x224Data([]byte{0x28})); err != nil {
		return err
	}
	p, err := c.readX224()
	if err != nil {
		return err
	}
	if len(p) < 4 || p[0]>>2 != 11 || p[1] != 0 {
		return errors.New("rdpconn: the server didn't attach the user")
	}
	c.userID = 1001 + binary.BigEndian.Uint16(p[2:])
	channels := []uint16{c.userID, c.ioChannel}
	if c.dvcChannel != 0 && c.dvcChannel != c.userID && c.dvcChannel != c.ioChannel {
		channels = append(channels, c.dvcChannel)
	} else {
		c.dvcChannel = 0
	}
	for _, ch := range channels {
		req := []byte{0x38}
		req = binary.BigEndian.AppendUint16(req, c.userID-1001)
		req = binary.BigEndian.AppendUint16(req, ch)
		if err := c.write(x224Data(req)); err != nil {
			return err
		}
		p, err := c.readX224()
		if err != nil {
			return err
		}
		if len(p) < 2 || p[0]>>2 != 15 || p[1] != 0 {
			if ch == c.dvcChannel && len(p) >= 2 && p[0]>>2 == 15 {
				c.dvcChannel = 0
				continue
			}
			return fmt.Errorf("rdpconn: the server didn't let us join channel %d", ch)
		}
	}
	return nil
}

// serverChannels reads the I/O and drdynvc channel IDs from the server network data (0x0C03) in a connect
// response.
func serverChannels(b []byte) (uint16, uint16) {
	for i := 0; i+8 <= len(b); i++ {
		if binary.LittleEndian.Uint16(b[i:]) != 0x0c01 {
			continue
		}
		j := i
		for j+4 <= len(b) {
			typ := binary.LittleEndian.Uint16(b[j:])
			l := int(binary.LittleEndian.Uint16(b[j+2:]))
			if l < 4 || j+l > len(b) || typ&0xff00 != 0x0c00 {
				break
			}
			if typ == 0x0c03 && l >= 8 {
				var dvc uint16
				if l >= 10 && binary.LittleEndian.Uint16(b[j+6:]) >= 1 {
					dvc = binary.LittleEndian.Uint16(b[j+8:])
				}
				return binary.LittleEndian.Uint16(b[j+4:]), dvc
			}
			j += l
		}
	}
	return 0, 0
}

func (c *Conn) readX224() ([]byte, error) {
	p, err := readTPKT(c.r)
	if err != nil {
		return nil, err
	}
	if len(p) < 3 || p[1] != 0xf0 {
		return nil, errors.New("rdpconn: bad X.224 data")
	}
	return p[3:], nil
}

// sendData is an MCS send data request on the I/O channel.
func (c *Conn) sendData(payload []byte) error { return c.sendChannel(c.ioChannel, payload) }
func (c *Conn) sendChannel(channel uint16, payload []byte) error {
	b := []byte{0x64}
	b = binary.BigEndian.AppendUint16(b, c.userID-1001)
	b = binary.BigEndian.AppendUint16(b, channel)
	b = append(b, 0x70)
	b = append(b, perLen(len(payload))...)
	return c.write(x224Data(append(b, payload...)))
}

// readSlow reads the next slow-path PDU's data on a channel, skipping fast-path updates, which
// onFast gets when it isn't nil.
func (c *Conn) readPDU(onFast func([]byte) error) ([]byte, error) {
	for {
		var first [1]byte
		if _, err := io.ReadFull(c.r, first[:]); err != nil {
			return nil, err
		}
		if first[0] == 3 {
			c.r.buf = append([]byte{3}, c.r.buf...)
			p, err := c.readX224()
			if err != nil {
				return nil, err
			}
			if len(p) == 0 {
				continue
			}
			switch p[0] >> 2 {
			case 26: // send data indication
				if len(p) < 7 {
					return nil, errors.New("rdpconn: short data indication")
				}
				d := p[6:]
				if d[0]&0x80 != 0 {
					if len(d) < 2 {
						return nil, io.ErrUnexpectedEOF
					}
					d = d[2:]
				} else {
					d = d[1:]
				}
				channel := binary.BigEndian.Uint16(p[3:])
				if c.dvcChannel != 0 && channel == c.dvcChannel {
					if err := c.handleDVC(d); err != nil {
						return nil, err
					}
					continue
				}
				return d, nil
			case 8:
				return nil, errDisconnected
			}
			continue
		}
		// Fast-path.
		var lb [1]byte
		if _, err := io.ReadFull(c.r, lb[:]); err != nil {
			return nil, err
		}
		n, hl := int(lb[0]), 2
		if n&0x80 != 0 {
			var lb2 [1]byte
			if _, err := io.ReadFull(c.r, lb2[:]); err != nil {
				return nil, err
			}
			n, hl = (n&0x7f)<<8|int(lb2[0]), 3
		}
		if n < hl {
			return nil, errors.New("rdpconn: bad fast-path length")
		}
		body := make([]byte, n-hl)
		if _, err := io.ReadFull(c.r, body); err != nil {
			return nil, err
		}
		if first[0]&0xc0 != 0 {
			return nil, errors.New("rdpconn: encrypted fast-path not supported")
		}
		if onFast != nil {
			if err := onFast(body); err != nil {
				return nil, err
			}
		}
	}
}

var errDisconnected = errors.New("rdpconn: the server ended the session")

// Client info: who signs in.

func (c *Conn) sendInfo(domain, user, password string) error {
	le16 := binary.LittleEndian.AppendUint16
	le32 := binary.LittleEndian.AppendUint32
	d, u, p := utf16le(domain), utf16le(user), utf16le(password)
	b := le16(nil, 0x0040) // SEC_INFO_PKT
	b = le16(b, 0)
	b = le32(b, 0)
	// mouse, no Ctrl+Alt+Del screen, autologon, unicode, maximise shell, Windows key
	b = le32(b, 0x0001|0x0002|0x0008|0x0010|0x0020|0x0100)
	for _, f := range [][]byte{d, u, p, nil, nil} {
		b = le16(b, uint16(len(f)))
	}
	for _, f := range [][]byte{d, u, p, nil, nil} {
		b = append(append(b, f...), 0, 0)
	}
	addr := utf16le("0.0.0.0")
	b = le16(b, 2)
	b = le16(b, uint16(len(addr)+2))
	b = append(append(b, addr...), 0, 0)
	dir := utf16le(`C:\Windows\System32\mstscax.dll`)
	b = le16(b, uint16(len(dir)+2))
	b = append(append(b, dir...), 0, 0)
	b = append(b, make([]byte, 172)...) // time zone: UTC
	b = le32(b, 0)
	b = le32(b, 0x1|0x4|0x8|0x20) // no wallpaper, menu animations, themes, cursor shadow
	b = le16(b, 0)
	return c.sendData(b)
}

// Licensing, capabilities and the finalization sequence.

const (
	pduDemandActive  = 1
	pduConfirmActive = 3
	pduDeactivateAll = 6
	pduData          = 7
)

func (c *Conn) activate() error {
	// The licensing PDU first, then Demand Active.
	for {
		d, err := c.readPDU(nil)
		if err != nil {
			return err
		}
		// A Share Control header starts with totalLength, which can have
		// SEC_LICENSE_PKT (0x80) set. Identify it by length and version/type
		// before interpreting the first word as Security Header flags.
		if len(d) >= 6 && int(binary.LittleEndian.Uint16(d)) == len(d) && binary.LittleEndian.Uint16(d[2:])&0xfff0 == 0x10 {
			if typ, body, ok := shareControl(d); ok && typ == pduDemandActive {
				return c.confirmActive(body)
			}
			continue
		}
		if len(d) >= 4 && binary.LittleEndian.Uint16(d)&0x0080 != 0 {
			if err := checkLicense(d[4:]); err != nil {
				return err
			}
		}
	}
}

func checkLicense(b []byte) error {
	if len(b) < 4 {
		return errors.New("rdpconn: short licensing PDU")
	}
	switch b[0] {
	case 0xff: // error alert; STATUS_VALID_CLIENT is the usual "no licence needed"
		if len(b) < 8 {
			return errors.New("rdpconn: short licence status")
		}
		if code := binary.LittleEndian.Uint32(b[4:]); code != 7 {
			return fmt.Errorf("rdpconn: server reported licence error 0x%08X", code)
		}
		return nil
	case 0x03: // new licence
		return nil
	}
	return fmt.Errorf("rdpconn: unsupported Remote Desktop licensing message 0x%02X", b[0])
}

// shareControl splits a share control header: the PDU type and what follows the header.
func shareControl(d []byte) (typ uint16, body []byte, ok bool) {
	if len(d) < 6 {
		return 0, nil, false
	}
	l := int(binary.LittleEndian.Uint16(d))
	if l == 0x8000 || l > len(d) || l < 6 {
		l = len(d)
	}
	return binary.LittleEndian.Uint16(d[2:]) & 0x0f, d[6:l], true
}

func capSet(typ uint16, body []byte) []byte {
	b := binary.LittleEndian.AppendUint16(nil, typ)
	b = binary.LittleEndian.AppendUint16(b, uint16(4+len(body)))
	return append(b, body...)
}

func (c *Conn) capabilities() [][]byte {
	le16 := binary.LittleEndian.AppendUint16
	le32 := binary.LittleEndian.AppendUint32
	general := le16(nil, 1)
	general = le16(general, 3)
	general = le16(general, 0x200)
	general = le16(general, 0)
	general = le16(general, 0)
	general = le16(general, 0x0001|0x0004|0x0400) // fast-path output, long credentials, no bitmap compression header
	general = le16(general, 0)
	general = le16(general, 0)
	general = le16(general, 0)
	general = append(general, 1, 1)

	bitmap := le16(nil, 32)
	bitmap = le16(bitmap, 1)
	bitmap = le16(bitmap, 1)
	bitmap = le16(bitmap, 1)
	bitmap = le16(bitmap, uint16(c.o.Width))
	bitmap = le16(bitmap, uint16(c.o.Height))
	bitmap = le16(bitmap, 0)
	bitmap = le16(bitmap, 1)         // desktop resize
	bitmap = le16(bitmap, 1)         // compression
	bitmap = append(bitmap, 0, 0x08) // high colour flags; skip alpha (no colour loss, no subsampling)
	bitmap = le16(bitmap, 1)
	bitmap = le16(bitmap, 0)

	order := make([]byte, 16+4)
	order = le16(order, 1)
	order = le16(order, 20)
	order = le16(order, 0)
	order = le16(order, 1)
	order = le16(order, 0)
	// MS-RDPBCGR 2.2.7.1.3 requires NEGOTIATEORDERSUPPORT and
	// ZEROBOUNDSDELTASSUPPORT even when the orderSupport array is empty.
	order = le16(order, 0x0002|0x0008|0x0020)
	order = append(order, make([]byte, 32)...)
	order = le16(order, 0)
	order = le16(order, 0)
	order = le32(order, 0)
	order = le32(order, 480*480)
	order = le16(order, 0)
	order = le16(order, 0)
	order = le16(order, 0)
	order = le16(order, 0)

	input := le16(nil, 0x0001|0x0004|0x0010|0x0020) // scan codes, extended mouse, Unicode, fast-path
	input = le16(input, 0)
	input = le32(input, 0x409)
	input = le32(input, 4)
	input = le32(input, 0)
	input = le32(input, 12)
	input = append(input, make([]byte, 64)...)

	return [][]byte{
		capSet(1, general),
		capSet(2, bitmap),
		capSet(3, order),
		capSet(4, make([]byte, 36)),       // bitmap cache rev. 1: none
		capSet(8, le16(le16(nil, 1), 20)), // pointer
		capSet(13, input),
		capSet(15, le32(nil, 0)),                           // brush
		capSet(16, make([]byte, 48)),                       // glyph cache: none
		capSet(17, make([]byte, 8)),                        // offscreen cache: none
		capSet(20, le32(nil, 0)),                           // virtual channels
		capSet(12, le32(nil, 0)),                           // sound
		capSet(14, le32(nil, 1)),                           // font
		capSet(5, le16(le16(le16(le16(nil, 0), 0), 2), 2)), // control
		capSet(7, make([]byte, 8)),                         // activation
		capSet(9, le32(nil, 0)),                            // share
		capSet(26, le32(nil, 0x3fffff)),                    // multifragment update
	}
}

func (c *Conn) confirmActive(body []byte) error {
	if len(body) < 8 {
		return errors.New("rdpconn: short Demand Active")
	}
	c.shareID = binary.LittleEndian.Uint32(body)
	// The desktop size the server chose, from its bitmap capability.
	srcLen := int(binary.LittleEndian.Uint16(body[4:]))
	w, h := c.o.Width, c.o.Height
	if caps := body[8:]; len(caps) > srcLen+4 {
		caps = caps[srcLen+4:]
		for len(caps) >= 4 {
			typ := binary.LittleEndian.Uint16(caps)
			l := int(binary.LittleEndian.Uint16(caps[2:]))
			if l < 4 || l > len(caps) {
				break
			}
			if typ == 2 && l >= 16 {
				w = int(binary.LittleEndian.Uint16(caps[12:]))
				h = int(binary.LittleEndian.Uint16(caps[14:]))
			}
			caps = caps[l:]
		}
	}
	if w <= 0 || h <= 0 || int64(w)*int64(h) > 64<<20 {
		return errors.New("rdpconn: invalid desktop size")
	}
	c.o.Width, c.o.Height = w, h
	c.mu.Lock()
	if c.fb == nil || c.fb.Rect.Dx() != w || c.fb.Rect.Dy() != h {
		c.fb = image.NewRGBA(image.Rect(0, 0, w, h))
		for i := 3; i < len(c.fb.Pix); i += 4 {
			c.fb.Pix[i] = 255
		}
	}
	c.mu.Unlock()

	caps := c.capabilities()
	var all []byte
	for _, cs := range caps {
		all = append(all, cs...)
	}
	src := []byte("MSTSC\x00")
	b := binary.LittleEndian.AppendUint32(nil, c.shareID)
	b = binary.LittleEndian.AppendUint16(b, 0x03ea)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(src)))
	b = binary.LittleEndian.AppendUint16(b, uint16(4+len(all)))
	b = append(b, src...)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(caps)))
	b = binary.LittleEndian.AppendUint16(b, 0)
	b = append(b, all...)
	if err := c.sendData(c.shareControlPDU(pduConfirmActive, b)); err != nil {
		return err
	}
	// Synchronize, cooperate, request control, font list.
	le16 := binary.LittleEndian.AppendUint16
	for _, p := range []struct {
		typ  byte
		body []byte
	}{
		{0x1f, le16(le16(nil, 1), 0x03ea)},
		{0x14, append(le16(le16(nil, 4), 0), 0, 0, 0, 0)},
		{0x14, append(le16(le16(nil, 1), 0), 0, 0, 0, 0)},
		{0x27, le16(le16(le16(le16(nil, 0), 0), 3), 0x32)},
	} {
		if err := c.sendData(c.dataPDU(p.typ, p.body)); err != nil {
			return err
		}
	}
	return nil
}

func (c *Conn) shareControlPDU(typ uint16, body []byte) []byte {
	b := binary.LittleEndian.AppendUint16(nil, uint16(6+len(body)))
	b = binary.LittleEndian.AppendUint16(b, typ|0x10)
	b = binary.LittleEndian.AppendUint16(b, c.userID)
	return append(b, body...)
}

func (c *Conn) dataPDU(typ2 byte, body []byte) []byte {
	b := binary.LittleEndian.AppendUint32(nil, c.shareID)
	b = append(b, 0, 1)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(body)+4))
	b = append(b, typ2, 0, 0, 0)
	return c.shareControlPDU(pduData, append(b, body...))
}

// The screen.

// Size is the desktop's size.
func (c *Conn) Size() (w, h int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fb == nil {
		return 0, 0
	}
	return c.fb.Rect.Dx(), c.fb.Rect.Dy()
}

// Snapshot calls f with the screen, unchanged while f runs.
func (c *Conn) Snapshot(f func(*image.RGBA)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(c.fb)
}

// Close ends the session.
func (c *Conn) Close() error {
	if c.c != nil {
		_ = c.write(x224Data([]byte{0x21, 0x80})) // disconnect provider ultimatum: user requested
		return c.c.Close()
	}
	return c.raw.Close()
}

// ErrorInfo is the reason the server gave for ending the session, when it gave one.
type ErrorInfo uint32

func (e ErrorInfo) Error() string {
	switch e {
	case 1, 2:
		return "rdpconn: the session was ended by an administrator or another tool"
	case 3:
		return "rdpconn: the session was idle too long"
	case 5:
		return "rdpconn: another device signed in to this account"
	case 12:
		return "rdpconn: the user signed out"
	case 0x10ea:
		return "rdpconn: the server rejected the client's RDP capabilities (0x10EA)"
	}
	return fmt.Sprintf("rdpconn: the server ended the session (0x%X)", uint32(e))
}

// Run reads updates until the session ends, calling onUpdate with each changed rectangle.
func (c *Conn) Run(onUpdate func(image.Rectangle)) error {
	var reason error
	fast := func(b []byte) error { return c.fastPath(b, onUpdate) }
	for {
		d, err := c.readPDU(fast)
		if err != nil {
			// Windows may reset the TCP connection immediately after Set Error Info.
			if reason != nil {
				return reason
			}
			return err
		}
		typ, body, ok := shareControl(d)
		if !ok {
			continue
		}
		switch typ {
		case pduDemandActive:
			if err := c.confirmActive(body); err != nil {
				return err
			}
			w, h := c.Size()
			onUpdate(image.Rect(0, 0, w, h))
		case pduData:
			if len(body) < 12 {
				continue
			}
			typ2, data := body[8], body[12:]
			switch typ2 {
			case 0x02: // update
				if len(data) >= 2 && binary.LittleEndian.Uint16(data) == 1 {
					if err := c.bitmapUpdate(data, onUpdate); err != nil {
						return err
					}
				}
			case 0x2f: // error info
				if len(data) >= 4 {
					if code := binary.LittleEndian.Uint32(data); code != 0 {
						reason = ErrorInfo(code)
					}
				}
			}
		}
	}
}

func (c *Conn) fastPath(b []byte, onUpdate func(image.Rectangle)) error {
	for len(b) >= 3 {
		hdr := b[0]
		b = b[1:]
		if hdr&0xc0 != 0 { // compressed: not asked for
			if len(b) < 1 {
				return nil
			}
			if b[0] != 0 {
				return errors.New("rdpconn: compressed fast-path update")
			}
			b = b[1:]
		}
		if len(b) < 2 {
			return nil
		}
		n := int(binary.LittleEndian.Uint16(b))
		b = b[2:]
		if n > len(b) {
			return errors.New("rdpconn: short fast-path update")
		}
		data := b[:n]
		b = b[n:]
		code, frag := hdr&0x0f, (hdr>>4)&3
		switch frag {
		case 2: // first
			c.frag = append(c.frag[:0], data...)
			continue
		case 3: // next
			c.frag = append(c.frag, data...)
			continue
		case 1: // last
			data = append(c.frag, data...)
			c.frag = nil
		}
		if code == 1 { // bitmap
			if err := c.bitmapUpdate(data, onUpdate); err != nil {
				return err
			}
		}
	}
	return nil
}

// bitmapUpdate draws a TS_UPDATE_BITMAP_DATA (starting at its update type).
func (c *Conn) bitmapUpdate(b []byte, onUpdate func(image.Rectangle)) error {
	if len(b) < 4 {
		return nil
	}
	count := int(binary.LittleEndian.Uint16(b[2:]))
	b = b[4:]
	for i := 0; i < count; i++ {
		if len(b) < 18 {
			return errors.New("rdpconn: short bitmap data")
		}
		var h struct {
			Left, Top, Right, Bottom, Width, Height, Bpp, Flags, Len uint16
		}
		_ = binary.Read(bytes.NewReader(b[:18]), binary.LittleEndian, &h)
		b = b[18:]
		if int(h.Len) > len(b) {
			return errors.New("rdpconn: short bitmap")
		}
		data := b[:h.Len]
		b = b[h.Len:]
		if h.Flags&0x1 != 0 && h.Flags&0x400 == 0 && len(data) >= 8 {
			data = data[8:] // compressed data header
		}
		w, ht := int(h.Width), int(h.Height)
		var px []byte // BGRA, top-down
		var err error
		switch {
		case h.Bpp != 32:
			return fmt.Errorf("rdpconn: %d-bit colour isn't supported; allow 32-bit colour on the server", h.Bpp)
		case h.Flags&0x1 != 0:
			px, err = planarDecode(data, w, ht)
		default:
			px, err = rawBottomUp(data, w, ht)
		}
		if err != nil {
			return err
		}
		dst := image.Rect(int(h.Left), int(h.Top), int(h.Right)+1, int(h.Bottom)+1)
		c.mu.Lock()
		blit(c.fb, dst, px, w)
		c.mu.Unlock()
		if onUpdate != nil {
			onUpdate(dst.Intersect(c.fb.Rect))
		}
	}
	return nil
}

// rawBottomUp turns uncompressed 32-bit rows (bottom row first) into top-down BGRA.
func rawBottomUp(data []byte, w, h int) ([]byte, error) {
	stride := w * 4
	if len(data) < stride*h {
		return nil, errors.New("rdpconn: short raw bitmap")
	}
	out := make([]byte, stride*h)
	for y := 0; y < h; y++ {
		copy(out[y*stride:], data[(h-1-y)*stride:(h-y)*stride])
	}
	return out, nil
}

// blit puts top-down BGRA pixels (w wide) at dst's corner, clipped to dst and the screen.
func blit(fb *image.RGBA, dst image.Rectangle, px []byte, w int) {
	r := dst.Intersect(fb.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		sy := y - dst.Min.Y
		for x := r.Min.X; x < r.Max.X; x++ {
			sx := x - dst.Min.X
			if sx >= w {
				break
			}
			s := (sy*w + sx) * 4
			if s+3 >= len(px) {
				return
			}
			o := fb.PixOffset(x, y)
			fb.Pix[o], fb.Pix[o+1], fb.Pix[o+2], fb.Pix[o+3] = px[s+2], px[s+1], px[s], 255
		}
	}
}
