// Package clipimage transfers one clipboard image at a time per authenticated
// peer. Only live processes keep partial images. Neither side writes to disk.
package clipimage

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"image/png"
	"sync"
	"time"

	"anyremote/internal/protocol"
)

const (
	chunk    = 128 << 10
	keep     = 2 * time.Minute
	maxPeers = 4
)

// An offer carries no bytes. Next is the length of the verified session's
// contiguous prefix, or -1 when the receiver declined the transfer.
type Packet struct {
	ID     string `json:"id"`
	Digest string `json:"digest,omitempty"`
	Size   int    `json:"size,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Data   []byte `json:"data,omitempty"`
	Ack    bool   `json:"ack,omitempty"`
	Next   int    `json:"next,omitempty"`
}
type partial struct {
	id, digest string
	size       int
	data       []byte
	complete   bool
	expires    *time.Timer
}
type Receiver struct {
	mu    sync.Mutex
	peers map[string]*partial
}

func (r *Receiver) Forget(peer string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.peers[peer]; p != nil {
		p.expires.Stop()
		delete(r.peers, peer)
	}
}
func digest(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

// Receive commits only complete images, and remembers the receipt if the
// final acknowledgement is lost. Never identify a sender by display name.
func (r *Receiver) Receive(peer string, m Packet, commit func([]byte) bool) Packet {
	ack := Packet{ID: m.ID, Ack: true, Next: -1}
	if peer == "" || m.Ack || len(m.ID) != 32 || len(m.Data) > chunk || commit == nil {
		return ack
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.peers[peer]
	if len(m.Data) == 0 {
		if len(m.Digest) != 64 || m.Size < 1 || m.Size > protocol.MaxClipboardImage {
			return ack
		}
		if p != nil && p.id == m.ID && (p.digest != m.Digest || p.size != m.Size) {
			return ack
		}
		if p == nil || p.digest != m.Digest || p.size != m.Size || p.complete && p.id != m.ID {
			if p == nil && len(r.peers) >= maxPeers {
				return ack
			}
			if p != nil {
				p.expires.Stop()
			}
			p = &partial{digest: m.Digest, size: m.Size}
			if r.peers == nil {
				r.peers = make(map[string]*partial)
			}
			r.peers[peer] = p
			p.expires = time.AfterFunc(keep, func() {
				r.mu.Lock()
				defer r.mu.Unlock()
				if r.peers[peer] == p {
					delete(r.peers, peer)
				}
			})
		}
		p.id = m.ID
	}
	if p == nil || p.id != m.ID {
		return ack
	}
	if p.complete {
		ack.Next = p.size
		return ack
	}
	if m.Offset == len(p.data) && len(m.Data) > 0 {
		if len(m.Data) > p.size-len(p.data) {
			return ack
		}
		p.data = append(p.data, m.Data...)
	}
	ack.Next = len(p.data)
	if ack.Next == p.size {
		cfg, err := png.DecodeConfig(bytes.NewReader(p.data))
		if err != nil || int64(cfg.Width)*int64(cfg.Height) > 32<<20 || digest(p.data) != p.digest || !commit(p.data) {
			ack.Next = -1
			delete(r.peers, peer)
			p.expires.Stop()
			return ack
		}
		p.complete = true
		p.data = nil
	}
	return ack
}

type job struct {
	peer   string
	offer  Packet
	data   []byte
	cancel chan struct{}
	expiry *time.Timer
	done   func(bool)
}
type Sender struct {
	mu      sync.Mutex
	current *job
	replies chan int
}
type Send func(Packet) error

func (s *Sender) Start(peer string, b []byte, send Send, closed <-chan struct{}, done func(bool)) {
	if len(b) == 0 || len(b) > protocol.MaxClipboardImage || peer == "" {
		if done != nil {
			done(false)
		}
		return
	}
	var id [16]byte
	rand.Read(id[:])
	j := &job{peer: peer, offer: Packet{ID: hex.EncodeToString(id[:]), Digest: digest(b), Size: len(b)}, data: bytes.Clone(b), done: done}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clear()
	s.current = j
	j.expiry = time.AfterFunc(keep, func() { s.finish(j, nil, false) })
	s.launch(j, send, closed)
}
func (s *Sender) clear() {
	if j := s.current; j != nil {
		j.expiry.Stop()
		close(j.cancel)
		s.current = nil
		s.replies = nil
	}
}
func (s *Sender) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clear()
}
func (s *Sender) finish(j *job, ch chan int, ok bool) {
	s.mu.Lock()
	if s.current != j || ch != nil && ch != s.replies {
		s.mu.Unlock()
		return
	}
	s.clear()
	s.mu.Unlock()
	if j.done != nil {
		j.done(ok)
	}
}
func (s *Sender) Resume(peer string, send Send, closed <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.current; j != nil && j.peer == peer {
		close(j.cancel)
		s.launch(j, send, closed)
	}
}
func (s *Sender) Ack(peer string, m Packet) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.current; j != nil && j.peer == peer && m.Ack && m.ID == j.offer.ID {
		select {
		case s.replies <- m.Next:
		default:
		}
	}
}
func (s *Sender) launch(j *job, send Send, closed <-chan struct{}) {
	cancel := make(chan struct{})
	ch := make(chan int, 4)
	j.cancel = cancel
	s.replies = ch
	go func() {
		off, retries := -1, 0
		for {
			select {
			case <-closed:
				return
			case <-cancel:
				return
			default:
			}
			packet := j.offer
			if off >= 0 {
				packet = Packet{ID: j.offer.ID, Offset: off, Data: j.data[off:min(off+chunk, len(j.data))]}
			}
			if err := send(packet); err != nil {
				select {
				case <-closed:
					return
				case <-cancel:
					return
				case <-time.After(300 * time.Millisecond):
				}
				retries++
			} else {
				select {
				case <-closed:
					return
				case <-cancel:
					return
				case next := <-ch:
					if next < 0 || next > len(j.data) {
						s.finish(j, ch, false)
						return
					}
					if next == len(j.data) {
						s.finish(j, ch, true)
						return
					}
					if next > off {
						off = next
						retries = 0
						continue
					}
					retries++
				case <-time.After(3 * time.Second):
					retries++
				}
			}
			if retries > 3 {
				s.finish(j, ch, false)
				return
			}
		}
	}()
}
