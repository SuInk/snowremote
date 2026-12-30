package host_test

import (
	"os"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

func TestVerifyRunningAppLiveWindowStream(t *testing.T) {
	if os.Getenv("ANYREMOTE_VERIFY_LIVE") == "" {
		t.Skip("set ANYREMOTE_VERIFY_LIVE=1 to verify live running SnowRemote.app stream")
	}

	store, err := auth.LoadOrCreateStore("", "")
	if err != nil {
		t.Fatalf("LoadOrCreateStore: %v", err)
	}

	frameCh := make(chan protocol.VideoFrame, 4)
	errCh := make(chan string, 4)

	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: "127.0.0.1:24946",
		PIN:      store.PIN(),
		Store:    store,
		Callbacks: clientconn.Callbacks{
			OnVideoFrame: func(vf protocol.VideoFrame) {
				select {
				case frameCh <- vf:
				default:
				}
			},
			OnError: func(code, message string) {
				select {
				case errCh <- code + ": " + message:
				default:
				}
			},
		},
	})
	if err != nil {
		t.Fatalf("Connect to live SnowRemote.app failed: %v", err)
	}
	defer cli.Close()

	t.Logf("Connected to live SnowRemote.app: ScreenRecording=%v Accessibility=%v Apps=%d",
		snap.Host.ScreenRecordingGranted, snap.Host.AccessibilityGranted, len(snap.Apps))

	if !snap.Host.ScreenRecordingGranted {
		t.Logf("NOTE: macOS ad-hoc signature refresh requires re-toggling Screen Recording once in System Settings")
		return
	}

	var targetWin *protocol.WindowInfo
	for _, app := range snap.Apps {
		if len(app.Windows) > 0 {
			w := app.Windows[0]
			targetWin = &w
			break
		}
	}
	if targetWin == nil {
		t.Fatal("no open windows found to test live capture")
	}

	t.Logf("Starting live ScreenCaptureKit stream on window #%d (%s - %s)...",
		targetWin.WindowID, targetWin.AppName, targetWin.Title)
	if err := cli.StartWindowStream(targetWin.WindowID, 60, 2300, 82, false); err != nil {
		t.Fatalf("StartWindowStream send failed: %v", err)
	}
	defer cli.StopWindowStream()

	select {
	case e := <-errCh:
		t.Fatalf("Host returned stream error: %s", e)
	case vf := <-frameCh:
		t.Logf("SUCCESS! Received live ScreenCaptureKit frame: WindowID=%d Size=%dx%d Bytes=%d",
			vf.WindowID, vf.Width, vf.Height, len(vf.Data))
		if len(vf.Data) < 1000 || vf.Width == 0 || vf.Height == 0 {
			t.Fatalf("unexpectedly small frame: %+v", vf)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for first ScreenCaptureKit frame")
	}
}
