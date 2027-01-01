package micstream

import (
	"strings"
	"testing"
)

func TestMatchCable(t *testing.T) {
	p := "CABLE Input (VB-Audio Virtual Cable)"
	r := "CABLE Output (VB-Audio Virtual Cable)"
	p2 := "CABLE Input (2- VB-Audio Virtual Cable)"
	r2 := "CABLE Output (2- VB-Audio Virtual Cable)"
	for _, tc := range []struct {
		name         string
		play, record []string
		index        int
		status       CableStatus
	}{
		{"none", nil, nil, -1, CableAbsent},
		{"physical only", []string{"Speakers (Realtek Audio)"}, []string{"Microphone"}, -1, CableAbsent},
		{"truncated", []string{"Speakers", p[:31]}, []string{r[:31]}, 1, CableReady},
		{"trimmed output", []string{p[:31]}, []string{strings.TrimSpace(r[:31])}, 0, CableReady},
		{"vb-audio point", []string{"CABLE Input (VB-Audio Point)"}, []string{"CABLE Output (VB-Audio Point)"}, 0, CableReady},
		{"case", []string{strings.ToUpper(p)}, []string{strings.ToLower(r)}, 0, CableReady},
		{"numbered", []string{"Speakers", p2[:31]}, []string{r2[:31]}, 1, CableReady},
		{"disabled playback", nil, []string{r}, -1, CableMissingInput},
		{"disabled recording", []string{p}, nil, -1, CableMissingOutput},
		{"other instance", []string{p}, []string{r2}, -1, CableAmbiguous},
		{"duplicate playback", []string{p, p2}, []string{r}, -1, CableAmbiguous},
		{"duplicate recording", []string{p}, []string{r, r}, -1, CableAmbiguous},
		{"swapped", []string{r}, []string{p}, -1, CableAbsent},
		{"untrusted playback", []string{"CABLE Input", p[:30], "Speakers " + p, "CABLE Input (A- VB-Audio Virtual Cable)", p + " other"}, []string{r}, -1, CableMissingInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			index, status := MatchCable(tc.play, tc.record)
			if index != tc.index || status != tc.status {
				t.Fatalf("got %d, %d; want %d, %d", index, status, tc.index, tc.status)
			}
		})
	}
}
