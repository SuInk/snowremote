package host

import (
	"slices"
	"sort"
	"strings"
	"time"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// Switching from a phone: the computer's installed apps, and its desktops (Spaces).

// installedAppsTTL: listing reads every app's Info.plist.
const installedAppsTTL = time.Minute

func (s *Server) installedApps() []platform.InstalledApp {
	al, ok := s.plat.(platform.AppLister)
	if !ok {
		return nil
	}
	s.appsMu.Lock()
	defer s.appsMu.Unlock()
	if s.apps == nil || time.Since(s.appsAt) > installedAppsTTL {
		if list, err := al.InstalledApps(); err == nil {
			s.apps, s.appsAt = list, time.Now()
		}
	}
	return s.apps
}

// appID is the ID of an installed app: that of its windows, once it has some, where that is known.
func (s *Server) appID(a platform.InstalledApp) string {
	if a.BundleID != "" {
		if id := s.catalog.AppID(a.BundleID); !strings.HasPrefix(id, "app:") || s.bundleApps() {
			return id
		}
	}
	// Without bundle IDs, the AI apps are known by name, from the Store or not.
	for _, n := range []string{a.Exe, a.Name} {
		if id := s.catalog.AppIDByName(n); n != "" && !strings.HasPrefix(id, "app:") {
			return id
		}
	}
	switch {
	case a.BundleID != "":
		return s.catalog.AppID(a.BundleID)
	case a.Exe != "":
		return s.catalog.AppIDByName(a.Exe)
	}
	return "app:" + strings.ToLower(a.Path)
}

// bundleApps says whether all apps have bundle IDs, as on a Mac: elsewhere the computer opens them.
func (s *Server) bundleApps() bool {
	_, opens := s.plat.(platform.AppOpener)
	return !opens
}

// launchApp opens an app of the snapshot or of the installed ones.
func (s *Server) launchApp(req protocol.LaunchAppRequest) error {
	if o, ok := s.plat.(platform.AppOpener); ok && req.WorkspacePath == "" && len(req.Args) == 0 {
		for _, a := range s.installedApps() {
			if s.appID(a) == req.AppID {
				return o.OpenApp(a)
			}
		}
	}
	return s.catalog.LaunchGUIApp(req)
}

func (c *clientConn) sendAppList(reqID string) {
	out := protocol.AppList{Apps: []protocol.InstalledApp{}}
	seen := map[string]bool{}
	for _, a := range c.srv.installedApps() {
		id := c.srv.appID(a)
		if seen[id] {
			continue
		}
		seen[id] = true
		out.Apps = append(out.Apps, protocol.InstalledApp{ID: id, Name: a.Name})
	}
	sort.Slice(out.Apps, func(i, j int) bool { return strings.ToLower(out.Apps[i].Name) < strings.ToLower(out.Apps[j].Name) })
	env, _ := protocol.NewEnvelope(protocol.MsgAppList, reqID, out)
	_ = c.sendEnvelope(env)
}

func (c *clientConn) switchSpace(req protocol.SwitchSpaceRequest, reqID string) {
	sw, ok := c.srv.plat.(platform.SpaceSwitcher)
	if !ok {
		c.sendError(reqID, "space_failed", "这台电脑不支持切换桌面")
		return
	}
	var err error
	if req.Index > 0 {
		if si, ok := c.srv.plat.(platform.SpaceIndexer); ok {
			err = si.SwitchSpaceTo(req.Index)
		} else {
			err = sw.SwitchSpace(max(-1, min(1, req.Way)))
		}
	} else {
		err = sw.SwitchSpace(max(-1, min(1, req.Way)))
	}
	if err != nil {
		c.sendError(reqID, "space_failed", err.Error())
		return
	}
	// The other desktop has other windows on screen.
	snap, _ := protocol.NewEnvelope(protocol.MsgStateSnapshot, "", c.srv.Snapshot())
	_ = c.sendEnvelope(snap)
}

// closeWindow closes a window and says so when it stays: the app may be asking about unsaved work.
func (c *clientConn) closeWindow(req protocol.CloseWindowRequest, reqID string) {
	cl, ok := c.srv.plat.(platform.WindowCloser)
	if !ok {
		c.sendError(reqID, "close_failed", "这台电脑不支持关闭窗口")
		return
	}
	if err := cl.CloseWindow(req.WindowID); err != nil {
		c.sendError(reqID, "close_failed", "无法关闭该窗口")
		return
	}
	open := func() bool {
		wins, err := c.srv.plat.ListWindows()
		return err != nil || slices.ContainsFunc(wins, func(w protocol.WindowInfo) bool { return w.WindowID == req.WindowID })
	}
	stays := true
	for i := 0; i < 8 && stays; i++ {
		time.Sleep(250 * time.Millisecond)
		stays = open()
	}
	if stays {
		c.sendError(reqID, "close_failed", "窗口尚未关闭，应用可能正在等待保存确认，请打开窗口查看")
	}
	snap, _ := protocol.NewEnvelope(protocol.MsgStateSnapshot, "", c.srv.Snapshot())
	_ = c.sendEnvelope(snap)
}
