package uiapp

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/sshconn"
	"anyremote/internal/terminalmcp"
)

type mcpPreferences struct {
	events   []terminalmcp.AccessEvent
	logError bool
	access   terminalmcp.Access
	problem  string
	clients  map[terminalmcp.Client]*mcpClientState
}

type mcpClientState struct {
	busy, registered bool
	note             string
}

func (a *App) checkMCPClient(client terminalmcp.Client, state *mcpClientState, install bool) {
	state.busy = true
	dir := a.configDir
	go func() {
		ok, err := client.Register(dir, install)
		a.runUI(func() {
			state.busy, state.registered = false, ok
			switch {
			case errors.Is(err, terminalmcp.ErrConflict):
				state.note = tr("已有同名的 anyremote 服务，已保留原配置。")
			case err != nil:
				state.note = tr("无法更新配置，请检查文件格式和读写权限。")
			case ok:
				state.note = tr("已写入用户配置。重新打开客户端后生效。")
			default:
				state.note = ""
			}
		})
	}()
}

func (a *App) saveMCPAccess(next terminalmcp.Access) {
	if err := terminalmcp.SaveAccess(a.configDir, next); err != nil {
		a.mcpPrefs.problem = tr("无法保存 MCP 权限，仍沿用之前的设置。")
		return
	}
	a.mcpPrefs.access = next
	a.mcpPrefs.problem = ""
}

type mcpChoice struct {
	id, name, detail, tooltip string
	checked                   bool
}

func (a *App) mcpChoices(access terminalmcp.Access) (devices, servers []mcpChoice) {
	// Discovery can describe a host, but cannot make it eligible for MCP.
	pinned := a.authStore.PinnedHosts()
	online := map[string]sideComputer{}
	for _, d := range a.sidebarComputers() {
		online[d.id] = d
	}
	for id, name := range pinned {
		d, found := online[id]
		status := tr("离线")
		if found {
			status = tr("在线")
		}
		tip := tr("设备 ID") + " " + id
		if name == "" {
			name = tr("未命名设备")
			if reported := firstNonEmpty(d.name, a.heardNames[id]); reported != "" && reported != id {
				tip += "\n" + fmt.Sprintf(tr("未验证名称：%s"), reported)
			}
		}
		if group := a.groupOf(id); group != "" {
			name += " · " + group
		}
		devices = append(devices, mcpChoice{id: id, name: name, detail: status, tooltip: tip, checked: slices.Contains(access.Devices, id)})
	}
	slices.SortFunc(devices, func(x, y mcpChoice) int {
		if x.name != y.name {
			return strings.Compare(x.name, y.name)
		}
		return strings.Compare(x.id, y.id)
	})
	// Keep identical names distinguishable without showing a raw ID.
	for i := 0; i < len(devices); {
		j := i + 1
		for j < len(devices) && devices[j].name == devices[i].name {
			j++
		}
		if j-i > 1 {
			for k := i; k < j; k++ {
				devices[k].name += fmt.Sprintf(" (%d)", k-i+1)
			}
		}
		i = j
	}
	for _, h := range a.sshHosts() {
		if h.Proto() == sshconn.KindSSH {
			servers = append(servers, mcpChoice{id: h.ID, name: h.DisplayLabel(), detail: h.Target(), checked: access.SSH[h.ID] == h.Target()})
		}
	}
	return devices, servers
}

func (a *App) renderMCPPreferences(c *ui.Context) {
	if a.mcpPrefs == nil {
		p := &mcpPreferences{clients: make(map[terminalmcp.Client]*mcpClientState)}
		p.refreshLog(a.configDir)
		var err error
		if p.access, err = terminalmcp.LoadAccess(a.configDir); err != nil {
			p.problem = tr("无法读取 MCP 权限，已暂停访问。")
		}
		for _, client := range []terminalmcp.Client{terminalmcp.Codex, terminalmcp.ClaudeCode} {
			p.clients[client] = &mcpClientState{}
			a.checkMCPClient(client, p.clients[client], false)
		}
		a.mcpPrefs = p
	}
	p := a.mcpPrefs
	prefsRows(c, func(c *ui.Context) {
		macSettingRow(c, tr("启用 MCP"), tr("允许本机 AI 读取所选终端的历史并执行命令。双向访问需在两端分别开启。"), func() {
			next := p.access
			if macSwitch(c.Key("pref-mcp"), &next.Enabled).Label(tr("MCP 总开关")).Changed() {
				a.saveMCPAccess(next)
			}
		})
	})
	if p.problem != "" {
		ui.Text(c, p.problem).FontSize(12).TextColor(c.Theme().Warning)
	}
	devices, servers := a.mcpChoices(p.access)
	a.mcpChoiceGroup(c, tr("允许访问的设备"), tr("先用 SnowRemote 连接一次要授权的电脑。"), devices, false)
	a.mcpChoiceGroup(c, tr("允许访问的 SSH 服务器"), tr("在「设备互联」添加 SSH 服务器并验证指纹。"), servers, true)
	active := func(choice mcpChoice) bool { return choice.checked }
	ready := p.access.Enabled && (slices.ContainsFunc(devices, active) || slices.ContainsFunc(servers, active))
	clientRow := func(client terminalmcp.Client) func(*ui.Context) {
		return func(c *ui.Context) {
			state := p.clients[client]
			note := state.note
			if state.registered && !ready {
				note = ""
			}
			macSettingRow(c, string(client), note, func() {
				if state.registered {
					status, color := tr("已接入"), c.Theme().Success
					if !ready {
						status, color = tr("已暂停"), c.Theme().TextMuted
					}
					statusDot(c, color)
					ui.Text(c, status).FontSize(13).TextColor(c.Theme().TextMuted)
					return
				}
				b := macButton(c.Key("mcp-add-"+string(client)), tr("一键接入"), ready).Label(fmt.Sprintf(tr("接入 %s"), client)).Disabled(!ready || state.busy)
				if b.Clicked() && ready && !state.busy {
					a.checkMCPClient(client, state, true)
				}
			})
		}
	}
	prefsSection(c, tr("AI 客户端"), func() {
		prefsRows(c, clientRow(terminalmcp.Codex), clientRow(terminalmcp.ClaudeCode), a.mcpPromptRow)
		note := tr("取消勾选会断开对应连接。关闭 MCP 会暂停全部访问，并保留选择。")
		if !ready {
			note = tr("开启 MCP 并至少勾选一个目标后，即可接入。")
			if p.clients[terminalmcp.Codex].registered || p.clients[terminalmcp.ClaudeCode].registered {
				note = tr("访问已暂停。开启 MCP 并勾选目标后即可恢复，无需重新接入。")
			}
		}
		ui.Text(c, note).FontSize(12).TextColor(c.Theme().TextMuted)
	})
	p.renderLog(c, a.configDir, devices, servers)
}

func (a *App) mcpChoiceGroup(c *ui.Context, title, empty string, choices []mcpChoice, ssh bool) {
	prefsSection(c, title, func() {
		groupedCard(c, func() {
			if len(choices) == 0 {
				ui.Text(c, empty).TextColor(c.Theme().TextMuted).FontSize(13).Padding(12, 16)
				return
			}
			for i, item := range choices {
				if i > 0 {
					macRowDivider(c)
				}
				ui.Row(c).FillWidth().MinHeight(42).Padding(8, 16).Gap(12).AlignItems(ui.Center).Children(func() {
					checked := item.checked
					key := "mcp-device-"
					if ssh {
						key = "mcp-ssh-"
					}
					box := ui.Checkbox(c.Key(key+item.id), &checked, item.name).Grow(1).MinWidth(0)
					if !ssh {
						box.Tooltip(item.tooltip)
					}
					if box.Changed() {
						a.setMCPChoice(item, ssh, checked)
					}
					ui.Text(c, item.detail).FontSize(12).TextColor(c.Theme().TextMuted).SingleLine().TruncateMiddle().MinWidth(0)
				})
			}
		})
	})
}

func (a *App) setMCPChoice(item mcpChoice, ssh, checked bool) {
	next := a.mcpPrefs.access
	if ssh {
		next.SSH = maps.Clone(next.SSH)
		if next.SSH == nil {
			next.SSH = make(map[string]string)
		}
		if checked {
			next.SSH[item.id] = item.detail
		} else {
			delete(next.SSH, item.id)
		}
	} else {
		next.Devices = slices.DeleteFunc(slices.Clone(next.Devices), func(id string) bool { return id == item.id })
		if checked {
			next.Devices = append(next.Devices, item.id)
		}
	}
	a.saveMCPAccess(next)
}

func (a *App) mcpPromptRow(c *ui.Context) {
	macSettingRow(c, tr("其他客户端"), tr("把提示词粘贴到本机的 AI 客户端，让它帮你配置。"), func() {
		if macButton(c.Key("mcp-copy-prompt"), tr("复制安装提示词"), false).Clicked() {
			entry, err := terminalmcp.LaunchJSON(a.configDir)
			if err != nil {
				c.Toast(tr("找不到 SnowRemote 程序，请重新打开应用。"))
				return
			}
			c.WriteClipboard(tr("请为当前 AI 客户端安装本机的 SnowRemote MCP 服务，使用当前用户范围和 stdio 传输。按客户端支持的格式添加下面的配置，保留其他设置。若已存在不同的 snowremote 配置，请先告诉我，不要覆盖。不要更改设备授权、读取凭据或自动批准工具。安装后只验证服务能否连接并列出工具，不要打开终端或执行远程命令。") + "\n\n" + entry)
			c.Toast(tr("已复制"))
		}
	})
}

func (p *mcpPreferences) refreshLog(dir string) {
	events, err := terminalmcp.AccessLog(dir)
	p.events, p.logError = events, err != nil
}

func (p *mcpPreferences) renderLog(c *ui.Context, dir string, devices, servers []mcpChoice) {
	prefsSection(c, tr("访问日志"), func() {
		groupedCard(c, func() {
			note := tr("仅保留本机最近 100 次 MCP 调用，不记录输入和输出。")
			if len(p.events) == 0 {
				note = tr("暂无 MCP 访问记录。")
			}
			if p.logError {
				note = tr("无法读取 MCP 访问日志。")
			}
			macSettingRow(c, note, "", func() {
				if macButton(c.Key("mcp-refresh"), tr("刷新"), false).Clicked() {
					p.refreshLog(dir)
				}
			})
			if len(p.events) == 0 {
				return
			}
			names := map[string]string{}
			for _, d := range devices {
				names[terminalmcp.TargetTag("host:"+d.id)] = d.name
			}
			for _, h := range servers {
				names[terminalmcp.TargetTag("ssh:"+h.id)] = "SSH · " + h.name
			}
			actions := map[string]string{
				"targets_list":   tr("列出目标"),
				"terminal_list":  tr("列出终端"),
				"terminal_open":  tr("打开终端"),
				"terminal_read":  tr("读取输出"),
				"terminal_write": tr("发送输入"),
				"terminal_close": tr("关闭句柄"),
			}
			for _, e := range p.events {
				macRowDivider(c)
				target := firstNonEmpty(names[e.Target], e.Target)
				sub := e.Time.Local().Format("2006-01-02 15:04:05")
				if target != "" {
					sub += " · " + target
				}
				macSettingRow(c, e.Client+" · "+actions[e.Action], sub, func() {
					label, color := tr("调用成功"), c.Theme().Success
					if !e.OK {
						label, color = tr("调用失败"), c.Theme().Warning
					}
					ui.Text(c, label).FontSize(12).TextColor(color)
				})
			}
		})
	})
}
