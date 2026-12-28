package platform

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
