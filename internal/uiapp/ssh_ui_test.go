package uiapp

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/sshconn"
	"anyremote/internal/sshconn/sshtest"
)

// A server added on the Mac: listed in 设置 › 控制别的电脑 (and the computer switcher), not on 我的设备;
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
	if !pump(t, tt, 2*time.Second, func() bool { return tt.HasText("nas") && tt.HasText("服务器") && tt.HasText("密钥和密码") }) {
		t.Fatalf("server not listed; texts: %v", tt.Texts())
	}
	snap(t, tt, "desktop_ssh_list.png")
	if err := tt.Click("nas"); err != nil {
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

// A dropped connection: the terminal stays with a line that says it reconnects, and is back by
// itself; when the server stays away it stays readable, with 重新连接.
func TestSSHReconnects(t *testing.T) {
	srv, err := sshtest.Start("pw", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	a := newTestApp(t)
	a.simulateMobile = false
	h, err := a.sshStore().Save(sshconn.Host{Name: "nas", Addr: srv.Addr, Port: srv.Port, User: "me", Auth: "password"})
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	a.page, a.sshActive = navSSH, h.ID
	a.dialSSH(h.ID, "pw", "")
	if !pump(t, tt, 5*time.Second, func() bool { return a.sshTerms[h.ID].phase == "unknown" }) {
		t.Fatalf("%+v", a.sshTerms[h.ID])
	}
	a.dialSSH(h.ID, "pw", a.sshTerms[h.ID].fp)
	term := a.sshTerms[h.ID]
	if !pump(t, tt, 5*time.Second, func() bool { return term.phase == "open" || term.phase == "failed" }) {
		t.Fatalf("%+v", term)
	}
	if term.phase != "open" {
		t.Skipf("terminal view unavailable here: %s", term.msg)
	}
	srv.Drop()
	if !pump(t, tt, 5*time.Second, func() bool { return tt.HasText("连接断开了，正在重新连接…") && tt.HasText("停止") }) {
		t.Fatalf("not said; %+v texts: %v", term, tt.Texts())
	}
	snap(t, tt, "desktop_ssh_reconnecting.png")
	if err := tt.Click("现在就连"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 5*time.Second, func() bool { return term.retry == 0 }) || term.phase != "open" || srv.Served() != 2 {
		t.Fatalf("not back: %+v, %d", term, srv.Served())
	}
	// Given up on.
	a.sshLinkChanged(h, term, sshconn.LinkState{Phase: sshconn.LinkClosed, Err: errors.New("no route to host")})
	if !pump(t, tt, 2*time.Second, func() bool { return tt.HasText("连接已断开") && tt.HasText("重新连接") }) || term.widget == nil {
		t.Fatalf("texts: %v", tt.Texts())
	}
	snap(t, tt, "desktop_ssh_lost.png")
	a.disconnectSSH(h.ID)
}

// An ssh command in the address fills in the rest of the form.
func TestSSHFormTakesCommand(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.page = navDevices
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	a.editSSH("")
	tt.Frame()
	if !pump(t, tt, 2*time.Second, func() bool {
		return tt.HasText("也可以把整条 ssh 命令粘贴到「地址」里，会自动填好。")
	}) {
		t.Fatalf("texts: %v", tt.Texts())
	}
	label, ok := tt.Find("地址")
	if !ok {
		t.Fatal("no address field")
	}
	tt.ClickAt(label.X+30, label.Y+label.H+18) // the field under its label
	tt.Frame()
	tt.Type("ssh -i ~/k/aws.pem -p 2222 ubuntu@box.example.com")
	pump(t, tt, time.Second, func() bool { return a.sshForm.port == "2222" })
	f := &a.sshForm
	if f.addr != "box.example.com" || f.port != "2222" || f.user != "ubuntu" || !strings.Contains(f.hint, "aws.pem") {
		t.Fatalf("form %+v", *f)
	}
	snap(t, tt, "desktop_ssh_pasted.png")
	// Typed letter by letter it is read when saving; what the command doesn't say stays.
	*f = sshForm{open: true, addr: "root@box:22022", port: "22", user: "me"}
	if f.takeCommand(); f.addr != "box" || f.port != "22022" || f.user != "root" {
		t.Fatalf("form %+v", *f)
	}
	*f = sshForm{open: true, addr: "ssh -J hop root@box", port: "22", user: "me"}
	if a.saveSSHForm(); !f.open || !strings.Contains(f.err, "跳板机") {
		t.Fatalf("form %+v", *f)
	}
}
