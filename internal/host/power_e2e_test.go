package host

import (
	"context"
	"log"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// Each power action reaches the command it should, with nothing actually run; the computer
// says which actions it has, and turns down ones it doesn't.
func TestPowerActions(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("checks the Mac's commands")
	}
	var mu sync.Mutex
	var ran []string
	old := platform.SetPowerRunner(func(name string, args ...string) error {
		mu.Lock()
		ran = append(ran, name+" "+strings.Join(args, " "))
		mu.Unlock()
		return nil
	})
	defer platform.SetPowerRunner(old)

	srv, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "135793"})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	phone, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: srv.ln.Addr().String(), PIN: "135793", Store: phone, ForceTCP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	if !slices.Contains(snap.Host.Power, protocol.PowerRestart) || len(snap.Host.Power) != 6 {
		t.Fatalf("host's power actions: %v", snap.Host.Power)
	}

	want := map[string]string{
		protocol.PowerDisplaySleep: "/usr/bin/pmset displaysleepnow",
		protocol.PowerSleep:        "/usr/bin/pmset sleepnow",
		protocol.PowerRestart:      `/usr/bin/osascript -e tell application "loginwindow" to «event aevtrrst»`,
		protocol.PowerShutdown:     `/usr/bin/osascript -e tell application "loginwindow" to «event aevtrsdn»`,
		protocol.PowerLogout:       `/usr/bin/osascript -e tell application "loginwindow" to «event aevtrlgo»`,
	}
	for action, cmd := range want {
		mu.Lock()
		ran = nil
		mu.Unlock()
		if err := cli.Power(action); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		mu.Lock()
		got := ran
		mu.Unlock()
		if len(got) != 1 || got[0] != cmd {
			t.Fatalf("%s ran %q, want %q", action, got, cmd)
		}
	}
	if err := cli.Power("format_disk"); err == nil || !strings.Contains(err.Error(), "不支持") {
		t.Fatalf("an unknown action: %v", err)
	}
}

// TestPowerHostFake runs a host whose power actions only log, for trying the phone's 电源 menu
// without the Mac locking or restarting: ANYREMOTE_POWER_FAKE=<config dir> go test -run PowerHostFake -timeout 0 ./internal/host
func TestPowerHostFake(t *testing.T) {
	dir := os.Getenv("ANYREMOTE_POWER_FAKE")
	if dir == "" {
		t.Skip("set ANYREMOTE_POWER_FAKE")
	}
	platform.SetPowerRunner(func(name string, args ...string) error {
		log.Printf("FAKE POWER: %s %s", name, strings.Join(args, " "))
		return nil
	})
	srv, err := NewServer(Config{ListenAddr: "0.0.0.0:7899", ConfigDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	time.Sleep(10 * time.Minute)
}
