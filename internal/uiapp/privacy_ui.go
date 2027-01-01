package uiapp

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/platform"
)

// MARK: - 设置 › 设备连接 › 隐私屏保
//
// What this Mac's own screens show while a device covers them. SnowRemote's mark is on all of them.

var privacyStyles = []platform.CurtainStyle{platform.CurtainUpdating, platform.CurtainBlack, platform.CurtainPicture}

// privacyLook is the look as set here, for the host.
func (a *App) privacyLook() platform.CurtainLook {
	look := platform.CurtainLook{Style: a.settings.PrivacyStyle, Text: strings.TrimSpace(a.settings.PrivacyText)}
	if !slices.Contains(privacyStyles, look.Style) {
		look.Style = platform.CurtainUpdating
	}
	if look.Style == platform.CurtainPicture && a.settings.PrivacyPicture != "" {
		look.Picture = filepath.Join(filepath.Dir(settingsFilePath(a.configDir)), a.settings.PrivacyPicture)
	}
	return look
}

func (a *App) privacyLookChanged() {
	a.saveSettings()
	if a.localHost != nil {
		a.localHost.SetPrivacyLook(a.privacyLook())
	}
}

func (a *App) privacyRows() []func(*ui.Context) {
	if runtime.GOOS != "darwin" {
		return nil
	}
	style := a.privacyLook().Style
	rows := []func(*ui.Context){a.privacyStyleRow}
	if style == platform.CurtainPicture {
		rows = append(rows, a.privacyPictureRow)
	}
	if style != platform.CurtainUpdating {
		rows = append(rows, a.privacyTextRow)
	}
	return rows
}

// renderPrivacyPrefs is the 隐私屏保 group; only a Mac's screens can be covered.
func (a *App) renderPrivacyPrefs(c *ui.Context) {
	if rows := a.privacyRows(); len(rows) > 0 {
		prefsSection(c, tr("隐私屏保"), func() { prefsRows(c, rows...) })
	}
}

func (a *App) privacyStyleRow(c *ui.Context) {
	macSettingRow(c, tr("隐私屏保"), tr("这台 Mac 的屏幕显示"), func() {
		sel := slices.Index(privacyStyles, a.privacyLook().Style)
		if i := macSelect(c, "privacy-style", []string{tr("更新画面"), tr("纯黑"), tr("图片")}, sel, 120); i >= 0 {
			a.settings.PrivacyStyle = privacyStyles[i]
			a.privacyLookChanged()
		}
	})
}

func (a *App) privacyPictureRow(c *ui.Context) {
	label := tr("选择…")
	if a.settings.PrivacyPicture != "" {
		label = tr("更换…")
	}
	macSettingRow(c, tr("图片"), "", func() {
		if macButton(c.Key("privacy-picture"), label, false).Clicked() {
			a.pickPrivacyPicture(func(err error) { c.Toast(err.Error()) })
		}
	})
}

func (a *App) privacyTextRow(c *ui.Context) {
	macSettingRow(c, tr("文字"), "", func() {
		in := macField(c, ui.TextInput(c.Key("privacy-text"), &a.settings.PrivacyText).
			Placeholder(tr("可不填")).Label(tr("文字"))).Width(240)
		if in.Changed() {
			a.privacyLookChanged()
		}
	})
}

func (a *App) pickPrivacyPicture(failed func(error)) {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       tr("选择图片"),
			ButtonLabel: tr("使用"),
			Filters:     []mygo.FileFilter{{Name: tr("图片"), Extensions: []string{"png", "jpg", "jpeg", "heic", "webp", "gif", "tiff"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		raw, err := os.ReadFile(paths[0])
		a.runUI(func() {
			if err == nil {
				err = a.setPrivacyPicture(raw, filepath.Ext(paths[0]))
			}
			if err != nil {
				failed(err)
			}
		})
	}()
}

// setPrivacyPicture keeps a copy of the picture beside the settings: the original may be moved.
func (a *App) setPrivacyPicture(raw []byte, ext string) error {
	dir := filepath.Dir(settingsFilePath(a.configDir))
	name := "privacy-screen" + strings.ToLower(ext)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
		return err
	}
	if old := a.settings.PrivacyPicture; old != "" && old != name {
		_ = os.Remove(filepath.Join(dir, filepath.Base(old)))
	}
	a.settings.PrivacyPicture = name
	a.privacyLookChanged()
	return nil
}
