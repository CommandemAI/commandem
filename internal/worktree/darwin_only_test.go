package worktree

import (
	"runtime"
	"testing"
)

// skipUnlessDarwin marks a test that depends on a macOS-only facility (the
// seatbelt sandbox-exec confinement, persistent terminal holders, the Keychain,
// Swift and the Tart VM). The Linux test host (Mission m-b804d195) runs every
// other test; a skip here always states the facility it needs, so a Linux pass
// never reads as proof of the macOS behavior.
func skipUnlessDarwin(t *testing.T, needs string) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("needs macOS: " + needs)
	}
}
