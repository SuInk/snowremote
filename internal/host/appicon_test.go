package host_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
)

// iconProvider is a Mac with one window of an app whose icon it can draw.
type iconProvider struct {
	mockLockableMacProvider
	asked []string
}

func (p *iconProvider) ListWindows() ([]protocol.WindowInfo, error) {
	return []protocol.WindowInfo{{
		WindowID: 7, PID: 70, AppName: "Fake Editor", BundleID: "dev.example.fake",
		AppPath: "/Applications/Fake Editor.app", Title: "main.go",
		Bounds: protocol.Rect{Width: 800, Height: 600},
	}}, nil
}

func (p *iconProvider) AppIcon(appPath string, size int) ([]byte, error) {
	p.asked = append(p.asked, fmt.Sprintf("%s@%d", appPath, size))
	return []byte("PNG:" + appPath), nil
}

func TestAppIconsReachTheClient(t *testing.T) {
	plat := &iconProvider{}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246810", Platform: plat})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()

	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	icons := make(chan protocol.AppIcon, 4)
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true,
		Callbacks: clientconn.Callbacks{OnAppIcon: func(ic protocol.AppIcon) { icons <- ic }},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	appID := ""
	for _, a := range snap.Apps {
		if a.AppPath == "/Applications/Fake Editor.app" {
			appID = a.ID
		}
	}
	if appID == "" {
		t.Fatalf("no app for the window in the snapshot: %+v", snap.Apps)
	}

	for round := 0; round < 2; round++ { // the second answer comes from the host's cache
		if err := cli.GetAppIcons([]string{appID, "no-such-app"}, 120); err != nil {
			t.Fatal(err)
		}
		select {
		case ic := <-icons:
			if ic.AppID != appID || !bytes.Equal(ic.PNG, []byte("PNG:/Applications/Fake Editor.app")) {
				t.Fatalf("icon = %q %q", ic.AppID, ic.PNG)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no icon arrived")
		}
	}
	if len(plat.asked) != 1 || plat.asked[0] != "/Applications/Fake Editor.app@120" {
		t.Fatalf("provider asked %v, want one draw at 120", plat.asked)
	}
}
