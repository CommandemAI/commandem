package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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
	// The in-turn web fixture runs the real hook path from Claude's settings.
	// The proxy uses os.Executable, which is this test binary under go test.
	if len(os.Args) > 1 && os.Args[1] == "__chat-permission-hook" {
		os.Exit(cmdChatPermissionHook(os.Args[2:]))
	}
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
	// override two blocks down: the candidate paths must use the inherited
	// support overrides and HOME that stashguard.Dir() saw when the shim was
	// generated. Computing them after swapping HOME would name a different
	// directory and leave the inherited shim on PATH.
	//
	// Even InspectionPath can inspect the inherited support directory before
	// HOME is private. Compare only possible inherited shim path strings;
	// never resolve, inspect or migrate state merely to scrub the test PATH.
	os.Setenv("PATH", scrubInheritedTestStashguardPATH(os.Getenv("PATH"), runtime.GOOS, os.Getenv))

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
	os.Unsetenv("COMMANDEM_SUPPORT_DIR")
	os.Unsetenv("POLARIS_SUPPORT_DIR")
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
	// A chat lane marks its agent's processes (B1, d6ba9bac0); a lane running
	// this suite would otherwise see every in-process chat, ask and autopilot
	// refused (2026-12-08: 20 failures from a lane's own go test run).
	os.Unsetenv(chatLaneMarkerEnv)
	inheritedChatLane = false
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
	if err != nil {
		fmt.Fprintln(os.Stderr, "test setup refuses to run without a private HOME:", err)
		os.Exit(1)
	}
	os.Setenv("HOME", tmp)
	// The fleet health check temp_leftovers scans the host temp folder, the
	// Chrome clone folder and the Go build cache, so a dirty host would add
	// a failing fleet item to every health and observe fixture (found
	// 2026-11-30 in batch V: 37k host entries failed six tests). Point the
	// scan at an empty private root. TMPDIR itself must NOT move: unix
	// socket paths under it would exceed the 104-byte limit.
	os.Setenv("COMMANDEM_TEMPCLEAN_ROOT", filepath.Join(tmp, "tempclean-scan"))
	code := m.Run()
	if tmp != "" {
		os.RemoveAll(tmp) // os.Exit skips defers; clean up explicitly
	}
	os.Exit(code)
}

// This is a pure test-startup PATH comparison, not a state resolver or an
// exception to the support guard. Include both Darwin spellings without
// probing which directory exists, and preserve unrelated PATH entries.
func scrubInheritedTestStashguardPATH(path, goos string, getenv func(string) string) string {
	candidates := map[string]bool{}
	home := getenv("HOME")
	expansionHome := home
	if goos == "windows" {
		expansionHome = getenv("USERPROFILE")
	}
	add := func(root string) {
		if root != "" {
			candidates[filepath.Join(root, "stashguard", "bin")] = true
		}
	}
	for _, key := range []string{"COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"} {
		root := strings.TrimSpace(getenv(key))
		if strings.HasSuffix(key, "_SUPPORT_DIR") && expansionHome != "" {
			if root == "~" {
				root = expansionHome
			} else if strings.HasPrefix(root, "~/") {
				root = filepath.Join(expansionHome, filepath.FromSlash(root[2:]))
			} else if goos == "windows" && strings.HasPrefix(root, `~\`) {
				root = filepath.Join(expansionHome, root[2:])
			}
		}
		add(root)
	}
	switch goos {
	case "darwin":
		if home != "" {
			base := filepath.Join(home, "Library", "Application Support")
			add(filepath.Join(base, "commandem"))
			add(filepath.Join(base, "polaris"))
		}
	case "windows":
		if local := strings.TrimSpace(getenv("LOCALAPPDATA")); local != "" {
			add(filepath.Join(local, "commandem"))
		} else if profile := getenv("USERPROFILE"); profile != "" {
			add(filepath.Join(profile, ".local", "share", "commandem"))
		}
	default:
		if xdg := strings.TrimSpace(getenv("XDG_DATA_HOME")); xdg != "" {
			add(filepath.Join(xdg, "commandem"))
		} else if home != "" {
			add(filepath.Join(home, ".local", "share", "commandem"))
		}
	}
	var kept []string
	for _, entry := range filepath.SplitList(path) {
		if !candidates[filepath.Clean(entry)] {
			kept = append(kept, entry)
		}
	}
	return strings.Join(kept, string(os.PathListSeparator))
}
