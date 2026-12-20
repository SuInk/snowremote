package uiapp

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// SubmitUnlockWithDraft encrypts (and optionally saves) the user-entered Mac password and sends it to the remote host.
func (a *App) SubmitUnlockWithDraft(verifyIfUnlocked bool) {
	pwd := a.unlockPasswordDraft
	if a.conn == nil || pwd == "" {
		return
	}
	h := a.snapshot.Host
	keep := a.unlockSaveChecked && h.HostID != ""
	verifyOnly := verifyIfUnlocked && !h.ScreenLocked
	a.unlockPasswordDraft = ""
	a.unlockInProgress = true
	a.unlockFailedThisLock = false
	a.unlockBannerIsErr = false
	if verifyOnly {
		a.unlockBannerMsg = tr("正在校验并加密保存 Mac 登录密码…")
	} else {
		a.unlockBannerMsg = tr("正在唤醒屏幕并解锁远端 Mac…")
	}
	if err := a.conn.UnlockHost(pwd, verifyOnly, keep, true); err != nil {
		a.unlockInProgress = false
		a.unlockBannerIsErr = true
		a.unlockBannerMsg = err.Error()
	}
}

// TriggerSavedUnlockNow immediately wakes and unlocks the connected Mac using its saved client vault password.
func (a *App) TriggerSavedUnlockNow() {
	if a.conn == nil {
		return
	}
	h := a.snapshot.Host
	if _, saved := a.authStore.GetUnlockMeta(h.HostID); !saved {
		a.unlockEditorOpen = true
		if a.mode == modeWindowStream {
			a.mobileSheetOpen = false
		}
		return
	}
	a.unlockInProgress = true
	a.unlockFailedThisLock = false
	a.unlockBannerIsErr = false
	a.unlockBannerMsg = tr("正在点亮屏幕并自动输入密码解锁 Mac…")
	if _, err := a.conn.UnlockSaved(false); err != nil {
		a.unlockInProgress = false
		a.unlockBannerIsErr = true
		a.unlockBannerMsg = err.Error()
	}
}

// maybeAutoUnlockRemoteHost triggers hands-free unlock whenever a remote Mac is locked and auto-unlock is enabled.
func (a *App) maybeAutoUnlockRemoteHost(host protocol.HostInfo) {
	if a.conn == nil || !host.CanUnlock || !host.ScreenLocked || a.isControllingLocalMac() {
		return
	}
	if a.unlockInProgress || a.unlockFailedThisLock {
		return
	}
	if time.Since(a.unlockLastAutoAttempt) < 8*time.Second {
		return
	}
	autoUnlock, saved := a.authStore.GetUnlockMeta(host.HostID)
	if !saved || !autoUnlock {
		return
	}
	a.unlockLastAutoAttempt = time.Now()
	a.unlockInProgress = true
	a.unlockBannerIsErr = false
	a.unlockBannerMsg = tr("检测到远端 Mac 已锁屏，正在自动唤醒并解锁…")
	if _, err := a.conn.UnlockSaved(false); err != nil {
		a.unlockInProgress = false
		a.unlockBannerIsErr = true
		a.unlockBannerMsg = err.Error()
	}
}

func (a *App) handleUnlockResult(res protocol.UnlockHostResult) {
	a.unlockInProgress = false
	a.snapshot.Host.ScreenLocked = res.ScreenLocked
	if !res.Success {
		a.unlockFailedThisLock = true
		a.unlockBannerIsErr = true
		a.unlockBannerMsg = res.Message
		a.unlockErrAt = time.Now()
		if strings.Contains(res.Message, "密码不正确") && a.snapshot.Host.HostID != "" {
			_ = a.authStore.SetAutoUnlock(a.snapshot.Host.HostID, false)
			a.unlockEditorOpen = true
		}
		return
	}

	a.unlockFailedThisLock = false
	a.unlockEditorOpen = false
	a.unlockSheetOpen = false
	a.vaultEditHostID = ""
	a.unlockShowPwd = false
	a.unlockBannerIsErr = false
	a.unlockBannerMsg = res.Message

	if !res.ScreenLocked && a.conn != nil {
		_ = a.conn.RefreshState()
		if a.wantDesktop {
			a.openChosenDesktop(false, a.wantFullscreen)
			return
		}
		if a.mode == modeWindowStream && a.activeWindow != nil {
			fps, maxW, qual, adaptive, _, _ := a.presetParams()
			_ = a.conn.StartWindowStreamEx(a.activeWindow.WindowID, fps, maxW, qual, a.effectiveShowCursor(), adaptive)
		}
	}
}

// renderTopUnlockBanners renders compact lock status / feedback strips below the top navigation bar.
func (a *App) renderTopUnlockBanners(c *ui.Context) {
	t := c.Theme()
	if a.conn != nil && a.snapshot.Host.ScreenLocked && a.mode != modeWindowStream && a.page != navWindows && a.page != navDevices {
		_, saved := a.authStore.GetUnlockMeta(a.snapshot.Host.HostID)
		ui.Row(c.Key("top-lock-strip")).FillWidth().Padding(8, 14).Gap(8).AlignItems(ui.Center).
			Background(t.Warning.Alpha(0.12)).Children(func() {
			sf(c, "lock.fill", svgLock, 14).Color(t.Warning)
			msg := tr("远端 Mac 已锁屏（解锁后可操控桌面窗口）")
			if a.unlockInProgress {
				msg = tr("正在唤醒并解锁远端 Mac…")
			}
			ui.Text(c, msg).FontSize(12).Bold().TextColor(t.Warning).Grow(1).SingleLine()
			if a.unlockInProgress {
				ui.Spinner(c)
			} else if saved {
				if ui.PrimaryButton(c.Key("top-ulk-now"), tr("立即解锁")).Clicked() {
					a.TriggerSavedUnlockNow()
				}
			} else {
				if ui.Button(c.Key("top-ulk-cfg"), tr("输入密码解锁")).Clicked() {
					a.unlockEditorOpen = true
					a.page = navWindows
				}
			}
		})
		ui.Divider(c)
	}

	if a.unlockBannerMsg != "" && !a.unlockInProgress {
		col := t.Success
		if a.unlockBannerIsErr {
			col = t.Danger
		}
		ui.Row(c.Key("top-ulk-msg")).FillWidth().Padding(7, 14).Gap(8).AlignItems(ui.Center).
			Background(t.Surface).Children(func() {
			sym := "lock.open.fill"
			ic := svgUnlock
			if a.unlockBannerIsErr {
				sym = "lock.fill"
				ic = svgLock
			}
			sf(c, sym, ic, 13.5).Color(col)
			ui.Text(c, a.unlockBannerMsg).FontSize(12).TextColor(col).Grow(1)
			if toolbarIconButton(c.Key("close-ulk-msg"), "xmark", svgClose, tr("关闭提示"), false).Clicked() {
				a.unlockBannerMsg = ""
			}
		})
		ui.Divider(c)
	}
}

// renderRemoteLockCard renders the interactive Mac wake & password unlock card when the remote screen is locked.
func (a *App) renderRemoteLockCard(c *ui.Context, keyPrefix string) {
	if a.conn == nil || !a.snapshot.Host.ScreenLocked {
		return
	}
	t := c.Theme()
	h := a.snapshot.Host
	autoUnlock, saved := a.authStore.GetUnlockMeta(h.HostID)
	if macStyle {
		a.renderMacLockCard(c, keyPrefix, autoUnlock, saved)
		return
	}

	ui.Column(c.Key(keyPrefix+"-card")).FillWidth().Padding(16).Gap(12).Radius(14).
		Background(t.Surface).Border(1, t.Warning.Alpha(0.45)).Children(func() {

		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(36, 36).Radius(10).Center().Background(t.Warning.Alpha(0.16)).Shrink(0).Children(func() {
				sf(c, "lock.laptopcomputer", svgLock, 18).Color(t.Warning)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				title := tr("远端 Mac 当前已锁屏")
				if h.Hostname != "" {
					title = fmt.Sprintf(tr("「%s」当前已锁屏"), h.Hostname)
				}
				ui.Text(c, title).FontSize(14.5).Bold().SingleLine()
				sub := tr("输入 Mac 系统登录密码即可远程点亮屏幕并进入桌面")
				if h.LoginUser != "" {
					sub = fmt.Sprintf(tr("登录账户：%s · 点亮屏幕并输入密码后即可操控窗口"), h.LoginUser)
				}
				ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted)
			})
		})

		if a.unlockBannerIsErr && a.unlockBannerMsg != "" {
			ui.Text(c, a.unlockBannerMsg).FontSize(12).TextColor(t.Danger)
		}

		if a.unlockInProgress {
			ui.Row(c).FillWidth().Padding(8, 4).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c)
				ui.Text(c, tr("正在点亮屏幕并自动输入密码解锁 Mac…")).FontSize(12.5).TextColor(t.TextMuted)
			})
			return
		}

		if saved && !a.unlockEditorOpen {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.PrimaryButton(c.Key(keyPrefix+"-oneclick"), tr("一键唤醒并解锁 Mac")).Grow(1).Clicked() {
					a.TriggerSavedUnlockNow()
				}
				if ui.Button(c.Key(keyPrefix+"-chg"), tr("修改密码")).Clicked() {
					a.unlockEditorOpen = true
				}
			})
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("检测到锁屏时自动唤醒并解锁")).FontSize(12).TextColor(t.TextMuted).Grow(1)
				au := autoUnlock
				if macSwitch(c.Key(keyPrefix+"-autosw"), &au).Changed() {
					_ = a.authStore.SetAutoUnlock(h.HostID, au)
					if au {
						a.unlockFailedThisLock = false
						a.TriggerSavedUnlockNow()
					}
				}
			})
			return
		}

		in := ui.TextInput(c.Key(keyPrefix+"-pwd"), &a.unlockPasswordDraft).
			Password().
			Placeholder(tr("输入 Mac 开机/锁屏登录密码…")).
			ReturnKey(ui.ReturnDone).
			FillWidth()
		if in.Submitted() && a.unlockPasswordDraft != "" {
			a.SubmitUnlockWithDraft(false)
		}

		ui.Checkbox(c.Key(keyPrefix+"-save"), &a.unlockSaveChecked, tr("加密保存密码，下次锁屏时自动唤醒解锁"))

		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if saved && a.unlockEditorOpen {
				if ui.Button(c.Key(keyPrefix+"-cancel"), tr("取消")).Clicked() {
					a.unlockEditorOpen = false
					a.unlockPasswordDraft = ""
				}
			}
			if ui.PrimaryButton(c.Key(keyPrefix+"-submit"), tr("唤醒并解锁 Mac")).Grow(1).
				Disabled(a.unlockPasswordDraft == "").Clicked() {
				a.SubmitUnlockWithDraft(false)
			}
		})
	})
}

// renderMacLockCard is the locked-Mac card in the app's own grouped style: one quiet row that
// says so, and the password on the same line with a capsule button, rather than a yellow box.
func (a *App) renderMacLockCard(c *ui.Context, keyPrefix string, autoUnlock, saved bool) {
	t := c.Theme()
	h := a.snapshot.Host
	groupedCard(c, func() {
		ui.Row(c.Key(keyPrefix+"-card")).FillWidth().MinHeight(52).Padding(10, 12).Gap(12).AlignItems(ui.Center).Children(func() {
			sf(c, "lock.fill", svgLock, 16).Color(t.Text.Alpha(0.7))
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				title := tr("已锁屏")
				if h.Hostname != "" {
					title = fmt.Sprintf(tr("%s 已锁屏"), h.Hostname)
				}
				ui.Text(c, title).FontSize(13).FontWeight(500).SingleLine()
				sub := tr("输入登录密码，点亮屏幕并解锁")
				if h.LoginUser != "" {
					sub = fmt.Sprintf(tr("输入 %s 的登录密码，点亮屏幕并解锁"), h.LoginUser)
				}
				if a.unlockBannerIsErr && a.unlockBannerMsg != "" {
					ui.Text(c, a.unlockBannerMsg).FontSize(11.5).TextColor(t.Danger).SingleLine()
				} else {
					ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				}
			})
			switch {
			case a.unlockInProgress:
				ui.Spinner(c).Size(14, 14)
				ui.Text(c, tr("正在解锁…")).FontSize(12).TextColor(t.TextMuted)
			case saved && !a.unlockEditorOpen:
				if macLink(c, keyPrefix+"-chg", tr("修改密码")) {
					a.unlockEditorOpen = true
				}
				if macButton(c.Key(keyPrefix+"-oneclick"), tr("解锁"), true).Clicked() {
					a.TriggerSavedUnlockNow()
				}
			default:
				in := ui.TextInput(c.Key(keyPrefix+"-pwd"), &a.unlockPasswordDraft).
					Password().Placeholder(tr("登录密码")).ReturnKey(ui.ReturnDone).Width(200)
				if in.Submitted() && a.unlockPasswordDraft != "" {
					a.SubmitUnlockWithDraft(false)
				}
				if saved && a.unlockEditorOpen && macLink(c, keyPrefix+"-cancel", tr("取消")) {
					a.unlockEditorOpen = false
					a.unlockPasswordDraft = ""
				}
				if macButton(c.Key(keyPrefix+"-submit"), tr("解锁"), true).Disabled(a.unlockPasswordDraft == "").Clicked() {
					a.SubmitUnlockWithDraft(false)
				}
			}
		})
		macRowDivider(c)
		ui.Row(c).FillWidth().MinHeight(40).Padding(6, 12).Gap(12).AlignItems(ui.Center).Children(func() {
			if saved && !a.unlockEditorOpen {
				ui.Text(c, tr("锁屏时自动解锁")).FontSize(12.5).Grow(1)
				au := autoUnlock
				if macSwitch(c.Key(keyPrefix+"-autosw"), &au).Label(tr("锁屏时自动解锁")).Changed() {
					_ = a.authStore.SetAutoUnlock(h.HostID, au)
					if au {
						a.unlockFailedThisLock = false
						a.TriggerSavedUnlockNow()
					}
				}
				return
			}
			ui.Text(c, tr("记住密码，下次锁屏自动解锁")).FontSize(12.5).Grow(1)
			macSwitch(c.Key(keyPrefix+"-save"), &a.unlockSaveChecked).Label(tr("记住密码，下次锁屏自动解锁"))
		})
	})
}

// renderHostUnlockConfigRows renders password save & auto-unlock settings inside the Connected Computer card on Devices page.
func (a *App) renderHostUnlockConfigRows(c *ui.Context) {
	if a.conn == nil || !a.snapshot.Host.CanUnlock {
		return
	}
	t := c.Theme()
	h := a.snapshot.Host
	autoUnlock, saved := a.authStore.GetUnlockMeta(h.HostID)

	ui.Divider(c)
	ui.Column(c.Key("dev-unlock-cfg")).FillWidth().Padding(12, 14).Gap(10).Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			sym := "lock.open"
			ic := svgUnlock
			col := t.Success
			if h.ScreenLocked {
				sym = "lock.fill"
				ic = svgLock
				col = t.Warning
			}
			sf(c, sym, ic, 16).Color(col)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tr("Mac 锁屏自动解锁")).FontSize(13.5).Bold().SingleLine()
					if h.ScreenLocked {
						ui.Box(c).Padding(1, 6).Radius(4).Background(t.Warning.Alpha(0.16)).Children(func() {
							ui.Text(c, tr("已锁屏")).FontSize(10.5).Bold().TextColor(t.Warning)
						})
					}
				})
				desc := tr("未保存登录密码（配置后支持手机端连接自动点亮解锁 Mac）")
				if saved {
					if autoUnlock {
						desc = tr("已加密保存密码 · 连接或锁屏时自动唤醒解锁")
					} else {
						desc = tr("已加密保存密码 · 仅手动点击时解锁")
					}
				}
				ui.Text(c, desc).FontSize(11.5).TextColor(t.TextMuted)
			})

			if a.unlockInProgress {
				ui.Spinner(c)
			} else if saved && !a.unlockEditorOpen {
				if h.ScreenLocked {
					if ui.PrimaryButton(c.Key("dev-ulk-now"), tr("立即解锁")).Clicked() {
						a.TriggerSavedUnlockNow()
					}
				}
				if ui.Button(c.Key("dev-ulk-edit"), tr("修改")).Clicked() {
					a.unlockEditorOpen = true
				}
				if ui.Button(c.Key("dev-ulk-del"), tr("清除")).Clicked() {
					_ = a.authStore.DeleteUnlockCredential(h.HostID)
					c.Toast(tr("已清除保存的 Mac 解锁密码"))
				}
			} else if !a.unlockEditorOpen {
				lbl := tr("设置密码")
				if h.ScreenLocked {
					lbl = tr("解锁 Mac")
				}
				if ui.PrimaryButton(c.Key("dev-ulk-open"), lbl).Clicked() {
					a.unlockEditorOpen = true
					a.unlockSaveChecked = true
				}
			}
		})

		if saved && !a.unlockEditorOpen {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("检测到远端 Mac 锁屏时自动唤醒并输入密码")).FontSize(12).TextColor(t.TextMuted).Grow(1)
				au := autoUnlock
				if macSwitch(c.Key("dev-ulk-autosw"), &au).Changed() {
					_ = a.authStore.SetAutoUnlock(h.HostID, au)
					if au && h.ScreenLocked {
						a.unlockFailedThisLock = false
						a.TriggerSavedUnlockNow()
					}
				}
			})
		}

		if a.unlockEditorOpen {
			acctHint := tr("输入远端 Mac 登录密码（X25519 端到端加密传输）")
			if h.LoginUser != "" {
				acctHint = fmt.Sprintf(tr("输入 Mac 账户「%s」登录密码（本地 AES-256 加密保存）"), h.LoginUser)
			}
			ui.Text(c, acctHint).FontSize(11.5).TextColor(t.TextMuted)
			in := ui.TextInput(c.Key("dev-ulk-pwd-in"), &a.unlockPasswordDraft).
				Password().
				Placeholder(tr("Mac 系统登录密码")).
				ReturnKey(ui.ReturnDone).
				FillWidth()
			if in.Submitted() && a.unlockPasswordDraft != "" {
				a.SubmitUnlockWithDraft(true)
			}
			ui.Checkbox(c.Key("dev-ulk-save-chk"), &a.unlockSaveChecked, tr("保存密码并在远端锁屏时自动唤醒解锁"))
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				if ui.Button(c.Key("dev-ulk-cancel"), tr("取消")).Clicked() {
					a.unlockEditorOpen = false
					a.unlockPasswordDraft = ""
				}
				btnLbl := tr("验证并保存密码")
				if h.ScreenLocked {
					btnLbl = tr("立即解锁并保存")
				} else if !a.unlockSaveChecked {
					btnLbl = tr("仅验证密码")
				}
				if ui.PrimaryButton(c.Key("dev-ulk-save-btn"), btnLbl).Grow(1).
					Disabled(a.unlockPasswordDraft == "").Clicked() {
					a.SubmitUnlockWithDraft(true)
				}
			})
		}
	})
}

// renderSavedUnlockVaultSection is 凭证 › 电脑登录密码: every computer this Mac knows (seen nearby or on
// the tailnet, or with a password saved), each saved or not. A password is saved while connected to
// that computer, since the computer keeps it sealed; clearing one or switching auto-unlock works any time.
func (a *App) renderSavedUnlockVaultSection(c *ui.Context) {
	t := c.Theme()
	type entry struct {
		id, name    string
		saved, auto bool
	}
	var list []entry
	idx := map[string]int{}
	for _, sc := range a.sidebarComputers() {
		if sc.server {
			continue
		}
		if _, dup := idx[sc.id]; dup {
			continue
		}
		idx[sc.id] = len(list)
		list = append(list, entry{id: sc.id, name: sc.name})
	}
	for _, item := range a.authStore.ListSavedUnlockHosts() {
		i, ok := idx[item.HostID]
		if !ok {
			name := item.Hostname
			if name == "" {
				name = tr("电脑")
			}
			idx[item.HostID] = len(list)
			list = append(list, entry{id: item.HostID, name: name})
			i = len(list) - 1
		}
		list[i].saved, list[i].auto = true, item.AutoUnlock
	}

	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, tr("电脑登录密码")).FontSize(13).FontWeight(600)
		groupedCard(c, func() {
			if len(list) == 0 {
				ui.Row(c).FillWidth().MinHeight(48).Padding(8, 14).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tr("还没有见过别的电脑")).FontSize(13).TextColor(t.TextMuted)
				})
			}
			for i, e := range list {
				e := e
				if i > 0 {
					ui.Box(c).FillWidth().Height(1).Margin(0, 14, 0, 14).Background(t.Text.Alpha(0.06))
				}
				here := a.conn != nil && a.snapshot.Host.HostID == e.id && a.snapshot.Host.CanUnlock
				ui.Row(c.Key("vault-row-"+e.id)).FillWidth().MinHeight(48).Padding(8, 14).Gap(12).AlignItems(ui.Center).Children(func() {
					sf(c, "laptopcomputer", svgLock, 16).Color(t.Accent)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, e.name).FontSize(13).SingleLine()
						st := tr("未保存")
						if e.saved {
							st = tr("已保存")
						}
						if !here && !e.saved {
							st += " · " + tr("连上后才能保存")
						}
						ui.Text(c, st).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
					})
					if e.saved {
						ui.Text(c, tr("自动解锁")).FontSize(11.5).TextColor(t.TextMuted)
						au := e.auto
						if macSwitch(c.Key("vault-sw-"+e.id), &au).Changed() {
							_ = a.authStore.SetAutoUnlock(e.id, au)
						}
					}
					if here {
						lbl := tr("保存…")
						if e.saved {
							lbl = tr("修改…")
						}
						if a.vaultEditHostID == e.id {
							if ui.Button(c.Key("vault-cancel-"+e.id), tr("取消")).Clicked() {
								a.vaultEditHostID = ""
								a.unlockPasswordDraft = ""
							}
						} else if ui.Button(c.Key("vault-edit-"+e.id), lbl).Clicked() {
							a.vaultEditHostID = e.id
							a.unlockPasswordDraft = ""
							a.unlockSaveChecked = true
							a.unlockBannerMsg = ""
						}
					}
					if e.saved && ui.Button(c.Key("vault-del-"+e.id), tr("删除")).Clicked() {
						_ = a.authStore.DeleteUnlockCredential(e.id)
						if a.vaultEditHostID == e.id {
							a.vaultEditHostID = ""
						}
						c.Toast(tr("已删除保存的密码"))
					}
				})
				if here && a.vaultEditHostID == e.id {
					ui.Column(c.Key("vault-inline-"+e.id)).FillWidth().Padding(4, 14, 12, 42).Gap(6).Children(func() {
						if a.unlockBannerIsErr && a.unlockBannerMsg != "" {
							ui.Text(c, a.unlockBannerMsg).FontSize(11.5).TextColor(t.Danger)
						}
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							in := macField(c, ui.TextInput(c.Key("vault-pwd-"+e.id), &a.unlockPasswordDraft).
								Placeholder(tr("输入那台 Mac 的登录密码…")).Autocorrect(false).Capitalize(ui.CapitalizeNone).
								ReturnKey(ui.ReturnDone)).Height(30).Grow(1)
							if !a.unlockShowPwd {
								in.Password()
							}
							in.AutoFocus()
							eye := ui.ButtonBase(c.Key("vault-eye-"+e.id)).Size(28, 28).Radius(6).Center().
								Label(tr("显示密码")).FocusRing(false)
							if eye.Hovered() {
								eye.Background(t.Text.Alpha(0.06))
							}
							eye.Children(func() {
								if a.unlockShowPwd {
									sf(c, "eye.slash", svgEyeSlash, 13.5).Color(t.TextMuted)
								} else {
									sf(c, "eye", svgEye, 13.5).Color(t.TextMuted)
								}
							})
							if eye.Clicked() {
								a.unlockShowPwd = !a.unlockShowPwd
							}
							saveBtn := macButton(c.Key("vault-submit-"+e.id), tr("验证并保存"), true).
								Disabled(a.unlockPasswordDraft == "" || a.unlockInProgress)
							if (saveBtn.Clicked() || in.Submitted()) && a.unlockPasswordDraft != "" && !a.unlockInProgress {
								a.unlockSaveChecked = true
								a.SubmitUnlockWithDraft(true)
							}
						})
						ui.Text(c, tr("密码经端到端加密发给那台 Mac 校验并加密封存，本机只保留开启它的密钥。")).
							FontSize(11).TextColor(t.TextMuted)
					})
				}
			}
		})
		ui.Text(c, tr("电脑锁屏时用它帮电脑解锁。密码加密存在那台电脑上，这台 Mac 只留打开它的钥匙。")).FontSize(12).LineHeight(1.45).TextColor(t.TextMuted)
	})
}
