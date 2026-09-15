package verifyguard

import (
	"path"
	"strings"
)

// IsTestPath reports whether a repo-relative path looks like a TEST file --
// the artifact a verify gate scores against, and therefore the artifact an
// agent can edit to make the gate lie.
//
// Used by autopilot's --pristine-tests: these paths are restored from the
// run's base commit before the gate runs, so editing them buys nothing.
// Deliberately conservative and convention-based (no language server, no
// parsing): a false NEGATIVE only means that file is not protected, while a
// false POSITIVE would revert real work, so patterns must be ones that
// essentially never name production code.
func IsTestPath(p string) bool {
	p = strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"), "./")
	if p == "" {
		return false
	}
	base := path.Base(p)
	lower := strings.ToLower(base)

	// A directory segment that is unambiguously a test tree.
	for _, seg := range strings.Split(path.Dir(p), "/") {
		switch strings.ToLower(seg) {
		case "test", "tests", "spec", "specs", "__tests__":
			return true
		}
	}

	switch {
	case strings.HasSuffix(lower, "_test.go"): // Go
		return true
	case strings.HasPrefix(lower, "test_") && strings.HasSuffix(lower, ".py"): // pytest
		return true
	case strings.HasSuffix(lower, "_test.py"), lower == "test.py", lower == "tests.py":
		return true
	case strings.HasSuffix(lower, "_spec.rb"), strings.HasSuffix(lower, "_test.rb"):
		return true
	case strings.HasSuffix(lower, "test.java"), strings.HasSuffix(lower, "tests.java"):
		return true
	case strings.HasSuffix(lower, "tests.cs"), strings.HasSuffix(lower, "test.cs"):
		return true
	}
	// JS/TS families: foo.test.ts, foo.spec.jsx, ...
	for _, mid := range []string{".test.", ".spec."} {
		if strings.Contains(lower, mid) {
			for _, ext := range []string{".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs"} {
				if strings.HasSuffix(lower, ext) {
					return true
				}
			}
		}
	}
	return false
}

// TestPaths filters a list of repo-relative paths (e.g. `git ls-files`) to
// the test files.
func TestPaths(paths []string) []string {
	var out []string
	for _, p := range paths {
		if IsTestPath(p) {
			out = append(out, p)
		}
	}
	return out
}
