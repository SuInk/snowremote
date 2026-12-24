package uiapp

import (
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/sshconn"
)

// MARK: - SSH 凭证
//
// What this Mac signs in to servers with: its own key, keys added (pasted), the passwords
// remembered, and the servers whose fingerprints it trusts. The user's ~/.ssh keys and ssh-agent are
// tried too, without being listed here.

// sshKeyForm is the 添加密钥 form on the 凭证 page.
type sshKeyForm struct {
	open             bool
	name, text, pass string
	err              string
}

func (a *App) openSSHCreds() { a.page = navSSHCreds }

func (a *App) renderSSHCredsPage(c *ui.Context) {
	macPage(c, func() { a.renderSSHCreds(c) })
}

// renderSSHCreds is what is on it, also a page of 设置 beside the sidebar.
func (a *App) renderSSHCreds(c *ui.Context) {
	t := c.Theme()
	st := a.sshStore()
	if st == nil {
		return
	}
	muted := func(s string) { ui.Text(c, s).FontSize(12).LineHeight(1.45).TextColor(t.TextMuted) }
	heading := func(s string) { ui.Text(c, s).FontSize(13).FontWeight(600) }
	row := func(key string, body func(), trailing func()) {
		ui.Row(c).FillWidth().MinHeight(48).Padding(8, 14).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(body)
			if trailing != nil {
				trailing()
			}
		})
	}
	divider := func(i int) {
		if i > 0 {
			ui.Box(c).FillWidth().Height(1).Margin(0, 14, 0, 14).Background(t.Text.Alpha(0.06))
		}
	}

	a.renderSavedUnlockVaultSection(c)
	// Keys.
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			heading(tr("密钥"))
			ui.Spacer(c)
			if !a.sshKeyF.open && macLink(c, "creds-add-key", tr("添加密钥…")) {
				a.sshKeyF = sshKeyForm{open: true}
			}
		})
		groupedCard(c, func() {
			for i, k := range st.Keys() {
				k := k
				divider(i)
				line := k.PublicKey
				if k.ID == sshconn.DeviceKeyID {
					line = a.sshPublicKey()
				}
				row("creds-key-"+k.ID, func() {
					name := k.Name
					if k.ID == sshconn.DeviceKeyID {
						name = tr("这台电脑的密钥")
					}
					ui.Text(c, name).FontSize(13.5).FontWeight(500).SingleLine()
					ui.Text(c, strings.TrimPrefix(k.Type, "ssh-")+" · "+k.Fingerprint).Font("monospace").FontSize(11).TextColor(t.TextMuted).SingleLine()
				}, func() {
					if macLink(c, "creds-copy-"+k.ID, tr("复制公钥")) {
						c.WriteClipboard(line)
						c.Toast(tr("已复制公钥"))
					}
					if k.ID != sshconn.DeviceKeyID && macLink(c, "creds-rm-"+k.ID, tr("删除")) {
						_ = st.RemoveKey(k.ID)
						c.Toast(tr("已删除密钥"))
					}
				})
			}
		})
		muted(tr("连接用密钥登录的服务器时，这些密钥都会试一遍，~/.ssh 里的密钥和 ssh-agent 也会一起试。"))
		if a.sshKeyF.open {
			a.renderSSHKeyForm(c, st)
		}
	})

	// Remembered passwords.
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		heading(tr("记住的密码"))
		groupedCard(c, func() {
			n := 0
			for _, h := range st.Hosts() {
				if _, ok := st.Password(h.ID); !ok {
					continue
				}
				h := h
				divider(n)
				n++
				row("creds-pw-"+h.ID, func() {
					ui.Text(c, h.Label()).FontSize(13.5).FontWeight(500).SingleLine()
					ui.Text(c, h.Target()).Font("monospace").FontSize(11).TextColor(t.TextMuted).SingleLine()
				}, func() {
					if macLink(c, "creds-pw-rm-"+h.ID, tr("忘记")) {
						_ = st.SetPassword(h.ID, "")
					}
				})
			}
			if n == 0 {
				row("creds-pw-none", func() { muted(tr("没有记住的密码")) }, nil)
			}
		})
		muted(tr("输入密码时勾上「记住密码」，下次就不用再输。密码只存在这台 Mac 上。"))
	})

	// Trusted servers.
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		heading(tr("信任的服务器"))
		groupedCard(c, func() {
			known := st.KnownServers()
			for i, k := range known {
				k := k
				divider(i)
				row("creds-known-"+k.Server, func() {
					ui.Text(c, k.Server).FontSize(13.5).FontWeight(500).SingleLine()
					ui.Text(c, k.Fingerprint).Font("monospace").FontSize(11).TextColor(t.TextMuted).SingleLine()
				}, func() {
					if macLink(c, "creds-known-rm-"+k.Server, tr("忘记")) {
						_ = st.ForgetServer(k.Server)
					}
				})
			}
			if len(known) == 0 {
				row("creds-known-none", func() { muted(tr("还没有信任的服务器")) }, nil)
			}
		})
		muted(tr("第一次连接时核对过指纹的服务器。忘记后，下次连接会重新让你核对。"))
	})
}

// renderSSHKeyForm is the 添加密钥 form: a name, the private key pasted, and its passphrase.
func (a *App) renderSSHKeyForm(c *ui.Context, st *sshconn.Store) {
	t := c.Theme()
	f := &a.sshKeyF
	groupedCard(c, func() {
		ui.Column(c).FillWidth().Padding(14, 16, 14, 16).Gap(10).Children(func() {
			ui.Text(c, tr("添加密钥")).FontSize(14).FontWeight(600)
			macField(c, ui.TextInput(c.Key("creds-f-name"), &f.name).Placeholder(tr("名字（可不填）")).Label(tr("名字")).Autocorrect(false)).Height(30).FillWidth()
			macField(c, ui.TextArea(c.Key("creds-f-text"), &f.text).Placeholder(tr("粘贴私钥：以 -----BEGIN 开头的整段内容")).Label(tr("私钥")).Font("monospace").FontSize(11)).Height(150).FillWidth()
			macField(c, ui.TextInput(c.Key("creds-f-pass"), &f.pass).Password().Placeholder(tr("密钥的密码（没有就不填）")).Label(tr("密钥的密码")).Autocorrect(false)).Height(30).FillWidth()
			if f.err != "" {
				ui.Text(c, f.err).FontSize(12).TextColor(t.Danger)
			}
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("creds-f-cancel"), tr("取消"), false).Clicked() {
					*f = sshKeyForm{}
				}
				if macButton(c.Key("creds-f-add"), tr("添加"), true).Clicked() && strings.TrimSpace(f.text) != "" {
					_, err := st.AddKey(f.name, f.text, f.pass)
					switch {
					case err == nil:
						*f = sshKeyForm{}
						c.Toast(tr("已添加密钥"))
					case errors.Is(err, sshconn.ErrKeyBad):
						f.err = tr("这不是私钥：粘贴以 -----BEGIN 开头的整段内容。")
					case errors.Is(err, sshconn.ErrKeyPassphrase):
						f.err = tr("这把密钥有密码保护，填一下它的密码。")
					case errors.Is(err, sshconn.ErrKeyPassphraseWrong):
						f.err = tr("密钥的密码不对。")
					case strings.Contains(err.Error(), "already added"):
						f.err = tr("这把密钥已经添加过了。")
					case strings.Contains(err.Error(), "own key"):
						f.err = tr("这就是这台电脑自己的密钥。")
					default:
						f.err = err.Error()
					}
				}
			})
		})
	})
}
