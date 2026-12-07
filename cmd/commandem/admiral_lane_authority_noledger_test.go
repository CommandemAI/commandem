package main

import (
	"os"
	"strings"
	"testing"
)

// A script without a terminal must get the lane-control refusal whether or not
// this machine has a chat lane ledger. Linux CI has none, and used to answer
// with the ledger error first.
func TestLaneControlRefusalDoesNotDependOnTheLedger(t *testing.T) {
	for _, tc := range []struct {
		name     string
		terminal bool
		wantAuth bool
	}{
		{"script without a terminal", false, true},
		// Control: an owner at a terminal with no ledger still reports the
		// real fault, so the refusal is not a blanket.
		{"terminal with no ledger", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range append(append([]string{}, announceOwnerEnv...), "COMMANDEM_AGENT_RUN", "POLARIS_AGENT_RUN", "COMMANDEM_PLUGIN", "POLARIS_PLUGIN",
				"COMMANDEM_SESSION_ID", "CLAUDE_CODE_SESSION_ID", "COMMANDEM_SQUADRON_MEMBER", "COMMANDEM_SQUADRON_PARENT_SESSION") {
				t.Setenv(k, "")
				os.Unsetenv(k) // LookupEnv sees even an empty value
			}
			_, err := preflightAdmiralLaneControlAt(t.TempDir(), nil, func() bool { return tc.terminal })
			if err == nil {
				t.Fatal("want a refusal")
			}
			if got := strings.Contains(err.Error(), "lane control"); got != tc.wantAuth {
				t.Fatalf("error %q: lane-control refusal = %v, want %v", err, got, tc.wantAuth)
			}
		})
	}
}
