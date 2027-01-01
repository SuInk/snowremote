package uiapp

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Computer groups, as on the phones: the user's own (家里, 公司…), each shown in the sidebar under its
// name with its computers, the ones online first; the computers in none stay under 我的设备 and 离线.

// groupAsk is the sheet asking a group's name: renaming is the group being renamed (none: a new
// one), computer the computer the new group is made for, which goes into it.
type groupAsk struct {
	open               bool
	renaming, computer string
	draft              string
	focused            bool // the field was given the keyboard once
}

// groupOf is a computer's group, "" when it is in none.
func (a *App) groupOf(id string) string {
	if id == "" {
		return ""
	}
	return a.settings.GroupOf[id]
}

// moveToGroup puts a computer into group g ("" takes it out of any).
func (a *App) moveToGroup(id, g string) {
	if id == "" || a.groupOf(id) == g {
		return
	}
	if g == "" {
		delete(a.settings.GroupOf, id)
	} else {
		if a.settings.GroupOf == nil {
			a.settings.GroupOf = map[string]string{}
		}
		a.settings.GroupOf[id] = g
	}
	a.saveSettings()
}

// addGroup makes a group at the end; the computer it was made for goes into it.
func (a *App) addGroup(name, moving string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	if !slices.Contains(a.settings.ComputerGroups, name) {
		a.settings.ComputerGroups = append(a.settings.ComputerGroups, name)
	}
	a.saveSettings()
	if moving != "" {
		a.moveToGroup(moving, name)
	}
}

// renameGroup renames a group; to the name of another, the two become one.
func (a *App) renameGroup(old, name string) {
	name = strings.TrimSpace(name)
	if name == "" || name == old {
		return
	}
	s := &a.settings
	if slices.Contains(s.ComputerGroups, name) {
		s.ComputerGroups = slices.DeleteFunc(s.ComputerGroups, func(g string) bool { return g == old })
	} else {
		for i, g := range s.ComputerGroups {
			if g == old {
				s.ComputerGroups[i] = name
			}
		}
	}
	for id, g := range s.GroupOf {
		if g == old {
			s.GroupOf[id] = name
		}
	}
	for i, g := range s.FoldedGroups {
		if g == old {
			s.FoldedGroups[i] = name
		}
	}
	a.saveSettings()
}

// deleteGroup takes a group away; its computers go back to 我的设备.
func (a *App) deleteGroup(g string) {
	s := &a.settings
	s.ComputerGroups = slices.DeleteFunc(s.ComputerGroups, func(x string) bool { return x == g })
	s.FoldedGroups = slices.DeleteFunc(s.FoldedGroups, func(x string) bool { return x == g })
	for id, x := range s.GroupOf {
		if x == g {
			delete(s.GroupOf, id)
		}
	}
	a.saveSettings()
}

func (a *App) groupFolded(g string) bool { return slices.Contains(a.settings.FoldedGroups, g) }

func (a *App) toggleGroupFold(g string) {
	if a.groupFolded(g) {
		a.settings.FoldedGroups = slices.DeleteFunc(a.settings.FoldedGroups, func(x string) bool { return x == g })
	} else {
		a.settings.FoldedGroups = append(a.settings.FoldedGroups, g)
	}
	a.saveSettings()
}

// groupMenu is a computer's 移到分组: the groups (its own ticked), 不分组, and 新建分组….
func (a *App) groupMenu(m *ui.Menu, id string) {
	if id == "" {
		return
	}
	m.Separator()
	m.Submenu(tr("移到分组"), func(m *ui.Menu) {
		cur := a.groupOf(id)
		for _, g := range a.settings.ComputerGroups {
			if m.Item(g).Checked(g == cur).Chosen() {
				a.moveToGroup(id, g)
			}
		}
		if cur != "" && m.Item(tr("不分组")).Chosen() {
			a.moveToGroup(id, "")
		}
		m.Separator()
		if m.Item(tr("新建分组…")).Chosen() {
			a.groupAsk = groupAsk{open: true, computer: id}
		}
	})
}

// renderGroupHeader is a group's name and count over its computers: click to fold it; a computer
// dropped on it goes into the group, at its end; right-click to rename or delete the group.
func (a *App) renderGroupHeader(c *ui.Context, g string, n int) {
	t := c.Theme()
	folded := a.groupFolded(g)
	b := ui.ButtonBase(c.Key("grp-"+g)).FillWidth().Padding(4, 10, 4, 10).Radius(6).Gap(6).AlignItems(ui.Center).
		Label(g).FocusRing(false)
	over := false
	if d, ok := ui.DragOver[computerDrag](b); ok && a.groupOf(d.id) != g {
		over = true
	}
	if got, ok := ui.Drop[computerDrag](b); ok {
		a.moveToGroup(got.id, g)
		a.moveComputer(got.id, "", slices.DeleteFunc(slices.Clone(a.shownOrder), func(id string) bool { return id == got.id }))
	}
	if over {
		b.Background(macAccent(t).Alpha(0.14))
	} else if b.Hovered() {
		b.Background(t.Text.Alpha(0.045))
	}
	if b.Clicked() {
		a.toggleGroupFold(g)
	}
	b.ContextMenu(func(m *ui.Menu) {
		if m.Item(tr("重命名…")).Chosen() {
			a.groupAsk = groupAsk{open: true, renaming: g, draft: g}
		}
		if m.Item(tr("删除分组")).Danger().Chosen() {
			a.deleteGroup(g)
		}
	})
	b.Children(func() {
		sym := "chevron.down"
		if folded {
			sym = "chevron.right"
		}
		sf(c, sym, svgChevronDown, 9).Color(t.TextMuted)
		ui.Text(c, g).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).SingleLine()
		ui.Spacer(c)
		ui.Text(c, fmt.Sprint(n)).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
	})
}

// renderGroupAskSheet asks a group's name.
func (a *App) renderGroupAskSheet(c *ui.Context) {
	ask := &a.groupAsk
	title := tr("新建分组")
	if ask.renaming != "" {
		title = fmt.Sprintf(tr("重命名“%s”"), ask.renaming)
	}
	done := func() {
		if ask.renaming != "" {
			a.renameGroup(ask.renaming, ask.draft)
		} else {
			a.addGroup(ask.draft, ask.computer)
		}
		*ask = groupAsk{}
	}
	macDialog(c, &ask.open, title, "", func() {
		in := macField(c, ui.TextInput(c.Key("grp-name"), &ask.draft).Placeholder(tr("例如：家里、公司")).Autocorrect(false)).FillWidth()
		if !ask.focused {
			in.Focus()
			ask.focused = true
		}
		if in.Submitted() && strings.TrimSpace(ask.draft) != "" {
			done()
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if macButton(c.Key("grp-cancel"), tr("取消"), false).Clicked() {
				*ask = groupAsk{}
			}
			if macButton(c.Key("grp-ok"), tr("确定"), true).Clicked() && strings.TrimSpace(ask.draft) != "" {
				done()
			}
		})
	})
}
