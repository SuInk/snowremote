package host

import (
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

func (c *clientConn) sendAppList(reqID string) {
	out := protocol.AppList{Apps: []protocol.InstalledApp{}}
	seen := map[string]bool{}
	for _, a := range c.srv.installedApps() {
		id := c.srv.catalog.AppID(a.BundleID)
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
	if err := sw.SwitchSpace(max(-1, min(1, req.Way))); err != nil {
		c.sendError(reqID, "space_failed", err.Error())
		return
	}
	// The other desktop has other windows on screen.
	snap, _ := protocol.NewEnvelope(protocol.MsgStateSnapshot, "", c.srv.Snapshot())
	_ = c.sendEnvelope(snap)
}
