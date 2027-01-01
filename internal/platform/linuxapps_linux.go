//go:build linux && !android

package platform

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"
)

// Compile-time assertions for the optional Provider interfaces implemented on Linux.
var (
	_ FocusInspector = (*linuxProvider)(nil)
	_ SpaceSwitcher  = (*linuxProvider)(nil)
	_ AppLister      = (*linuxProvider)(nil)
	_ AppOpener      = (*linuxProvider)(nil)
	_ ImageClipboard = (*linuxProvider)(nil)
)

// TextInputAt reports whether the current X11 cursor name indicates an editable text box
// (e.g. "xterm", "text", "ibeam"). This mirrors the I-beam text-cursor check on macOS and Windows
// so mobile clients pop up the keyboard automatically when tapping text inputs on Linux.
func (p *linuxProvider) TextInputAt(windowID uint32, rx, ry float64) (editable, known bool) {
	if p.wl != nil {
		return false, false
	}
	x, err := p.session()
	if err != nil || !x.hasXFixes {
		return false, false
	}
	c, err := xfixes.GetCursorImageAndName(x.c).Reply()
	if err != nil {
		return false, false
	}
	if isTextCursorName(c.Name) {
		return true, true
	}
	return false, false
}

func isTextCursorName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "xterm", "text", "ibeam", "i-beam", "vertical-text", "sb_v_double_arrow_text":
		return true
	default:
		return false
	}
}

func (p *linuxProvider) SpaceCount() int {
	if p.wl != nil {
		return 0
	}
	x, err := p.session()
	if err != nil {
		return 0
	}
	if n := x.prop32(x.root, "_NET_NUMBER_OF_DESKTOPS"); len(n) > 0 && n[0] > 0 {
		return int(n[0])
	}
	return 1
}

func (p *linuxProvider) CurrentSpace() int {
	if p.wl != nil {
		return 0
	}
	x, err := p.session()
	if err != nil {
		return 1
	}
	if cProp := x.prop32(x.root, "_NET_CURRENT_DESKTOP"); len(cProp) > 0 {
		return int(cProp[0]) + 1
	}
	return 1
}

func (p *linuxProvider) SpaceNames() []string {
	if p.wl != nil {
		return nil
	}
	x, err := p.session()
	if err != nil {
		return nil
	}
	reply := x.prop(x.root, "_NET_DESKTOP_NAMES")
	if reply == nil || len(reply.Value) == 0 {
		return nil
	}
	raw := strings.TrimRight(string(reply.Value), "\x00")
	if raw == "" {
		return nil
	}
	return strings.Split(raw, "\x00")
}

func (p *linuxProvider) SwitchSpaceTo(index int) error {
	if p.wl != nil {
		return errors.New("Wayland 模式暂不支持切换桌面")
	}
	x, err := p.session()
	if err != nil {
		return err
	}
	nProp := x.prop32(x.root, "_NET_NUMBER_OF_DESKTOPS")
	if len(nProp) == 0 || index < 1 || index > int(nProp[0]) {
		return errors.New("目标桌面不存在")
	}
	return x.clientMessage(x.root, "_NET_CURRENT_DESKTOP", [5]uint32{uint32(index - 1), uint32(xproto.TimeCurrentTime)})
}

// SwitchSpace switches virtual desktops (workspaces) on X11 via EWMH _NET_CURRENT_DESKTOP.
// way: -1 left, 1 right, 0 toggle desktop/overview.
func (p *linuxProvider) SwitchSpace(way int) error {
	if p.wl != nil {
		return errors.New("Wayland 模式暂不支持切换桌面")
	}
	x, err := p.session()
	if err != nil {
		return err
	}
	if way == 0 {
		// Toggle showing desktop via EWMH if supported, otherwise report unsupported.
		cur := uint32(0)
		if v := x.prop32(x.root, "_NET_SHOWING_DESKTOP"); len(v) > 0 {
			cur = v[0]
		}
		next := uint32(1)
		if cur != 0 {
			next = 0
		}
		return x.clientMessage(x.root, "_NET_SHOWING_DESKTOP", [5]uint32{next})
	}
	nProp := x.prop32(x.root, "_NET_NUMBER_OF_DESKTOPS")
	if len(nProp) == 0 || nProp[0] <= 1 {
		return errors.New("当前只有一个桌面")
	}
	total := int(nProp[0])
	cur := 0
	if cProp := x.prop32(x.root, "_NET_CURRENT_DESKTOP"); len(cProp) > 0 {
		cur = int(cProp[0])
	}
	next := cur + way
	if next < 0 {
		return errors.New("已经在最左边的桌面了")
	}
	if next >= total {
		return errors.New("已经在最右边的桌面了")
	}
	return x.clientMessage(x.root, "_NET_CURRENT_DESKTOP", [5]uint32{uint32(next), uint32(xproto.TimeCurrentTime)})
}

// InstalledApps scans standard Freedesktop .desktop directories and returns launchable GUI apps.
func (p *linuxProvider) InstalledApps() ([]InstalledApp, error) {
	dirs := desktopAppDirs()
	seen := make(map[string]InstalledApp)
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".desktop") {
				continue
			}
			id := strings.TrimSuffix(ent.Name(), ".desktop")
			if _, exists := seen[id]; exists {
				continue // higher-priority directory (e.g. ~/.local/share) wins
			}
			full := filepath.Join(dir, ent.Name())
			app, ok := parseDesktopEntryFile(full, id)
			if !ok {
				continue
			}
			seen[id] = app
		}
	}
	out := make([]InstalledApp, 0, len(seen))
	for _, app := range seen {
		out = append(out, app)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// OpenApp launches a Linux desktop application via gtk-launch, gio launch, or its parsed Exec command.
func (p *linuxProvider) OpenApp(a InstalledApp) error {
	env := p.guiEnv()
	if a.BundleID != "" {
		if bin, err := exec.LookPath("gtk-launch"); err == nil && bin != "" {
			cmd := exec.Command(bin, a.BundleID)
			cmd.Env = env
			if err := cmd.Start(); err == nil {
				go cmd.Wait()
				return nil
			}
		}
	}
	if a.Path != "" {
		if bin, err := exec.LookPath("gio"); err == nil && bin != "" {
			cmd := exec.Command(bin, "launch", a.Path)
			cmd.Env = env
			if err := cmd.Start(); err == nil {
				go cmd.Wait()
				return nil
			}
		}
		if args := parseDesktopExecFromFile(a.Path); len(args) > 0 {
			cmd := exec.Command(args[0], args[1:]...)
			cmd.Env = env
			if err := cmd.Start(); err == nil {
				go cmd.Wait()
				return nil
			}
		}
	}
	if a.Exe != "" {
		cmd := exec.Command(a.Exe)
		cmd.Env = env
		if err := cmd.Start(); err == nil {
			go cmd.Wait()
			return nil
		}
	}
	return fmt.Errorf("无法打开应用 %s", a.Name)
}

func (p *linuxProvider) guiEnv() []string {
	env := os.Environ()
	if p.display != "" && os.Getenv("DISPLAY") == "" {
		env = append(env, "DISPLAY="+p.display)
	}
	return env
}

func desktopAppDirs() []string {
	var dirs []string
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		dirs = append(dirs, filepath.Join(xdg, "applications"))
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "share", "applications"))
	}
	dirs = append(dirs,
		"/usr/local/share/applications",
		"/usr/share/applications",
		"/var/lib/flatpak/exports/share/applications",
		"/var/lib/snapd/desktop/applications",
	)
	return dirs
}

func parseDesktopEntryFile(path, id string) (InstalledApp, bool) {
	f, err := os.Open(path)
	if err != nil {
		return InstalledApp{}, false
	}
	defer f.Close()
	return parseDesktopEntry(f, path, id)
}

func parseDesktopEntry(r *os.File, path, id string) (InstalledApp, bool) {
	sc := bufio.NewScanner(r)
	inMain := false
	var typ, name, nameZhCN, nameZh, execLine string
	var noDisplay, hidden, terminal bool

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inMain = line == "[Desktop Entry]"
			continue
		}
		if !inMain {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch k {
		case "Type":
			typ = v
		case "Name":
			name = v
		case "Name[zh_CN]":
			nameZhCN = v
		case "Name[zh]":
			nameZh = v
		case "Exec":
			execLine = v
		case "NoDisplay":
			noDisplay = strings.EqualFold(v, "true")
		case "Hidden":
			hidden = strings.EqualFold(v, "true")
		case "Terminal":
			terminal = strings.EqualFold(v, "true")
		}
	}
	if typ != "Application" || noDisplay || hidden || terminal || execLine == "" {
		return InstalledApp{}, false
	}
	displayName := nameZhCN
	if displayName == "" {
		displayName = nameZh
	}
	if displayName == "" {
		displayName = name
	}
	if displayName == "" {
		return InstalledApp{}, false
	}
	args := splitDesktopExec(execLine)
	if len(args) == 0 {
		return InstalledApp{}, false
	}
	exe := filepath.Base(args[0])
	return InstalledApp{
		BundleID: id,
		Name:     displayName,
		Path:     path,
		Exe:      exe,
	}, true
}

func parseDesktopExecFromFile(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	inMain := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inMain = line == "[Desktop Entry]"
			continue
		}
		if !inMain {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == "Exec" {
			return splitDesktopExec(strings.TrimSpace(v))
		}
	}
	return nil
}

// splitDesktopExec parses a Freedesktop Exec= string into argv, stripping %u/%U/%f/%F field codes.
func splitDesktopExec(s string) []string {
	var args []string
	var cur strings.Builder
	var quote byte
	inTok := false
	flush := func() {
		if !inTok {
			return
		}
		tok := cur.String()
		cur.Reset()
		inTok = false
		if len(tok) == 2 && tok[0] == '%' {
			switch tok[1] {
			case 'f', 'F', 'u', 'U', 'd', 'D', 'n', 'N', 'i', 'c', 'k', 'v', 'm':
				return
			}
		}
		args = append(args, tok)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote == '"' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
			} else if c == quote {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
			inTok = true
		case ' ', '\t':
			flush()
		case '\\':
			inTok = true
			if i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
			}
		default:
			inTok = true
			cur.WriteByte(c)
		}
	}
	flush()
	return args
}
