package host_test

import (
	"os"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

// ANYREMOTE_VERIFY_PHONE_SCREEN=<host:port> streams the first display of a running Mac host through
// a phone-shaped screen: pictures upright in the phone's shape at two pixels a point, then turned
// when the phone turns, then the display as it is again. PIN in ANYREMOTE_VERIFY_PIN (default: the
// host on this Mac's own). It changes the Mac's screens for a few seconds.
func TestVerifyLivePhoneScreen(t *testing.T) {
	ep := os.Getenv("ANYREMOTE_VERIFY_PHONE_SCREEN")
	if ep == "" {
		t.Skip("set ANYREMOTE_VERIFY_PHONE_SCREEN=host:port")
	}
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	pin := os.Getenv("ANYREMOTE_VERIFY_PIN")
	if pin == "" {
		if hs, err := auth.LoadOrCreateStore("", ""); err == nil {
			pin = hs.PIN()
		}
	}
	frames := make(chan protocol.VideoFrame, 64)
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
	t.Logf("display before: %+v", d)

	// waitShape waits for pictures of the shape want (width/height), at least minW wide.
	waitShape := func(what string, want float64, minW uint32) protocol.VideoFrame {
		t.Helper()
		deadline := time.After(15 * time.Second)
		for {
			select {
			case vf := <-frames:
				ratio := float64(vf.Width) / float64(vf.Height)
				if vf.Width >= minW && ratio > want*0.97 && ratio < want*1.03 {
					t.Logf("%s: %dx%d", what, vf.Width, vf.Height)
					return vf
				}
			case e := <-errs:
				t.Fatalf("%s: host error: %s", what, e)
			case <-deadline:
				t.Fatalf("%s: no %.3f-shaped pictures", what, want)
			}
		}
	}

	cli.SetStreamCodec("hevc")
	cli.SetDisplayFit(393, 852) // an iPhone upright: a 600×1300 point screen
	if err := cli.StartWindowStreamEx(d.DisplayID, 30, 1200, 80, false, false); err != nil {
		t.Fatal(err)
	}
	waitShape("upright", 600.0/1300.0, 1200)
	if hold := os.Getenv("ANYREMOTE_VERIFY_PHONE_SCREEN_HOLD"); hold != "" {
		// Keep it a while and then just disconnect (or have the host killed meanwhile): the Mac's
		// screens must come back by themselves.
		d, _ := time.ParseDuration(hold)
		time.Sleep(d)
		return
	}
	if err := cli.SendInput(protocol.InputEvent{WindowID: d.DisplayID, Kind: protocol.InputMouseMove, RX: 0.5, RY: 0.5}); err != nil {
		t.Fatal(err)
	}

	cli.SetDisplayFit(852, 393) // turned
	if err := cli.UpdateWindowStreamEx(d.DisplayID, 30, 2600, 80, false, false); err != nil {
		t.Fatal(err)
	}
	waitShape("turned", 1300.0/600.0, 2000)

	cli.SetDisplayFit(0, 0) // as it is again
	if err := cli.StartWindowStreamEx(d.DisplayID, 30, 4000, 80, false, false); err != nil {
		t.Fatal(err)
	}
	waitShape("as it is", d.Bounds.Width/d.Bounds.Height, 1000)
	_ = cli.StopWindowStream()
}
