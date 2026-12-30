package platform

import (
	"strings"
	"testing"

	"anyremote/internal/protocol"
)

func TestLANState(t *testing.T) {
	const app = `C:\Users\me\AppData\Local\Programs\SnowRemote\SnowRemote.exe`
	expand := func(s string) string { return strings.ReplaceAll(s, "%USERPROFILE%", `C:\Users\me`) }
	rule := func(action, rest string) string { return "v2.33|Action=" + action + "|Active=TRUE|Dir=In|" + rest }
	const own = `Protocol=6|App=` + app + `|Name=SnowRemote|`
	for _, c := range []struct {
		name  string
		on    int
		rules []string
		want  LANState
	}{
		{"no rules", fwPublic, nil, LANClosed},
		{"ours", fwPrivate | fwPublic, []string{rule("Allow", `App=`+app+`|RA4=LocalSubnet|RA6=LocalSubnet|Name=SnowRemote|`)}, LANOpen},
		{"another case, a variable", fwPublic, []string{rule("Allow", `Protocol=6|App=%UserProfile%\x.exe|Name=x|`), rule("Allow", strings.ReplaceAll(own, `C:\Users\me`, `%USERPROFILE%`))}, LANOpen},
		{"only at home, on a public network too", fwPrivate | fwPublic, []string{rule("Allow", "Profile=Private|"+own)}, LANClosed},
		{"only at home, and there", fwPrivate, []string{rule("Allow", "Profile=Private|"+own)}, LANOpen},
		{"Windows' question answered with no", fwPublic, []string{rule("Allow", own), rule("Block", "Profile=Public|"+own)}, LANBlocked},
		{"blocked on another network", fwPrivate, []string{rule("Allow", own), rule("Block", "Profile=Public|"+own)}, LANOpen},
		{"UDP", fwPublic, []string{rule("Allow", `Protocol=17|App=`+app+`|`)}, LANClosed},
		{"another port", fwPublic, []string{rule("Allow", "LPort=80|"+own)}, LANClosed},
		{"the port for anyone", fwPublic, []string{rule("Allow", "Protocol=6|LPort=24946|Name=x|")}, LANOpen},
		{"a range", fwPublic, []string{rule("Allow", "Protocol=6|LPort2_10=24000-25000|Name=x|")}, LANOpen},
		{"old port only", fwPublic, []string{rule("Allow", "Protocol=6|LPort=7890|Name=x|")}, LANClosed},
		{"another app", fwPublic, []string{rule("Allow", `Protocol=6|App=C:\other.exe|`)}, LANClosed},
		{"one address", fwPublic, []string{rule("Allow", own+"RA4=192.168.1.9|")}, LANClosed},
		{"one network card", fwPublic, []string{rule("Allow", own+"IFType=Wireless|")}, LANClosed},
		{"turned off", fwPublic, []string{strings.Replace(rule("Allow", own), "TRUE", "FALSE", 1)}, LANClosed},
		{"outgoing", fwPublic, []string{strings.Replace(rule("Block", own), "Dir=In", "Dir=Out", 1)}, LANClosed},
		{"everything on every port", fwPublic, []string{rule("Allow", "Name=x|")}, LANClosed},
		{"firewall off", 0, nil, LANOpen},
	} {
		var rules []fwRule
		for _, s := range c.rules {
			if r, ok := parseFirewallRule(s, app, protocol.DefaultPort, expand); ok {
				rules = append(rules, r)
			}
		}
		if got := lanState(rules, c.on); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
