package uiapp

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/clientconn"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// A split pane has its own decoder, local input state and client. Both panes
// share the native window's event loop, device identity and network nodes.
type multiDevice struct {
	retained     clientconn.Sessions
	split        *App
	splitParent  *App
	rightFocused bool
}

func (a *App) sessions() *clientconn.Sessions {
	if a.splitParent != nil {
		return &a.splitParent.retained
	}
	return &a.retained
}

func (a *App) otherConnected(sc sideComputer) bool {
	return a.retained.Has(sc.id) || a.split != nil && a.split.sideConnected(sc)
}

// A removed device may still own the second pane, including a pending dial.
func (a *App) disconnectOther(id string) {
	if id == "" {
		return
	}
	if v := a.split; v != nil && (v.desiredHost == id || v.connectedTo(id)) {
		a.closeSplit(false)
	}
	a.retained.Disconnect(id)
}

func (a *App) connectLabel(sc sideComputer) string {
	if a.otherConnected(sc) {
		return tr("切换")
	}
	return tr("连接")
}

func (a *App) focusedPane() *App {
	if a.rightFocused && a.split != nil {
		return a.split
	}
	return a
}

func (a *App) focusPane() {
	root := a
	if a.splitParent != nil {
		root = a.splitParent
	}
	if root.focusedPane() != a {
		old := root.focusedPane()
		old.releaseDesktopInput()
		old.dsFocus = false
		root.rightFocused = a != root
	}
	a.dsFocus = true
	a.claimSound()
}

func (a *App) closeSplit(keep bool) {
	v := a.split
	if v == nil {
		return
	}
	a.split = nil
	a.rightFocused = false
	v.scanStop()
	v.endRemote(keep)
	v.vdec.Close()
	if a.activeWindow != nil {
		a.focusPane()
	}
}

func (a *App) startSplit(sc sideComputer) {
	if a.conn == nil || sc.server || sc.id == "" || sc.id == a.snapshot.Host.HostID || a.splitParent != nil {
		return
	}
	if a.split != nil && a.split.sideConnected(sc) {
		a.split.focusPane()
		return
	}
	a.closeSplit(true)
	ctx, cancel := context.WithCancel(a.scanCtx)
	v := &App{
		multiDevice: multiDevice{splitParent: a},
		viewer:      true, viewerShown: true, desktop: true, win: a.win,
		services: a.services, hasSvc: a.hasSvc, authStore: a.authStore, configDir: a.configDir,
		scanCtx: ctx, scanStop: cancel, settings: a.settings,
		frameSlot: make(chan protocol.VideoFrame, 1), videoQ: make(chan protocol.VideoFrame, 48),
		fpsTick: time.Now(), pendingUI: make(chan func(), 256),
		besideState:   besideState{vdec: platform.NewVideoDecoder()},
		endpointInput: sc.ep, selectedHostID: sc.ep,
	}
	a.split = v
	if a.activeWindow == nil {
		d, ok := a.chosenDisplay()
		if !ok {
			a.closeSplit(false)
			return
		}
		a.openWindowStream(displayWindow(d))
	}
	go v.frameDecodeWorker()
	go v.videoDecodeWorker()
	v.connectToHost(append([]string{sc.ep}, sc.eps...), sc.id)
}

func (a *App) splitMenu(m *ui.Menu) {
	if a.split != nil {
		if m.Item(tr("关闭分屏")).Chosen() {
			a.closeSplit(true)
		}
		m.Separator()
	}
	n := 0
	for _, sc := range a.sidebarComputers() {
		if sc.server || sc.id == "" || a.sideConnected(sc) {
			continue
		}
		n++
		on := a.split != nil && a.split.desiredHost == sc.id
		item := m.Item(sc.name).Checked(on)
		if a.retained.Has(sc.id) {
			item.Trailing(tr("已连接"))
		}
		if item.Chosen() {
			a.startSplit(sc)
		}
	}
	if n == 0 {
		m.Item(tr("没有其他在线电脑")).Disabled(true)
	}
}

func (a *App) renderPanes(c *ui.Context) {
	if a.split == nil {
		a.renderDesktopStream(c)
		return
	}
	t := c.Theme()
	closeRight := false
	ui.Row(c.Key("two-computers")).Grow(1).Basis(0).FillWidth().Gap(2).Children(func() {
		for i, v := range []*App{a, a.split} {
			active := a.focusedPane() == v
			border := t.Border
			if active {
				border = t.Accent
			}
			ui.Column(c.Key(i)).Grow(1).Basis(0).MinWidth(0).FillHeight().Border(1, border).Clip().Children(func() {
				ui.Row(c).FillWidth().Height(32).Padding(0, 8).AlignItems(ui.Center).Gap(6).Children(func() {
					label := v.snapshot.Host.Hostname
					if label == "" {
						label = v.desiredEndpoint
					}
					if label == "" {
						label = v.endpointInput
					}
					if active {
						statusDotSmall(c, t.Accent)
					}
					title := ui.ButtonBase(c.Key("focus-pane")).Grow(1).MinWidth(0).Height(30).AlignItems(ui.Center).Label(label)
					title.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(600).SingleLine().Shrink(1) })
					if title.Clicked() {
						v.focusPane()
					}
					if i == 1 && barIcon(c, "end-split", "xmark", svgClose, tr("关闭分屏"), false).Clicked() {
						closeRight = true
					}
				})
				if v.activeWindow != nil {
					v.renderDesktopStream(c)
				} else {
					ui.Column(c).Grow(1).FillWidth().Center().Gap(8).Children(func() {
						if v.connecting {
							ui.Spinner(c)
							ui.Text(c, tr("正在连接…"))
							return
						}
						msg := v.failedMsg
						if msg == "" {
							msg = tr("请先在设备列表连接这台电脑")
						}
						ui.Text(c, msg).FontSize(13).TextColor(t.TextMuted)
					})
				}
			})
		}
	})
	if closeRight {
		a.closeSplit(true)
	}
}
