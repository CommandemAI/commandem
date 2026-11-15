package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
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
	// A test binary is never the `local-turn` engine. agents.localAgent execs
	// os.Executable() with `local-turn <prompt>`; inside a test that is THIS
	// binary, which would run the whole suite again, and any test that reaches
	// that spawn would chain test binaries without end (a 7-process orphan chain
	// was found 2026-11-12). Refuse the argv before any initialization.
	if len(os.Args) > 1 && os.Args[1] == "local-turn" {
		fmt.Fprintln(os.Stderr, "test binary refuses to act as the local-turn engine")
		os.Exit(3)
	}
	// Recovery workers re-exec this binary in CLI boundary tests. Preserve the
	// same earliest receiver boundary as main, before any HOME/PATH mutation,
	// support inspection or test fixture initialization.
	if handled, code := tryPrivacyRecoveryReceiver(os.Args[1:]); handled {
		os.Exit(code)
	}
	// internal/stashguard's generated `git`-wrapper directory, if this test
	// binary's OWN process happens to be running inside a commandem-spawned
	// agent (claudebin/codexbin/geminibin.CleanEnvAt all call
	// stashguard.PrependPATH on an agent child's env -- see that package's
	// doc comment, "confines an agent process commandem spawns"), legitimately
	// precedes the real `git` on this process's inherited PATH: a `go test`
	// launched from such an agent's own shell inherits that PATH like
	// anything else the agent runs. That is correct behavior for the agent,
	// but it is NOT a passthrough no-op for the tests in this package that
	// shell a real `git` in-process (internal/workbench's git() helper, and
	// any fixture built on top of it): the shim resolves every non-stash
	// subcommand by first running `git config --get alias.<cmd>` through the
	// REAL binary (internal/stashguard.go's scriptTemplate, "paid on every
	// non-stash subcommand that reaches here") before exec-ing the real git
	// for the call itself -- a SECOND real git process per logical call,
	// silently doubling any git-process-count assertion depending on which
	// shell happened to launch `go test` (convicted 2026-10-14 via
	// GIT_TRACE2_EVENT: TestWorkbenchLookup* counted 8/20/8/4 instead of the
	// expected 4/10/4/2 only when run from inside an agent session, and `ps`
	// ancestry showed `claude -p` spawned by `commandem chat` as this
	// process's own parent chain).
	//
	// Scrubbed HERE -- once, for the whole package, same as COMMANDEM_HOME/
	// POLARIS_HOME and the agent-run markers below, and for the identical
	// reason: a test's hermeticity must not depend on whether the shell that
	// launched `go test` was itself agent-spawned. MUST run before the HOME
	// override two blocks down: the lookup follows the exact same
	// COMMANDEM_HOME/POLARIS_HOME/HOME resolution chain stashguard.Dir() used
	// to generate the directory that is actually sitting on PATH right now,
	// so computing it after swapping HOME would resolve a different
	// (nonexistent) directory and strip nothing.
	//
	// Uses support.InspectionPath (the non-migrating resolver), NOT
	// support.Path: this call's only job is to compute a path string for a
	// PATH comparison, so it must never have the production side effect of
	// support.Path's migrate=true branch. Before this fix it used
	// support.Path, and because TestMain runs before every test AND before
	// every re-exec'd child process (a test that spawns
	// exec.Command(os.Args[0], ...) runs this same TestMain again in the
	// child, inheriting whatever HOME the parent had just set via
	// t.Setenv), this incidental lookup silently migrated a legacy
	// ~/Library/Application Support/polaris directory the PARENT test had
	// just seeded under its OWN isolated HOME -- before that test's actual
	// assertions ran. Reproduced: TestCollaborationRecoveryInboxMainPreservesStartupState's
	// "legacy" subtest failed deterministically (its seeded polaris/
	// incognito/abandoned-fixture tree came back renamed to commandem/...,
	// even though the subtest's own dispatch path never resolves through
	// the migrating Dir()). `go tool trace`-style conviction: instrumenting
	// migrateLegacyDir to print its caller showed the stack rooted at this
	// exact line via TestMain -> support.Path -> Dir -> resolveDir, never at
	// the recovery-inbox dispatch code. Switching to InspectionPath removes
	// the side effect entirely; the PATH-scrub behavior is unchanged
	// (InspectionPath resolves the identical directory in every case this
	// repo's CI and dev machines are in -- it only differs from Path when a
	// legacy-but-not-yet-migrated directory exists, which never applies to
	// this hermetic test HOME).
	if shimDir := support.InspectionPath("stashguard", "bin"); shimDir != "" {
		var kept []string
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			if dir != shimDir {
				kept = append(kept, dir)
			}
		}
		os.Setenv("PATH", strings.Join(kept, string(os.PathListSeparator)))
	}

	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_") {
			if i := strings.IndexByte(kv, '='); i > 0 {
				os.Unsetenv(kv[:i])
			}
		}
	}
	// A waited gh invocation can leave a detached telemetry sender writing
	// into a fixture HOME after cleanup. Disable that writer and inherited
	// owner-auth overrides, as the e2e base environment does. Tests using an owned
	// fake may still explicitly set synthetic credentials after TestMain.
	os.Setenv("GH_TELEMETRY", "0")
	for _, key := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_CONFIG_DIR"} {
		os.Unsetenv(key)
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
	// Pin the REAL Go caches before HOME moves. A test that runs `go build`
	// (activity_news_test) otherwise populates a fresh module cache under its
	// temp HOME: a network download per run, and read-only module files that
	// make t.TempDir cleanup fail with "permission denied".
	// Computed, never `go env`: TestMain also runs in re-exec'd children
	// under a fixture HOME, and spawning the go tool there writes Go's own
	// state into that HOME (caught by TestApprovalsExplainMainStartupIsReadOnly).
	if os.Getenv("GOMODCACHE") == "" {
		gopath := os.Getenv("GOPATH")
		if gopath == "" {
			if h, err := os.UserHomeDir(); err == nil {
				gopath = filepath.Join(h, "go")
			}
		}
		if gopath != "" {
			os.Setenv("GOMODCACHE", filepath.Join(filepath.SplitList(gopath)[0], "pkg", "mod"))
		}
	}
	if os.Getenv("GOCACHE") == "" {
		if d, err := os.UserCacheDir(); err == nil {
			os.Setenv("GOCACHE", filepath.Join(d, "go-build"))
		}
	}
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
