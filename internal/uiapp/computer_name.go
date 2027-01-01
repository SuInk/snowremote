package uiapp

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

type computerNameEdit struct {
	open, focused      bool
	id, current, draft string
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
	save := func(name string) {
		a.setComputerAlias(edit.id, name)
		*edit = computerNameEdit{}
	}
	macDialog(c, &edit.open, tr("编辑电脑名称"), tr("只更改这台电脑上的显示名称。留空可恢复原名。"), func() {
		field := macField(c, ui.TextInput(c.Key("computer-name"), &edit.draft).
			Label(tr("显示名称")).Placeholder(edit.current).Autocorrect(false)).FillWidth()
		if !edit.focused {
			field.Focus()
			edit.focused = true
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
			if macButton(c.Key("computer-name-save"), tr("保存"), true).Clicked() {
				save(edit.draft)
			}
		})
	})
}
