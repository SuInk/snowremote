package micstream

import "strings"

// CableStatus describes the standard VB-CABLE pair as visible to WinMM.
// The service entry alone can persist across a reboot or disabled endpoints.
type CableStatus uint8

const (
	CableAbsent CableStatus = iota
	CableMissingInput
	CableMissingOutput
	CableAmbiguous
	CableReady
)

// MatchCable returns a playback index only for one unambiguous, matched pair.
// The recording endpoint is named Output and the playback endpoint Input.
func MatchCable(playback, recording []string) (int, CableStatus) {
	out, a, dupOut := cableEndpoint(playback, "cable input (")
	in, b, dupIn := cableEndpoint(recording, "cable output (")
	switch {
	case dupOut || dupIn:
		return -1, CableAmbiguous
	case out < 0 && in < 0:
		return -1, CableAbsent
	case out < 0:
		return -1, CableMissingInput
	case in < 0:
		return -1, CableMissingOutput
	case a != b:
		return -1, CableAmbiguous
	default:
		return out, CableReady
	}
}

func cableEndpoint(names []string, prefix string) (index int, instance string, duplicate bool) {
	index = -1
	for i, name := range names {
		// WinMM exposes at most 31 UTF-16 units and some Windows locales/tools trim
		// a trailing space left by truncation (e.g. "CABLE Output (VB-Audio Virtual ").
		name = strings.TrimSpace(strings.ToLower(name))
		rest, ok := strings.CutPrefix(name, prefix)
		if !ok {
			continue
		}
		number := ""
		if digits, _, ok := strings.Cut(rest, "- "); ok {
			if len(digits) == 0 || len(digits) > 3 || digits[0] == '0' || strings.Trim(digits, "0123456789") != "" {
				continue
			}
			number = digits + "- "
		}
		matched := false
		for _, suffix := range []string{"vb-audio virtual cable)", "vb-audio point)"} {
			want := prefix + number + suffix
			trunc := want
			if len(trunc) > 31 {
				trunc = strings.TrimSpace(trunc[:31])
			}
			if name == want || name == trunc {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if index >= 0 {
			return -1, "", true
		}
		index, instance = i, number
	}
	return index, instance, false
}
