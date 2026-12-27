//go:build windows

package uiapp

import (
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"

	"anyremote/internal/platform"
	"anyremote/internal/winvdd"
)

// RunHelper handles elevated desktop-only setup helpers (e.g. `-install-vdd <dir>`).
func RunHelper(args []string) {
	if len(args) == 3 && args[1] == "-install-vdd" {
		if err := winvdd.RunElevatedInstall(args[2]); err != nil {
			log.Printf("-install-vdd: %v", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
}

type windowsVDDSetup struct {
	checked, busy, installing          bool
	installed, ready, bundled, attempt bool
	err                                error
}

// Keep device enumeration off the UI thread and out of the render loop.
// Only the local Install button can request elevation.
func (a *App) checkWindowsVDD(install bool) {
	if a.vddSetup.busy {
		return
	}
	a.vddSetup.busy, a.vddSetup.installing = true, install
	go func() {
		s := windowsVDDSetup{checked: true, bundled: winvdd.Bundled()}
		if install && s.bundled && !winvdd.Installed() {
			s.attempt = true
			s.err = winvdd.StartSetup()
			if s.err == nil {
				// Let Windows register the virtual output, then deactivate it so the user's
				// desktop stays clean until a phone connects with 跟随手机.
				deadline := time.Now().Add(3 * time.Second)
				for time.Now().Before(deadline) {
					if platform.VirtualDisplayAvailable() {
						_ = platform.DisableVirtualDisplay()
						break
					}
					time.Sleep(150 * time.Millisecond)
				}
			}
		}
		s.installed = winvdd.Installed()
		s.ready = platform.VirtualDisplayAvailable()
		a.runUI(func() { a.vddSetup = s })
	}()
}

func (s windowsVDDSetup) hint() string {
	switch {
	case s.installing:
		return tr("正在等待 Windows 授权或虚拟显示器驱动安装完成…")
	case s.busy:
		return tr("正在检测虚拟显示器…")
	case s.ready:
		return tr("已就绪。手机开启「跟随手机」时自动启用独立虚拟屏，不旋转主屏、不打乱桌面图标。")
	case s.installed:
		return tr("已安装驱动，尚未检测到虚拟输出。如刚安装，请稍等片刻后点「重新检测」或重启电脑。")
	case s.attempt && (s.err == nil || errors.Is(s.err, windows.ERROR_CANCELLED)):
		return tr("虚拟显示器尚未启用，「跟随手机」将继续通过旋转主屏实现。")
	case s.err != nil:
		return fmt.Sprintf(tr("虚拟显示器安装未完成，仍可使用旋转主屏。%s"), s.err)
	case !s.bundled:
		return tr("此版本未内置虚拟显示器驱动，「跟随手机」将通过旋转主屏实现。")
	default:
		return tr("内置开源 Virtual Display Driver（SignPath 签名）。安装后「跟随手机」改用独立虚拟屏，不旋转主屏、不挤压桌面图标。")
	}
}

func (a *App) windowsVDDRows() []func(*ui.Context) {
	if !a.vddSetup.checked && !a.vddSetup.busy {
		a.checkWindowsVDD(false)
	}
	s := a.vddSetup
	rows := []func(*ui.Context){func(c *ui.Context) {
		macSettingRow(c, tr("手机虚拟屏驱动"), s.hint(), func() {
			if s.busy {
				return
			}
			if s.bundled && !s.installed && !s.ready {
				if macButton(c.Key("windows-install-vdd"), tr("安装驱动…"), false).Clicked() {
					a.checkWindowsVDD(true)
				}
			}
			if macButton(c.Key("windows-check-vdd"), tr("重新检测"), false).Clicked() {
				a.checkWindowsVDD(false)
			}
		})
	}}
	if s.bundled {
		rows = append(rows, func(c *ui.Context) {
			macSettingRow(c, "Virtual Display Driver · VirtualDrivers", tr("MIT 开源虚拟显示器驱动（SignPath Foundation 签名）。"), func() {
				if macButton(c.Key("windows-vdd-vendor"), tr("访问项目"), false).Clicked() {
					c.OpenURL(winvdd.RepoURL)
				}
			})
		})
	}
	return rows
}
