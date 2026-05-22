// Package match provides fuzzy project-name resolution shared by the
// CLI dispatch surface (verbs.go) and the checks package. The algorithm
// is: exact (case-sensitive) -> unique prefix (case-insensitive) ->
// unique substring (case-insensitive) -> error.
package match

import (
	"fmt"
	"strings"
)

// AmbiguousError is returned when multiple names match the pattern.
// Candidates lists the matching names so callers can format them.
type AmbiguousError struct {
	Pattern    string
	Kind       string // "prefix" or "substring"
	Candidates []string
}

func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("pattern '%s' matches multiple by %s: %s",
		e.Pattern, e.Kind, strings.Join(e.Candidates, ", "))
}

// NotFoundError is returned when no name matches the pattern.
type NotFoundError struct {
	Pattern string
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("no project matches '%s'", e.Pattern)
}

// Match finds a unique match for pattern in names.
// Returns (index, nil) on a unique match, or (-1, error) on zero or
// ambiguous matches. The error is *AmbiguousError when multiple names
// match, or *NotFoundError when none do.
func Match(pattern string, names []string) (int, error) {
	// Exact (case-sensitive).
	for i, n := range names {
		if n == pattern {
			return i, nil
		}
	}

	lower := strings.ToLower(pattern)

	// Unique prefix (case-insensitive).
	var prefixIdx []int
	for i, n := range names {
		if strings.HasPrefix(strings.ToLower(n), lower) {
			prefixIdx = append(prefixIdx, i)
		}
	}
	if len(prefixIdx) == 1 {
		return prefixIdx[0], nil
	}
	if len(prefixIdx) > 1 {
		return -1, &AmbiguousError{
			Pattern:    pattern,
			Kind:       "prefix",
			Candidates: gatherNames(names, prefixIdx),
		}
	}

	// Unique substring (case-insensitive).
	var substrIdx []int
	for i, n := range names {
		if strings.Contains(strings.ToLower(n), lower) {
			substrIdx = append(substrIdx, i)
		}
	}
	if len(substrIdx) == 1 {
		return substrIdx[0], nil
	}
	if len(substrIdx) > 1 {
		return -1, &AmbiguousError{
			Pattern:    pattern,
			Kind:       "substring",
			Candidates: gatherNames(names, substrIdx),
		}
	}

	return -1, &NotFoundError{Pattern: pattern}
}

func gatherNames(names []string, idx []int) []string {
	out := make([]string, len(idx))
	for i, j := range idx {
		out[i] = names[j]
	}
	return out
}
