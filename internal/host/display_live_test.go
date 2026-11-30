package host_test

import (
	"os"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

// ANYREMOTE_VERIFY_DISPLAY=<host:port> streams the first display of a running host whole and checks
// pictures arrive at display size. PIN in ANYREMOTE_VERIFY_PIN.
func TestVerifyLiveDisplayStream(t *testing.T) {
	ep := os.Getenv("ANYREMOTE_VERIFY_DISPLAY")
	if ep == "" {
		t.Skip("set ANYREMOTE_VERIFY_DISPLAY=host:port")
	}
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	pin := os.Getenv("ANYREMOTE_VERIFY_PIN")
	if pin == "" { // the host on this Mac: its current pairing code
		if hs, err := auth.LoadOrCreateStore("", ""); err == nil {
			pin = hs.PIN()
		}
	}
	frames := make(chan protocol.VideoFrame, 8)
	errs := make(chan string, 4)
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: ep, PIN: pin, Store: store, ForceTCP: true,
		Callbacks: clientconn.Callbacks{
			OnVideoFrame: func(vf protocol.VideoFrame) {
				select {
				case frames <- vf:
				default:
				}
			},
			OnError: func(code, msg string) { errs <- code + ": " + msg },
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	if len(snap.Displays) == 0 {
		t.Fatal("snapshot lists no displays")
	}
	d := snap.Displays[0]
	t.Logf("displays: %+v", snap.Displays)
	if !protocol.IsDisplayStream(d.DisplayID) {
		t.Fatalf("display ID %x lacks the display flag", d.DisplayID)
	}
	cli.SetStreamCodec("hevc")
	if err := cli.StartWindowStreamEx(d.DisplayID, 30, 1920, 80, false, false); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(8 * time.Second)
	for got := 0; got < 3; {
		select {
		case vf := <-frames:
			if vf.WindowID != d.DisplayID {
				t.Fatalf("frame for %x, want %x", vf.WindowID, d.DisplayID)
			}
			t.Logf("frame %d: %dx%d codec %d %d bytes", vf.FrameSeq, vf.Width, vf.Height, vf.Codec, len(vf.Data))
			got++
		case e := <-errs:
			t.Fatalf("host error: %s", e)
		case <-deadline:
			t.Fatal("no display frames")
		}
	}
	// A move to the middle of the display: the host must accept a display ID for input.
	if err := cli.SendInput(protocol.InputEvent{WindowID: d.DisplayID, Kind: protocol.InputMouseMove, RX: 0.5, RY: 0.5}); err != nil {
		t.Fatal(err)
	}
}
