package mobilecore

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/platform/micstream"
)

type micMac struct {
	fakeMac
	address chan string
	out     *micstream.Broadcast
	stopped chan bool
}

func (m *micMac) MicrophoneRoute() string { return "pipe" }
func (m *micMac) OpenMicrophone(rate int) error {
	if rate != 48000 {
		return fmt.Errorf("rate %d", rate)
	}
	// Substitute a loopback listener for Windows named pipes on other OSes.
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	m.out = micstream.New(l, rate)
	m.address <- l.Addr().String()
	return nil
}
func (m *micMac) WriteMicrophone(p []byte) error { return m.out.Write(p) }
func (m *micMac) CloseMicrophone() {
	if m.out == nil {
		return // the host closes it as it starts
	}
	m.out.Close()
	m.stopped <- true
}

func connectMicReader(t *testing.T, address string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp4", address, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	h := make([]byte, 44)
	if _, err := io.ReadFull(conn, h); err != nil || string(h[:4]) != "RIFF" || binary.LittleEndian.Uint32(h[24:]) != 48000 {
		t.Fatal("invalid WAV header", err)
	}
	return conn
}

func TestMicrophoneRoundTrip(t *testing.T) {
	old := platform.OfferMicrophone
	defer func() { platform.OfferMicrophone = old }()
	platform.OfferMicrophone = true

	m := &micMac{address: make(chan string, 1), stopped: make(chan bool, 3)}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "12345678", Platform: m})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	c, err := NewCore(t.TempDir(), "iPhone", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Disconnect()
	if _, err = c.StartMicrophone(48000); err == nil {
		t.Fatal("started offline")
	}
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	trustOn(t, c, ep, "12345678")
	c.Connect(ep)
	deadline := time.Now().Add(15 * time.Second)
	for !c.host().Microphone && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	for _, disconnect := range []bool{false, true} {
		if _, err := c.StartHostMicrophone("other-host", 48000); err == nil {
			t.Fatal("accepted permission for a different computer")
		}
		mic, err := c.StartHostMicrophone(c.host().HostID, 48000)
		if err != nil {
			t.Fatal(err)
		}
		if mic.Destination() != "Windows 本机管道" {
			t.Fatal("route not delivered", mic.Destination())
		}
		if _, err := c.StartMicrophone(48000); err == nil {
			t.Fatal("second stream accepted")
		}
		if err := mic.Write([]byte{1}); err == nil {
			t.Fatal("truncated sample")
		}
		address := <-m.address
		readers := []net.Conn{connectMicReader(t, address), connectMicReader(t, address), connectMicReader(t, address)}
		want := make([]byte, 1920) // 20 ms of PCM16LE at 48 kHz
		for n := 0; n < 12; n++ {
			for i := range want {
				want[i] = byte(n + i)
			}
			frame := bytes.Clone(want)
			if err := mic.Write(frame); err != nil {
				t.Fatal(err)
			}
			clear(frame)
			for i, r := range readers {
				got := make([]byte, len(want))
				if _, err := io.ReadFull(r, got); err != nil || !bytes.Equal(got, want) {
					t.Fatalf("reader %d frame %d: audio changed or missing: %v", i, n, err)
				}
			}
		}
		if disconnect {
			c.Disconnect()
		} else {
			mic.Close()
		}
		select {
		case <-m.stopped:
		case <-time.After(2 * time.Second):
			t.Fatal("microphone not released")
		}
		for _, r := range readers {
			r.SetReadDeadline(time.Now().Add(time.Second))
			if n, err := r.Read(make([]byte, 1)); n != 0 || err != io.EOF {
				t.Fatalf("reader not closed on disconnect=%v: %d, %v", disconnect, n, err)
			}
		}
		mic.Close()
		if mic.Write(want) == nil {
			t.Fatal("write after stop succeeded")
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.inputs) != 0 {
		t.Fatal("microphone injected keyboard input")
	}
}
