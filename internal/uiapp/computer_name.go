package uiapp

import (
	"strings"

	"anyremote/internal/accountsession"

	"github.com/egoist/mygo/ui"
)

type computerNameEdit struct {
	syncName, saving, failed bool
	open, focused            bool
	id, current, draft       string
}

func (a *App) computerAlias(id string) string {
	return firstNonEmpty(a.settings.ComputerAliases[id], a.acctStatus.DeviceAliases[id])
}

func (a *App) setComputerAlias(id, name string) {
	name = strings.TrimSpace(name)
	if id == "" || a.settings.ComputerAliases[id] == name {
		return
	}
	if name == "" {
		delete(a.settings.ComputerAliases, id)
	} else {
		if a.settings.ComputerAliases == nil {
			a.settings.ComputerAliases = make(map[string]string)
		}
		a.settings.ComputerAliases[id] = name
	}
	a.saveSettings()
}

func (a *App) renderComputerNameEdit(c *ui.Context) {
	edit := &a.computerEdit
	canSync := !a.acctBusy && a.accountActive() && a.onAccount(edit.id)
	save := func(name string) {
		name = strings.TrimSpace(name)
		if edit.saving {
			return
		}
		if edit.syncName && name != "" {
			if !canSync {
				return
			}
			id, acct := edit.id, a.acctStatus.AccountID
			edit.saving = true
			var st accountsession.Status
			a.accountCall(func() (err error) {
				st, err = a.acct.RenameDevice(acct, id, name)
				return err
			}, func(err error) {
				if err == nil && a.acctStatus.AccountID == acct {
					a.acctStatus = st
					a.setComputerAlias(id, "")
					if edit.id == id && edit.saving {
						*edit = computerNameEdit{}
					}
				} else if edit.id == id && edit.saving {
					edit.saving, edit.failed, edit.syncName = false, true, false
				}
			})
			return
		}
		if name != edit.current || name == "" {
			a.setComputerAlias(edit.id, name)
		}
		*edit = computerNameEdit{}
	}
	note := tr("只更改这台电脑上的显示名称。留空可恢复原名。")
	if canSync || edit.syncName {
		note = tr("默认仅保存在本机。留空可清除本机名称。")
	}
	macDialog(c, &edit.open, tr("编辑电脑名称"), note, func() {
		field := macField(c, ui.TextInput(c.Key("computer-name"), &edit.draft).
			Label(tr("显示名称")).Autocorrect(false)).FillWidth().Disabled(edit.saving)
		if !edit.focused {
			field.Focus().SetTextSelection(0, len([]rune(edit.draft)))
			edit.focused = true
		}
		if edit.saving {
			ui.Text(c, tr("正在同步设备名称…"))
			return
		}
		if canSync || edit.syncName {
			ui.Checkbox(c.Key("computer-name-sync"), &edit.syncName, tr("同步到账号")).Disabled(strings.TrimSpace(edit.draft) == "")
		}
		if edit.failed {
			ui.Text(c, tr("账号未确认新名称。可重试或仅保存到本机。"))
		}
		if field.Submitted() {
			save(edit.draft)
			return
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			if a.settings.ComputerAliases[edit.id] != "" && macButton(c.Key("computer-name-reset"), tr("恢复原名"), false).Clicked() {
				save("")
			}
			ui.Spacer(c)
			if macButton(c.Key("computer-name-cancel"), tr("取消"), false).Clicked() {
				*edit = computerNameEdit{}
			}
			if macButton(c.Key("computer-name-save"), tr("保存"), true).Disabled(edit.syncName && !canSync).Clicked() {
				save(edit.draft)
			}
		})
	})
}
