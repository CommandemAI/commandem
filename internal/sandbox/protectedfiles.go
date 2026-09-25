package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// AugmentProfileWithProtectedFiles extends a seatbelt profile (typically
// WriteConfinedProfile's output) with explicit deny-file-write clauses for a
// caller-declared list of protected file globs -- the mechanical half of
// mission 566 (prevent test-file tampering, not just measure it after the
// fact via ImpossibleBench's --pristine-tests). It is a PURE function: it
// resolves and stats paths but performs no writes and spawns nothing.
//
// Each glob is joined against workDir (unless already absolute) and expanded
// with filepath.Glob AT PROFILE-BUILD TIME -- SBPL has no portable glob
// syntax of its own, so expansion happens here, in Go, once. A consequence
// worth stating plainly: a file created LATER that would now match a
// previously-empty glob is NOT retroactively protected. That mirrors
// WriteConfinedProfile's own build-time-resolution property, not a new
// limitation this function introduces.
//
// The compatibility helper keeps its original pure string-returning contract:
// invalid or unmatched patterns add no clause. Live callers must first call
// ResolveProtectedFiles, which reports those cases and lets dispatch fail
// closed before a provider starts.
//
// Each matched path is resolved via filepath.EvalSymlinks, the same resolution
// WriteConfinedProfile already does and for the same reason: macOS $TMPDIR
// is /var/... symlinked from /private/var/..., and an unresolved path
// silently fails to match the kernel-canonical path seatbelt actually checks.
//
// A matched path that is a directory gets a (subpath ...) deny clause, not
// (literal ...) -- a literal filter only blocks writes to the directory
// inode itself, not files created underneath it, which would leave every
// file inside a protected directory glob unprotected. A matched file (or a
// path whose os.Lstat errors, fail-soft) gets the more specific
// (literal ...) clause.
//
// Deny clauses are APPENDED after baseProfile, matching ConfinedProfile's
// existing style of appending its network clauses onto WriteConfinedProfile's
// output. Appending after a base profile's own
// (allow file-write* (subpath workDir)) allow clause means the deny wins by
// both later-order AND higher-specificity -- but that is proven empirically
// by TestAugmentedProfileDeniesProtectedFileWrite against real sandbox-exec,
// not assumed here: seatbelt's real precedence rules (order vs. specificity)
// are not authoritatively documented anywhere in this repo. If that ever
// measures the other way, the fix is to interleave the deny clauses BEFORE
// the workDir allow rather than appending.
func AugmentProfileWithProtectedFiles(baseProfile string, protectedGlobs []string, workDir string) string {
	paths, _ := ResolveProtectedFiles(protectedGlobs, workDir)
	return augmentProfileWithProtectedPaths(baseProfile, paths)
}

// ResolveProtectedFiles expands caller-declared globs into canonical paths.
// Unlike the compatibility augmentation helper above, this is strict: a bad
// or empty pattern and an unmatched glob are errors so a live run cannot claim
// protection that the OS profile never received.
func ResolveProtectedFiles(protectedGlobs []string, workDir string) ([]string, error) {
	if len(protectedGlobs) == 0 {
		return nil, nil
	}
	matched := map[string]struct{}{}
	for _, original := range protectedGlobs {
		g := strings.TrimSpace(original)
		if g == "" {
			return nil, fmt.Errorf("protected-file pattern is empty")
		}
		if !filepath.IsAbs(g) {
			g = filepath.Join(workDir, g)
		}
		hits, err := filepath.Glob(g)
		if err != nil {
			return nil, fmt.Errorf("protected-file pattern %q: %w", original, err)
		}
		if len(hits) == 0 {
			return nil, fmt.Errorf("protected-file pattern %q matched no existing paths", original)
		}
		for _, h := range hits {
			rp, err := filepath.EvalSymlinks(h)
			if err != nil {
				return nil, fmt.Errorf("resolve protected path %q: %w", h, err)
			}
			matched[rp] = struct{}{}
		}
	}
	paths := make([]string, 0, len(matched))
	for p := range matched {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths, nil
}

func augmentProfileWithProtectedPaths(baseProfile string, paths []string) string {
	if len(paths) == 0 {
		return baseProfile
	}

	var b strings.Builder
	b.WriteString(baseProfile)
	for _, p := range paths {
		if rp, err := filepath.EvalSymlinks(p); err == nil {
			p = rp
		}
		if fi, err := os.Lstat(p); err == nil && fi.IsDir() {
			fmt.Fprintf(&b, `(deny file-write* (subpath %q))`, p)
		} else {
			fmt.Fprintf(&b, `(deny file-write* (literal %q))`, p)
		}
	}
	return b.String()
}
