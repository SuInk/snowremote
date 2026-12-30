package host_test

import (
	"testing"

	"anyremote/internal/host"
	"anyremote/internal/protocol"
)

type spacesProvider struct {
	fitProvider
	count int
}

func (p *spacesProvider) SpaceCount() int     { return p.count }
func (*spacesProvider) SwitchSpace(int) error { return nil }
func (*spacesProvider) ListDisplays() ([]protocol.DisplayInfo, error) {
	return []protocol.DisplayInfo{{DisplayID: fakeDisplay}, {DisplayID: fakeDisplay + 1}}, nil
}

func TestDesktopCountIndependentOfMonitors(t *testing.T) {
	p := &spacesProvider{}
	srv, err := host.NewServer(host.Config{ConfigDir: t.TempDir(), Platform: p})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	for _, n := range []int{1, 3, 1, 0} {
		p.count = n
		snap := srv.Snapshot()
		if len(snap.Displays) != 2 || snap.Host.SpaceCount != n || snap.Host.Spaces != (n > 0) {
			t.Fatalf("desktop count %d: got %d, available %v, monitors %d", n, snap.Host.SpaceCount, snap.Host.Spaces, len(snap.Displays))
		}
		if srv.HostInfo().SpaceCount != 0 {
			t.Fatal("public host info should not include virtual desktop count")
		}
	}
	p.count, p.locked = 3, true
	if h := srv.Snapshot().Host; h.Spaces || h.SpaceCount != 0 {
		t.Fatal("offered desktop controls on a locked screen")
	}
}
