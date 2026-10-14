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
func CollapseHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+string(os.PathSeparator)) {
		return "~" + p[len(home):]
	}
	return p
}

// ExpandHome is the inverse: "~" or "~/..." -> an absolute path under the user's
// home. Anything else (already absolute, or a non-tilde relative path) is
// returned unchanged. Apply on READ so in-memory paths are ALWAYS absolute and
// every consumer keeps getting a real filesystem path.
func ExpandHome(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~"+string(os.PathSeparator)) {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == "~" {
		return home
	}
	return home + p[1:]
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
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "darwin" {
		base := filepath.Join(home, "Library", "Application Support")
		newDir := filepath.Join(base, dirName)
		if migrate {
			onceAny, _ := migrateAttempts.LoadOrStore(newDir, &sync.Once{})
			onceAny.(*sync.Once).Do(func() { migrateLegacyDir(base, newDir) })
		} else if _, err := os.Stat(newDir); os.IsNotExist(err) {
			legacy := filepath.Join(base, legacyDirName)
			if info, err := os.Stat(legacy); err == nil && info.IsDir() {
				return legacy
			}
		}
		return newDir
	}
	if runtime.GOOS == "windows" {
		return windowsStateDir(home, os.Getenv("LOCALAPPDATA"))
	}
	// Linux / other: XDG Base Directory.
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, dirName)
	}
	return filepath.Join(home, ".local", "share", dirName)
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

// homeOverride reads the explicit support-dir override (COMMANDEM_HOME, or the
// legacy POLARIS_HOME). Read directly here -- Dir() can run before the env
// aliasing in main -- and cleaned of a trailing slash.
//
// Under testing.Testing(), a value that is merely INHERITED from the
// environment that launched the test binary (unchanged since package init)
// is neutralized once a test has isolated HOME away from its own startup
// value -- see testguard.go's inheritedStaleOverride for why. Production
// behavior (testing.Testing() false) is unaffected.
func homeOverride() string {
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
	return filepath.Join(append([]string{base}, parts...)...)
}

// InspectionPath resolves state without moving the legacy support directory.
// If only that directory exists on macOS, inspect it in place. Calling this
// does not consume Dir's one-time migration or create any directory.
func InspectionPath(parts ...string) string {
	base := resolveDir(false)
	if base == "" {
		return ""
	}
	return filepath.Join(append([]string{base}, parts...)...)
}

// LogDir is where `commandem run` writes detached run-command logs:
// ~/Library/Logs (the standard user log location, separate from the
// application-support tree). "" if the home dir can't be resolved -
// callers must treat that as "no log location" rather than writing to
// an absolute /Library/Logs they can't create.
func LogDir() string {
	if h := homeOverride(); h != "" {
		return filepath.Join(h, "logs")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Logs")
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); xdg != "" {
		return filepath.Join(xdg, dirName, "logs")
	}
	return filepath.Join(home, ".local", "state", dirName, "logs")
}
