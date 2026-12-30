//go:build linux && !android

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"

	"anyremote/internal/protocol"
)

const x11AllDisplaysID = protocol.DisplayStreamFlag | 99

func (s *x11Session) initRandR() {
	if randr.Init(s.c) != nil {
		return
	}
	if v, err := randr.QueryVersion(s.c, 1, 5).Reply(); err == nil && (v.MajorVersion > 1 || (v.MajorVersion == 1 && v.MinorVersion >= 5)) {
		s.hasRandR = true
	}
}

type x11Monitor struct {
	name    string
	primary bool
	x, y    int
	w, h    int
}

func (s *x11Session) randrMonitors() []x11Monitor {
	if !s.hasRandR {
		return nil
	}
	rep, err := randr.GetMonitors(s.c, s.root, true).Reply()
	if err != nil || len(rep.Monitors) == 0 {
		return nil
	}
	out := make([]x11Monitor, 0, len(rep.Monitors))
	for _, m := range rep.Monitors {
		if m.Width == 0 || m.Height == 0 {
			continue
		}
		name := ""
		if m.Name != 0 {
			if an, err := xproto.GetAtomName(s.c, m.Name).Reply(); err == nil {
				name = strings.TrimSpace(an.Name)
			}
		}
		out = append(out, x11Monitor{
			name:    name,
			primary: m.Primary,
			x:       int(m.X),
			y:       int(m.Y),
			w:       int(m.Width),
			h:       int(m.Height),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].primary != out[j].primary {
			return out[i].primary
		}
		if out[i].x != out[j].x {
			return out[i].x < out[j].x
		}
		return out[i].y < out[j].y
	})
	return out
}

func (s *x11Session) listDisplays(displayEnv string) []protocol.DisplayInfo {
	mons := s.randrMonitors()
	if len(mons) <= 1 {
		return []protocol.DisplayInfo{{
			DisplayID: x11DisplayID,
			Name:      "X11 屏幕 " + displayEnv,
			Main:      true,
			Bounds:    protocol.Rect{Width: float64(s.width), Height: float64(s.height)},
		}}
	}
	out := make([]protocol.DisplayInfo, 0, len(mons)+1)
	for i, m := range mons {
		name := m.name
		if name == "" {
			name = fmt.Sprintf("显示器 %d", i+1)
		}
		out = append(out, protocol.DisplayInfo{
			DisplayID: protocol.DisplayStreamFlag | uint32(i+1),
			Name:      name,
			Main:      m.primary || i == 0,
			Bounds:    protocol.Rect{X: float64(m.x), Y: float64(m.y), Width: float64(m.w), Height: float64(m.h)},
		})
	}
	out = append(out, protocol.DisplayInfo{
		DisplayID: x11AllDisplaysID,
		Name:      "所有显示器 " + displayEnv,
		Main:      false,
		Bounds:    protocol.Rect{Width: float64(s.width), Height: float64(s.height)},
	})
	return out
}

func (s *x11Session) displayRect(id uint32) (x, y, w, h int) {
	if id == x11AllDisplaysID {
		return 0, 0, s.width, s.height
	}
	mons := s.randrMonitors()
	if len(mons) <= 1 {
		return 0, 0, s.width, s.height
	}
	idx := 0
	if id != 0 {
		raw := int(id &^ protocol.DisplayStreamFlag)
		if raw >= 1 && raw <= len(mons) {
			idx = raw - 1
		}
	}
	m := mons[idx]
	return m.x, m.y, m.w, m.h
}

func (p *linuxProvider) setInhibitSleep(enable bool) error {
	p.sleepMu.Lock()
	defer p.sleepMu.Unlock()
	if !enable {
		if p.sleepCmd != nil && p.sleepCmd.Process != nil {
			_ = p.sleepCmd.Process.Kill()
			_, _ = p.sleepCmd.Process.Wait()
		}
		p.sleepCmd = nil
		return nil
	}
	if p.sleepCmd != nil {
		return nil
	}
	inhibit, err := exec.LookPath("systemd-inhibit")
	if err != nil {
		return nil
	}
	cmd := exec.Command(inhibit, "--what=idle:sleep", "--who=SnowRemote", "--why=Remote control session", "--mode=block", "sleep", "86400")
	if err := cmd.Start(); err == nil {
		p.sleepCmd = cmd
	}
	return nil
}

func (p *linuxProvider) detectLockStatus() ScreenLockStatus {
	p.lockMu.Lock()
	defer p.lockMu.Unlock()
	if time.Since(p.lockAt) < 2*time.Second {
		return p.lockCached
	}
	user := os.Getenv("USER")
	st := ScreenLockStatus{LoginUser: user}
	if loginctl, err := exec.LookPath("loginctl"); err == nil {
		sid := os.Getenv("XDG_SESSION_ID")
		args := []string{"show-session", "--property=LockedHint", "--value"}
		if sid != "" {
			args = []string{"show-session", sid, "--property=LockedHint", "--value"}
		}
		if out, err := exec.Command(loginctl, args...).Output(); err == nil {
			if strings.EqualFold(strings.TrimSpace(string(out)), "yes") {
				st.ScreenLocked = true
			}
		}
	}
	p.lockCached = st
	p.lockAt = time.Now()
	return st
}

// AppIcon returns a PNG icon for appPath via X11 _NET_WM_ICON or standard freedesktop icon directories.
func (p *linuxProvider) AppIcon(appPath string, size int) ([]byte, error) {
	if size <= 0 {
		size = 64
	}
	if x, err := p.session(); err == nil && appPath != "" {
		a := x.atom("_NET_WM_ICON")
		if a != 0 {
			for _, w := range x.clientWindows() {
				pid := 0
				if v := x.prop32(w, "_NET_WM_PID"); len(v) > 0 {
					pid = int(v[0])
				}
				if pid > 0 {
					if exe, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); exe == appPath {
						if rep, err := xproto.GetProperty(x.c, false, w, a, xproto.GetPropertyTypeAny, 0, 1<<20).Reply(); err == nil && rep.Format == 32 && rep.ValueLen > 2 {
							cards := make([]uint32, rep.ValueLen)
							for i := range cards {
								cards[i] = xgb.Get32(rep.Value[i*4:])
							}
							if pngBytes, err := decodeNetWMIconPNG(cards, size); err == nil {
								return pngBytes, nil
							}
						}
					}
				}
			}
		}
	}
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(appPath), filepath.Ext(appPath)))
	if base != "" {
		home, _ := os.UserHomeDir()
		candidates := []string{
			filepath.Join(home, ".local/share/icons/hicolor/128x128/apps", base+".png"),
			filepath.Join(home, ".local/share/icons/hicolor/64x64/apps", base+".png"),
			filepath.Join("/usr/share/icons/hicolor/128x128/apps", base+".png"),
			filepath.Join("/usr/share/icons/hicolor/64x64/apps", base+".png"),
			filepath.Join("/usr/share/icons/hicolor/48x48/apps", base+".png"),
			filepath.Join("/usr/share/pixmaps", base+".png"),
		}
		for _, c := range candidates {
			if b, err := os.ReadFile(c); err == nil && len(b) > 8 {
				return b, nil
			}
		}
	}
	return nil, fmt.Errorf("icon not found for %s", appPath)
}

// WriteClipboardFiles places local file URIs onto the X11 or Wayland clipboard for file manager paste.
func (p *linuxProvider) WriteClipboardFiles(paths []string) error {
	clean := make([]string, 0, len(paths))
	for _, path := range paths {
		if path == "" {
			continue
		}
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		clean = append(clean, path)
	}
	uriList, gnomeCopied := formatLinuxFileURIList(clean)
	if uriList == "" {
		return fmt.Errorf("empty file paths")
	}
	if p.wl != nil {
		return p.wl.writeClipboardMime("text/uri-list", []byte(uriList))
	}
	x, err := p.session()
	if err != nil || x.clip == nil {
		return fmt.Errorf("clipboard unavailable")
	}
	return x.clip.writeFiles(uriList, gnomeCopied)
}
