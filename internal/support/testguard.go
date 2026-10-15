package support

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// startupHome is $HOME as the process saw it at package init, before any
// test's t.Setenv("HOME", ...) could replace it. For a `go test` binary that
// is the real user's home (inherited from the shell that ran `go test`). It
// is a var, not a const, so TestGuardRefusesUnisolatedTestWrite can swap it
// to simulate "the real home" with a temp dir while still exercising the
// real guard logic -- never the owner's actual settings.
var startupHome = os.Getenv("HOME")

// startupLocalAppData is %LOCALAPPDATA% as the process saw it at package
// init, mirroring startupHome -- the Windows counterpart startupSupportDir
// needs to reconstruct the REAL (unisolated) support dir there, the same
// way startupHome lets it do so on darwin/Linux.
var startupLocalAppData = os.Getenv("LOCALAPPDATA")

// startupSupportDir is what Dir() would resolve to under startupHome's
// darwin/XDG rule, recomputed on every call (not cached) so a test that
// swaps startupHome sees it reflected immediately.
//
// Deliberately IGNORES COMMANDEM_HOME/POLARIS_HOME entirely, even though
// Dir() itself checks them first -- those are exactly the variables a
// properly isolated test (or a test that spawns a CHILD process with them
// pre-set via cmd.Env, e.g. TestAccountSaltFirstUseIsCrossProcessCreateOnce)
// uses to redirect its own writes. A child process's own "startup" already
// has the override baked in from birth, so treating a live COMMANDEM_HOME as
// part of the REFERENCE point would compare an isolated write's path against
// itself and always "match". startupHome has no such problem: a legitimately
// isolated test's tempdir is never a prefix match for the real
// ~/Library/Application Support/commandem, with or without an override in
// play, so anchoring on HOME alone is the one comparison that is safe in
// both the plain-test and the spawns-a-child-with-COMMANDEM_HOME-set shapes.
// "" if no home could be resolved at startup.
func startupSupportDir() string {
	if startupHome == "" {
		return ""
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(startupHome, "Library", "Application Support", dirName)
	}
	if runtime.GOOS == "windows" {
		// Previously MISSING entirely (found via a native Windows ARM64
		// `go test` run, 2026-10-15): this fell through to the Linux/XDG
		// branch below, computing a dir that never matched what
		// resolveDir's own windows branch (windowsStateDir) actually
		// produces -- so GuardTestWrite could never correctly recognize a
		// write under the REAL Windows support dir, and the write-safety
		// net (see guardTestSettingsWrite's doc comment for the incident
		// it exists to prevent) was silently inert on Windows.
		return windowsStateDir(startupHome, startupLocalAppData)
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, dirName)
	}
	return filepath.Join(startupHome, ".local", "share", dirName)
}

// testHomeOverride returns the live HOME environment variable when a test
// has deliberately isolated it away from this process's startup value (the
// t.Setenv("HOME", t.TempDir()) idiom this whole suite uses) AND the
// current platform is Windows -- "" otherwise (including on darwin/Linux,
// where os.UserHomeDir() already honors $HOME directly, so resolveDir
// needs no help there).
//
// Why Windows needs this and no other platform does: os.UserHomeDir()
// reads USERPROFILE on Windows, never HOME (confirmed via a native
// Windows ARM64 run, 2026-10-15) -- so a test's t.Setenv("HOME", ...) was
// normally COMPLETELY INVISIBLE to resolveDir's `home` variable there, and
// Dir()/LogDir() kept resolving through the real %LOCALAPPDATA% on every
// Windows test run regardless of isolation -- the Windows instance of the
// exact hazard CLAUDE.md's "Settings reverting = test leak" memory already
// names for darwin/Linux, previously invisible because nobody had run
// native Windows tests before. Gated on testing.Testing() (a real
// deployment never calls this) and on HOME having actually diverged from
// startupHome (mirrors inheritedStaleOverride's own divergence check
// above): a Windows test binary that never isolates HOME at all must
// still resolve through the real, unisolated directory, same as
// production.
func testHomeOverride() string {
	if runtime.GOOS != "windows" || !testing.Testing() {
		return ""
	}
	h := strings.TrimSpace(os.Getenv("HOME"))
	if h == "" || h == startupHome {
		return ""
	}
	return h
}

// startupCommandemHome / startupPolarisHome capture COMMANDEM_HOME and
// POLARIS_HOME exactly as homeOverride would have read them at package init,
// mirroring startupHome above. Vars (not consts) so a test can swap one to
// simulate "the override this process inherited at startup" the same way
// TestGuardRefusesUnisolatedTestWrite swaps startupHome to simulate the real
// home.
var startupCommandemHome = strings.TrimSpace(os.Getenv("COMMANDEM_HOME"))
var startupPolarisHome = strings.TrimSpace(os.Getenv("POLARIS_HOME"))

// inheritedStaleOverride reports whether the environment variable named key,
// currently holding value, is a value this process INHERITED at startup
// (unchanged since package init) rather than one a test deliberately set for
// itself -- and that the test has since isolated HOME away from its own
// startup value without also giving itself a fresh override.
//
// Why this exists (2026-10-13): a Codex test runner exported a global
// COMMANDEM_HOME, and tests that isolated only HOME
// (t.Setenv("HOME", t.TempDir())) still resolved support.Dir() through that
// INHERITED COMMANDEM_HOME, because homeOverride() checks COMMANDEM_HOME/
// POLARIS_HOME before HOME. Every such test then shared the ONE inherited
// directory instead of its own isolated HOME-derived one, leaking fixtures
// (comments, policy, ...) between tests that each believed they were
// isolated. GuardTestWrite doesn't catch this: it only refuses a write under
// the REAL support dir resolved from startupHome, and an inherited override
// from an arbitrary CI/shared shell is rarely that literal path -- it is an
// unrelated shared directory, so the leak is invisible to that guard.
//
// The distinguishing signal: a deliberately-isolated test either sets its
// OWN COMMANDEM_HOME (so the live value no longer matches what this process
// saw at init) or never isolates HOME at all. An inherited, stale override is
// identifiable because (a) its current value is UNCHANGED from what this
// process captured at startup, and (b) HOME has since diverged from
// startupHome -- i.e. the test isolated HOME but left the inherited override
// live. Neutralizing it (rather than honoring it) makes resolution fall
// through to the isolated HOME, which is the fix at the source: every
// consumer of Dir()/Path()/LogDir() -- reads and writes alike -- lands under
// the test's own isolated directory instead of the shared inherited one.
//
// Gated on testing.Testing(), so a real deployment's COMMANDEM_HOME (set
// once at process start and never touched again) is honored exactly as
// before: HOME never diverges from startupHome outside a test binary that
// calls t.Setenv.
func inheritedStaleOverride(key, value string) bool {
	if !testing.Testing() {
		return false
	}
	var startupValue string
	switch key {
	case "COMMANDEM_HOME":
		startupValue = startupCommandemHome
	case "POLARIS_HOME":
		startupValue = startupPolarisHome
	default:
		return false
	}
	if startupValue == "" || value != startupValue {
		return false
	}
	// Compared the same way startupHome itself was captured (no trimming),
	// so this never drifts from what package init actually recorded.
	return os.Getenv("HOME") != startupHome
}

// ErrTestWritesRealSettings is returned when a test binary tries to write the
// settings file of the home it was launched from, i.e. the owner's real
// settings.toml. Kept as a distinct, named error (rather than folding into
// ErrTestWritesRealSupportDir) because SavePreferences's callers/tests
// already match on it.
var ErrTestWritesRealSettings = errors.New("refusing to write the real settings.toml from a test binary: isolate the test with t.Setenv(\"COMMANDEM_HOME\", t.TempDir()) or t.Setenv(\"HOME\", t.TempDir())")

// ErrTestWritesRealSupportDir is GuardTestWrite's general-purpose refusal.
var ErrTestWritesRealSupportDir = errors.New("refusing a test write under the real commandem support dir: isolate the test with t.Setenv(\"COMMANDEM_HOME\", t.TempDir())")

// guardTestSettingsWrite refuses a settings write from a test binary that has
// isolated neither COMMANDEM_HOME nor HOME.
//
// Why it exists (2026-10-13): TestSavePreferences_ValidModes called
// SavePreferences(Preferences{DefaultMode: mode}) with no isolation, so every
// `go test ./...` (including the pre-push hook, which parallel agents run all
// day) rewrote the owner's REAL settings.toml with a near-zero struct. The
// comment-preserving writer then deleted every key whose new value was zero:
// [roles] (super_floor=off, demotion_mode=never), a2a_enabled, and the rest.
// The owner's "stop demoting Opus" setting silently reverted to the built-in
// defaults several times a day. A watcher on the file convicted it (the write
// landed 2s after support.test started), and a fake-HOME run plus a per-test
// bisect named the test. Fixing that one test does not stop the next one, so
// the write path itself refuses: a test that forgets to isolate now fails
// loudly instead of clobbering real state.
//
// The production binary is unaffected: testing.Testing() is false outside a
// test binary.
func guardTestSettingsWrite() error {
	if GuardTestWrite(SettingsPath()) != nil {
		return ErrTestWritesRealSettings
	}
	return nil
}

// GuardTestWrite is the general form (Mission 770): it refuses ANY write
// whose target lies under the REAL support dir -- the one this process
// would have resolved at startup, before any test touched the environment --
// when running inside a test binary. Every settings.toml write already went
// through guardTestSettingsWrite; that fix stopped the one convicted test but
// not the next one, so the same fake-HOME sweep that re-verified it also
// found half a dozen OTHER tests quietly writing caches and scaffolds into
// the real support dir (transcript parse cache, gemini_quota_observation,
// directives.md, the codex session-graph feature cache, the interaction-
// event pseudonymization salt, the agents-run lock). Each of those got its
// own isolation fix; this is the backstop so the NEXT one fails loudly
// instead of landing silently.
//
// internal/store.WriteAtomic / AppendLine (the two primitives almost every
// support-dir writer in the tree goes through) call this before touching
// disk, so wiring it in there -- rather than at every individual call site --
// covers the diskcache sidecars, sessiongraph caches, gemini quota
// observation, the interaction-events journal, and directives.md's scaffold
// in one place. The interaction-event salt file and SavePreferences's own
// inline writer (both predate / avoid the store-package dependency) call it
// directly.
//
// Deliberately NOT applied to the agents.lock.lck / settings.toml.lck lock
// SENTINEL files: those are flock-only bookkeeping (opened, never written
// meaningful content, never removed) that the project's own test harnesses
// already special-case as harmless plumbing -- see
// cmd/commandem/worker_pool_preferences_test.go's and
// internal/support/worker_pool_preferences_test.go's explicit ".lck" skip in
// their unchanged-tree assertions. Guarding lock ACQUISITION itself would
// also block legitimate same-process concurrency tests that have no reason
// to isolate HOME. The data files those locks protect (agents.lock,
// settings.toml, ...) are still fully guarded.
//
// Returns nil (never blocks) outside a test binary (testing.Testing() is
// false) or when path does not fall under the REAL support dir resolved at
// startup -- a test writing its OWN t.TempDir() project fixture is unaffected
// no matter what HOME currently is.
func GuardTestWrite(path string) error {
	if !testing.Testing() {
		return nil
	}
	dir := startupSupportDir()
	if dir == "" || path == "" {
		return nil
	}
	clean := filepath.Clean(path)
	if clean != dir && !strings.HasPrefix(clean, dir+string(filepath.Separator)) {
		return nil
	}
	return ErrTestWritesRealSupportDir
}
