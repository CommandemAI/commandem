// Package support is the single source of truth for commandem's
// on-disk locations. Before this, every store (state.json,
// agents.json, agents.lock, check_state.json, history.jsonl, the
// projects/ registry, notion.toml) independently hardcoded
// `filepath.Join(home, "Library", "Application Support", "commandem",
// ...)` with three different UserHomeDir error styles - the
// duplication CLAUDE.md's migration-trigger-status names as the main
// debt.
//
// It also pins the macOS assumption to ONE place: the deferred
// cross-platform work (Linux XDG_*, Windows %AppData%) is a change
// here and nowhere else.
//
// Contract preserved from the old call sites: a UserHomeDir failure
// yields "" (not a relative/garbage path), so existing
// empty-string-means-unavailable handling keeps working.
package support

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// CollapseHome rewrites an absolute path under the user's home dir to its
// "~/..." form, so a STORED path (e.g. a registry working_dir) doesn't bake in
// the literal "/Users/<name>" -- a privacy + portability win for files that may
// be backed up, synced (sync-state/iCloud), or shared. A path not under home,
// or already relative, is returned unchanged. Apply on WRITE.
//
// The "~/..." remainder is always emitted with a forward slash, regardless
// of the host OS's native separator -- found via a native Windows ARM64 run
// (2026-10-15): the old code joined with os.PathSeparator ('\' on Windows),
// so a path collapsed on Windows produced "~\Code\proj", which ExpandHome
// on a DIFFERENT OS (or the pre-fix ExpandHome below, which only recognized
// the host's own native separator) could never expand back -- defeating
// this function's own documented "portability win for files that may be...
// synced" promise. Every stored "~/..." value in this codebase (manifests,
// docs, tests) already uses "/", so this also makes a Windows-collapsed
// value consistent with every other one on disk.
func CollapseHome(p string) string {
	home, err := currentHome()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+string(os.PathSeparator)) {
		rest := strings.TrimPrefix(p[len(home):], string(os.PathSeparator))
		return "~/" + filepath.ToSlash(rest)
	}
	return p
}

// ExpandHome is the inverse: "~" or "~/..." -> an absolute path under the user's
// home. Anything else (already absolute, or a non-tilde relative path) is
// returned unchanged. Apply on READ so in-memory paths are ALWAYS absolute and
// every consumer keeps getting a real filesystem path.
//
// Accepts a "~/..." remainder (forward slash, the stored/portable form
// CollapseHome now always emits) OR "~"+the host's native separator, not
// just the latter. Found via a native Windows ARM64 run (2026-10-15): the
// old code only recognized "~"+os.PathSeparator ("~\" on Windows), so a
// manifest's "~/Code/x" (every stored tilde path in this codebase uses "/",
// including ones written before this fix, or on a different OS) silently
// failed the prefix check and was returned UNCHANGED -- the literal "~"
// then got joined onto repoPath by LoadManifest's caller, producing the
// exact "<repoPath>/~/Code/x" doubled-path bug CollapseHome's own doc
// comment already names as the thing this package exists to prevent.
func ExpandHome(p string) string {
	slashForm := strings.HasPrefix(p, "~/")
	nativeForm := strings.HasPrefix(p, "~"+string(os.PathSeparator))
	if p != "~" && !slashForm && !nativeForm {
		return p
	}
	home, err := currentHome()
	if err != nil || home == "" {
		return p
	}
	if p == "~" {
		return home
	}
	rest := p[1:] // leading separator (either form) retained
	if slashForm {
		rest = filepath.FromSlash(rest)
	}
	return home + rest
}

// currentHome resolves the user's home directory the way CollapseHome/
// ExpandHome need it: os.UserHomeDir(), EXCEPT under a Windows test binary
// that has isolated HOME away from its own startup value (testHomeOverride,
// testguard.go). Needed for the SAME reason resolveDir/LogDir need it:
// os.UserHomeDir() reads USERPROFILE on Windows, never HOME, so without
// this a Windows test's t.Setenv("HOME", t.TempDir()) is invisible here
// too -- found when TestExpandHomeAcceptsStoredSlashForm itself failed on
// a native Windows run despite isolating HOME, resolving through the REAL
// home instead (2026-10-15). Production behavior (testing.Testing() false,
// or HOME never touched) is identical to a bare os.UserHomeDir() call.
func currentHome() (string, error) {
	if h := testHomeOverride(); h != "" {
		return h, nil
	}
	return os.UserHomeDir()
}

// dirName is the application-support base directory name. The product was
// renamed Polaris -> Commandem; see migrateLegacyDir for the one-time move of
// the old "commandem" tree so a user's registry/state/agents/memory carry over.
const dirName = "commandem"

// legacyDirName is the pre-rename base directory name, migrated from once.
const legacyDirName = "polaris"

// migrateAttempts tracks, per resolved destination directory, whether the
// one-time Polaris -> Commandem migration has already been attempted in
// this process. Keyed by newDir rather than a single global sync.Once
// (shipped `c2df16a`-era, replaced here): HOME -- and therefore the
// resolved base/newDir pair -- can legitimately change within one process.
// Every `go test` binary in cmd/commandem runs many test functions that
// each isolate their OWN HOME via t.Setenv, and a single global sync.Once,
// once consumed by whichever directory pair asked FIRST (which can be an
// entirely incidental caller, e.g. a test-harness PATH check that happens
// to run before a test's own HOME override), silently skipped migration
// for every OTHER directory pair for the rest of the process -- even
// though migrateLegacyDir is itself idempotent per call (it bails
// immediately once newDir exists), so the only thing sync.Once bought was
// avoiding a redundant stat on a REPEAT call for the SAME directory. A
// per-key map preserves exactly that optimization while giving a
// DIFFERENT key (a different resolved HOME) its own independent first
// attempt -- matching the real invariant: migrate each concrete directory
// at most once, not "migrate at most once ever, for whichever directory
// happened to ask first." Production is unaffected: a real process
// resolves one HOME for its whole life, so this is still exactly one
// attempt per directory, same as before.
var migrateAttempts sync.Map // newDir (string) -> *sync.Once

// Dir is Commandem's application-support base. Resolution, in order:
//   - COMMANDEM_SUPPORT_DIR (or legacy POLARIS_SUPPORT_DIR): the narrow app/test
//     override, with ~/ expansion, matching the Swift support resolver.
//   - COMMANDEM_HOME (or legacy POLARIS_HOME): use it verbatim -- the explicit
//     override a headless/Docker node sets to a mounted volume (`-e
//     COMMANDEM_HOME=/data -v vol:/data`), so all state lands in one place.
//   - macOS: ~/Library/Application Support/commandem (+ the one-time Polaris->
//     Commandem legacy migration).
//   - Linux/other: XDG -- $XDG_DATA_HOME/commandem, else ~/.local/share/commandem.
//
// "" if no base can be resolved (a home-less environment with no override).
func Dir() string {
	return resolveDir(true)
}

func resolveDir(migrate bool) string {
	if h := homeOverride(); h != "" {
		return guardTestResolvedPath(h)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "darwin" {
		base := filepath.Join(home, "Library", "Application Support")
		newDir := guardTestResolvedPath(filepath.Join(base, dirName))
		if migrate {
			onceAny, _ := migrateAttempts.LoadOrStore(newDir, &sync.Once{})
			onceAny.(*sync.Once).Do(func() { migrateLegacyDir(base, newDir) })
		} else if _, err := os.Stat(newDir); os.IsNotExist(err) {
			legacy := filepath.Join(base, legacyDirName)
			if info, err := os.Stat(legacy); err == nil && info.IsDir() {
				return guardTestResolvedPath(legacy)
			}
		}
		return newDir
	}
	if runtime.GOOS == "windows" {
		if h := testHomeOverride(); h != "" {
			// A test isolated HOME via t.Setenv("HOME", t.TempDir()), the
			// cross-platform idiom this whole suite uses -- but
			// os.UserHomeDir() reads USERPROFILE on Windows, never HOME,
			// so that Setenv is invisible to the `home` variable above.
			// Found via a native Windows ARM64 `go test` run (2026-10-15):
			// every test in this repo that isolates ONLY HOME was a
			// complete no-op on Windows, so Dir() kept resolving through
			// the REAL %LOCALAPPDATA%\commandem on every test run -- the
			// Windows instance of the exact hazard CLAUDE.md's "Settings
			// reverting = test leak" memory already names for darwin/
			// Linux. testHomeOverride (testguard.go) honors the isolated
			// HOME here, using the SAME shape the Linux/XDG fallback below
			// already uses (no Windows-only tempdir convention needed).
			// Production behavior (testing.Testing() false, or HOME never
			// touched) is unaffected: it falls through to the real
			// windowsStateDir call below exactly as before.
			return guardTestResolvedPath(filepath.Join(h, ".local", "share", dirName))
		}
		return guardTestResolvedPath(windowsStateDir(home, os.Getenv("LOCALAPPDATA")))
	}
	// Linux / other: XDG Base Directory.
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return guardTestResolvedPath(filepath.Join(xdg, dirName))
	}
	return guardTestResolvedPath(filepath.Join(home, ".local", "share", dirName))
}

// windowsStateDir resolves commandem's Windows state directory to
// %LOCALAPPDATA%\commandem. Persistent local app state that must not roam
// across machines or be exposed to slow network-profile sync belongs in
// LOCALAPPDATA, not APPDATA (Roaming) and not a borrowed Unix convention --
// notable here because commandem's state includes flock-style lock files
// (internal/store), and file locking over a roaming/network profile share is
// actively unsafe. Before this, resolveDir had no "windows" case at all and
// fell through to the Linux/XDG branch, silently creating a dotfile-style
// `C:\Users\<name>\.local\share\commandem\` tree -- not where a Windows user
// or installer would look.
//
// A pure function of its two inputs (no runtime.GOOS check, no syscall) so it
// is unit-testable on any host without a build tag or an actual Windows
// machine -- resolveDir is the only caller that supplies the live OS values.
// Falls back to the pre-existing Unix-style path under home if LOCALAPPDATA
// is unset, matching the override-first/home-fallback pattern COMMANDEM_HOME
// already uses.
func windowsStateDir(home, localAppData string) string {
	if v := strings.TrimSpace(localAppData); v != "" {
		return filepath.Join(v, dirName)
	}
	return filepath.Join(home, ".local", "share", dirName)
}

// homeOverride reads narrow SUPPORT_DIR overrides before HOME overrides, like
// Swift's CommandemSupportDir. Read directly here because Dir can precede main's
// environment aliasing. Only the narrow override expands ~/; HOME stays verbatim.
//
// Under testing.Testing(), a value that is merely INHERITED from the
// environment that launched the test binary (unchanged since package init)
// is neutralized once a test has isolated HOME away from its own startup
// value -- see testguard.go's inheritedStaleOverride for why. Production
// behavior (testing.Testing() false) is unaffected.
func homeOverride() string {
	for _, k := range []string{"COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			if inheritedStaleOverride(k, v) {
				continue
			}
			return filepath.Clean(ExpandHome(v))
		}
	}
	for _, k := range []string{"COMMANDEM_HOME", "POLARIS_HOME"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			if inheritedStaleOverride(k, v) {
				continue
			}
			return strings.TrimRight(v, "/")
		}
	}
	return ""
}

// migrateLegacyDir performs the one-time Polaris -> Commandem support-dir
// rename: if the new "commandem" dir is absent but the legacy "commandem" dir
// exists, move it so the user's registry/state/agents/memory carry over. It is
// best-effort and never destructive -- if the new dir already exists it does
// nothing, and a rename failure just leaves the legacy dir in place (the user
// can move it by hand). Same-filesystem rename, so it's atomic in practice.
func migrateLegacyDir(base, newDir string) {
	if _, err := os.Stat(newDir); err == nil {
		return // new dir already exists; never overwrite it
	}
	legacy := filepath.Join(base, legacyDirName)
	fi, err := os.Stat(legacy)
	if err != nil || !fi.IsDir() {
		return // nothing to migrate
	}
	_ = os.Rename(legacy, newDir) // best effort; leaves legacy intact on failure
}

// Path joins parts under Dir(). It returns "" when Dir() is "" so a
// caller never accidentally builds a path rooted at the process CWD
// (the old inline code returned "" on the same condition).
func Path(parts ...string) string {
	base := Dir()
	if base == "" {
		return ""
	}
	return guardTestResolvedPath(filepath.Join(append([]string{base}, parts...)...))
}

// InspectionPath resolves state without moving the legacy support directory.
// If only that directory exists on macOS, inspect it in place. Calling this
// does not consume Dir's one-time migration or create any directory.
func InspectionPath(parts ...string) string {
	base := resolveDir(false)
	if base == "" {
		return ""
	}
	return guardTestResolvedPath(filepath.Join(append([]string{base}, parts...)...))
}

// LogDir is where `commandem run` writes detached run-command logs:
// ~/Library/Logs (the standard user log location, separate from the
// application-support tree). "" if the home dir can't be resolved -
// callers must treat that as "no log location" rather than writing to
// an absolute /Library/Logs they can't create.
func LogDir() string {
	if h := homeOverride(); h != "" {
		// Match Dir()'s own treatment of the SAME override: Dir() returns
		// it verbatim (no filepath.Join), so a "/data/commandem"-style
		// override's separator style survives unchanged. filepath.Join
		// here previously normalized to the host's native separator (a
		// forward-slash override became "\data\commandem\logs" on
		// Windows), inconsistent with Dir() for the identical input --
		// found via a native Windows ARM64 run, 2026-10-15.
		return guardTestResolvedPath(h + "/logs")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "darwin" {
		return guardTestResolvedPath(filepath.Join(home, "Library", "Logs"))
	}
	if runtime.GOOS == "windows" {
		// Previously MISSING entirely (found via a native Windows ARM64
		// `go test` run, 2026-10-15): unlike Dir() (fixed for Mission
		// 827), LogDir() had no runtime.GOOS == "windows" case at all and
		// fell straight through to the Linux/XDG-shaped return below,
		// writing logs to a dotfile-style `%USERPROFILE%\.local\state\
		// commandem\logs` tree instead of anywhere alongside Dir()'s own
		// %LOCALAPPDATA%\commandem. Same test-isolation case as Dir()
		// above, for the same reason.
		if h := testHomeOverride(); h != "" {
			return guardTestResolvedPath(filepath.Join(h, ".local", "state", dirName, "logs"))
		}
		return guardTestResolvedPath(filepath.Join(windowsStateDir(home, os.Getenv("LOCALAPPDATA")), "logs"))
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); xdg != "" {
		return guardTestResolvedPath(filepath.Join(xdg, dirName, "logs"))
	}
	return guardTestResolvedPath(filepath.Join(home, ".local", "state", dirName, "logs"))
}
