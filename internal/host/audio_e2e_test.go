package host

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// fakeAudio is a provider whose "sound" is a counter: a packet every 21 ms holding its number.
type fakeAudio struct {
	platform.Provider
	running atomic.Int32
}

func (f *fakeAudio) StartAudio(ctx context.Context, onPacket func(platform.AudioPacket)) error {
	f.running.Add(1)
	go func() {
		defer f.running.Add(-1)
		tk := time.NewTicker(21 * time.Millisecond)
		defer tk.Stop()
		var n byte
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
			}
			n++
			onPacket(platform.AudioPacket{SampleRate: 48000, Channels: 2, Data: []byte{0x21, n, 0xAA}})
		}
	}()
	return nil
}

// The computer's sound reaches the phone over the WebSocket and over WebRTC, stops when asked,
// and stops when the phone leaves.
func TestAudioReachesPhone(t *testing.T) {
	for _, tc := range []struct {
		name     string
		forceTCP bool
	}{{"websocket", true}, {"webrtc", false}} {
		t.Run(tc.name, func(t *testing.T) {
			base, err := platform.NewProvider()
			if err != nil {
				t.Fatal(err)
			}
			fa := &fakeAudio{Provider: base}
			srv, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246801", Platform: fa})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if err := srv.Start(ctx); err != nil {
				t.Fatal(err)
			}
			defer srv.Shutdown()

			phone, err := auth.LoadOrCreateStore(t.TempDir(), "")
			if err != nil {
				t.Fatal(err)
			}
			var got atomic.Int64
			var bad atomic.Int64
			cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
				Endpoint: srv.ln.Addr().String(), PIN: "246801", Store: phone, ForceTCP: tc.forceTCP,
				Callbacks: clientconn.Callbacks{
					OnAudio: func(vf protocol.VideoFrame) {
						if vf.Codec != protocol.CodecAAC || vf.Width != 48000 || vf.Height != 2 || len(vf.Data) != 3 {
							bad.Add(1)
						}
						got.Add(1)
					},
					OnVideoFrame: func(vf protocol.VideoFrame) { bad.Add(1) },
				},
			})
			if err != nil {
				t.Fatalf("connect: %v", err)
			}
			defer cli.Close()

			if !tc.forceTCP {
				deadline := time.Now().Add(10 * time.Second)
				for !cli.IsRTCConnected() && time.Now().Before(deadline) {
					time.Sleep(50 * time.Millisecond)
				}
				if !cli.IsRTCConnected() {
					t.Fatal("WebRTC didn't connect")
				}
				time.Sleep(300 * time.Millisecond) // the audio channel opens just after
			}

			if err := cli.StartAudio(); err != nil {
				t.Fatal(err)
			}
			time.Sleep(1 * time.Second)
			if n := got.Load(); n < 30 {
				t.Fatalf("%d sound packets in 1 s, want ~47", n)
			}
			if bad.Load() != 0 {
				t.Fatalf("%d packets were wrong or went to the picture", bad.Load())
			}
			if !tc.forceTCP {
				srv.clientsMu.Lock()
				for c := range srv.clients {
					c.rtcMu.Lock()
					if c.rtc == nil || !c.rtc.HasAudioChannel() {
						t.Error("sound didn't have the WebRTC audio channel")
					}
					c.rtcMu.Unlock()
				}
				srv.clientsMu.Unlock()
			}

			_ = cli.StopAudio()
			time.Sleep(200 * time.Millisecond)
			if fa.running.Load() != 0 {
				t.Fatal("capture still running after StopAudio")
			}
			before := got.Load()
			time.Sleep(300 * time.Millisecond)
			if got.Load() != before {
				t.Fatal("sound kept coming after StopAudio")
			}

			_ = cli.StartAudio()
			time.Sleep(200 * time.Millisecond)
			_ = cli.Close()
			time.Sleep(300 * time.Millisecond)
			if fa.running.Load() != 0 {
				t.Fatal("capture still running after the phone left")
			}
		})
	}
}
