// Package silentfail is the deterministic pre-pass behind the
// `commandem review --lens silent-failure` review focus (roadmap Mission
// 842): before any model call, it AST-scans every changed Go file's
// current on-disk content for mechanically-certain silent-failure
// patterns -- a bare `_ = err` discard and an empty `if err != nil {}`
// body -- plus a line-based scan for fallback/mock markers, then narrows
// the hits to the lines a diff actually added. Feeding these candidates
// into the lens prompt means the lens is not prompt-only: the model
// verifies and explains evidence a deterministic pass already found for
// free, matching CLAUDE.md's "named mechanism, not a guess" causal-design
// directive.
//
// The idea generalizes the marketplace plugin `pr-review-toolkit`'s
// silent-failure-hunter lens (see
// the 2026 10 14 plugin deepdive claude code note (internal)); the severity
// taxonomy below (CRITICAL/HIGH/MEDIUM) and prompt text are written
// independently for Commandem -- no prose or code from that (Apache-2.0)
// plugin is reused.
package silentfail

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Severity mirrors the lens's three-tier taxonomy.
const (
	SeverityCritical = "CRITICAL"
	SeverityHigh     = "HIGH"
	SeverityMedium   = "MEDIUM"
)

// Candidate is one deterministic finding from the pre-pass: a
// mechanically-certain pattern at a specific file:line, found before any
// model judgment runs.
type Candidate struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Pattern  string `json:"pattern"` // machine name: swallowed_error, empty_catch, fallback_mock
	Severity string `json:"severity"`
	Snippet  string `json:"snippet"`
}

var (
	errIdentRe        = regexp.MustCompile(`(?i)err`)
	fallbackCommentRe = regexp.MustCompile(`(?i)//.*\b(mock|stub|fallback|placeholder|hardcoded)\b`)
)

// ScanGoSource AST-walks one Go file's full source for the two
// mechanically-certain patterns (a bare error discard, an empty
// err-nil catch), plus a line scan for fallback/mock comment markers.
// changedLines, when non-nil, narrows results to those line numbers (a
// diff's added lines); nil means report everything in the file. A file
// that fails to parse (binary, a transient syntax error mid-edit) returns
// an error -- callers treat that as best-effort and skip it, never fatal.
func ScanGoSource(path string, src []byte, changedLines map[int]bool) ([]Candidate, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	lines := strings.Split(string(src), "\n")
	snippet := func(line int) string {
		if line-1 >= 0 && line-1 < len(lines) {
			return strings.TrimSpace(lines[line-1])
		}
		return ""
	}
	keep := func(line int) bool {
		return changedLines == nil || changedLines[line]
	}

	var out []Candidate
	ast.Inspect(file, func(n ast.Node) bool {
		switch stmt := n.(type) {
		case *ast.AssignStmt:
			if isBareErrorDiscard(stmt) {
				pos := fset.Position(stmt.Pos())
				if keep(pos.Line) {
					out = append(out, Candidate{File: path, Line: pos.Line, Pattern: "swallowed_error", Severity: SeverityHigh, Snippet: snippet(pos.Line)})
				}
			}
		case *ast.IfStmt:
			if isEmptyErrCatch(stmt) {
				pos := fset.Position(stmt.Pos())
				if keep(pos.Line) {
					out = append(out, Candidate{File: path, Line: pos.Line, Pattern: "empty_catch", Severity: SeverityCritical, Snippet: snippet(pos.Line)})
				}
			}
		}
		return true
	})

	for _, cg := range file.Comments {
		for _, c := range cg.List {
			if fallbackCommentRe.MatchString(c.Text) {
				pos := fset.Position(c.Pos())
				if keep(pos.Line) {
					out = append(out, Candidate{File: path, Line: pos.Line, Pattern: "fallback_mock", Severity: SeverityMedium, Snippet: snippet(pos.Line)})
				}
			}
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	return out, nil
}

// isBareErrorDiscard matches `_ = err` (or any single identifier whose name
// reads as an error): a statement that deliberately throws the error away
// with zero handling -- no log, no wrap, no return. A multi-value discard
// like `_, _ = f()` is deliberately NOT matched; this rule targets
// specifically the single-value, error-named discard idiom.
func isBareErrorDiscard(a *ast.AssignStmt) bool {
	if a.Tok != token.ASSIGN || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
		return false
	}
	lhs, ok := a.Lhs[0].(*ast.Ident)
	if !ok || lhs.Name != "_" {
		return false
	}
	rhs, ok := a.Rhs[0].(*ast.Ident)
	if !ok {
		return false
	}
	return errIdentRe.MatchString(rhs.Name)
}

// isEmptyErrCatch matches `if <x> != nil {}` where x reads as an error and
// the block has zero statements -- the lens's zero-tolerance empty-catch
// case. A non-empty body (even just a log line) is explicitly NOT matched:
// that is handled, not silent.
func isEmptyErrCatch(s *ast.IfStmt) bool {
	if s.Body == nil || len(s.Body.List) != 0 {
		return false
	}
	bin, ok := s.Cond.(*ast.BinaryExpr)
	if !ok || bin.Op != token.NEQ {
		return false
	}
	var other *ast.Ident
	switch {
	case isNilIdent(bin.X):
		other, _ = bin.Y.(*ast.Ident)
	case isNilIdent(bin.Y):
		other, _ = bin.X.(*ast.Ident)
	default:
		return false
	}
	return other != nil && errIdentRe.MatchString(other.Name)
}

func isNilIdent(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "nil"
}

var (
	diffNewFileRe = regexp.MustCompile(`^\+\+\+ b/(.+)$`)
	diffHunkRe    = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@`)
)

// ChangedLines parses a unified diff (`git diff` output) into, per file,
// the set of post-image line numbers the diff ADDED. ScanGoSource uses
// this to narrow a whole-file AST scan down to only the lines a diff
// actually touched, so the lens sees candidates relevant to the change
// under review rather than every pre-existing instance in the file.
func ChangedLines(diff string) map[string]map[int]bool {
	out := map[string]map[int]bool{}
	var currentFile string
	var newLine int
	for _, line := range strings.Split(diff, "\n") {
		if m := diffNewFileRe.FindStringSubmatch(line); m != nil {
			currentFile = m[1]
			continue
		}
		if m := diffHunkRe.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[1])
			newLine = n
			continue
		}
		if currentFile == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
			// Diff file headers, not content lines.
		case strings.HasPrefix(line, "+"):
			if out[currentFile] == nil {
				out[currentFile] = map[int]bool{}
			}
			out[currentFile][newLine] = true
			newLine++
		case strings.HasPrefix(line, "-"):
			// Old-side-only line: doesn't exist in the new file, so it
			// never advances the new-side line counter.
		default:
			newLine++
		}
	}
	return out
}

// ScanDiff is the primary entry point: given a unified diff and the
// directory it applies to, it AST-scans every changed .go file's on-disk
// content (the diff must apply to real files for the diff to exist at
// all) and narrows results to the lines the diff actually added. A file
// that can't be read or parsed is skipped, never fatal -- a best-effort
// floor, like the rest of Commandem's static-analysis seams
// (internal/blastradius).
func ScanDiff(dir, diff string) []Candidate {
	changed := ChangedLines(diff)
	files := make([]string, 0, len(changed))
	for f := range changed {
		files = append(files, f)
	}
	sort.Strings(files)

	var out []Candidate
	for _, f := range files {
		if !strings.HasSuffix(f, ".go") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			continue
		}
		cands, err := ScanGoSource(f, src, changed[f])
		if err != nil {
			continue
		}
		out = append(out, cands...)
	}
	return out
}

// LensPrompt builds the silent-failure review prompt. Deterministic
// pre-pass candidates, when present, are included so the model VERIFIES
// mechanically-found evidence (confirm or dismiss, with a reason) instead
// of re-discovering it from scratch, and is explicitly asked to also look
// for patterns the narrow deterministic rules cannot catch (a broad
// catch-all, a mock surviving into a production path, a silent optional
// guard). Written independently of any third-party plugin's prompt text.
func LensPrompt(diff string, candidates []Candidate) string {
	var b strings.Builder
	b.WriteString("You are reviewing a code diff specifically for SILENT FAILURE patterns: places an error or exceptional condition is dropped, muffled, or faked rather than surfaced.\n")
	b.WriteString("Flag each with a severity:\n")
	b.WriteString("  CRITICAL: an error is caught, returned, or recovered and then completely ignored (an empty handler, a discarded value) with no logging, wrapping, or propagation.\n")
	b.WriteString("  HIGH: error handling is broader than it needs to be, so it could mask an unrelated failure (a catch-all that never inspects what it caught).\n")
	b.WriteString("  MEDIUM: a mock, stub, or hardcoded fallback value is reachable from a non-test production path, or a failable step is skipped silently with no else/handling branch.\n")
	b.WriteString("Do NOT flag an error that is logged, wrapped, returned, or otherwise visibly handled -- only the SILENT cases.\n")
	if len(candidates) > 0 {
		b.WriteString("\nA deterministic pre-pass already found these mechanically-certain candidates in the diff. Verify each (confirm or dismiss, with a one-line reason) and also look for anything else:\n")
		for _, c := range candidates {
			fmt.Fprintf(&b, "  - %s:%d [%s] %s\n", c.File, c.Line, c.Pattern, c.Snippet)
		}
	}
	b.WriteString("\nRespond with STRICT JSON only, no prose, no code fences, in exactly this shape:\n")
	b.WriteString(`{"findings":[{"file":"...","line":0,"severity":"CRITICAL|HIGH|MEDIUM","issue":"...","evidence":"..."}]}`)
	b.WriteString("\n\nDiff:\n\n")
	b.WriteString(diff)
	return b.String()
}
