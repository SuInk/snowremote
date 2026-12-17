//go:build darwin && !ios

package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"

	"anyremote/internal/protocol"
)

// agentFuncs are the Swift side's agent screen calls (ar_agent_*), absent from an older library.
type agentFuncs struct {
	start       func(w, h int32) uint32
	stop        func()
	id          func() uint32
	click       func(x, y float64, button, clicks, borrow int32) uintptr
	scroll      func(x, y float64, dx, dy int32) uintptr
	key         func(key, mods string, borrow int32) uintptr
	closeWindow func(windowID uint32) uintptr
	quitApp     func(name string) uintptr
	typeText    func(text string) uintptr
	openApp     func(name string) uintptr
	listWindows func() uintptr
	screenshot  func(maxWidth int32, outW, outH *uint32, outLen *int32) uintptr
}

func (p *darwinProvider) agentLib() (*agentFuncs, error) {
	p.agentOnce.Do(func() {
		if _, err := purego.Dlsym(p.lib, "ar_agent_close_window"); err != nil {
			return // a library from before the agent screen (or its first version)
		}
		f := &agentFuncs{}
		purego.RegisterLibFunc(&f.start, p.lib, "ar_agent_screen_start")
		purego.RegisterLibFunc(&f.stop, p.lib, "ar_agent_screen_stop")
		purego.RegisterLibFunc(&f.id, p.lib, "ar_agent_screen_id")
		purego.RegisterLibFunc(&f.click, p.lib, "ar_agent_click")
		purego.RegisterLibFunc(&f.scroll, p.lib, "ar_agent_scroll")
		purego.RegisterLibFunc(&f.key, p.lib, "ar_agent_key")
		purego.RegisterLibFunc(&f.typeText, p.lib, "ar_agent_type")
		purego.RegisterLibFunc(&f.openApp, p.lib, "ar_agent_open_app")
		purego.RegisterLibFunc(&f.listWindows, p.lib, "ar_agent_list_windows")
		purego.RegisterLibFunc(&f.screenshot, p.lib, "ar_agent_screenshot")
		purego.RegisterLibFunc(&f.closeWindow, p.lib, "ar_agent_close_window")
		purego.RegisterLibFunc(&f.quitApp, p.lib, "ar_agent_quit_app")
		p.agent = f
	})
	if p.agent == nil {
		return nil, errors.New("这个版本的 AnyRemote 原生库没有代理屏")
	}
	return p.agent, nil
}

func (p *darwinProvider) StartAgentScreen(width, height int) (uint32, error) {
	f, err := p.agentLib()
	if err != nil {
		return 0, err
	}
	id := f.start(int32(width), int32(height))
	if id == 0 {
		return 0, fmt.Errorf("代理屏开不了：%s", p.lastErrorString())
	}
	return id | protocol.DisplayStreamFlag, nil
}

func (p *darwinProvider) StopAgentScreen() {
	if f, err := p.agentLib(); err == nil {
		f.stop()
	}
}

func (p *darwinProvider) AgentScreenID() uint32 {
	f, err := p.agentLib()
	if err != nil {
		return 0
	}
	if id := f.id(); id != 0 {
		return id | protocol.DisplayStreamFlag
	}
	return 0
}

func (p *darwinProvider) AgentScreenshot(maxWidth int) ([]byte, int, int, error) {
	f, err := p.agentLib()
	if err != nil {
		return nil, 0, 0, err
	}
	var w, h uint32
	var n int32
	ptr := f.screenshot(int32(maxWidth), &w, &h, &n)
	if ptr == 0 || n <= 0 {
		return nil, 0, 0, fmt.Errorf("代理屏截图失败：%s", p.lastErrorString())
	}
	defer p.freeBuffer(ptr)
	data := make([]byte, n)
	copy(data, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), n))
	return data, int(w), int(h), nil
}

// agentHit reads an ar_agent_* JSON answer: the window hit, or its error.
func (p *darwinProvider) agentHit(ptr uintptr) (AgentHit, error) {
	if ptr == 0 {
		return AgentHit{}, errors.New("没有回应")
	}
	defer p.freeBuffer(ptr)
	var out struct {
		AgentHit
		Error string `json:"error"`
	}
	if err := json.Unmarshal(cStringBytes(ptr), &out); err != nil {
		return AgentHit{}, err
	}
	if out.Error != "" {
		return out.AgentHit, errors.New(out.Error)
	}
	return out.AgentHit, nil
}

func flag(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

func (p *darwinProvider) AgentClick(x, y float64, button, clicks int, borrow bool) (AgentHit, error) {
	f, err := p.agentLib()
	if err != nil {
		return AgentHit{}, err
	}
	return p.agentHit(f.click(x, y, int32(button), int32(clicks), flag(borrow)))
}

func (p *darwinProvider) AgentScroll(x, y float64, dx, dy int) (AgentHit, error) {
	f, err := p.agentLib()
	if err != nil {
		return AgentHit{}, err
	}
	return p.agentHit(f.scroll(x, y, int32(dx), int32(dy)))
}

func (p *darwinProvider) AgentKey(key string, mods []string, borrow bool) (AgentHit, error) {
	f, err := p.agentLib()
	if err != nil {
		return AgentHit{}, err
	}
	return p.agentHit(f.key(key, strings.Join(mods, ","), flag(borrow)))
}

func (p *darwinProvider) AgentType(text string) (AgentHit, error) {
	f, err := p.agentLib()
	if err != nil {
		return AgentHit{}, err
	}
	return p.agentHit(f.typeText(text))
}

func (p *darwinProvider) AgentCloseWindow(windowID uint32) (AgentHit, error) {
	f, err := p.agentLib()
	if err != nil {
		return AgentHit{}, err
	}
	return p.agentHit(f.closeWindow(windowID))
}

func (p *darwinProvider) AgentQuitApp(name string) (AgentHit, error) {
	f, err := p.agentLib()
	if err != nil {
		return AgentHit{}, err
	}
	return p.agentHit(f.quitApp(name))
}

func (p *darwinProvider) AgentOpenApp(name string) (AgentHit, error) {
	f, err := p.agentLib()
	if err != nil {
		return AgentHit{}, err
	}
	return p.agentHit(f.openApp(name))
}

func (p *darwinProvider) AgentWindows() ([]AgentWindow, error) {
	f, err := p.agentLib()
	if err != nil {
		return nil, err
	}
	ptr := f.listWindows()
	if ptr == 0 {
		return nil, nil
	}
	defer p.freeBuffer(ptr)
	var list []AgentWindow
	return list, json.Unmarshal(cStringBytes(ptr), &list)
}
