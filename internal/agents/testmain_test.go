package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestMain clears the agent-run env markers before any test runs. The runtime
// SETS these on a spawn (RunTurn sets COMMANDEM_AGENT_RUN; a detached re-exec
// sets COMMANDEM_DETACHED; a plugin spawn sets COMMANDEM_PLUGIN). When `go test`
// itself runs INSIDE an agent/detached run -- a fan-out worktree autopilot, the
// runner, a soak -- an inherited marker changes the production behavior under
// test (the self-gate caps bypassPermissions, the elevated/override wall shifts,
// the plugin gate refuses), so a test that asserts the NON-agent shape fails
// only in that context. This is the "passes in a shell, fails inside an agent
// run" class the 2026-09-06 backlog fan-out surfaced. Clear them once so the
// baseline is a non-agent context; a test that needs one set does so via
// t.Setenv (auto-restored per test).
func TestMain(m *testing.M) {
	os.Unsetenv("COMMANDEM_AGENT_RUN")
	os.Unsetenv("COMMANDEM_DETACHED")
	os.Unsetenv("COMMANDEM_PLUGIN")
	tmp, err := os.MkdirTemp("", "commandem-agents-test-home-*")
	var physical string
	if err == nil {
		// Fake provider calls now acquire maintenance leases via support.Dir.
		// A private default HOME protects tests without their own override;
		// clearing inherited roots preserves per-test HOME isolation.
		physical, err = filepath.EvalSymlinks(tmp)
	}
	if err == nil {
		err = os.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", tmp)
	}
	if err == nil {
		err = os.Setenv("HOME", physical)
	}
	for _, key := range []string{"COMMANDEM_HOME", "POLARIS_HOME", "XDG_DATA_HOME"} {
		if err == nil {
			err = os.Unsetenv(key)
		}
	}
	if err != nil {
		if tmp != "" {
			_ = os.RemoveAll(tmp)
		}
		fmt.Fprintln(os.Stderr, "agents tests: private support isolation unavailable")
		os.Exit(1)
	}
	code := m.Run()
	if tmp != "" {
		_ = os.RemoveAll(tmp)
	}
	os.Exit(code)
}
