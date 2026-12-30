package uiapp

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
)

// 设置 › 连接记录 lists the device that connected, as connected now and then with how long it stayed.
func TestConnectionLogPage(t *testing.T) {
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "886644"})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	app.localHost = srv
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Scroll(c).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(16).Gap(24).Children(func() { app.renderMacThisMacPrefs(c) })
		})
	}, 640, 520, ui.TesterOptions{})

	tt.Frame()
	if !tt.HasText("连接记录") {
		t.Fatalf("no 连接记录 row: %v", tt.Texts())
	}
	app.prefsSub = "connlog"
	tt.Frame()
	if !tt.HasText(tr("还没有设备连过这台 Mac")) {
		t.Fatalf("empty log: %v", tt.Texts())
	}

	phone, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "886644", Store: phone, ForceTCP: true})
	if err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	name := phone.Identity().DeviceName
	if !tt.HasText(name) || !hasPart(tt, "正在连接") {
		t.Fatalf("connected device not listed: %v", tt.Texts())
	}
	snap(t, tt, "connlog_1_connected.png")
	_ = cli.Close()
	time.Sleep(300 * time.Millisecond)
	tt.Frame()
	if !hasPart(tt, "不到 1 分钟") {
		t.Fatalf("stay not ended: %v", tt.Texts())
	}
	snap(t, tt, "connlog_2_left.png")
}

func hasPart(tt *ui.Tester, part string) bool {
	for _, s := range tt.Texts() {
		if strings.Contains(s, part) {
			return true
		}
	}
	return false
}
