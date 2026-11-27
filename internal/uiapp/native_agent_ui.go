package uiapp

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// openAgentThread enters a native mobile conversation view and subscribes to live incremental updates.
func (a *App) openAgentThread(th protocol.AgentThreadSummary) {
	a.activeThreadID = th.ThreadID
	a.activeThread = protocol.AgentThreadSnapshotPayload{Summary: th}
	if th.Workspace != "" {
		a.diffWorkspace = th.Workspace
	}
	a.page = navChats
	if a.conn != nil {
		_ = a.conn.WatchAgentThread(th.ThreadID)
		if th.Workspace != "" {
			_ = a.conn.GetGitDiff(th.Workspace)
		}
	}
}

func (a *App) closeAgentThreadToInbox() {
	a.activeThreadID = ""
	if a.conn != nil {
		_ = a.conn.WatchAgentThread("")
		_ = a.conn.ListAgentThreads()
	}
}

func (a *App) submitNativeAgentPrompt(promptText string) {
	txt := strings.TrimSpace(promptText)
	if txt == "" || a.conn == nil {
		return
	}
	ws := a.activeThread.Summary.Workspace
	if ws == "" {
		ws = a.diffWorkspace
	}
	_ = a.conn.SendAgentPrompt(protocol.SendAgentPromptRequest{
		ThreadID:  a.activeThreadID,
		Provider:  a.activeThread.Summary.Provider,
		Workspace: ws,
		Prompt:    txt,
	})
}

func providerBadgeStyle(provider string) (label, mono string, accent ui.Color) {
	switch provider {
	case protocol.ProviderAntigravity:
		return "Antigravity", "A", ui.Hex("#0A84FF")
	case protocol.ProviderClaude:
		return "Claude", "C", ui.Hex("#D97757")
	case protocol.ProviderCodex:
		return "Codex", "X", ui.Hex("#10A37F")
	default:
		return "Agent", "AI", ui.Hex("#6366F1")
	}
}

func formatRelativeTime(unixSec int64) string {
	if unixSec <= 0 {
		return ""
	}
	d := time.Since(time.Unix(unixSec, 0))
	if d < 45*time.Second {
		return "刚刚"
	}
	if d < time.Hour {
		return fmt.Sprintf("%d分钟前", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%d小时前", int(d.Hours()))
	}
	return time.Unix(unixSec, 0).Format("01-02 15:04")
}

// MARK: - Tab 1: Native AI Conversations (Inbox + Native Mobile Chat Stream)

func (a *App) renderNativeChatsTab(c *ui.Context) {
	if a.desktop && a.conn != nil {
		// Desktop: the list and the open conversation side by side, like Mail.
		t := c.Theme()
		ui.Row(c).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).Width(chatListWidth(a.mainWidth(c))).Shrink(0).FillHeight().Background(t.Surface).Children(func() {
				a.renderNativeThreadInbox(c)
			})
			ui.Box(c).Width(1).FillHeight().Background(t.Border)
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Children(func() {
				if a.activeThreadID != "" {
					a.renderNativeThreadDetail(c)
					return
				}
				ui.Column(c).Grow(1).Basis(0).FillWidth().Center().Gap(8).Children(func() {
					sf(c, "bubble.left.and.bubble.right", svgChat, 30).Color(t.TextMuted.Alpha(0.6))
					ui.Text(c, "选一个会话").FontSize(14).Bold().TextColor(t.TextMuted)
					ui.Text(c, "电脑上 Antigravity、Claude、Codex 的对话都在左边").FontSize(12.5).TextColor(t.TextMuted)
				})
			})
		})
		return
	}
	if a.activeThreadID != "" {
		a.renderNativeThreadDetail(c)
		return
	}
	a.renderNativeThreadInbox(c)
}

// chatListWidth is the conversation list's width beside an open conversation on desktop.
func chatListWidth(mainW float32) float32 {
	return min(max(mainW*0.36, 300), 400)
}

func (a *App) renderNativeThreadInbox(c *ui.Context) {
	t := c.Theme()

	if a.conn == nil {
		ui.Column(c).Grow(1).Basis(0).FillWidth().Center().Padding(32).Gap(12).Children(func() {
			sf(c, "bubble.left.and.bubble.right", svgChat, 34).Color(t.TextMuted)
			msg := "尚未连接电脑主机"
			if a.connecting {
				msg = "正在连接电脑主机…"
			}
			ui.Text(c, msg).FontSize(14).Bold().TextColor(t.TextMuted)
			if !a.connecting {
				if ui.PrimaryButton(c, "选择或配对电脑").Clicked() {
					a.page = navDevices
				}
			}
		})
		return
	}

	ui.Column(c).Grow(1).Basis(0).FillWidth().Children(func() {
		// Provider Filter Segmented Bar + Search
		ui.Column(c).FillWidth().Padding(10, 12, 10, 12).Gap(8).Background(t.Surface).Shrink(0).Children(func() {
			ui.SearchField(c, &a.searchQuery).Placeholder("搜索会话").FillWidth()
			ui.Row(c.Key("prov-filter")).Gap(4).Children(func() {
				filters := []struct {
					id  string
					lbl string
				}{
					{"", "全部"},
					{protocol.ProviderAntigravity, "Antigravity"},
					{protocol.ProviderClaude, "Claude"},
					{protocol.ProviderCodex, "Codex"},
				}
				for _, f := range filters {
					f := f
					active := a.providerFilter == f.id
					fb := ui.ButtonBase(c.Key("pf-"+f.lbl)).Height(26).Padding(0, 10).Radius(13).Center().Label(f.lbl).Selected(active)
					if active {
						fb.Background(t.Text)
					} else if fb.Hovered() {
						fb.Background(secondaryFill(t))
					}
					fb.Children(func() {
						col := t.TextMuted
						if active {
							col = t.Background
						}
						ui.Text(c, f.lbl).FontSize(12).Bold().TextColor(col).SingleLine()
					})
					if fb.Clicked() {
						a.providerFilter = f.id
					}
				}
			})
		})
		ui.Divider(c)

		q := strings.ToLower(strings.TrimSpace(a.searchQuery))
		var visible []protocol.AgentThreadSummary
		for _, th := range a.agentThreads {
			if a.providerFilter != "" && th.Provider != a.providerFilter {
				continue
			}
			if q != "" {
				hay := strings.ToLower(th.Title + " " + th.Preview + " " + th.Workspace + " " + th.Provider)
				if !strings.Contains(hay, q) {
					continue
				}
			}
			visible = append(visible, th)
		}

		ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
			if len(visible) == 0 {
				ui.Column(c).FillWidth().Padding(48, 16).Center().Gap(8).Children(func() {
					msg := "还没有会话"
					if q != "" || a.providerFilter != "" {
						msg = "没有匹配的会话"
					}
					ui.Text(c, msg).FontSize(13.5).Bold().TextColor(t.TextMuted)
					ui.Text(c, "电脑上 Antigravity、Claude、Codex 的对话会自动出现在这里。").
						FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center)
					if ui.Button(c, "刷新").Clicked() {
						_ = a.conn.ListAgentThreads()
					}
				})
				return
			}
			pad := float32(0)
			if !a.desktop {
				pad = 16 // phone: one inset card, iOS style
			}
			ui.Column(c).FillWidth().Padding(pad*0.75, pad, a.tabBarReserve(0), pad).Children(func() {
				list := func() {
					for i, th := range visible {
						if i > 0 {
							ui.Divider(c).Margin(0, 0, 0, 44)
						}
						a.renderThreadRow(c, th)
					}
				}
				if a.desktop {
					list()
				} else {
					groupedCard(c, list)
				}
			})
		})
	})
}

// renderThreadRow is one conversation in the list: a quiet, Mail-like row.
func (a *App) renderThreadRow(c *ui.Context, th protocol.AgentThreadSummary) {
	t := c.Theme()
	pName, pMono, pColor := providerBadgeStyle(th.Provider)
	selected := a.desktop && th.ThreadID == a.activeThreadID
	row := ui.ButtonBase(c.Key("th-card-"+th.ThreadID)).FillWidth().Padding(11, 14, 11, 12).
		AlignItems(ui.Stretch).Label(th.Title).Selected(selected)
	switch {
	case selected:
		row.Background(t.Text.Alpha(0.07))
	case row.Hovered():
		row.Background(t.Text.Alpha(0.035))
	}
	row.Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
			ui.Box(c).Size(22, 22).Radius(6).Shrink(0).Center().Margin(1, 0, 0, 0).
				Background(pColor.Alpha(0.14)).Children(func() {
				ui.Text(c, pMono).FontSize(11).Bold().TextColor(pColor)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, th.Title).FontSize(13.5).Bold().TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
					if th.Status == "running" {
						statusDot(c, t.Success)
					}
					ui.Text(c, formatRelativeTime(th.UpdatedAt)).FontSize(11.5).TextColor(t.TextMuted).Shrink(0).SingleLine()
				})
				meta := pName
				if th.Workspace != "" {
					meta += " · " + filepath.Base(th.Workspace)
				}
				if th.ChangedFiles > 0 {
					meta += fmt.Sprintf(" · %d 处改动", th.ChangedFiles)
				}
				ui.Text(c, meta).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				if th.Preview != "" {
					lines := 2
					if a.desktop {
						lines = 1
					}
					ui.Text(c, th.Preview).FontSize(12.5).TextColor(t.TextMuted).MaxLines(lines)
				}
			})
		})
	})
	if row.Clicked() {
		a.openAgentThread(th)
	}
}

func (a *App) renderNativeThreadDetail(c *ui.Context) {
	t := c.Theme()
	sum := a.activeThread.Summary
	msgs := a.activeThread.Messages
	_, _, pColor := providerBadgeStyle(sum.Provider)

	ui.Column(c).Grow(1).Basis(0).FillWidth().Children(func() {
		// Native Vertical Chat Stream (100% Phone-Optimized Typography, Zero Horizontal Pan!)
		ui.Scroll(c.Key("chat-scroll-" + sum.ThreadID)).Grow(1).Basis(0).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(820).Padding(14, 14, 22, 14).Gap(14).Children(func() {
				if len(msgs) == 0 {
					ui.Column(c).FillWidth().Padding(48, 16).Center().Gap(8).Children(func() {
						ui.Spinner(c)
						ui.Text(c, "正在同步原生对话记录…").FontSize(12.5).TextColor(t.TextMuted)
					})
					return
				}

				for _, m := range msgs {
					m := m
					if m.Role == "user" {
						a.renderNativeUserBubble(c, m)
					} else {
						a.renderNativeAssistantCard(c, m, pColor)
					}
				}
			})
		})

		// Bottom Native Prompt & Command Composer
		ui.Divider(c)
		ui.Column(c).FillWidth().Padding(8, 12, 10, 12).Gap(8).Background(t.Surface).Shrink(0).Children(func() {
			// Quick 1-Tap Prompt & Workspace Command Pills
			ui.ScrollHorizontal(c).FillWidth().Gap(6).Shrink(0).Children(func() {
				quicks := []struct {
					lbl string
					act func()
				}{
					{"继续推进", func() { a.submitNativeAgentPrompt("请继续推进当前任务") }},
					{"跑测试 (! go test)", func() { a.submitNativeAgentPrompt("! go test ./...") }},
					{"Git 状态", func() { a.submitNativeAgentPrompt("! git status -sb") }},
					{"总结改动", func() { a.submitNativeAgentPrompt("请简明总结目前的改动与验证结果") }},
					{"查看 Diff", func() {
						if sum.Workspace != "" {
							a.diffWorkspace = sum.Workspace
						}
						if a.conn != nil {
							_ = a.conn.GetGitDiff(a.diffWorkspace)
						}
						a.page = navDiffs
					}},
				}
				for _, qp := range quicks {
					qp := qp
					b := ui.ButtonBase(c.Key("qp-"+qp.lbl)).Height(27).Padding(0, 11).Radius(13.5).Shrink(0).Center().
						Background(secondaryFill(t))
					if b.Hovered() {
						b.Background(t.SurfaceHover)
					}
					b.Children(func() {
						ui.Text(c, qp.lbl).FontSize(11.5).Bold().TextColor(t.Text).SingleLine()
					})
					if b.Clicked() {
						qp.act()
					}
				}
			})

			if a.promptAckBanner != "" {
				ui.Text(c, a.promptAckBanner).FontSize(11).TextColor(t.Success).Padding(0, 4).SingleLine()
			}

			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				_, _, bSafe, _ := c.SafeArea()
				inp := ui.TextInput(c.Key(a.inputKey("native-chat-input")), &a.agentDraft).
					Radius(18).
					Placeholder("发消息给电脑 AI，或输入 ! 命令 直接执行…").ReturnKey(ui.ReturnSend).Grow(1)
				a.consumeInputFocus("native-chat", inp)
				sendNow := inp.Submitted()
				sendBtn := ui.ButtonBase(c.Key("native-chat-send")).Height(34).Padding(0, 15).Radius(17).Shrink(0).Center().
					Background(t.Accent)
				if sendBtn.Hovered() {
					sendBtn.Background(t.AccentHover)
				}
				sendBtn.Children(func() {
					ui.Text(c, "发送").FontSize(12.5).Bold().TextColor(ui.RGB(255, 255, 255))
				})
				if sendBtn.Clicked() {
					sendNow = true
				}
				if bSafe > 100 {
					if ui.Button(c.Key("native-chat-hide"), "收起").Shrink(0).Clicked() {
						a.dismissKeyboard()
					}
				}
				if sendNow && strings.TrimSpace(a.agentDraft) != "" {
					draft := a.agentDraft
					a.agentDraft = ""
					a.submitNativeAgentPrompt(draft)
				}
			})
		})
	})
}

func (a *App) renderNativeUserBubble(c *ui.Context, m protocol.AgentMessage) {
	t := c.Theme()
	ui.Column(c.Key("msg-"+m.ID)).FillWidth().AlignItems(ui.End).Padding(0, 0, 0, 44).Gap(3).Children(func() {
		ui.Column(c).Padding(10, 14).Radius(18).
			Background(t.Accent).Children(func() {
			ui.Text(c, m.Text).FontSize(13.5).TextColor(ui.RGB(255, 255, 255)).Selectable()
		})
		var meta []string
		if m.Pending {
			meta = append(meta, "已投递")
		}
		if ts := formatRelativeTime(m.Timestamp); ts != "" {
			meta = append(meta, ts)
		}
		if len(meta) > 0 {
			ui.Text(c, strings.Join(meta, " · ")).FontSize(10).TextColor(t.TextMuted).Padding(0, 4).SingleLine()
		}
	})
}

func (a *App) renderNativeAssistantCard(c *ui.Context, m protocol.AgentMessage, pColor ui.Color) {
	t := c.Theme()
	ui.Column(c.Key("msg-"+m.ID)).FillWidth().Padding(13, 14).Gap(9).Radius(15).
		Background(t.Surface).Border(1, t.Border).Children(func() {

		// Header: Agent Dot + Model + Timestamp
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			statusDot(c, pColor)
			lbl := "AI 助手"
			if m.Model != "" {
				lbl = m.Model
			}
			ui.Text(c, lbl).FontSize(11.5).Bold().TextColor(t.TextMuted).Grow(1).SingleLine()
			if ts := formatRelativeTime(m.Timestamp); ts != "" {
				ui.Text(c, ts).FontSize(10.5).TextColor(t.TextMuted).Shrink(0).SingleLine()
			}
		})

		// Collapsible Thinking / Reasoning Pill with Vector Chevron
		if m.Thinking != "" {
			expanded := a.expandedThinking[m.ID]
			thBtn := ui.ButtonBase(c.Key("thk-"+m.ID)).FillWidth().Padding(7, 11).Radius(10).
				Background(secondaryFill(t)).AlignItems(ui.Start)
			thBtn.Children(func() {
				ui.Column(c).FillWidth().Gap(5).Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						if expanded {
							sf(c, "chevron.down", svgChevronDown, 10).Color(t.TextMuted)
							ui.Text(c, "思考过程").FontSize(11.5).Bold().TextColor(t.TextMuted).SingleLine()
						} else {
							sf(c, "chevron.right", svgChevronRight, 10).Color(t.TextMuted)
							ui.Text(c, "思考过程 · 点击展开").FontSize(11.5).Bold().TextColor(t.TextMuted).SingleLine()
						}
					})
					if expanded {
						ui.Text(c, m.Thinking).FontSize(12).TextColor(t.TextMuted).Selectable()
					}
				})
			})
			if thBtn.Clicked() {
				a.expandedThinking[m.ID] = !expanded
			}
		}

		// Compact Wrapped Tool Call Chips
		if len(m.ToolCalls) > 0 {
			ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
				limit := min(len(m.ToolCalls), 8)
				for i := 0; i < limit; i++ {
					tc := m.ToolCalls[i]
					ui.Box(c).Padding(3.5, 9).Radius(8).Background(secondaryFill(t)).Children(func() {
						ui.Text(c, tc.Summary).FontSize(11).TextColor(t.TextMuted).SingleLine()
					})
				}
				if len(m.ToolCalls) > limit {
					ui.Box(c).Padding(3.5, 9).Radius(8).Background(secondaryFill(t)).Children(func() {
						ui.Textf(c, "+%d 步操作", len(m.ToolCalls)-limit).FontSize(11).TextColor(t.TextMuted).SingleLine()
					})
				}
			})
		}

		// Native Structured Markdown Body (Headings, Hanging-Indent Bullets, Code Blocks with Copy!)
		if m.Text != "" {
			a.renderNativeMarkdownBlocks(c, m.ID, m.Text)
		}
	})
}

func (a *App) renderNativeMarkdownBlocks(c *ui.Context, msgID, md string) {
	t := c.Theme()
	lines := strings.Split(md, "\n")
	inCode := false
	var codeBuf []string
	var paraBuf []string
	blockIdx := 0

	flushPara := func() {
		if len(paraBuf) == 0 {
			return
		}
		joined := strings.TrimSpace(strings.Join(paraBuf, "\n"))
		paraBuf = paraBuf[:0]
		if joined != "" {
			ui.Text(c, joined).FontSize(13.5).TextColor(t.Text).Selectable()
		}
	}

	flushCode := func() {
		code := strings.TrimRight(strings.Join(codeBuf, "\n"), "\n")
		codeBuf = codeBuf[:0]
		if code == "" {
			return
		}
		blockIdx++
		bKey := fmt.Sprintf("%s-code-%d", msgID, blockIdx)
		codeCopy := code
		ui.Column(c.Key(bKey)).FillWidth().Radius(10).Clip().
			Background(ui.Hex("#141418")).Border(1, t.Border).Children(func() {
			ui.Row(c).FillWidth().Padding(4, 10).Justify(ui.SpaceBetween).AlignItems(ui.Center).
				Background(ui.Hex("#1E1E24")).Children(func() {
				ui.Text(c, "代码片段").FontSize(10.5).Bold().TextColor(ui.RGB(165, 165, 180))
				cpBtn := ui.ButtonBase(c.Key(bKey+"-cp")).Height(20).Padding(0, 7).Radius(5).Center()
				cpBtn.Children(func() {
					ui.Text(c, "复制").FontSize(10.5).Bold().TextColor(t.Accent)
				})
				if cpBtn.Clicked() && a.hasSvc {
					a.services.WriteClipboard(codeCopy)
					c.Toast("已复制代码片段")
				}
			})
			ui.Box(c).FillWidth().Padding(9, 11).Children(func() {
				ui.Text(c, codeCopy).FontSize(12).TextColor(ui.RGB(232, 232, 240)).Selectable()
			})
		})
	}

	for _, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, "```") {
			if inCode {
				flushCode()
				inCode = false
			} else {
				flushPara()
				inCode = true
			}
			continue
		}
		if inCode {
			codeBuf = append(codeBuf, ln)
			continue
		}
		if trimmed == "" {
			flushPara()
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			flushPara()
			hdr := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			if hdr != "" {
				ui.Text(c, hdr).FontSize(14.5).Bold().TextColor(t.Text).Padding(3, 0, 1, 0)
			}
			continue
		}
		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
			flushPara()
			itemTxt := strings.TrimSpace(trimmed[2:])
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Padding(1, 2).Children(func() {
				ui.Box(c).Padding(7, 0, 0, 0).Shrink(0).Children(func() {
					ui.Box(c).Size(4.5, 4.5).Radius(2.5).Background(t.TextMuted)
				})
				ui.Text(c, itemTxt).FontSize(13.5).TextColor(t.Text).Grow(1).MinWidth(0).Selectable()
			})
			continue
		}
		paraBuf = append(paraBuf, ln)
	}
	if inCode {
		flushCode()
	}
	flushPara()
}

// MARK: - Tab 2: Native Mobile Git Diff & 1-Tap Approve/Reject Page

func (a *App) renderNativeDiffsTab(c *ui.Context) {
	t := c.Theme()
	if a.conn == nil {
		ui.Column(c).Grow(1).Basis(0).FillWidth().Center().Padding(32).Gap(12).Children(func() {
			sf(c, "plus.forwardslash.minus", svgDiff, 32).Color(t.TextMuted)
			ui.Text(c, "连接电脑后即可审批项目代码变更").FontSize(13.5).TextColor(t.TextMuted)
		})
		return
	}

	// Collect candidate workspaces from threads
	wsSet := map[string]bool{}
	var workspaces []string
	if a.diffWorkspace != "" {
		wsSet[a.diffWorkspace] = true
		workspaces = append(workspaces, a.diffWorkspace)
	}
	for _, th := range a.agentThreads {
		if th.Workspace != "" && !wsSet[th.Workspace] {
			wsSet[th.Workspace] = true
			workspaces = append(workspaces, th.Workspace)
		}
	}

	diff := a.gitDiff
	ui.Column(c).Grow(1).Basis(0).FillWidth().Children(func() {
		// Workspace Summary Header
		ui.Column(c).FillWidth().Padding(10, 14).Gap(8).Background(t.Surface).Shrink(0).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				wsTitle := "默认工作区"
				if diff.Workspace != "" {
					wsTitle = filepath.Base(diff.Workspace)
				} else if a.diffWorkspace != "" {
					wsTitle = filepath.Base(a.diffWorkspace)
				}
				if len(workspaces) > 1 {
					toolbarMenuButton(c.Key("diff-ws-pick"), "folder", svgGrid, wsTitle, false, func(m *ui.Menu) {
						for _, w := range workspaces {
							w := w
							if m.Item(filepath.Base(w)).Subtitle(w).Radio(w == a.diffWorkspace).Chosen() {
								a.diffWorkspace = w
								_ = a.conn.GetGitDiff(w)
							}
						}
					})
				} else {
					ui.Text(c, wsTitle).FontSize(14).Bold().SingleLine()
				}

				if diff.Branch != "" {
					ui.Box(c).Padding(2, 7).Radius(5).Background(t.Background).Border(1, t.Border).Children(func() {
						ui.Text(c, diff.Branch).FontSize(11).Bold().TextColor(t.TextMuted).SingleLine()
					})
				}

				ui.Spacer(c)

				if diff.TotalAdd > 0 || diff.TotalDel > 0 {
					ui.Box(c).Padding(2, 7).Radius(6).Background(secondaryFill(t)).Children(func() {
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							ui.Textf(c, "+%d", diff.TotalAdd).FontSize(11.5).Bold().TextColor(t.Success).SingleLine()
							ui.Textf(c, "-%d", diff.TotalDel).FontSize(11.5).Bold().TextColor(t.Danger).SingleLine()
						})
					})
				}
			})

			// Batch Stage & Commit Bar when there are changes
			if len(diff.Files) > 0 {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c.Key("git-commit-msg"), &a.commitDraft).
						Placeholder("输入 Commit 提交说明…").Grow(1)
					if ui.Button(c.Key("git-stage-all"), "全部暂存").Shrink(0).Clicked() {
						_ = a.conn.ApplyGitAction(protocol.GitFileActionRequest{
							Workspace: diff.Workspace,
							Action:    "stage_all",
						})
					}
					if ui.PrimaryButton(c.Key("git-commit-btn"), "提交").Shrink(0).Clicked() {
						msg := a.commitDraft
						a.commitDraft = ""
						_ = a.conn.ApplyGitAction(protocol.GitFileActionRequest{
							Workspace:     diff.Workspace,
							Action:        "commit",
							CommitMessage: msg,
						})
						c.Toast("已提交代码变更")
					}
				})
			}
		})
		ui.Divider(c)

		ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(12, 14, 28, 14).Gap(12).Children(func() {
				if !diff.IsRepo {
					ui.Column(c).FillWidth().Padding(48, 16).Center().Gap(8).Children(func() {
						ui.Text(c, "当前目录尚未初始化 Git 仓库").FontSize(13.5).Bold().TextColor(t.TextMuted)
						if diff.Workspace != "" {
							ui.Text(c, diff.Workspace).FontSize(11.5).TextColor(t.TextMuted).TextAlign(ui.Center)
						}
					})
					return
				}
				if len(diff.Files) == 0 {
					ui.Column(c).FillWidth().Padding(48, 16).Center().Gap(8).Children(func() {
						ui.Text(c, "工作区干净，暂无未提交改动").FontSize(13.5).Bold().TextColor(t.Success)
						ui.Text(c, diff.Workspace).FontSize(11.5).TextColor(t.TextMuted).TextAlign(ui.Center)
					})
					return
				}

				for idx, f := range diff.Files {
					f := f
					expanded, hasKey := a.expandedDiffFiles[f.Path]
					if !hasKey {
						expanded = idx < 3
					}

					ui.Column(c.Key("df-"+f.Path)).FillWidth().Radius(14).Clip().
						Background(t.Surface).Border(1, t.Border).Children(func() {

						// Tappable File Header
						hdr := ui.ButtonBase(c.Key("df-hdr-"+f.Path)).FillWidth().Padding(11, 13).AlignItems(ui.Center)
						hdr.Children(func() {
							ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
								stCol := t.Warning
								if f.Status == "A" || f.Status == "??" {
									stCol = t.Success
								} else if f.Status == "D" {
									stCol = t.Danger
								}
								ui.Box(c).Padding(2, 6).Radius(5).Shrink(0).Background(stCol.Alpha(0.16)).Children(func() {
									ui.Text(c, f.Status).FontSize(10.5).Bold().TextColor(stCol).SingleLine()
								})

								ui.Text(c, f.Path).FontSize(13).Bold().TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()

								if f.Staged {
									ui.Box(c).Padding(2, 6).Radius(5).Shrink(0).Background(t.Success.Alpha(0.16)).Children(func() {
										ui.Text(c, "已暂存").FontSize(10).Bold().TextColor(t.Success).SingleLine()
									})
								}
								ui.Textf(c, "+%d -%d", f.Additions, f.Deletions).FontSize(11).Bold().TextColor(t.TextMuted).Shrink(0).SingleLine()
							})
						})
						if hdr.Clicked() {
							a.expandedDiffFiles[f.Path] = !expanded
						}

						// Native Color-Coded Unified Diff Lines
						if expanded && len(f.Lines) > 0 {
							ui.Divider(c)
							ui.Column(c).FillWidth().Padding(6, 0).Background(ui.Hex("#131418")).Children(func() {
								limit := min(len(f.Lines), 60)
								for li := 0; li < limit; li++ {
									dl := f.Lines[li]
									rowBg := ui.RGBA(0, 0, 0, 0)
									txtCol := ui.RGB(205, 208, 218)
									switch dl.Kind {
									case "add":
										rowBg = ui.RGBA(46, 160, 67, 0.18)
										txtCol = ui.RGB(126, 231, 135)
									case "del":
										rowBg = ui.RGBA(248, 81, 73, 0.18)
										txtCol = ui.RGB(255, 161, 152)
									case "hunk":
										rowBg = ui.RGBA(56, 139, 253, 0.14)
										txtCol = ui.RGB(121, 192, 255)
									}
									ui.Box(c).FillWidth().Padding(1.5, 10).Background(rowBg).Children(func() {
										ui.Text(c, dl.Text).FontSize(11.5).TextColor(txtCol).Selectable()
									})
								}
								if len(f.Lines) > limit {
									ui.Textf(c, "… 其余 %d 行已折叠", len(f.Lines)-limit).
										FontSize(11).TextColor(ui.RGB(140, 144, 158)).Padding(4, 10)
								}
							})
						}

						// 1-Tap Mobile Reject / Stage Approval Action Row
						ui.Divider(c)
						ui.Row(c).FillWidth().Padding(8, 12).Gap(8).Children(func() {
							rejBtn := ui.ButtonBase(c.Key("df-rej-"+f.Path)).Grow(1).Basis(0).Height(34).Radius(9).Center().
								Background(t.Danger.Alpha(0.12)).Border(1, t.Danger.Alpha(0.32))
							rejBtn.Children(func() {
								ui.Text(c, "撤回改动").FontSize(12).Bold().TextColor(t.Danger)
							})
							if rejBtn.Clicked() {
								_ = a.conn.ApplyGitAction(protocol.GitFileActionRequest{
									Workspace: diff.Workspace,
									Action:    "discard",
									Path:      f.Path,
								})
								c.Toast("已撤回 " + filepath.Base(f.Path))
							}

							stageAct := "stage"
							stageLbl := "确认暂存"
							if f.Staged {
								stageAct = "unstage"
								stageLbl = "取消暂存"
							}
							stgBtn := ui.ButtonBase(c.Key("df-stg-" + f.Path)).Grow(1.2).Basis(0).Height(34).Radius(9).Center().
								Background(t.Accent)
							stgBtn.Children(func() {
								ui.Text(c, stageLbl).FontSize(12).Bold().TextColor(ui.RGB(255, 255, 255))
							})
							if stgBtn.Clicked() {
								_ = a.conn.ApplyGitAction(protocol.GitFileActionRequest{
									Workspace: diff.Workspace,
									Action:    stageAct,
									Path:      f.Path,
								})
							}
						})
					})
				}
			})
		})
	})
}
