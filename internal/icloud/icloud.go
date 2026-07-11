// Package icloud finds (and the caller removes) iCloud conflicted-copy
// files. When iCloud can't reconcile two versions of a tracked source file
// it leaves a duplicate named "<base> <N>.<ext>" (e.g. "chat 2.go"). The
// real file is the un-numbered one (and is in git); the numbered duplicate
// is stale churn. The standing iCloud-hygiene directive calls for sweeping
// them; this is the implementation that backs `commandem doctor`.
package icloud

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// conflictRe matches an iCloud conflicted-copy basename: "<base> <N>.<ext>"
// -- a space, one or more digits, then a single trailing extension. iCloud
// inserts " 2", " 3", ... before the extension. (Multi-extension names like
// "a 2.tar.gz" are intentionally NOT matched: source files -- the files
// that matter here -- have one extension, and a tighter pattern is safer.)
var conflictRe = regexp.MustCompile(`^(.+) (\d+)\.([^.]+)$`)

// Conflict is one stale iCloud duplicate and the real file it shadows.
type Conflict struct {
	Path     string // the conflicted copy, e.g. /repo/chat 2.go
	Original string // its real counterpart, e.g. /repo/chat.go (exists)
}

// FindConflicts walks dir (skipping VCS/build/dependency dirs) and returns
// every conflicted copy whose REAL counterpart ALSO exists in the same
// directory. That co-existence is the safety condition: it distinguishes a
// stale iCloud duplicate of an existing file from a file a human genuinely
// named "foo 2.go". Unreadable entries are skipped, not fatal.
func FindConflicts(dir string) ([]Conflict, error) {
	var out []Conflict
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // skip an unreadable entry; keep walking
		}
		if d.IsDir() {
			if skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		m := conflictRe.FindStringSubmatch(d.Name())
		if m == nil {
			return nil
		}
		original := filepath.Join(filepath.Dir(path), m[1]+"."+m[3])
		if fi, e := os.Stat(original); e == nil && !fi.IsDir() {
			out = append(out, Conflict{Path: path, Original: original})
		}
		return nil
	})
	return out, err
}

// Remove deletes a conflicted copy. Kept here (next to the finder) so the
// "what counts as removable" decision lives in one place.
func Remove(c Conflict) error { return os.Remove(c.Path) }

// skipDir reports dirs whose contents are regenerable / not source, so the
// walk doesn't descend into build output, dependencies, or VCS metadata
// (and so a ".build 2/" inside node_modules can't produce noise).
func skipDir(name string) bool {
	switch name {
	case ".git", ".build", "node_modules", "vendor", ".venv", "venv",
		"__pycache__", ".next", "dist", "target", ".mypy_cache", ".pytest_cache":
		return true
	}
	// Any *.nosync dir (the iCloud-exclusion convention) is regenerable or
	// already excluded from sync, so never sweep inside it.
	return strings.HasSuffix(name, ".nosync")
}
