//go:build commandem_testsupport

package main

import (
	"os"

	"github.com/CommandemAI/commandem/internal/support"
)

// admiralLaneControlRootOverride exists only in the test binary the e2e
// harness builds with -tags commandem_testsupport. It lets a test point the
// lane-control ledger at a private support root (COMMANDEM_SUPPORT_DIR, then
// COMMANDEM_HOME, then HOME, the order support.Dir uses) so no test reads the
// owner's real ledger. A production build compiles the stub instead and never
// reads the environment here.
func admiralLaneControlRootOverride() (string, bool) {
	for _, k := range []string{"COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "COMMANDEM_HOME", "POLARIS_HOME", "HOME"} {
		if os.Getenv(k) != "" {
			if dir := support.Dir(); dir != "" {
				return dir, true
			}
			return "", false
		}
	}
	return "", false
}
