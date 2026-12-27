package transport

import (
	"crypto/rand"
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"

	"anyremote/internal/protocol"
)

// The picture's way when WebRTC finds none, as when the two ends reach each other only over Tailscale:
// media.go's packets in SRTP on the tailnet or the local network, rather than in the WebSocket, whose TCP holds everything behind a lost
// packet. WebRTC stays off the tailnet: it is for the way around it, which is quicker when it exists.
//
// Every packet uses SRTP, with fresh keys sent inside device-to-device TLS. The
// computer opens a socket when asked and tells its port over the WebSocket. The device sends empty
// packets there until pictures or probes come back; from the first the computer knows where to
// send. After that the device's packets are media reports, and an empty one now and then keeps
// firewalls on the way open.

const (
	udpHelloFast = 200 * time.Millisecond // until something comes back
	udpHelloSlow = 5 * time.Second
	udpHelloHard = 10 * time.Second // how long to keep that up
	udpMaxPacket = 2048
	udpWaiting   = 2048 // packets read but not looked at yet
)

// UDPSender is the computer's end.
type UDPSender struct {
	pc      net.PacketConn
	from    netip.Addr // the device's address: packets from others aren't even opened
	session *pictureSRTP

	mu sync.Mutex
	to net.Addr
	// Limit the SRTP sequence gap during outages. Once the media history
	// is exhausted send only probes until an authenticated report arrives.
	unanswered int
	media      *mediaSender // nil until the device is heard
	closed     bool
}

// NewUDPSender takes over pc and waits on it for the device at from.
func NewUDPSender(pc net.PacketConn, from netip.Addr) (*UDPSender, []byte, error) {
	params := make([]byte, 2*pictureParamsSize)
	if _, err := rand.Read(params); err != nil {
		return nil, nil, err
	}
	s, err := newPictureSRTP(params, true)
	if err != nil {
		return nil, nil, err
	}
	u := &UDPSender{pc: pc, from: from.Unmap(), session: s}
	go u.read()
	return u, params, nil
}

func (u *UDPSender) read() {
	buf := make([]byte, udpMaxPacket)
	for {
		n, addr, err := u.pc.ReadFrom(buf)
		if err != nil {
			if u.isClosed() || errors.Is(err, net.ErrClosed) {
				u.Close()
				return
			}
			time.Sleep(20 * time.Millisecond) // e.g. an ICMP answer to an earlier packet
			continue
		}
		ua, ok := addr.(*net.UDPAddr)
		if !ok || ua.AddrPort().Addr().Unmap() != u.from {
			continue
		}
		plain, err := u.session.unprotect(buf[:n])
		if err != nil {
			continue
		}
		u.mu.Lock()
		if u.closed {
			u.mu.Unlock()
			return
		}
		u.to = addr
		if len(plain) >= mediaReportHead {
			u.unanswered = 0
		}
		if u.media == nil {
			u.media = newMediaSender(u.write)
		}
		media := u.media
		u.mu.Unlock()
		media.onReport(plain)
	}
}

func (u *UDPSender) write(plain []byte) {
	u.mu.Lock()
	if len(plain) > 0 && plain[0] != mediaProbe {
		if u.unanswered >= mediaRing {
			u.mu.Unlock()
			return
		}
		u.unanswered++
	}
	to := u.to
	u.mu.Unlock()
	if packet, err := u.session.protect(plain); err == nil {
		_, _ = u.pc.WriteTo(packet, to)
	}
}

func (u *UDPSender) isClosed() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.closed
}

func (u *UDPSender) sender() *mediaSender {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.media
}

// Live says whether packets get there and reports come back.
func (u *UDPSender) Live() bool {
	u.mu.Lock()
	m, stalled := u.media, u.unanswered >= mediaRing
	u.mu.Unlock()
	return !stalled && m != nil && m.live()
}

// Ask and Look measure this way, see look.go.
func (u *UDPSender) Ask() {
	if m := u.sender(); m != nil {
		m.askNow()
	}
}

func (u *UDPSender) Look() Look {
	if m := u.sender(); m != nil {
		return m.look(time.Now())
	}
	return Look{}
}

// BufferedFramesBytes is how much of the pictures waits to leave.
func (u *UDPSender) BufferedFramesBytes() uint64 {
	if m := u.sender(); m != nil {
		return uint64(m.buffered())
	}
	return 0
}

// TakeLoss is how many packets were lost, of how many settled, since it was last asked.
func (u *UDPSender) TakeLoss() (lost, of int) {
	if m := u.sender(); m != nil {
		return m.takeLoss()
	}
	return 0, 0
}

// TrySendVideoFrame sends a frame, or returns ErrFrameSkipped with too much still waiting.
func (u *UDPSender) TrySendVideoFrame(vf protocol.VideoFrame) error {
	m := u.sender()
	if m == nil {
		return errors.New("no device on the udp socket yet")
	}
	return m.send(vf.WindowID, protocol.EncodeVideoFrame(vf), mediaIsKey(vf))
}

// Close ends it and closes the socket.
func (u *UDPSender) Close() {
	u.mu.Lock()
	media, was := u.media, u.closed
	u.closed = true
	u.mu.Unlock()
	if was {
		return
	}
	if media != nil {
		media.close()
	}
	_ = u.pc.Close()
}

// UDPReceiver is the device's end.
type UDPReceiver struct {
	conn    net.Conn
	session *pictureSRTP
	stop    chan struct{}
	once    sync.Once
	heard   chan struct{} // closed with the first packet from the computer
}

// NewUDPReceiver takes over conn, a socket to the port the computer told, and gives the pictures
// that come to onFrame, one at a time.
func NewUDPReceiver(conn net.Conn, params []byte, onFrame func(protocol.VideoFrame)) (*UDPReceiver, error) {
	s, err := newPictureSRTP(params, false)
	if err != nil {
		return nil, err
	}
	r := &UDPReceiver{conn: conn, session: s, stop: make(chan struct{}), heard: make(chan struct{})}
	packets := make(chan []byte, udpWaiting)
	go r.read(packets)
	go r.take(packets, onFrame)
	go r.hello()
	return r, nil
}

func (r *UDPReceiver) write(plain []byte) {
	if packet, err := r.session.protect(plain); err == nil {
		_, _ = r.conn.Write(packet)
	}
}

// read only empties the socket: the in-process node's holds 32 KB, less than a keyframe's burst.
func (r *UDPReceiver) read(packets chan<- []byte) {
	defer close(packets)
	buf := make([]byte, udpMaxPacket)
	for {
		n, err := r.conn.Read(buf)
		if err != nil {
			select {
			case <-r.stop:
				return
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(20 * time.Millisecond) // e.g. the computer's port isn't open any more
			continue
		}
		select {
		case packets <- append([]byte(nil), buf[:n]...):
		default: // as good as lost on the way: it is sent again
		}
	}
}

func (r *UDPReceiver) take(packets <-chan []byte, onFrame func(protocol.VideoFrame)) {
	frames := showFrames(onFrame)
	defer close(frames)
	in := newMediaReceiver(r.write, func(raw []byte) { frames <- raw })
	first := true
	for p := range packets {
		plain, err := r.session.unprotect(p)
		if err != nil {
			continue
		}
		if first {
			first = false
			close(r.heard)
		}
		in.onPacket(plain)
	}
}

func (r *UDPReceiver) hello() {
	for began := time.Now(); ; {
		r.write(nil)
		wait := udpHelloFast
		if r.Heard() || time.Since(began) > udpHelloHard {
			wait = udpHelloSlow
		}
		select {
		case <-r.stop:
			return
		case <-time.After(wait):
		}
	}
}

// Heard says whether anything has come from the computer.
func (r *UDPReceiver) Heard() bool {
	select {
	case <-r.heard:
		return true
	default:
		return false
	}
}

// Close ends it and closes the socket.
func (r *UDPReceiver) Close() {
	r.once.Do(func() {
		close(r.stop)
		_ = r.conn.Close()
	})
}
