// Package vncconn is a VNC (RFB 3.3–3.8) client for showing a computer that doesn't run SnowRemote:
// macOS Screen Sharing, x11vnc, TigerVNC, a Raspberry Pi.
//
// It signs in with no password, the classic VNC password (DES challenge), or Apple's own
// (security type 30: Diffie-Hellman, then the user name and password under AES), which macOS Screen
// Sharing asks for. It keeps the whole screen as RGBA, from Raw, CopyRect and ZRLE updates, and sends
// the pointer and keys.
package vncconn

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/aes"
	"crypto/des"
	"crypto/md5"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"math/big"
	"net"
	"strings"
	"sync"
	"time"
)

// Security types.
const (
	secNone  = 1
	secVNC   = 2
	secApple = 30
)

// Encodings asked for.
const (
	encRaw         = 0
	encCopyRect    = 1
	encZRLE        = 16
	encDesktopSize = -223
)

// Errors for the user to act on.
var (
	// ErrAuth: the server refused the password (or user name).
	ErrAuth = errors.New("vncconn: the server refused the sign-in")
	// ErrNeedPassword: the server wants a password and none was given.
	ErrNeedPassword = errors.New("vncconn: a password is needed")
	// ErrNoSecurity: the server offered no way of signing in this client knows.
	ErrNoSecurity = errors.New("vncconn: no supported way to sign in")
)

// Options are how to sign in.
type Options struct {
	User     string // for Apple's sign-in (macOS); others ignore it
	Password string
}

// Conn is a signed-in VNC session.
type Conn struct {
	c    net.Conn
	r    *bufio.Reader
	wmu  sync.Mutex
	Name string

	mu      sync.Mutex
	layout  desktopLayout
	fb      *image.RGBA
	zr      *bufio.Reader // ZRLE's one zlib stream, for the whole session
	zfeed   chan []byte
	zpipe   *io.PipeReader
	buttons uint8
}

// Handshake signs in over c (a connection to the server's VNC port) and reads the screen's size.
func Handshake(c net.Conn, o Options) (*Conn, error) {
	v := &Conn{c: c, r: bufio.NewReaderSize(c, 64*1024)}
	if err := v.handshake(o); err != nil {
		return nil, err
	}
	return v, nil
}

// Dial connects with dial (such as tailnet.Dial's) and signs in.
func Dial(ctx context.Context, dial func(ctx context.Context, network, addr string) (net.Conn, error), addr string, o Options) (*Conn, error) {
	c, err := dial(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}
	v, err := Handshake(c, o)
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	_ = c.SetDeadline(time.Time{})
	return v, nil
}

func (v *Conn) handshake(o Options) error {
	var ver [12]byte
	if _, err := io.ReadFull(v.r, ver[:]); err != nil {
		return err
	}
	var major, minor int
	if _, err := fmt.Sscanf(string(ver[:]), "RFB %03d.%03d\n", &major, &minor); err != nil || major != 3 {
		return fmt.Errorf("vncconn: not a VNC server (%q)", strings.TrimSpace(string(ver[:])))
	}
	// Apple's server says 3.889; it speaks 3.8.
	if minor >= 8 {
		minor = 8
	} else if minor >= 7 {
		minor = 7
	} else {
		minor = 3
	}
	if _, err := fmt.Fprintf(v.c, "RFB 003.%03d\n", minor); err != nil {
		return err
	}
	var sec uint32
	if minor == 3 {
		if err := binary.Read(v.r, binary.BigEndian, &sec); err != nil {
			return err
		}
		if sec == 0 {
			return v.failure()
		}
	} else {
		n, err := v.r.ReadByte()
		if err != nil {
			return err
		}
		if n == 0 {
			return v.failure()
		}
		types := make([]byte, n)
		if _, err := io.ReadFull(v.r, types); err != nil {
			return err
		}
		sec = uint32(pickSecurity(types, o))
		if sec == 0 {
			return ErrNoSecurity
		}
		if _, err := v.c.Write([]byte{byte(sec)}); err != nil {
			return err
		}
	}
	switch sec {
	case secNone:
	case secVNC:
		if o.Password == "" {
			return ErrNeedPassword
		}
		var ch [16]byte
		if _, err := io.ReadFull(v.r, ch[:]); err != nil {
			return err
		}
		if _, err := v.c.Write(vncAuthResponse(o.Password, ch)); err != nil {
			return err
		}
	case secApple:
		if o.Password == "" {
			return ErrNeedPassword
		}
		if err := v.appleAuth(o); err != nil {
			return err
		}
	default:
		return ErrNoSecurity
	}
	if sec != secNone || minor == 8 {
		var res uint32
		if err := binary.Read(v.r, binary.BigEndian, &res); err != nil {
			return err
		}
		if res != 0 {
			if minor == 8 {
				_ = v.failure()
			}
			return ErrAuth
		}
	}
	// ClientInit: share the desktop with whoever else is watching.
	if _, err := v.c.Write([]byte{1}); err != nil {
		return err
	}
	var si struct {
		W, H uint16
		PF   [16]byte
		N    uint32
	}
	if err := binary.Read(v.r, binary.BigEndian, &si); err != nil {
		return err
	}
	if si.N > 1<<16 {
		return errors.New("vncconn: bad server name")
	}
	name := make([]byte, si.N)
	if _, err := io.ReadFull(v.r, name); err != nil {
		return err
	}
	v.Name = string(name)
	v.fb = image.NewRGBA(image.Rect(0, 0, int(si.W), int(si.H)))
	// 32-bit true colour, little-endian, red in the low byte… as R,G,B in bytes 0..2: shifts 0,8,16.
	pf := []byte{0, 0, 0, 0, 32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 0, 8, 16, 0, 0, 0}
	enc := []int32{encZRLE, encCopyRect, encRaw, encExtendedDesktopSize, encDesktopSize}
	msg := []byte{2, 0}
	msg = binary.BigEndian.AppendUint16(msg, uint16(len(enc)))
	for _, e := range enc {
		msg = binary.BigEndian.AppendUint32(msg, uint32(e))
	}
	return v.write(append(pf, msg...))
}

// pickSecurity is the type to use of those offered: Apple's when there is a user name (Macs refuse
// the plain VNC password unless it was set up), then the VNC password, then none.
func pickSecurity(types []byte, o Options) byte {
	has := func(t byte) bool { return bytes.IndexByte(types, t) >= 0 }
	switch {
	case has(secApple) && (o.User != "" || !has(secVNC) && !has(secNone)):
		return secApple
	case has(secVNC) && (o.Password != "" || !has(secNone)):
		return secVNC
	case has(secNone):
		return secNone
	case has(secApple):
		return secApple
	}
	return 0
}

func (v *Conn) failure() error {
	var n uint32
	if err := binary.Read(v.r, binary.BigEndian, &n); err != nil || n > 4096 {
		return errors.New("vncconn: the server refused the connection")
	}
	b := make([]byte, n)
	_, _ = io.ReadFull(v.r, b)
	return fmt.Errorf("vncconn: the server refused: %s", b)
}

// vncAuthResponse is the challenge encrypted with DES, the password (8 bytes at most) as the key with
// each byte's bits reversed.
func vncAuthResponse(password string, ch [16]byte) []byte {
	var key [8]byte
	copy(key[:], password)
	for i, b := range key {
		var r byte
		for j := 0; j < 8; j++ {
			r |= (b >> j & 1) << (7 - j)
		}
		key[i] = r
	}
	blk, _ := des.NewCipher(key[:])
	out := make([]byte, 16)
	blk.Encrypt(out[:8], ch[:8])
	blk.Encrypt(out[8:], ch[8:])
	return out
}

// appleAuth is security type 30: the server sends a Diffie-Hellman generator, prime and its public
// value; the MD5 of the shared secret is an AES-128 key for 64 bytes of user name and 64 of password.
func (v *Conn) appleAuth(o Options) error {
	var hdr struct{ G, KeyLen uint16 }
	if err := binary.Read(v.r, binary.BigEndian, &hdr); err != nil {
		return err
	}
	if hdr.KeyLen == 0 || hdr.KeyLen > 1024 {
		return errors.New("vncconn: bad Apple sign-in")
	}
	buf := make([]byte, 2*int(hdr.KeyLen))
	if _, err := io.ReadFull(v.r, buf); err != nil {
		return err
	}
	resp, err := appleResponse(o, hdr.G, buf[:hdr.KeyLen], buf[hdr.KeyLen:])
	if err != nil {
		return err
	}
	_, err = v.c.Write(resp)
	return err
}

func appleResponse(o Options, g uint16, primeB, serverPubB []byte) ([]byte, error) {
	keyLen := len(primeB)
	p := new(big.Int).SetBytes(primeB)
	priv, err := rand.Int(rand.Reader, p)
	if err != nil {
		return nil, err
	}
	pub := new(big.Int).Exp(big.NewInt(int64(g)), priv, p)
	shared := new(big.Int).Exp(new(big.Int).SetBytes(serverPubB), priv, p)
	key := md5.Sum(shared.FillBytes(make([]byte, keyLen)))
	creds := make([]byte, 128)
	_, _ = rand.Read(creds)
	putCString(creds[:64], o.User)
	putCString(creds[64:], o.Password)
	blk, _ := aes.NewCipher(key[:])
	for i := 0; i < len(creds); i += 16 {
		blk.Encrypt(creds[i:i+16], creds[i:i+16])
	}
	return append(creds, pub.FillBytes(make([]byte, keyLen))...), nil
}

func putCString(dst []byte, s string) {
	n := copy(dst[:len(dst)-1], s)
	dst[n] = 0
}

func (v *Conn) write(b []byte) error {
	v.wmu.Lock()
	defer v.wmu.Unlock()
	_, err := v.c.Write(b)
	return err
}

// Size is the screen's size.
func (v *Conn) Size() (w, h int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.fb.Rect.Dx(), v.fb.Rect.Dy()
}

// Snapshot calls f with the screen, which stays unchanged while f runs.
func (v *Conn) Snapshot(f func(*image.RGBA)) {
	v.mu.Lock()
	defer v.mu.Unlock()
	f(v.fb)
}

// RequestUpdate asks for what changed (incremental) or the whole screen.
func (v *Conn) RequestUpdate(incremental bool) error {
	w, h := v.Size()
	b := []byte{3, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	if incremental {
		b[1] = 1
	}
	binary.BigEndian.PutUint16(b[6:], uint16(w))
	binary.BigEndian.PutUint16(b[8:], uint16(h))
	return v.write(b)
}

// Pointer moves the pointer to (x, y) in screen pixels with buttons held (bit 0 left, 1 middle,
// 2 right, 3/4 wheel up/down).
func (v *Conn) Pointer(x, y int, buttons uint8) error {
	w, h := v.Size()
	x, y = clamp(x, 0, w-1), clamp(y, 0, h-1)
	b := []byte{5, buttons, 0, 0, 0, 0}
	binary.BigEndian.PutUint16(b[2:], uint16(x))
	binary.BigEndian.PutUint16(b[4:], uint16(y))
	return v.write(b)
}

// Key presses or releases an X keysym.
func (v *Conn) Key(keysym uint32, down bool) error {
	b := []byte{4, 0, 0, 0, 0, 0, 0, 0}
	if down {
		b[1] = 1
	}
	binary.BigEndian.PutUint32(b[4:], keysym)
	return v.write(b)
}

// Close ends the session.
func (v *Conn) Close() error {
	err := v.c.Close()
	if v.zpipe != nil {
		_ = v.zpipe.Close()
	}
	return err
}

// Run reads the server's messages until the connection ends, asking for updates as it goes and
// calling onUpdate with the changed rectangle when new pixels are available.
func (v *Conn) Run(onUpdate func(image.Rectangle)) error {
	if err := v.RequestUpdate(false); err != nil {
		return err
	}
	for {
		t, err := v.r.ReadByte()
		if err != nil {
			return err
		}
		switch t {
		case 0:
			dirty, resized, err := v.readUpdate()
			if err != nil {
				return err
			}
			// DesktopSize replaces the framebuffer. Keep the previous picture on
			// screen and request all pixels, including unchanged areas.
			if !resized && !dirty.Empty() && onUpdate != nil {
				onUpdate(dirty)
			}
			if err := v.RequestUpdate(!resized); err != nil {
				return err
			}
		case 1: // colour map: not asked for (true colour); skip it
			var hdr struct {
				Pad      byte
				First, N uint16
			}
			if err := binary.Read(v.r, binary.BigEndian, &hdr); err != nil {
				return err
			}
			if _, err := v.r.Discard(int(hdr.N) * 6); err != nil {
				return err
			}
		case 2: // bell
		case 3: // cut text
			var hdr struct {
				Pad [3]byte
				N   uint32
			}
			if err := binary.Read(v.r, binary.BigEndian, &hdr); err != nil {
				return err
			}
			if _, err := v.r.Discard(int(hdr.N)); err != nil {
				return err
			}
		default:
			return fmt.Errorf("vncconn: unknown server message %d", t)
		}
	}
}

func (v *Conn) readUpdate() (image.Rectangle, bool, error) {
	var hdr struct {
		Pad byte
		N   uint16
	}
	if err := binary.Read(v.r, binary.BigEndian, &hdr); err != nil {
		return image.Rectangle{}, false, err
	}
	var dirty image.Rectangle
	var resized bool
	for i := 0; i < int(hdr.N); i++ {
		var rh struct {
			X, Y, W, H uint16
			Enc        int32
		}
		if err := binary.Read(v.r, binary.BigEndian, &rh); err != nil {
			return dirty, resized, err
		}
		r := image.Rect(int(rh.X), int(rh.Y), int(rh.X)+int(rh.W), int(rh.Y)+int(rh.H))
		var err error
		switch rh.Enc {
		case encRaw:
			err = v.readRaw(r)
		case encCopyRect:
			err = v.readCopyRect(r)
		case encZRLE:
			err = v.readZRLE(r)
		case encExtendedDesktopSize:
			changed, err := v.extendedSize(rh.X, rh.Y, rh.W, rh.H)
			if err != nil {
				return dirty, resized, err
			}
			resized = resized || changed
			continue
		case encDesktopSize:
			resized = true
			v.mu.Lock()
			v.layout = desktopLayout{}
			v.fb = image.NewRGBA(image.Rect(0, 0, int(rh.W), int(rh.H)))
			v.mu.Unlock()
			r = image.Rect(0, 0, int(rh.W), int(rh.H))
		default:
			return dirty, resized, fmt.Errorf("vncconn: unasked-for encoding %d", rh.Enc)
		}
		if err != nil {
			return dirty, resized, err
		}
		dirty = dirty.Union(r)
	}
	return dirty, resized, nil
}

func (v *Conn) readRaw(r image.Rectangle) error {
	row := make([]byte, r.Dx()*4)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		if _, err := io.ReadFull(v.r, row); err != nil {
			return err
		}
		v.mu.Lock()
		v.putRow(r.Min.X, y, row, 4)
		v.mu.Unlock()
	}
	return nil
}

// putRow copies pixels of bpp bytes (R, G, B first) into the screen at (x, y), clipped to it.
func (v *Conn) putRow(x, y int, px []byte, bpp int) {
	fb := v.fb
	if y < 0 || y >= fb.Rect.Dy() {
		return
	}
	n := len(px) / bpp
	for i := 0; i < n; i++ {
		xx := x + i
		if xx < 0 || xx >= fb.Rect.Dx() {
			continue
		}
		o := fb.PixOffset(xx, y)
		fb.Pix[o], fb.Pix[o+1], fb.Pix[o+2], fb.Pix[o+3] = px[i*bpp], px[i*bpp+1], px[i*bpp+2], 255
	}
}

func (v *Conn) readCopyRect(r image.Rectangle) error {
	var src struct{ X, Y uint16 }
	if err := binary.Read(v.r, binary.BigEndian, &src); err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	from := image.Rect(int(src.X), int(src.Y), int(src.X)+r.Dx(), int(src.Y)+r.Dy())
	if !from.In(v.fb.Rect) || !r.In(v.fb.Rect) {
		return nil
	}
	tmp := image.NewRGBA(from)
	for y := from.Min.Y; y < from.Max.Y; y++ {
		copy(tmp.Pix[tmp.PixOffset(from.Min.X, y):], v.fb.Pix[v.fb.PixOffset(from.Min.X, y):v.fb.PixOffset(from.Max.X, y)])
	}
	for y := 0; y < r.Dy(); y++ {
		copy(v.fb.Pix[v.fb.PixOffset(r.Min.X, r.Min.Y+y):], tmp.Pix[tmp.PixOffset(from.Min.X, from.Min.Y+y):tmp.PixOffset(from.Max.X, from.Min.Y+y)])
	}
	return nil
}

func (v *Conn) readZRLE(r image.Rectangle) error {
	var n uint32
	if err := binary.Read(v.r, binary.BigEndian, &n); err != nil {
		return err
	}
	if n > 64<<20 {
		return errors.New("vncconn: ZRLE rectangle too big")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(v.r, data); err != nil {
		return err
	}
	if v.zfeed == nil {
		// ZRLE is one zlib stream for the whole session, each rectangle's part ending in a sync flush.
		// A goroutine feeds the parts in order through a pipe, so the inflater waits for the next part
		// instead of failing at the end of this one.
		pr, pw := io.Pipe()
		v.zfeed = make(chan []byte, 16)
		go func() {
			for b := range v.zfeed {
				if _, err := pw.Write(b); err != nil {
					return
				}
			}
			_ = pw.Close()
		}()
		v.zpipe = pr
	}
	v.zfeed <- data
	if v.zr == nil {
		zr, err := zlib.NewReader(v.zpipe)
		if err != nil {
			return err
		}
		v.zr = bufio.NewReaderSize(zr, 64*1024)
	}
	return v.decodeZRLE(v.zr, r)
}

func (v *Conn) decodeZRLE(zr *bufio.Reader, r image.Rectangle) error {
	cpix := make([]byte, 3)
	readPix := func() ([]byte, error) {
		_, err := io.ReadFull(zr, cpix)
		return []byte{cpix[0], cpix[1], cpix[2]}, err
	}
	tile := make([]byte, 64*64*3)
	for ty := r.Min.Y; ty < r.Max.Y; ty += 64 {
		for tx := r.Min.X; tx < r.Max.X; tx += 64 {
			tw, th := min(64, r.Max.X-tx), min(64, r.Max.Y-ty)
			sub, err := zr.ReadByte()
			if err != nil {
				return err
			}
			px := tile[:tw*th*3]
			switch {
			case sub == 0:
				if _, err := io.ReadFull(zr, px); err != nil {
					return err
				}
			case sub == 1:
				c, err := readPix()
				if err != nil {
					return err
				}
				for i := 0; i < tw*th; i++ {
					copy(px[i*3:], c)
				}
			case sub >= 2 && sub <= 16:
				pal := make([][]byte, sub)
				for i := range pal {
					if pal[i], err = readPix(); err != nil {
						return err
					}
				}
				bits := 4
				switch {
				case sub == 2:
					bits = 1
				case sub <= 4:
					bits = 2
				}
				for y := 0; y < th; y++ {
					var cur byte
					left := 0
					for x := 0; x < tw; x++ {
						if left == 0 {
							if cur, err = zr.ReadByte(); err != nil {
								return err
							}
							left = 8
						}
						left -= bits
						idx := int(cur>>left) & (1<<bits - 1)
						if idx >= len(pal) {
							idx = 0
						}
						copy(px[(y*tw+x)*3:], pal[idx])
					}
				}
			case sub == 128 || sub >= 130:
				var pal [][]byte
				if sub >= 130 {
					pal = make([][]byte, sub-128)
					for i := range pal {
						if pal[i], err = readPix(); err != nil {
							return err
						}
					}
				}
				for i := 0; i < tw*th; {
					var c []byte
					run := 1
					if pal == nil {
						if c, err = readPix(); err != nil {
							return err
						}
						if run, err = readRun(zr); err != nil {
							return err
						}
					} else {
						b, err := zr.ReadByte()
						if err != nil {
							return err
						}
						c = pal[int(b&0x7f)%len(pal)]
						if b&0x80 != 0 {
							if run, err = readRun(zr); err != nil {
								return err
							}
						}
					}
					for ; run > 0 && i < tw*th; run-- {
						copy(px[i*3:], c)
						i++
					}
				}
			default:
				return fmt.Errorf("vncconn: bad ZRLE tile %d", sub)
			}
			v.mu.Lock()
			for y := 0; y < th; y++ {
				v.putRow(tx, ty+y, px[y*tw*3:(y+1)*tw*3], 3)
			}
			v.mu.Unlock()
		}
	}
	return nil
}

func readRun(r *bufio.Reader) (int, error) {
	n := 1
	for {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		n += int(b)
		if b != 255 {
			return n, nil
		}
	}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
