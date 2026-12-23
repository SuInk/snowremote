package uiapp

import (
	"context"
	"image/color"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/host"
)

// A Windows keyboard on a Mac: Ctrl+C is ⌘C there. Between two PCs, or two Macs, keys go as they are.
func TestPCKeyboardOnMac(t *testing.T) {
	defer func(was string) { localOS = was }(localOS)
	for _, tc := range []struct {
		here, there string
		held        ui.Modifiers
		want        []string
	}{
		{"windows", "darwin", ui.Ctrl, []string{"cmd"}},
		{"linux", "darwin", ui.Ctrl | ui.Shift, []string{"cmd", "shift"}},
		{"windows", "darwin", ui.Super, []string{"ctrl"}},
		{"windows", "windows", ui.Ctrl, []string{"ctrl"}},
		{"darwin", "darwin", ui.Ctrl, []string{"ctrl"}},
		{"darwin", "windows", ui.Super, []string{"cmd"}},
	} {
		localOS = tc.here
		a := &App{}
		a.snapshot.Host.OS = tc.there
		if got := a.remoteMods(tc.held); !slices.Equal(got, tc.want) {
			t.Errorf("%s on %s: %v, want %v", tc.here, tc.there, got, tc.want)
		}
	}
}

// A computer on nobody's account asks the other one's person, as a phone does: both show the same
// digits, and the answer (or giving up) ends the wait.
func TestDesktopAsksToConnect(t *testing.T) {
	for _, answer := range []string{"allow", "deny", "cancel"} {
		t.Run(answer, func(t *testing.T) {
			srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), Platform: newFakeComputer(color.RGBA{40, 90, 160, 255})})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if err := srv.Start(ctx); err != nil {
				t.Fatal(err)
			}
			defer srv.Shutdown()
			srv.SetAccess(true, false)
			srv.SetAccountOnly(true)
			srv.SetLANAsking(true)
			asked, say, ended := make(chan string, 1), make(chan bool, 1), make(chan struct{})
			srv.SetPairingApprover(func(ctx context.Context, r host.PairingRequest) bool {
				defer close(ended)
				asked <- r.Code
				select {
				case ok := <-say:
					return ok
				case <-ctx.Done():
					return false
				}
			})

			a, err := New(Options{ConfigDir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			defer a.cleanup()
			tt := ui.NewTesterWith(a.View, 1280, 820, ui.TesterOptions{Dark: true})
			a.connectToEndpoint(hostEP(srv))
			var code string
			select {
			case code = <-asked:
			case <-time.After(5 * time.Second):
				t.Fatal("the other computer wasn't asked")
			}
			if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText(code) }) {
				t.Fatalf("the digits %s aren't shown: %v", code, tt.Texts())
			}
			saveSnap(t, tt, "asking.png")
			switch answer {
			case "allow":
				say <- true
				if !pump(t, tt, 5*time.Second, func() bool { return a.conn != nil }) {
					t.Fatalf("not connected: %q", a.failedMsg)
				}
			case "deny":
				say <- false
				if !pump(t, tt, 5*time.Second, func() bool { return a.failedMsg == "电脑上拒绝了这台设备" }) {
					t.Fatalf("the refusal isn't told: %q", a.failedMsg)
				}
			case "cancel":
				if err := tt.Click("取消"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				select {
				case <-ended:
				case <-time.After(10 * time.Second):
					t.Fatal("the question stayed up on the other computer")
				}
				if a.conn != nil || a.connecting {
					t.Fatal("still connecting")
				}
			}
			if !pump(t, tt, time.Second, func() bool { return !tt.HasText(code) }) {
				t.Fatal("the digits stayed up")
			}
		})
	}
}

func hostEP(srv *host.Server) string {
	return "127.0.0.1:" + strconv.Itoa(srv.Port())
}
