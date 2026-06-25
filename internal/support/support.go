// Package support is the single source of truth for polaris's
// on-disk locations. Before this, every store (state.json,
// agents.json, agents.lock, check_state.json, history.jsonl, the
// projects/ registry, notion.toml) independently hardcoded
// `filepath.Join(home, "Library", "Application Support", "polaris",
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
	"strings"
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

// Dir is polaris's application-support base:
// ~/Library/Application Support/polaris. "" if the home dir can't be
// resolved (effectively never on macOS).
func Dir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "polaris")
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

// LogDir is where `polaris run` writes detached run-command logs:
// ~/Library/Logs (the standard user log location, separate from the
// application-support tree). "" if the home dir can't be resolved -
// callers must treat that as "no log location" rather than writing to
// an absolute /Library/Logs they can't create.
func LogDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Logs")
}
