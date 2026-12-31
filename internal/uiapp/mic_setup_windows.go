//go:build windows

package uiapp

import (
	"errors"
	"fmt"

	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"

	"anyremote/internal/platform"
	"anyremote/internal/platform/micstream"
	"anyremote/internal/winmic"
)

type windowsMicSetup struct {
	checked, busy, installing     bool
	installed, bundled, attempted bool
	status                        micstream.CableStatus
	err                           error
}

// Keep device enumeration off the UI thread and out of the render loop.
// Only the local Install button can request elevation.
func (a *App) checkWindowsMic(install bool) {
	if a.micSetup.busy {
		return
	}
	a.micSetup.busy, a.micSetup.installing = true, install
	go func() {
		s := windowsMicSetup{checked: true, bundled: winmic.Bundled()}
		if install && s.bundled && platform.WindowsCableStatus() == micstream.CableAbsent {
			s.attempted = true
			s.err = winmic.StartSetup()
		}
		s.installed = winmic.Installed()
		s.status = platform.WindowsCableStatus()
		a.runUI(func() { a.micSetup = s })
	}()
}

func (s windowsMicSetup) hint() string {
	switch {
	case s.installing:
		return tr("正在等待 Windows 授权或驱动安装完成…")
	case s.busy:
		return tr("正在检测虚拟音频设备…")
	case s.status == micstream.CableReady:
		return tr("已找到配对设备。在手机上点「麦克风」后，在语音应用中选择 CABLE Output。")
	case s.status == micstream.CableMissingInput:
		return tr("未找到 CABLE Input。请在 Windows 声音设置中启用此播放设备。")
	case s.status == micstream.CableMissingOutput:
		return tr("未找到 CABLE Output。请在 Windows 声音设置中启用此录音设备。")
	case s.status == micstream.CableAmbiguous:
		return tr("无法确定设备配对。请仅启用同一组 CABLE Input 和 CABLE Output。")
	case s.installed:
		return tr("已安装驱动，尚未找到音频设备。首次安装请重启，否则请检查设备名称和启用状态。")
	case s.attempted && (s.err == nil || errors.Is(s.err, windows.ERROR_CANCELLED)):
		return tr("驱动尚未启用，仍可使用本机 WAV 管道。")
	case s.err != nil:
		return fmt.Sprintf(tr("驱动安装未完成，仍可使用本机 WAV 管道。%s"), s.err)
	case !s.bundled:
		return tr("语音应用需安装 VB-CABLE。未安装时仅提供本机 WAV 管道。")
	default:
		return tr("内置 VB-Audio 的 VB-CABLE。授权后点 Install Driver，重启电脑再选 CABLE Output。")
	}
}

func (a *App) windowsMicRows() []func(*ui.Context) {
	if !a.micSetup.checked && !a.micSetup.busy {
		a.checkWindowsMic(false)
	}
	s := a.micSetup
	rows := []func(*ui.Context){func(c *ui.Context) {
		macSettingRow(c, tr("手机麦克风设备"), s.hint(), func() {
			if s.busy {
				return
			}
			if s.bundled && !s.installed && s.status == micstream.CableAbsent {
				if macButton(c.Key("windows-install-mic"), tr("安装驱动…"), false).Clicked() {
					a.checkWindowsMic(true)
				}
			}
			if macButton(c.Key("windows-check-mic"), tr("重新检测"), false).Clicked() {
				a.checkWindowsMic(false)
			}
		})
	}}
	if !s.busy && s.status != micstream.CableReady {
		rows = append(rows, func(c *ui.Context) {
			macSettingRow(c, tr("本机 WAV 管道"), platform.WindowsMicPipe, func() {
				if macButton(c.Key("windows-copy-mic"), tr("复制地址"), false).Clicked() {
					c.WriteClipboard(platform.WindowsMicPipe)
				}
			})
		})
	}
	if s.bundled || s.status != micstream.CableReady {
		rows = append(rows, func(c *ui.Context) {
			macSettingRow(c, "VB-CABLE · VB-Audio", tr("VB-CABLE 是捐赠软件，欢迎前往 www.vb-cable.com 支持作者。"), func() {
				if macButton(c.Key("windows-mic-vendor"), tr("访问官网"), false).Clicked() {
					c.OpenURL("https://www.vb-cable.com/")
				}
			})
		})
	}
	return rows
}
