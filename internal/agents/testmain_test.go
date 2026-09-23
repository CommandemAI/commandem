package agents

import (
	"os"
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
	if err == nil {
		os.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", tmp)
	}
	code := m.Run()
	if tmp != "" {
		_ = os.RemoveAll(tmp)
	}
	os.Exit(code)
}
