// Package commandemignore reads per-project .commandemignore files and gates
// sensitive paths out of the coderag index and session-import ingestion.
// Pattern semantics follow gitignore conventions: patterns without a slash
// match the file basename anywhere in the tree; patterns with a slash are
// anchored to the project root. ** is not supported in v1.
package polarisignore

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// Load reads .commandemignore from dir. Returns nil, nil when the file is absent.
func Load(dir string) ([]string, error) {
	f, err := os.Open(filepath.Join(dir, ".polarisignore"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var patterns []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, line)
	}
	return patterns, sc.Err()
}

// MatchRel reports whether rel (a slash-separated path relative to the project
// root) is covered by any pattern in patterns. Patterns without "/" are matched
// against the base name only; patterns with "/" are anchored to the root.
func MatchRel(patterns []string, rel string) bool {
	rel = filepath.ToSlash(rel)
	base := filepath.Base(rel)
	for _, p := range patterns {
		if strings.Contains(p, "/") {
			if ok, _ := filepath.Match(p, rel); ok {
				return true
			}
		} else {
			if ok, _ := filepath.Match(p, base); ok {
				return true
			}
		}
	}
	return false
}

// MatchAny reports whether text contains a substring matching any pattern's
// base name. Used as a heuristic to filter session transcript turns that
// reference sensitive files.
func MatchAny(patterns []string, text string) bool {
	for _, p := range patterns {
		if strings.Contains(text, filepath.Base(p)) {
			return true
		}
	}
	return false
}
