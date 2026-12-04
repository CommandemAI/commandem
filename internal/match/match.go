// Package match provides fuzzy project-name resolution shared by the
// CLI dispatch surface (verbs.go) and the checks package. The algorithm
// is: exact (case-sensitive) -> unique prefix (case-insensitive) ->
// unique substring (case-insensitive) -> error.
package match

import (
	"fmt"
	"sort"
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
	return NoProjectText(e.Pattern)
}

// NoProjectText is the one wording for "this pattern names no registered
// project", shared by every verb (Fable surfaces audit 2026-12-04, item g:
// "matches", "matched" and "matching" had all been in use).
func NoProjectText(pattern string) string {
	return fmt.Sprintf("no project matches '%s'", pattern)
}

// NoProjectLine is NoProjectText as the CLI's stderr line.
func NoProjectLine(pattern string) string {
	return "commandem: " + NoProjectText(pattern) + "."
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

// Suggest returns up to n names most similar to pattern, best first -- the
// "did you mean?" list a caller prints when Match returns NotFound. Ranking
// combines an edit-distance similarity with a subsequence bonus (so an
// abbreviation like "plrs" still points at "commandem"); names below a
// similarity floor are dropped so a wild miss suggests nothing rather than
// noise. Ties break alphabetically for determinism.
func Suggest(pattern string, names []string, n int) []string {
	if pattern == "" || n <= 0 {
		return nil
	}
	p := strings.ToLower(pattern)
	type scored struct {
		name  string
		score float64
	}
	var ranked []scored
	for _, name := range names {
		if s := similarity(p, strings.ToLower(name)); s > 0 {
			ranked = append(ranked, scored{name, s})
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].name < ranked[j].name
	})
	var out []string
	for _, sc := range ranked {
		if sc.score < 0.34 { // similarity floor: below this it's a wild miss
			break
		}
		out = append(out, sc.name)
		if len(out) >= n {
			break
		}
	}
	return out
}

// similarity scores two lowercased strings in [0,1.3], blending a normalized
// Levenshtein similarity with a subsequence bonus.
func similarity(p, name string) float64 {
	if p == "" || name == "" {
		return 0
	}
	d := levenshtein(p, name)
	maxLen := len(p)
	if len(name) > maxLen {
		maxLen = len(name)
	}
	sim := 1 - float64(d)/float64(maxLen)
	if isSubsequence(p, name) {
		sim += 0.3
	}
	return sim
}

// isSubsequence reports whether every byte of p appears in name in order.
func isSubsequence(p, name string) bool {
	i := 0
	for j := 0; j < len(name) && i < len(p); j++ {
		if p[i] == name[j] {
			i++
		}
	}
	return i == len(p)
}

// levenshtein is the classic edit distance (single-row DP).
func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min3(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

func min3(a, b, c int) int {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}
