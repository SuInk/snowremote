package host

import (
	"testing"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// appsHost is a computer that opens its apps itself, as Windows does.
type appsHost struct {
	platform.Provider
	apps   []platform.InstalledApp
	opened []string
}

func (p *appsHost) InstalledApps() ([]platform.InstalledApp, error) { return p.apps, nil }
func (p *appsHost) OpenApp(a platform.InstalledApp) error {
	p.opened = append(p.opened, a.Name)
	return nil
}

// An app of the list has the ID its windows get, so that the phone shows it once and finds its
// window after opening it.
func TestInstalledAppsHaveTheirWindowsID(t *testing.T) {
	apps := []struct {
		app platform.InstalledApp
		win protocol.WindowInfo
	}{
		{platform.InstalledApp{Name: "Microsoft Edge", Exe: "msedge", Path: `shell:AppsFolder\MSEdge`},
			protocol.WindowInfo{AppName: "msedge"}},
		{platform.InstalledApp{Name: "Calculator", BundleID: "Microsoft.WindowsCalculator_8wekyb3d8bbwe!App", Path: `shell:AppsFolder\Microsoft.WindowsCalculator_8wekyb3d8bbwe!App`},
			protocol.WindowInfo{AppName: "Calculator", BundleID: "Microsoft.WindowsCalculator_8wekyb3d8bbwe!App"}},
		{platform.InstalledApp{Name: "Visual Studio Code", Exe: "Code", Path: `shell:AppsFolder\Microsoft.VisualStudioCode`},
			protocol.WindowInfo{AppName: "Code"}},
		{platform.InstalledApp{Name: "Claude", BundleID: "Claude_pzs8sxrjxfjjc!Claude", Path: `shell:AppsFolder\Claude_pzs8sxrjxfjjc!Claude`},
			protocol.WindowInfo{AppName: "claude", BundleID: "Claude_pzs8sxrjxfjjc!Claude"}},
	}
	p := &appsHost{}
	for _, a := range apps {
		p.apps = append(p.apps, a.app)
	}
	s, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246810", Platform: p})
	if err != nil {
		t.Fatal(err)
	}
	for i, a := range apps {
		a.win.WindowID, a.win.Title = uint32(i+1), "x"
		id := s.appID(a.app)
		found := false
		for _, e := range s.catalog.Snapshot([]protocol.WindowInfo{a.win}) {
			found = found || e.ID == id && len(e.Windows) == 1
		}
		if !found {
			t.Errorf("%s: %q isn't the ID of its window", a.app.Name, id)
		}
		if err := s.launchApp(protocol.LaunchAppRequest{AppID: id}); err != nil || len(p.opened) != i+1 || p.opened[i] != a.app.Name {
			t.Errorf("%s: opened %v, %v", a.app.Name, p.opened, err)
		}
	}
}
