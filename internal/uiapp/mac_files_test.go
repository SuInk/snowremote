package uiapp

import (
	"image/color"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
	"anyremote/internal/wol"
)

func connectFake(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	_, ep := startFakeHost(t, newFakeComputer(color.RGBA{40, 90, 160, 255}))
	a := newTestApp(t)
	a.simulateMobile = false
	trustOn(t, a, ep, "886644")
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	tt.Frame()
	a.connectToEndpoint(ep)
	if !pump(t, tt, 8*time.Second, func() bool { return a.conn != nil }) {
		t.Fatalf("not connected; %s %v", a.failedMsg, tt.Texts())
	}
	return a, tt
}

// 文件: a folder of the computer lists, a file comes into 下载 without replacing one there, and a
// file sent lands in the folder shown.
func TestFilesPage(t *testing.T) {
	a, tt := connectFake(t)
	far, here := t.TempDir(), t.TempDir()
	a.downloadsDir = here
	_ = os.Mkdir(filepath.Join(far, "照片"), 0o755)
	body := make([]byte, 700_000)
	body[699_999] = 7
	_ = os.WriteFile(filepath.Join(far, "报告.bin"), body, 0o644)
	_ = os.WriteFile(filepath.Join(far, ".secret"), nil, 0o644)
	_ = os.WriteFile(filepath.Join(here, "报告.bin"), []byte("mine"), 0o644)

	a.page = navFiles
	a.filesHost = a.chatHost()
	a.openRemoteDir(far)
	if !pump(t, tt, 5*time.Second, func() bool { return tt.HasText("报告.bin") && tt.HasText("照片") }) {
		t.Fatalf("not listed: %s %v", a.filesErr, tt.Texts())
	}
	if tt.HasText(".secret") {
		t.Error("a hidden file shows")
	}
	if err := tt.Click("下载到这台电脑"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 10*time.Second, func() bool { return tt.HasText("已存到「下载」") }) {
		t.Fatalf("not downloaded: %v", tt.Texts())
	}
	snap(t, tt, "desktop_files.png")
	if got, _ := os.ReadFile(filepath.Join(here, "报告 2.bin")); len(got) != len(body) || got[699_999] != 7 {
		t.Errorf("downloaded %d bytes", len(got))
	}
	if got, _ := os.ReadFile(filepath.Join(here, "报告.bin")); string(got) != "mine" {
		t.Error("the file already there was replaced")
	}

	src := filepath.Join(t.TempDir(), "发过去.txt")
	_ = os.WriteFile(src, []byte("hi"), 0o644)
	a.sendToRemoteDir(a.filesDir.Path, []string{src})
	if !pump(t, tt, 5*time.Second, func() bool { return tt.HasText("已存到这个文件夹") && len(a.filesDir.Entries) == 4 }) {
		t.Fatalf("not sent: %v", tt.Texts())
	}
	if got, _ := os.ReadFile(filepath.Join(far, "发过去.txt")); string(got) != "hi" {
		t.Errorf("sent %q", got)
	}
	if err := tt.Click("照片"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 5*time.Second, func() bool { return tt.HasText("这个文件夹是空的") }) {
		t.Fatalf("folder not opened: %v", tt.Texts())
	}
}

func TestRemoteFileNames(t *testing.T) {
	if got := joinRemote(`C:\Users\me`, "a.txt"); got != `C:\Users\me\a.txt` {
		t.Error(got)
	}
	if got := joinRemote("/", "a"); got != "/a" {
		t.Error(got)
	}
	for in, want := range map[string]string{"../../x": ".._.._x", "..": "file", `a\b`: "a_b", "好.txt": "好.txt"} {
		if got := localFileName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// 唤醒: how to wake a computer is kept when it is connected to, and the packets go out.
func TestWakeRemembersAndSends(t *testing.T) {
	a := newTestApp(t)
	const mac = "02:00:00:00:be:ef"
	a.rememberWake(protocol.HostInfo{HostID: "h1", Wake: []protocol.WakeTarget{{MAC: mac}}})
	a.rememberWake(protocol.HostInfo{HostID: "h1"}) // says nothing now: kept
	if !a.canWake("h1") || a.canWake("h2") {
		t.Fatalf("remembered %+v", a.settings.WakeTargets)
	}
	ln, err := net.ListenUDP("udp4", &net.UDPAddr{Port: 9})
	if err != nil {
		t.Skipf("port 9 not free: %v", err)
	}
	defer ln.Close()
	a.wakeComputer("h1", "书房")
	want, _ := wol.MagicPacket(mac)
	_ = ln.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 200)
	n, _, err := ln.ReadFromUDP(buf)
	if err != nil || string(buf[:n]) != string(want) {
		t.Fatalf("packet %x, %v", buf[:n], err)
	}
	if !a.isWaking("h1") {
		t.Error("not shown as waking")
	}
}
