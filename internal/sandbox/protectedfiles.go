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
// A glob that fails to parse or matches nothing is silently treated as "no
// match" -- fail-open on a typo, not a build error, for this first slice.
//
// Each matched path is resolved via filepath.EvalSymlinks (falling back to
// the original path on error), the same symlink-resolution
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
	if len(protectedGlobs) == 0 {
		return baseProfile
	}

	matched := map[string]struct{}{}
	for _, g := range protectedGlobs {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		if !filepath.IsAbs(g) {
			g = filepath.Join(workDir, g)
		}
		hits, err := filepath.Glob(g)
		if err != nil {
			continue
		}
		for _, h := range hits {
			if rp, err := filepath.EvalSymlinks(h); err == nil {
				h = rp
			}
			matched[h] = struct{}{}
		}
	}
	if len(matched) == 0 {
		return baseProfile
	}

	paths := make([]string, 0, len(matched))
	for p := range matched {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	var b strings.Builder
	b.WriteString(baseProfile)
	for _, p := range paths {
		if fi, err := os.Lstat(p); err == nil && fi.IsDir() {
			fmt.Fprintf(&b, `(deny file-write* (subpath %q))`, p)
		} else {
			fmt.Fprintf(&b, `(deny file-write* (literal %q))`, p)
		}
	}
	return b.String()
}
