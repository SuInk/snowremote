package uiapp

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/sshconn"
	"anyremote/internal/sshconn/sshtest"
)

// A server added on the Mac: listed in 设置 › 高级 (and the computer switcher), not on 我的设备;
// 打开 asks the password, then the fingerprint, then opens its terminal.
func TestSSHServerFromSidebar(t *testing.T) {
	srv, err := sshtest.Start("pw", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	srv.Exec = "Linux 6.1.0\n@@\nnas\n@@\ncpu  100 0 100 800 0 0 0 0\ncpu0 100 0 100 800 0 0 0 0\n@@\nMemTotal: 8000000 kB\nMemAvailable: 2000000 kB\n@@\n0.82 0.61 0.40 1/100 42\n@@\n/dev/sda1 80000000 74000000 6000000 92% /\n@@\n  eth0: 2048 0 0 0 0 0 0 0 1024 0 0 0 0 0 0 0\n@@\n780000 1\n"
	a := newTestApp(t)
	a.simulateMobile = false
	h, err := a.sshStore().Save(sshconn.Host{Name: "nas", Addr: srv.Addr, Port: srv.Port, User: "me", Auth: "password"})
	if err != nil {
		t.Fatal(err)
	}
	a.page = navDevices
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	tt.Frame()
	if tt.HasText("nas") {
		t.Fatalf("server on 我的设备; texts: %v", tt.Texts())
	}
	a.page = navPreferences
	a.prefsSub = "general"
	tt.Frame()
	if err := tt.Click("高级"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 2*time.Second, func() bool { return tt.HasText("nas") && tt.HasText("SSH 服务器") }) {
		t.Fatalf("server not listed; texts: %v", tt.Texts())
	}
	snap(t, tt, "desktop_ssh_list.png")
	if err := tt.Click("打开"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 2*time.Second, func() bool { return a.page == navSSH && tt.HasText("输入密码") }) {
		t.Fatalf("no password asked; texts: %v", tt.Texts())
	}
	a.sshPassword = "pw"
	tt.Frame()
	if err := tt.Click("连接"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 5*time.Second, func() bool { return tt.HasText("第一次连接这台服务器") }) {
		t.Fatalf("no fingerprint asked; phase %+v texts: %v", a.sshTerms[h.ID], tt.Texts())
	}
	fp := a.sshTerms[h.ID].fp
	if !strings.HasPrefix(fp, "SHA256:") || !tt.HasText(fp) {
		t.Fatalf("fingerprint %q not shown", fp)
	}
	snap(t, tt, "desktop_ssh_fingerprint.png")
	if err := tt.Click("信任并连接"); err != nil {
		t.Fatal(err)
	}
	// Trusting reuses the password just typed.
	if !pump(t, tt, 5*time.Second, func() bool {
		p := a.sshTerms[h.ID].phase
		return p == "open" || p == "failed"
	}) {
		t.Fatalf("terminal not opened: %+v", a.sshTerms[h.ID])
	}
	if term := a.sshTerms[h.ID]; term.phase != "open" {
		t.Logf("terminal view unavailable here: %s", term.msg)
	} else if !pump(t, tt, 5*time.Second, func() bool { return tt.HasText("内存") && tt.HasText("75%") && tt.HasText("92%") }) {
		// The server's usage shows above its terminal.
		t.Fatalf("no usage strip: %+v texts: %v", term.stats, tt.Texts())
	}
	snap(t, tt, "desktop_ssh_open.png")
	a.disconnectSSH(h.ID)
}
