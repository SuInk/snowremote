package uiapp

import (
	"slices"

	"anyremote/internal/protocol"
	"github.com/egoist/mygo/ui"
)

func (d *remoteDesk) readyForTools() bool {
	return !d.asking && !d.sending && d.button == 0 && d.bmp != nil
}

func (d *remoteDesk) screenMenu(m *ui.Menu) {
	for _, option := range []struct {
		title  string
		factor float32
	}{
		{tr("适应窗口"), 1}, {tr("150%（滚轮平移）"), 1.5}, {tr("放大两倍（滚轮平移）"), 2},
	} {
		if m.Item(option.title).Checked(max(d.zoom, 1) == option.factor).Chosen() {
			d.zoom, d.panX, d.panY, d.focus = option.factor, 0, 0, true
			d.wheelX, d.wheelY = 0, 0
		}
	}
}

func (d *remoteDesk) shortcutsMenu(m *ui.Menu) {
	key := func(k string, mods ...string) {
		d.send(protocol.InputEvent{Kind: protocol.InputKeyShortcut, Key: k, Modifiers: mods})
		d.focus = true
	}
	if m.Item(tr("发送 Ctrl+Alt+Del")).Chosen() {
		key("delete", "ctrl", "alt")
	}
	if m.Item(tr("按 Windows 键")).Chosen() {
		key("win")
	}
}

func deskTools(saved []string) []string {
	if saved == nil {
		return []string{"screen", "keys"}
	}
	out := []string{}
	for _, id := range saved {
		if (id == "screen" || id == "keys" || id == "password") && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func (a *App) renderDeskTools(c *ui.Context, d *remoteDesk) {
	for _, id := range deskTools(a.settings.DeskTools) {
		switch id {
		case "screen":
			barIcon(c, "desk-screen", "display", svgDisplay, tr("屏幕"), d.zoom > 1).Menu(d.screenMenu)
		case "keys":
			barIcon(c, "desk-keys", "keyboard", svgKeyboard, tr("快捷键"), false).Menu(d.shortcutsMenu)
		case "password":
			if barIcon(c, "desk-password", "key", svgKey, tr("输入锁屏密码"), false).Clicked() {
				d.asking, d.compose = true, ""
			}
		}
	}
}

func (a *App) customizeDeskTools(m *ui.Menu) {
	tools := deskTools(a.settings.DeskTools)
	save := func(next []string) { a.settings.DeskTools = next; a.saveSettings() }
	for _, tool := range []struct{ id, title string }{{"screen", tr("屏幕")}, {"keys", tr("快捷键")}, {"password", tr("输入锁屏密码")}} {
		i := slices.Index(tools, tool.id)
		m.Submenu(tool.title, func(sub *ui.Menu) {
			if i < 0 {
				if sub.Item(tr("添加到工具栏")).Chosen() {
					save(append(tools, tool.id))
				}
				return
			}
			if i > 0 && sub.Item(tr("左移")).Chosen() {
				tools[i], tools[i-1] = tools[i-1], tools[i]
				save(tools)
			}
			if i+1 < len(tools) && sub.Item(tr("右移")).Chosen() {
				tools[i], tools[i+1] = tools[i+1], tools[i]
				save(tools)
			}
			if sub.Item(tr("从工具栏移除")).Chosen() {
				save(slices.Delete(tools, i, i+1))
			}
		})
	}
	m.Separator()
	if m.Item(tr("恢复默认")).Chosen() {
		save(nil)
	}
}
