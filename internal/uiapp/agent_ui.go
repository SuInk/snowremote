package uiapp

import (
	"os"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// agentMCPCommand is the line that gives Claude Code this Mac's agent screen tools.
func agentMCPCommand() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		exe = "/Applications/AnyRemote.app/Contents/MacOS/AnyRemote"
	}
	if strings.ContainsAny(exe, " '\"") {
		exe = "'" + strings.ReplaceAll(exe, "'", `'\''`) + "'"
	}
	return "claude mcp add anyremote -- " + exe + " mcp"
}

// renderMacAgentPrefs is 设置 › 高级 › 代理屏: a screen of its own for Claude Code or Codex, its
// switch, the pause, and the line that connects an agent to it.
func (a *App) renderMacAgentPrefs(c *ui.Context) {
	if runtime.GOOS != "darwin" || a.simulateMobile || a.localHost == nil {
		return
	}
	st := a.localHost.AgentState()
	if !st.Available {
		return
	}
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("代理屏"), "")
		groupedCard(c, func() {
			macSettingRow(c, tr("代理屏"), tr("给 Claude Code 或 Codex 单独一块屏幕，它在上面操作，不动你的光标和键盘。手机上能看。"), func() {
				on := st.On
				if ui.Switch(c.Key("agent-on"), &on).Label(tr("代理屏")).Changed() {
					action := protocol.AgentStop
					if on {
						action = protocol.AgentStart
					}
					go func() {
						if err := a.localHost.AgentControl(action); err != nil {
							a.runUI(func() { c.Toast(err.Error()) })
						}
					}()
				}
			})
			macRowDivider(c)
			sub := tr("暂停后代理的操作会停住，直到继续。")
			if st.Status == protocol.AIWorking && !st.Paused && st.LastAction != "" {
				sub = tr("正在：") + st.LastAction
			} else if st.Paused && st.Waiting > 0 {
				sub = tr("已暂停，代理在等你继续。")
			}
			macSettingRow(c, tr("暂停代理"), sub, func() {
				paused := st.Paused
				if ui.Switch(c.Key("agent-pause"), &paused).Label(tr("暂停代理")).Changed() {
					action := protocol.AgentResume
					if paused {
						action = protocol.AgentPause
					}
					_ = a.localHost.AgentControl(action)
				}
			})
			macRowDivider(c)
			cmd := agentMCPCommand()
			ui.Column(c).FillWidth().Padding(8, 12).Gap(6).Children(func() {
				ui.Text(c, tr("在终端里运行这一行，把代理屏接入 Claude Code：")).FontSize(12).TextColor(t.TextMuted)
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, cmd).Font("monospace").FontSize(11.5).Grow(1).MinWidth(0).Selectable()
					if pillButton(c.Key("agent-cp"), tr("复制"), false, 26).Clicked() {
						c.WriteClipboard(cmd)
						c.Toast(tr("已复制"))
					}
				})
			})
		})
	})
}
