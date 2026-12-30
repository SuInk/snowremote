package uiapp

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const maxProfileNameRunes = 32

// MARK: - 昵称和头像
//
// The account's nickname and picture, kept by the account service (account.Profile): GitHub and
// Google fill them in at sign-in until the person sets their own here. The picture is fetched once per
// URL and shown in the sidebar and on the account page.

type profileState struct {
	acctAvatarFor  string     // the AvatarURL acctAvatar was fetched for ("" none)
	acctAvatar     *ui.Bitmap // the account's picture, once fetched
	acctNameEdit   bool       // the nickname field is open
	acctNameDraft  string
	acctNameInit   string     // trimmed value when editing started, to skip no-op saves
	acctNameBusy   bool
	acctAvatarBusy bool
}

// accountName is the name to show for the account: its nickname, else what accountDisplayName finds.
func (a *App) accountName() string {
	if n := strings.TrimSpace(a.acctStatus.Name); n != "" {
		return n
	}
	return a.accountDisplayName()
}

// syncAvatar fetches the account's picture when its URL changed.
func (a *App) syncAvatar() {
	url := a.acctStatus.AvatarURL
	if !a.signedIn() {
		url = ""
	}
	if url == a.acctAvatarFor {
		return
	}
	a.acctAvatarFor = url
	if url == "" || a.acct == nil {
		a.acctAvatar = nil
		return
	}
	sess := a.acct
	go func() {
		raw, err := sess.Avatar(url)
		if err != nil {
			return
		}
		bmp, err := ui.DecodeBitmap(raw)
		if err != nil {
			return
		}
		a.runUI(func() {
			if a.acctAvatarFor == url {
				a.acctAvatar = bmp
			}
		})
	}()
}

// accountAvatar is the account's picture in a circle, else the first letter of its name, else a person.
func (a *App) accountAvatar(c *ui.Context, size float32) {
	t := c.Theme()
	a.syncAvatar()
	box := ui.Box(c).Size(size, size).Radius(size / 2).Shrink(0).Clip().Center()
	switch r := []rune(a.accountName()); {
	case a.acctAvatar != nil && a.signedIn():
		box.Children(func() {
			ui.Image(c, a.acctAvatar).Size(size, size).Fit(ui.Cover).Label(tr("头像"))
		})
	case len(r) > 0 && a.signedIn():
		box.Background(macAccent(t).Alpha(0.85)).Children(func() {
			ui.Text(c, strings.ToUpper(string(r[0]))).FontSize(size * 0.46).FontWeight(600).TextColor(ui.RGB(255, 255, 255))
		})
	default:
		box.Background(t.Text.Alpha(0.1)).Children(func() {
			sf(c, "person.fill", svgUser, size/2).Color(t.TextMuted)
		})
	}
}

// renderProfileCard is the top of the account page: the picture (click to change it), the nickname
// (编辑 opens a field), with 退出登录.
func (a *App) renderProfileCard(c *ui.Context) {
	t := c.Theme()
	active := a.accountActive()
	ui.Row(c).FillWidth().Gap(14).AlignItems(ui.Center).Children(func() {
		a.accountPictureButton(c, 56, active)
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			if a.acctNameEdit {
				trimmed := strings.TrimSpace(a.acctNameDraft)
				n := utf8.RuneCountInString(trimmed)
				over := n > maxProfileNameRunes
				placeholder := firstNonEmpty(a.accountName(), tr("最多 32 个字"))
				in := a.accountInput(c, "acct-name", tr("昵称"), &a.acctNameDraft, placeholder, false)
				in.AutoFocus()
				in.OnShortcut(0, ui.KeyEscape, func() {
					if !a.acctNameBusy {
						a.cancelEditName()
					}
				})
				if over {
					ui.Text(c, fmt.Sprintf(tr("已超出 %d / 32 字"), n)).FontSize(11.5).TextColor(t.Danger)
				} else if n > 20 {
					ui.Text(c, fmt.Sprintf("%d / %d", n, maxProfileNameRunes)).FontSize(11.5).TextColor(t.TextMuted)
				}
				ui.Row(c).Gap(8).Children(func() {
					if pillButton(c.Key("acct-name-cancel"), tr("取消"), false, 30).Disabled(a.acctNameBusy).Clicked() {
						a.cancelEditName()
					}
					saveLabel := tr("保存")
					if a.acctNameBusy {
						saveLabel = tr("保存中…")
					}
					if pillButton(c.Key("acct-name-save"), saveLabel, true, 30).Disabled(a.acctNameBusy || over).Clicked() || (!a.acctNameBusy && !over && in.Submitted()) {
						a.saveName(a.acctNameDraft)
					}
				})
				return
			}
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.accountName()).FontSize(17).Bold().SingleLine().Shrink(1).MinWidth(0)
				if active && macLink(c, "acct-name-edit", tr("编辑")) {
					a.editAccountName()
				}
			})
		})
		if pillButton(c.Key("acct-out"), tr("退出登录"), false, 32).Clicked() {
			a.askSignOut()
		}
	})
}

// accountPictureButton is the account's picture; pure without any badge or overlay, clickable to change it.
func (a *App) accountPictureButton(c *ui.Context, size float32, active bool) {
	pic := ui.ButtonBase(c.Key("acct-avatar")).Size(size, size).Radius(size / 2).Clip().Shrink(0).Label(tr("更换头像")).Tooltip(tr("更换头像")).FocusRing(false)
	pic.Children(func() {
		a.accountAvatar(c, size)
		if a.acctAvatarBusy {
			ui.Box(c).Absolute().Fill().Radius(size / 2).Center().Background(ui.RGBA(0, 0, 0, 0.42)).Children(func() {
				ui.Spinner(c).Size(16, 16)
			})
		}
	})
	if !active || a.acctAvatarBusy {
		return
	}
	if a.acctStatus.AvatarURL == "" {
		if pic.Clicked() {
			a.pickAvatar()
		}
		return
	}
	pic.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item(tr("更换头像…")).Chosen() {
			a.pickAvatar()
		}
		if m.Item(tr("移除头像")).Danger().Chosen() {
			a.setAvatar(nil)
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomStart, Self: ui.AnchorTopStart})
}

// editAccountName opens the nickname field, empty while the name is only what a sign-in gave.
func (a *App) editAccountName() {
	a.acctNameDraft = a.acctStatus.Name
	if !a.acctStatus.NameSet {
		a.acctNameDraft = ""
	}
	a.acctNameInit = strings.TrimSpace(a.acctNameDraft)
	a.acctErr = ""
	a.acctNameEdit = true
}

func (a *App) cancelEditName() {
	a.acctNameEdit = false
	a.acctErr = ""
}

func (a *App) saveName(name string) {
	if a.acctNameBusy {
		return
	}
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > maxProfileNameRunes {
		return
	}
	if name == a.acctNameInit {
		a.acctNameEdit = false
		return
	}
	a.acctNameBusy = true
	a.accountCall(func() error {
		st, err := a.acct.SetName(name)
		if err == nil {
			a.runUI(func() { a.acctStatus = st })
		}
		return err
	}, func(err error) {
		a.acctNameBusy = false
		if err == nil {
			a.acctNameEdit = false
			if name == "" {
				a.pendingToast = tr("已恢复默认昵称")
			} else {
				a.pendingToast = tr("昵称已保存")
			}
		}
	})
}

// pickAvatar asks for a picture and uploads it.
func (a *App) pickAvatar() {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       tr("选择头像"),
			ButtonLabel: tr("使用"),
			Filters:     []mygo.FileFilter{{Name: tr("图片"), Extensions: []string{"png", "jpg", "jpeg", "gif"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		raw, err := os.ReadFile(paths[0])
		a.runUI(func() {
			if err != nil {
				a.acctErr = err.Error()
				return
			}
			a.setAvatar(raw)
		})
	}()
}

// setAvatar uploads a picture (nil removes it).
func (a *App) setAvatar(raw []byte) {
	if a.acct == nil || a.acctAvatarBusy {
		return
	}
	if raw != nil && len(raw) > 30<<20 {
		a.acctErr = errors.New(tr("图片太大")).Error()
		return
	}
	a.acctAvatarBusy = true
	a.acctErr = ""
	sess := a.acct
	go func() {
		st, err := sess.SetAvatar(raw)
		var bmp *ui.Bitmap
		if err == nil && raw != nil {
			bmp, _ = ui.DecodeBitmap(raw)
		}
		a.runUI(func() {
			a.acctAvatarBusy = false
			if err != nil {
				a.acctErr = err.Error()
				return
			}
			a.acctStatus, a.acctErr = st, ""
			if raw == nil {
				a.acctAvatarFor, a.acctAvatar = "", nil
				a.pendingToast = tr("头像已移除")
				return
			}
			if bmp != nil && st.AvatarURL != "" {
				a.acctAvatarFor, a.acctAvatar = st.AvatarURL, bmp
			}
			a.pendingToast = tr("头像已更新")
		})
	}()
}
