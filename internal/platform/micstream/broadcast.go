// Package micstream fans out a live PCM stream to local, access-controlled
// byte streams. Each new reader receives a fresh streaming WAV header.
package micstream

import (
	"encoding/binary"
	"errors"
	"net"
	"sync"
	"time"
)

type Broadcast struct {
	listener net.Listener
	header   []byte
	mu       sync.Mutex
	readers  map[net.Conn]chan []byte
	err      error
	done     chan struct{}
	wg       sync.WaitGroup
}

func New(l net.Listener, rate int) *Broadcast {
	b := &Broadcast{listener: l, header: wavHeader(rate), readers: make(map[net.Conn]chan []byte), done: make(chan struct{})}
	b.wg.Add(1)
	go b.accept()
	return b
}

func wavHeader(rate int) []byte {
	h := make([]byte, 44)
	copy(h, "RIFF")
	copy(h[8:], "WAVEfmt ")
	copy(h[36:], "data")
	le := binary.LittleEndian
	le.PutUint32(h[4:], 0xffffffff)
	le.PutUint32(h[16:], 16)
	le.PutUint16(h[20:], 1)
	le.PutUint16(h[22:], 1)
	le.PutUint32(h[24:], uint32(rate))
	le.PutUint32(h[28:], uint32(rate*2))
	le.PutUint16(h[32:], 2)
	le.PutUint16(h[34:], 16)
	le.PutUint32(h[40:], 0xffffffff)
	return h
}

func (b *Broadcast) accept() {
	defer b.wg.Done()
	for {
		c, err := b.listener.Accept()
		b.mu.Lock()
		if err != nil {
			b.err = err
			b.mu.Unlock()
			return
		}
		if b.err != nil || len(b.readers) >= 16 {
			b.mu.Unlock()
			_ = c.Close()
			continue
		}
		q := make(chan []byte, 4)
		b.readers[c] = q
		b.wg.Add(1)
		b.mu.Unlock()
		go b.serve(c, q)
	}
}

func (b *Broadcast) serve(c net.Conn, q <-chan []byte) {
	defer b.wg.Done()
	defer func() { b.mu.Lock(); delete(b.readers, c); b.mu.Unlock(); _ = c.Close() }()
	p := b.header
	for {
		_ = c.SetWriteDeadline(time.Now().Add(time.Second))
		if n, err := c.Write(p); err != nil || n != len(p) {
			return
		}
		select {
		case <-b.done:
			return
		case p = <-q:
		}
	}
}

// Write never waits for a reader. A slow reader only loses its own old audio.
func (b *Broadcast) Write(p []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return errors.New("本机音频管道已关闭")
	}
	if len(b.readers) == 0 {
		return nil
	}
	frame := append([]byte(nil), p...)
	for _, q := range b.readers {
		select {
		case q <- frame:
			continue
		default:
		}
		select {
		case <-q:
		default:
		}
		q <- frame
	}
	return nil
}

func (b *Broadcast) Close() {
	b.mu.Lock()
	b.err = net.ErrClosed
	close(b.done)
	conns := make([]net.Conn, 0, len(b.readers))
	for c := range b.readers {
		conns = append(conns, c)
	}
	b.mu.Unlock()
	_ = b.listener.Close()
	for _, c := range conns {
		_ = c.Close()
	}
	b.wg.Wait()
}
