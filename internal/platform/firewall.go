package platform

import (
	"strconv"
	"strings"
)

// LANState is whether this computer's own firewall lets the devices on its local network reach
// SnowRemote.
type LANState int

const (
	LANOpen    LANState = iota // it does, or there is nothing here that SnowRemote could change
	LANClosed                  // no rule lets them in
	LANBlocked                 // a rule keeps them out: Windows' own question was answered with no
)

// Windows Firewall keeps its rules in the registry, where anyone may read them, each as text:
//
//	v2.33|Action=Allow|Active=TRUE|Dir=In|Protocol=6|Profile=Private|LPort=24946|App=C:\…\SnowRemote.exe|Name=…|

// The networks a rule is for, as INetFwPolicy2 has them. A rule that names none is for all.
const (
	fwDomain  = 1
	fwPrivate = 2
	fwPublic  = 4
)

type fwRule struct {
	allow    bool
	profiles int
}

// parseFirewallRule reads a rule that decides whether the local network reaches app on a TCP port. ok is
// false for all others, and for those that only let a few addresses or network cards in.
func parseFirewallRule(text, app string, port int, expand func(string) string) (r fwRule, ok bool) {
	in, active, forApp, narrow, ported, portHit := false, false, false, false, false, false
	remote, remoteHit := false, false
	for _, f := range strings.Split(text, "|") {
		k, v, _ := strings.Cut(f, "=")
		switch {
		case k == "Action":
			r.allow = strings.EqualFold(v, "Allow")
		case k == "Active":
			active = strings.EqualFold(v, "TRUE")
		case k == "Dir":
			in = strings.EqualFold(v, "In")
		case k == "Protocol":
			if v != "6" {
				return r, false
			}
		case k == "Profile":
			r.profiles |= map[string]int{"domain": fwDomain, "private": fwPrivate, "public": fwPublic}[strings.ToLower(v)]
		case k == "App":
			if !strings.EqualFold(expand(v), app) {
				return r, false
			}
			forApp = true
		case strings.HasPrefix(k, "LPort"): // LPort, or LPort2_10 for a range
			ported = true
			portHit = portHit || portIn(v, port)
		case strings.HasPrefix(k, "RA4"):
			remote = true
			remoteHit = remoteHit || strings.EqualFold(v, "LocalSubnet")
		case strings.HasPrefix(k, "RA6"), k == "Name", k == "Desc", k == "EmbedCtxt", k == "Edge", k == "Defer", strings.HasPrefix(k, "v2."), k == "":
		default:
			narrow = true // a service, a network card, a user, …
		}
	}
	if !in || !active || narrow || ported && !portHit || remote && !remoteHit || !forApp && !ported {
		return r, false
	}
	if r.profiles == 0 {
		r.profiles = fwDomain | fwPrivate | fwPublic
	}
	return r, true
}

func portIn(v string, port int) bool {
	from, to, ranged := strings.Cut(v, "-")
	lo, err := strconv.Atoi(from)
	if err != nil {
		return false
	}
	hi := lo
	if ranged {
		if hi, err = strconv.Atoi(to); err != nil {
			return false
		}
	}
	return lo <= port && port <= hi
}

// lanState is what the rules make of the networks (profiles) the computer is on. One that blocks wins
// over any that allow, as in Windows.
func lanState(rules []fwRule, on int) LANState {
	let := 0
	for _, r := range rules {
		if !r.allow && r.profiles&on != 0 {
			return LANBlocked
		}
		if r.allow {
			let |= r.profiles
		}
	}
	if on&^let != 0 {
		return LANClosed
	}
	return LANOpen
}
