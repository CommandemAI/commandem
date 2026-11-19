package rules

// Smart groups: FILTER-DEFINED project sections (owner-approved 2026-07-27,
// the customizable-surfaces phase). A group whose file carries a `filter`
// expression has COMPUTED membership -- evaluated here, Go-side, next to
// the bucket policy, so every shell (menubar, iOS, TUI, `status`) inherits
// the same answer from the stream instead of re-implementing predicates.
//
// The expression language is deliberately tiny: a space-separated
// CONJUNCTION of predicates (every term must hold), each optionally
// negated with "!". No OR, no parens -- two smart groups express an OR,
// and a grammar would outgrow the need (the rules-table YAGNI, honored).
//
// Predicates (documented in `commandem group -h`):
//
//	dirty       uncommitted changes          attention   in the attention bucket
//	stalled     a stalled claude session     active      in the active bucket
//	idle        in the idle bucket           running     a long-run in flight
//	prs         open PRs to review           error       last run errored
//	tag:<t>     has tag t
//
// Unknown predicates evaluate FALSE (a typo yields an empty group, visible
// immediately, rather than a silent partial match).

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/project"
)

// SmartMatch reports whether p satisfies the filter expression.
func SmartMatch(p project.Project, filter string) bool {
	terms := strings.Fields(filter)
	if len(terms) == 0 {
		return false
	}
	for _, t := range terms {
		want := true
		if strings.HasPrefix(t, "!") {
			want = false
			t = strings.TrimPrefix(t, "!")
		}
		if smartPredicate(p, strings.ToLower(t)) != want {
			return false
		}
	}
	return true
}

func smartPredicate(p project.Project, term string) bool {
	if tag, ok := strings.CutPrefix(term, "tag:"); ok {
		for _, t := range p.Tags {
			if strings.EqualFold(t, tag) {
				return true
			}
		}
		return false
	}
	switch term {
	case "dirty":
		return p.Git != nil && p.Git.Dirty
	case "stalled":
		return Stalled(p)
	case "attention":
		return Bucket(p) == BucketAttention
	case "active":
		return Bucket(p) == BucketActive
	case "idle":
		return Bucket(p) == BucketQuiet
	case "running":
		return p.RunningPID != nil && *p.RunningPID > 0
	case "prs":
		return p.GH != nil && p.GH.OpenPRs > 0
	case "error":
		return p.Error != ""
	}
	return false
}

// SmartGroupsFor evaluates every filtered group against one project and
// returns the names it belongs to (sorted by the caller's group order).
func SmartGroupsFor(p project.Project, filters map[string]string) []string {
	var out []string
	for name, f := range filters {
		if SmartMatch(p, f) {
			out = append(out, name)
		}
	}
	return out
}
