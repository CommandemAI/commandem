package main

import (
	"os"
	"strings"
	"testing"
)

// TestMain scrubs every GIT_* variable from the test process env before any
// test runs. The pre-commit framework exports GIT_INDEX_FILE
// (`.git/next-index-N.lock`) while hooks run, and tests here both build git
// fixture repos AND call production code that shells `git` in-process -- an
// inherited GIT_INDEX_FILE makes all of it operate against the REAL repo's
// staging index: empty fixture trees, phantom deletions, "invalid object"
// commits, and lock collisions inside the real .git. That was the entire
// class of "fails only under pre-commit" flakes. Scrubbing once here keeps
// every fixture and every in-process git child hermetic.
func TestMain(m *testing.M) {
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_") {
			if i := strings.IndexByte(kv, '='); i > 0 {
				os.Unsetenv(kv[:i])
			}
		}
	}
	// Hermetic HOME for the whole package -- the same leak class as GIT_*,
	// caught the same way (by it happening): tests here call production code
	// in-process (execVerb), and any verb that touches the registry or state
	// resolves the REAL support dir unless HOME is redirected. new_test's
	// fixtures (testproj/goproj/existing) were silently registering into the
	// user's live registry on every `go test` run -- and every pre-commit --
	// until they surfaced in the actual app's sidebar. Tests that need a
	// specific HOME still t.Setenv over this. The COMMANDEM_HOME/POLARIS_HOME
	// overrides are cleared too (they outrank HOME in support.Dir).
	os.Unsetenv("COMMANDEM_HOME")
	os.Unsetenv("POLARIS_HOME")
	// Agent-run markers: the runtime SETS these on a spawn (RunTurn,
	// startDetachedRun, a plugin spawn). When `go test` runs INSIDE an
	// agent/detached run -- a fan-out worktree autopilot, the runner, a soak --
	// an inherited marker changes production behavior under test: maybeDetach
	// short-circuits, the plugin fleet-gate refuses, agentSelfGate caps
	// bypassPermissions. That is the "passes in a shell, fails inside an agent
	// run" class the 2026-09-06 backlog fan-out surfaced (three tests). Clear
	// them once so the baseline is a NON-agent context; a test that needs one
	// set does so explicitly via t.Setenv (auto-restored per test).
	os.Unsetenv("COMMANDEM_AGENT_RUN")
	os.Unsetenv("COMMANDEM_DETACHED")
	os.Unsetenv("COMMANDEM_PLUGIN")
	tmp, err := os.MkdirTemp("", "commandem-cmd-test-home-*")
	if err == nil {
		os.Setenv("HOME", tmp)
	}
	code := m.Run()
	if tmp != "" {
		os.RemoveAll(tmp) // os.Exit skips defers; clean up explicitly
	}
	os.Exit(code)
}
