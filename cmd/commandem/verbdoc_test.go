package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// movedDocFiles are the root CLAUDE.md and the docs files its detailed
// sections moved to (2026-11-12 slimming). Path checks read all of them.
var movedDocFiles = []string{
	"../../CLAUDE.md",
	"../../docs/verb-index.md", "../../docs/agent-runtime.md",
	"../../docs/fleet-outpost.md", "../../docs/status-and-stream.md",
	"../../docs/render-performance.md", "../../docs/testing.md",
	"../../docs/contract-resilience.md", "../../docs/scope-and-positioning.md",
	"../../docs/dependencies-and-migrations.md", "../../docs/dev-workflow.md",
	"../../docs/experiments.md",
}

// TestDocPackagePathsResolve guards CLAUDE.md against PATH drift: every
// cmd/<pkg>/ and internal/<pkg>/ package path it cites must resolve to a real
// directory. This is the check the verb-NAME guard couldn't be: it's what let
// the pervasive cmd/polaris -> cmd/commandem rename drift sit undetected.
func TestDocPackagePathsResolve(t *testing.T) {
	var doc []byte
	for _, f := range movedDocFiles {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Skipf("%s not readable: %v", f, err)
		}
		doc = append(doc, b...)
	}
	re := regexp.MustCompile(`\b((?:cmd|internal)/[a-z][a-z0-9]*)\b`)
	// Prose shorthands that read like a path but aren't one ("the cmd/internal
	// split" = cmd vs internal). The only real cmd path is cmd/commandem.
	prose := map[string]bool{"cmd/internal": true}
	seen := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(string(doc), -1) {
		p := m[1]
		if seen[p] || prose[p] {
			continue
		}
		seen[p] = true
		if fi, err := os.Stat("../../" + p); err != nil || !fi.IsDir() {
			t.Errorf("CLAUDE.md or the docs moved from it cite %s/ but it is not a real directory (doc path drift)", p)
		}
	}
}

// TestEveryVerbDocumented asserts every registered verb name appears
// somewhere in docs/verb-index.md (the verb catalog moved out of CLAUDE.md), so the doc can't silently drift behind the
// ~80-verb surface (a committee-audit finding: over half were undocumented).
// The cobra tree is the source of truth; this just guards the doc against it.
//
// A small allowlist covers plumbing verbs that are intentionally not in the
// user-facing doc (shell completion, the hidden help command).
func TestEveryVerbDocumented(t *testing.T) {
	doc, err := os.ReadFile("../../docs/verb-index.md")
	if err != nil {
		t.Skipf("docs/verb-index.md not readable from test cwd: %v", err)
	}
	text := string(doc)

	undocOK := map[string]bool{
		"completion":    true, // shell completion plumbing
		"help":          true, // cobra's built-in
		"local-turn":    true, // hidden subprocess half of `chat --agent local` (phase 412)
		"provider-turn": true, // hidden subprocess half of `chat --agent api:<profile>` (phase 472)
	}

	var missing []string
	for _, c := range newRootCmd().Commands() {
		name := c.Name()
		// `__`-prefixed verbs are internal plumbing (e.g. the PreToolUse
		// permission hook), not part of the user-facing surface.
		if undocOK[name] || strings.HasPrefix(name, "__") {
			continue
		}
		// Match `commandem <verb>` or `<verb>` as a backticked/quoted token so
		// a substring of another word doesn't count as documented.
		if strings.Contains(text, "commandem "+name) ||
			strings.Contains(text, "`"+name+"`") ||
			strings.Contains(text, "\n"+name+" ") {
			continue
		}
		missing = append(missing, name)
	}
	if len(missing) > 0 {
		t.Errorf("%d verb(s) missing from docs/verb-index.md: %s\n"+
			"Document them (a one-line mention is enough) or add to the allowlist.",
			len(missing), strings.Join(missing, ", "))
	}
}
