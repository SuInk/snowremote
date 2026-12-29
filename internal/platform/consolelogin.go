package platform

import "time"

// Only transport history survives an incomplete WTS snapshot. The SID, app
// registration and disconnected state must all be confirmed again to route.
type adminSession struct {
	sid          string
	rdp          bool
	local        bool
	disconnected bool
}

type rdpOrigin struct {
	sid  string
	seen time.Time
}

type loginTracker struct {
	origins map[uint32]rdpOrigin
}

const sessionSwitchGrace = 10 * time.Second

func (t *loginTracker) route(now time.Time, console uint32, sessions map[uint32]adminSession, users map[string]string, authorized func(string, string) bool) loginRoute {
	if t.origins == nil {
		t.origins = make(map[uint32]rdpOrigin)
	}
	// A disconnect notification can precede both the new console and a
	// readable user token. By the next poll WTS may have cleared the protocol.
	incomplete := false
	for id, old := range t.origins {
		s := sessions[id]
		if id == console || s.local || (s.sid != "" && s.sid != old.sid) ||
			users[old.sid] == "" || now.Sub(old.seen) > sessionSwitchGrace {
			delete(t.origins, id)
		} else if s.sid == "" {
			// Don't select a different user just because one source vanished
			// for a poll. Wait for a complete snapshot or expiry.
			incomplete = true
		}
	}
	var eligible []loginCandidate
	for id, s := range sessions {
		app := users[s.sid]
		if s.sid == "" || app == "" || id == console || s.local {
			continue
		}
		remote := s.rdp || t.origins[id].sid == s.sid
		if remote {
			t.origins[id] = rdpOrigin{s.sid, now}
		}
		if s.disconnected && authorized(s.sid, app) {
			eligible = append(eligible, loginCandidate{id, s.sid, app, remote})
		}
	}
	if incomplete {
		return loginRoute{}
	}
	return chooseLoginRoute(console, eligible)
}

// One authorized RDP session can use an otherwise empty physical console's
// Windows sign-in screen. Never pick between users or mix their input.
type loginRoute struct {
	source, console uint32
	sid, app        string
}

type loginCandidate struct {
	id       uint32
	sid, app string
	rdp      bool
}

func chooseLoginRoute(console uint32, candidates []loginCandidate) loginRoute {
	if console == 0 || console == ^uint32(0) {
		return loginRoute{}
	}
	var route loginRoute
	for _, c := range candidates {
		if !c.rdp || c.sid == "" || c.app == "" || c.id == 0 || c.id == ^uint32(0) || c.id == console {
			continue
		}
		if route.source != 0 {
			return loginRoute{}
		}
		route = loginRoute{c.id, console, c.sid, c.app}
	}
	return route
}

// Coordinates come from the console helper, never the disconnected
// session's RDP monitor or a phone-sized crop.
type loginDisplay struct {
	x, y, w, h int
}

func (d loginDisplay) valid() bool {
	return d.w > 0 && d.h > 0 && d.w <= 16384 && d.h <= 16384 && d.w*d.h <= 32<<20
}
