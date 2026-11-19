// Package smartgroup evaluates user-defined filter expressions over a
// project's snapshot fields -- the "smart groups" feature (roadmap phase 148):
// filter-defined sidebar sections like "dirty and stalled", "tag:client and
// attention", "has-open-prs". The evaluator is PURE and lives here (not in a
// shell) so every surface -- the CLI, the menubar, the web dashboard -- gets
// the same membership from the same code, exactly as rules.Bucket is computed
// once Go-side and rendered everywhere.
//
// Grammar (deliberately tiny -- a filter, not a query language):
//
//	expr   := orTerm ( "or" orTerm )*
//	orTerm := atom ( "and"? atom )*          // adjacency also means AND
//	atom   := "not"|"!" atom | predicate | "tag:" NAME | NAME OP NUMBER
//
// AND binds tighter than OR; there are no parentheses (v1). Keywords are
// case-insensitive. An empty expression matches nothing (a group with no rule
// shows no projects, which is the safe default).
package smartgroup

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/rules"
)

// Facts are the computed signals an atom can reference that do NOT live
// directly on project.Project -- the attention bucket and its specific reason.
// The caller fills these from internal/rules (rules.Bucket / AttentionReason)
// so this package never imports rules (no cycle) and stays unit-testable with
// hand-built facts.
type Facts struct {
	Bucket string // rules.BucketAttention | BucketActive | BucketQuiet
	Reason string // rules.Reason string for an attention bucket, else ""
}

// Eval reports whether a project matches the expression. A malformed
// expression returns an error (surfaced once at config-load / --test time, not
// per render). The membership is deterministic given (p, facts).
func Eval(expr string, p *project.Project, f Facts) (bool, error) {
	toks := tokenize(expr)
	if len(toks) == 0 {
		return false, nil
	}
	return evalOr(toks, p, f)
}

// Valid reports whether an expression parses (every atom is recognized),
// without needing a project -- for config validation and the editor.
func Valid(expr string) error {
	toks := tokenize(expr)
	if len(toks) == 0 {
		return fmt.Errorf("empty expression")
	}
	// Evaluate against a zero project: it exercises every atom's recognition
	// (an unknown predicate errors) without asserting a truth value.
	var zero project.Project
	_, err := evalOr(toks, &zero, Facts{})
	return err
}

func tokenize(expr string) []string {
	// Whitespace-separated; lowercased. "tag:Foo" keeps its value case via a
	// special case below, so lowercase only the keyword position matters --
	// tags compare case-insensitively anyway (project tags are lowercased by
	// convention, and we fold both sides).
	fields := strings.Fields(strings.TrimSpace(expr))
	out := make([]string, 0, len(fields))
	for _, tok := range fields {
		out = append(out, tok)
	}
	return out
}

// evalOr splits on "or" (lowest precedence) and ORs the AND-groups.
func evalOr(toks []string, p *project.Project, f Facts) (bool, error) {
	groups := splitKeyword(toks, "or")
	for _, g := range groups {
		ok, err := evalAnd(g, p, f)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// evalAnd ANDs a run of atoms. Atoms are adjacency-joined; an explicit "and"
// keyword is allowed and skipped. A leading "not"/"!" negates the next atom.
func evalAnd(toks []string, p *project.Project, f Facts) (bool, error) {
	if len(toks) == 0 {
		return false, fmt.Errorf("empty clause (a stray 'or'/'and'?)")
	}
	negate := false
	sawAtom := false
	pendingOp := "" // an operator that still needs an atom after it
	result := true
	for _, tok := range toks {
		lt := strings.ToLower(tok)
		if lt == "and" {
			if !sawAtom {
				return false, fmt.Errorf("'and' with no left-hand predicate")
			}
			pendingOp = "and"
			continue
		}
		if lt == "not" || lt == "!" {
			negate = !negate
			pendingOp = "not"
			continue
		}
		v, err := evalAtom(tok, p, f)
		if err != nil {
			return false, err
		}
		if negate {
			v = !v
			negate = false
		}
		result = result && v
		sawAtom = true
		pendingOp = ""
	}
	if !sawAtom {
		return false, fmt.Errorf("clause has no predicate")
	}
	if pendingOp != "" {
		return false, fmt.Errorf("dangling %q with no predicate after it", pendingOp)
	}
	return result, nil
}

// splitKeyword partitions tokens on a case-insensitive keyword.
func splitKeyword(toks []string, kw string) [][]string {
	var groups [][]string
	var cur []string
	for _, t := range toks {
		if strings.EqualFold(t, kw) {
			groups = append(groups, cur)
			cur = nil
			continue
		}
		cur = append(cur, t)
	}
	groups = append(groups, cur)
	return groups
}

// evalAtom evaluates one predicate. tag:NAME and NAME<op>NUMBER are handled
// first; the rest are boolean predicates over the project + facts.
func evalAtom(tok string, p *project.Project, f Facts) (bool, error) {
	// tag:<name>
	if rest, ok := cutPrefixFold(tok, "tag:"); ok {
		want := strings.ToLower(strings.TrimSpace(rest))
		for _, t := range p.Tags {
			if strings.ToLower(t) == want {
				return true, nil
			}
		}
		return false, nil
	}

	// Numeric comparison: field <op> number (e.g. ahead>2, dirty-files>=5).
	if field, op, n, ok := parseComparison(tok); ok {
		val, kerr := numericField(field, p)
		if kerr != nil {
			return false, kerr
		}
		return compare(val, op, n), nil
	}

	// Boolean predicates.
	switch strings.ToLower(tok) {
	case "dirty":
		return p.Git != nil && p.Git.Dirty, nil
	case "clean":
		return p.Git != nil && !p.Git.Dirty, nil
	case "ahead":
		return p.Git != nil && p.Git.Ahead > 0, nil
	case "behind":
		return p.Git != nil && p.Git.Behind > 0, nil
	case "error", "errored":
		return strings.TrimSpace(p.Error) != "", nil
	case "running":
		return p.RunningPID != nil, nil
	case "attention":
		return f.Bucket == rules.BucketAttention, nil
	case "active":
		return f.Bucket == rules.BucketActive, nil
	case "idle", "quiet":
		return f.Bucket == rules.BucketQuiet, nil
	case "has-open-prs", "open-prs", "prs":
		return p.GH != nil && p.GH.OpenPRs > 0, nil
	case "my-prs":
		return p.GH != nil && p.GH.MyOpenPRs > 0, nil
	case "review", "awaiting-review":
		return p.GH != nil && p.GH.AwaitingMyReview > 0, nil
	case "approvals":
		return p.PendingApprovals > 0, nil
	case "failing-checks", "failing":
		return p.CheckOK != nil && !*p.CheckOK, nil
	case "passing-checks", "passing":
		return p.CheckOK != nil && *p.CheckOK, nil
	case "dir-missing", "missing":
		return p.DirMissing, nil
	// Reason-derived predicates: exact match against rules.AttentionReason
	// (the predicate spellings ARE the wire strings, lowercased).
	case "stalled", "monitor-down", "links", "agent-plan", "killed",
		"finished-run":
		return f.Reason == strings.ToLower(tok), nil
	}
	return false, fmt.Errorf("unknown predicate %q", tok)
}

func numericField(field string, p *project.Project) (int, error) {
	switch field {
	case "ahead":
		if p.Git != nil {
			return p.Git.Ahead, nil
		}
		return 0, nil
	case "behind":
		if p.Git != nil {
			return p.Git.Behind, nil
		}
		return 0, nil
	case "dirty-files", "dirty-file-count":
		if p.Git != nil {
			return p.Git.DirtyFileCount, nil
		}
		return 0, nil
	case "open-prs", "prs":
		if p.GH != nil {
			return p.GH.OpenPRs, nil
		}
		return 0, nil
	case "my-prs":
		if p.GH != nil {
			return p.GH.MyOpenPRs, nil
		}
		return 0, nil
	case "review", "awaiting-review":
		if p.GH != nil {
			return p.GH.AwaitingMyReview, nil
		}
		return 0, nil
	case "approvals":
		return p.PendingApprovals, nil
	}
	return 0, fmt.Errorf("unknown numeric field %q", field)
}

// parseComparison splits "field<op>number" (op: > >= < <= = ==). Returns ok
// false when the token isn't a comparison (so it falls through to booleans).
func parseComparison(tok string) (field, op string, n int, ok bool) {
	for _, o := range []string{">=", "<=", "==", ">", "<", "="} {
		if i := strings.Index(tok, o); i > 0 {
			f := tok[:i]
			numStr := tok[i+len(o):]
			v, err := strconv.Atoi(strings.TrimSpace(numStr))
			if err != nil {
				return "", "", 0, false
			}
			return strings.ToLower(strings.TrimSpace(f)), o, v, true
		}
	}
	return "", "", 0, false
}

func compare(val int, op string, n int) bool {
	switch op {
	case ">":
		return val > n
	case ">=":
		return val >= n
	case "<":
		return val < n
	case "<=":
		return val <= n
	case "=", "==":
		return val == n
	}
	return false
}

func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):], true
	}
	return "", false
}
