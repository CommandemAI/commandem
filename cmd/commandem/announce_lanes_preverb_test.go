package main

import (
	"runtime"
	"testing"
)

// Separate additive current-API follow-up: exercise actual Cobra resolution
// with the read selector before the verb, then exercise execute's early seam.
func TestAnnounceLanesPreverbCobraAndExecute(t *testing.T) {
	for _, actual := range []bool{false, true} {
		name := "cobra"
		if actual {
			name = "execute"
		}
		t.Run(name, func(t *testing.T) {
			f := chatLanesCLIIsolate(t)
			if actual && runtime.GOOS == "darwin" {
				f = chatLanesLegacyOnly(t, f)
			} else {
				f.seed(t, chatLanesLegacyFixture)
			}
			before := chatLanesTree(t, f.home)
			defer chatLanesTreeUnchanged(t, f.home, before)
			snapshot := chatLanesDecode(t, chatLanesRun(t, actual, "--lanes", "--json", "announce"), "available")
			if len(snapshot.Lanes) != 2 {
				t.Error("preverb selection did not read the private ledger")
			}
		})
	}
}
