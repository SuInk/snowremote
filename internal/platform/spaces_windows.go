package platform

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// Explorer stores an ordered list of 16-byte desktop GUIDs. Some versions keep
// it under the current session instead. Task View works even without the list.
func (*winProvider) SpaceCount() int {
	const explorer = `Software\Microsoft\Windows\CurrentVersion\Explorer\`
	for _, path := range []string{
		fmt.Sprintf(explorer+`SessionInfo\%d\VirtualDesktops`, ownSession()),
		explorer + `VirtualDesktops`,
	} {
		key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		ids, _, err := key.GetBinaryValue("VirtualDesktopIDs")
		key.Close()
		if err == nil {
			if n := winSpaceCount(ids); n > 0 {
				return n
			}
		}
	}
	return 1
}

// Send each shortcut in one batch so pointer or keyboard input cannot split it.
func (p *winProvider) SwitchSpace(way int) error {
	p.inputMu.Lock()
	defer p.inputMu.Unlock()
	session := currentSession()
	if session.attachment == winDisconnected {
		return errSessionDisconnected
	}
	if session.attachment == winConsoleLogin || secureDesktop() {
		return errors.New("请先解锁电脑或关闭安全提示")
	}
	if !adminInput.sendKeys(winSpaceShortcut(way)) {
		return errors.New("未能发送 Windows 桌面快捷键")
	}
	return nil
}
