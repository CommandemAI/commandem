package blastradius

// godiff.go bridges a gap the design doc assumed away: it says references are
// found "for each changed function/method in the diff (already identified by
// the intent-grouping pass)", but the structured-review intent pass produces
// only file lists + prose, never function DEFINITION POSITIONS -- and LSP
// textDocument/references needs an exact file:line:col on the symbol name. So
// this file derives those positions itself, for the Go pilot: parse the unified
// diff for the new-side line ranges each hunk touches per .go file, then parse
// each changed file (from its working-tree state, which is the new side) with
// go/parser and take every top-level func/method whose body OVERLAPS a touched
// line. A change inside a function body therefore flags that function as
// changed, and its name identifier is where gopls is asked "who calls this?".
//
// This is deliberately Go-specific (go/parser is stdlib and already used in
// internal/verifyguard). Other languages need their own extractor before their
// server is piloted; until then CallersForDiff finds no symbols and returns nil.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Symbol is a changed function/method definition site: the file it lives in
// (relative to the project dir) and the 0-based LSP coordinates of its NAME
// identifier (what a references query is anchored on).
type Symbol struct {
	File    string // project-relative, slash-separated
	Name    string
	DefLine int // 0-based (LSP)
	DefCol  int // 0-based (LSP), byte offset -- correct for ASCII Go identifiers
}

// ChangedGoSymbols returns the changed function/method definitions in a unified
// git diff, resolved against the working-tree state under projectDir. Deduped
// by (file, name). Files that don't parse, or aren't .go, contribute nothing.
func ChangedGoSymbols(projectDir, diff string) []Symbol {
	touched := changedLinesByFile(diff)
	var out []Symbol
	seen := map[string]bool{}
	for relFile, lines := range touched {
		if !strings.HasSuffix(relFile, ".go") {
			continue
		}
		abs := filepath.Join(projectDir, filepath.FromSlash(relFile))
		src, err := os.ReadFile(abs)
		if err != nil {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, abs, src, parser.SkipObjectResolution)
		if err != nil {
			continue // a file mid-edit may not parse; skip rather than guess
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name == nil {
				continue
			}
			startLine := fset.Position(fn.Pos()).Line
			endLine := fset.Position(fn.End()).Line
			if !overlaps(lines, startLine, endLine) {
				continue
			}
			namePos := fset.Position(fn.Name.Pos())
			key := relFile + "#" + fn.Name.Name
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, Symbol{
				File:    relFile,
				Name:    fn.Name.Name,
				DefLine: namePos.Line - 1,   // 1-based -> 0-based
				DefCol:  namePos.Column - 1, // 1-based -> 0-based
			})
		}
	}
	return out
}

// changedLinesByFile parses a unified diff into the set of NEW-side line
// numbers touched per file. It reads the `+++ b/<path>` file headers and the
// `@@ -a,b +c,d @@` hunk headers, then walks the hunk body counting new-side
// lines (context + additions advance the new-side counter; deletions do not).
// A pure-deletion hunk still marks the line where the deletion happened so the
// enclosing function is flagged.
func changedLinesByFile(diff string) map[string]map[int]bool {
	out := map[string]map[int]bool{}
	var curFile string
	var newLine int
	inHunk := false
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++ "):
			curFile = stripDiffPathPrefix(strings.TrimPrefix(line, "+++ "))
			inHunk = false
		case strings.HasPrefix(line, "--- "):
			// old-side header; the +++ that follows sets curFile
			inHunk = false
		case strings.HasPrefix(line, "@@"):
			newLine = parseHunkNewStart(line)
			inHunk = curFile != "" && newLine > 0
		case inHunk:
			if len(line) == 0 {
				// a blank body line is context (advances new side)
				markLine(out, curFile, newLine)
				newLine++
				continue
			}
			switch line[0] {
			case '+':
				markLine(out, curFile, newLine)
				newLine++
			case '-':
				// deletion: flag the current new-side line so the enclosing
				// function is still considered changed, but don't advance.
				markLine(out, curFile, newLine)
			case '\\':
				// "\ No newline at end of file" -- not a body line
			default: // ' ' context
				newLine++
			}
		}
	}
	return out
}

func markLine(out map[string]map[int]bool, file string, line int) {
	if file == "" || line <= 0 {
		return
	}
	if out[file] == nil {
		out[file] = map[int]bool{}
	}
	out[file][line] = true
}

// stripDiffPathPrefix turns "b/cmd/foo.go" (or "a/..") into "cmd/foo.go", and
// drops a trailing tab-delimited timestamp some diff formats append. "/dev/null"
// (a deletion's new side) becomes "" so it's ignored.
func stripDiffPathPrefix(p string) string {
	if tab := strings.IndexByte(p, '\t'); tab >= 0 {
		p = p[:tab]
	}
	p = strings.TrimSpace(p)
	if p == "/dev/null" {
		return ""
	}
	if strings.HasPrefix(p, "a/") || strings.HasPrefix(p, "b/") {
		p = p[2:]
	}
	return filepath.ToSlash(p)
}

// parseHunkNewStart reads the new-side start line from "@@ -a,b +c,d @@".
func parseHunkNewStart(hunk string) int {
	plus := strings.IndexByte(hunk, '+')
	if plus < 0 {
		return 0
	}
	rest := hunk[plus+1:]
	end := strings.IndexAny(rest, ", ")
	if end >= 0 {
		rest = rest[:end]
	}
	n, err := strconv.Atoi(rest)
	if err != nil {
		return 0
	}
	return n
}

func overlaps(lines map[int]bool, start, end int) bool {
	for l := range lines {
		if l >= start && l <= end {
			return true
		}
	}
	return false
}
