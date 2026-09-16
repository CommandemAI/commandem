package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseAgentFrontmatter_BlockDescription(t *testing.T) {
	src := `---
name: reviewer
description: |
  Reviews a diff against the project's CLAUDE.md, commandem.toml, and recent
  history. Surfaces inconsistencies, missing tests, and scope creep.
tools:
  - Read
  - Grep
model: claude-sonnet-4-6
---

# Reviewer

body
`
	got := parseAgentFrontmatter("/tmp/reviewer.md", []byte(src))
	if got.Name != "reviewer" {
		t.Errorf("Name = %q, want reviewer", got.Name)
	}
	if got.Model != "claude-sonnet-4-6" {
		t.Errorf("Model = %q", got.Model)
	}
	if got.Description == "" {
		t.Fatal("Description empty")
	}
	// The "|" block must have folded into a single description line
	// (the listing view collapses multi-line descriptions).
	if want := "Reviews a diff against the project's CLAUDE.md, commandem.toml, and recent history. Surfaces inconsistencies, missing tests, and scope creep."; got.Description != want {
		t.Errorf("Description = %q,\n want %q", got.Description, want)
	}
}

func TestParseAgentFrontmatter_InlineDescription(t *testing.T) {
	src := `---
name: tidy
description: cleans up imports and reformats
---

body
`
	got := parseAgentFrontmatter("/tmp/tidy.md", []byte(src))
	if got.Name != "tidy" || got.Description != "cleans up imports and reformats" {
		t.Errorf("got=%+v", got)
	}
	if got.Model != "" {
		t.Errorf("Model = %q, want empty (none given)", got.Model)
	}
}

func TestParseAgentFrontmatter_NoFrontmatterFallsBackToFilename(t *testing.T) {
	got := parseAgentFrontmatter("/tmp/lookup.md", []byte("# just a body\n"))
	// Fallback name = filename without .md so the listing view
	// still shows something useful for a malformed file.
	if got.Name != "lookup" {
		t.Errorf("Name = %q, want lookup (fallback)", got.Name)
	}
	if got.Description != "" {
		t.Errorf("Description = %q, want empty", got.Description)
	}
}

func TestParseAgentFrontmatter_UnknownKeysIgnored(t *testing.T) {
	// VS Code superset keys (handoffs, target, mcp-servers, hooks,
	// argument-hint, user-invocable) must not break or pollute the
	// shared-core fields. Claude's own runtime ignores unknowns
	// per the doctrine; commandem does the same.
	src := `---
name: hybrid
description: one-line
handoffs: [other-agent]
target: claude-code
mcp-servers:
  - foo
user-invocable: true
argument-hint: file-path
---
body
`
	got := parseAgentFrontmatter("/tmp/hybrid.md", []byte(src))
	if got.Name != "hybrid" || got.Description != "one-line" {
		t.Errorf("got=%+v", got)
	}
}

func TestLoadAgentFilesMissingDirIsNotAnError(t *testing.T) {
	// The common case during adoption: project exists but no
	// .claude/agents dir yet. Must yield a nil slice and nil err.
	dir := t.TempDir()
	files, err := loadAgentFiles(dir)
	if err != nil {
		t.Errorf("missing dir should not error: %v", err)
	}
	if files != nil {
		t.Errorf("missing dir should yield nil slice, got %v", files)
	}
}

func TestLoadAgentFilesSortsByName(t *testing.T) {
	dir := t.TempDir()
	agentsDir := filepath.Join(dir, ".claude", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Write files in non-alphabetical order; loadAgentFiles must
	// sort by parsed name so the listing view is reproducible.
	files := map[string]string{
		"zebra.md":    "---\nname: zebra\ndescription: z\n---\n",
		"alpha.md":    "---\nname: alpha\ndescription: a\n---\n",
		"middle.md":   "---\nname: middle\ndescription: m\n---\n",
		"ignored.txt": "this should not be picked up",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(agentsDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := loadAgentFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3 (ignored.txt must be skipped)", len(got))
	}
	want := []string{"alpha", "middle", "zebra"}
	for i, w := range want {
		if got[i].Name != w {
			t.Errorf("got[%d].Name = %q, want %q", i, got[i].Name, w)
		}
	}
}

func TestNormalizeAgentName(t *testing.T) {
	cases := map[string]string{
		"Commander":  "commander",
		"HAL 9000":   "hal-9000",
		"My_Helper!": "my-helper",
		"  spaced  ": "spaced",
		"a--b":       "a-b",
		"!!!":        "",
	}
	for in, want := range cases {
		if got := normalizeAgentName(in); got != want {
			t.Errorf("normalizeAgentName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRewriteAgentNameField(t *testing.T) {
	src := "---\nname: commander\ndescription: the orchestrator\nmodel: opus\n---\n\nname: not-this (in the body)\n"
	out, ok := rewriteAgentNameField(src, "hal-9000")
	if !ok {
		t.Fatal("expected a name line to be rewritten")
	}
	if !contains(out, "name: hal-9000") {
		t.Errorf("frontmatter name not rewritten:\n%s", out)
	}
	// The body's later "name:" line must be untouched (only frontmatter changes).
	if !contains(out, "name: not-this (in the body)") {
		t.Errorf("body name line must be preserved:\n%s", out)
	}
	// Description + model preserved byte for byte.
	if !contains(out, "description: the orchestrator") || !contains(out, "model: opus") {
		t.Errorf("other frontmatter fields must be preserved:\n%s", out)
	}
	// A file with no frontmatter name reports no change.
	if _, ok := rewriteAgentNameField("no frontmatter here", "x"); ok {
		t.Error("a file without a name field must report no change")
	}
}
