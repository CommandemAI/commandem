package agentpolicy

import (
	"os"
	"strings"
	"testing"
)

// TestMain makes the package's tests hermetic against git's own environment.
// ownCallKind refuses any GIT_* variable in the process (git's environment can
// redirect a call), and git exports some into hooks, so a run started from the
// pre-push hook failed every own-workbench disclosure control while the same
// tests passed under `make test`. Tests that need a GIT_* variable set it
// themselves.
func TestMain(m *testing.M) {
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "GIT_") {
			os.Unsetenv(k)
		}
	}
	os.Exit(m.Run())
}
