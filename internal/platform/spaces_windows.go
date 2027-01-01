package platform

import (
	"errors"
	"fmt"
	"time"

	"golang.org/x/sys/windows/registry"
)

func winDesktopRegistry() (ids, current []byte) {
	const explorer = `Software\Microsoft\Windows\CurrentVersion\Explorer\`
	for _, path := range []string{
		fmt.Sprintf(explorer+`SessionInfo\%d\VirtualDesktops`, ownSession()),
		explorer + `VirtualDesktops`,
	} {
		key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		vIDs, _, err := key.GetBinaryValue("VirtualDesktopIDs")
		vCur, _, _ := key.GetBinaryValue("CurrentVirtualDesktop")
		key.Close()
		if err == nil && winSpaceCount(vIDs) > 0 {
			return vIDs, vCur
		}
	}
	return nil, nil
}

// Explorer stores an ordered list of 16-byte desktop GUIDs. Some versions keep
// it under the current session instead. Task View works even without the list.
func (*winProvider) SpaceCount() int {
	ids, _ := winDesktopRegistry()
	if n := winSpaceCount(ids); n > 0 {
		return n
	}
	return 1
}

func (*winProvider) CurrentSpace() int {
	ids, cur := winDesktopRegistry()
	return winCurrentSpace(ids, cur)
}

func (*winProvider) SpaceNames() []string {
	ids, _ := winDesktopRegistry()
	n := winSpaceCount(ids)
	if n <= 0 {
		return nil
	}
	const desktopsRoot = `Software\Microsoft\Windows\CurrentVersion\Explorer\VirtualDesktops\Desktops\`
	names := make([]string, n)
	hasAny := false
	for i := 0; i < n; i++ {
		guid := formatWinGUID(ids[i*16 : (i+1)*16])
		if guid == "" {
			continue
		}
		key, err := registry.OpenKey(registry.CURRENT_USER, desktopsRoot+guid, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		name, _, err := key.GetStringValue("Name")
		key.Close()
		if err == nil && name != "" {
			names[i] = name
			hasAny = true
		}
	}
	if !hasAny {
		return nil
	}
	return names
}

func (p *winProvider) SwitchSpaceTo(index int) error {
	total := p.SpaceCount()
	if index < 1 || index > total {
		return errors.New("目标桌面不存在")
	}
	cur := p.CurrentSpace()
	delta := index - cur
	if delta == 0 {
		return nil
	}
	way := 1
	steps := delta
	if delta < 0 {
		way = -1
		steps = -delta
	}
	for i := 0; i < steps; i++ {
		if err := p.SwitchSpace(way); err != nil {
			return err
		}
		if i+1 < steps {
			time.Sleep(60 * time.Millisecond)
		}
	}
	return nil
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
