package main

import (
	"os"
	"strings"
	"testing"
)

// TestEveryVerbDocumented asserts every registered verb name appears
// somewhere in CLAUDE.md, so the doc can't silently drift behind the
// ~80-verb surface (a committee-audit finding: over half were undocumented).
// The cobra tree is the source of truth; this just guards the doc against it.
//
// A small allowlist covers plumbing verbs that are intentionally not in the
// user-facing doc (shell completion, the hidden help command).
func TestEveryVerbDocumented(t *testing.T) {
	doc, err := os.ReadFile("../../CLAUDE.md")
	if err != nil {
		t.Skipf("CLAUDE.md not readable from test cwd: %v", err)
	}
	text := string(doc)

	undocOK := map[string]bool{
		"completion": true, // shell completion plumbing
		"help":       true, // cobra's built-in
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
		t.Errorf("%d verb(s) missing from CLAUDE.md: %s\n"+
			"Document them (a one-line mention is enough) or add to the allowlist.",
			len(missing), strings.Join(missing, ", "))
	}
}
