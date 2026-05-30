package main

import (
	"testing"
)

func TestParseConventionalCommit(t *testing.T) {
	tests := []struct {
		subject   string
		wantType  string
		wantScope string
		wantDesc  string
		wantBreak bool
	}{
		{
			subject:   "feat(cli): add MCP server",
			wantType:  "feat",
			wantScope: "cli",
			wantDesc:  "add MCP server",
		},
		{
			subject:   "fix!: breaking change",
			wantType:  "fix",
			wantDesc:  "breaking change",
			wantBreak: true,
		},
		{
			subject:  "non-conventional message",
			wantType: "other",
			wantDesc: "non-conventional message",
		},
		{
			subject:  "refactor: no scope",
			wantType: "refactor",
			wantDesc: "no scope",
		},
		{
			subject:   "refactor!(cli): rename foo to bar",
			wantType:  "refactor",
			wantScope: "cli",
			wantDesc:  "rename foo to bar",
			wantBreak: true,
		},
		{
			subject:   "docs(claude): update CLAUDE.md",
			wantType:  "docs",
			wantScope: "claude",
			wantDesc:  "update CLAUDE.md",
		},
		{
			subject:  "chore: bump version",
			wantType: "chore",
			wantDesc: "bump version",
		},
	}
	for _, tt := range tests {
		t.Run(tt.subject, func(t *testing.T) {
			typ, scope, desc, brk := parseConventionalCommit(tt.subject)
			if typ != tt.wantType {
				t.Errorf("type = %q, want %q", typ, tt.wantType)
			}
			if scope != tt.wantScope {
				t.Errorf("scope = %q, want %q", scope, tt.wantScope)
			}
			if desc != tt.wantDesc {
				t.Errorf("desc = %q, want %q", desc, tt.wantDesc)
			}
			if brk != tt.wantBreak {
				t.Errorf("breaking = %v, want %v", brk, tt.wantBreak)
			}
		})
	}
}

func TestGroupCommits(t *testing.T) {
	commits := []parsedCommit{
		{Type: "feat", Description: "add foo"},
		{Type: "fix", Description: "fix bar"},
		{Type: "feat", Description: "add baz"},
		{Type: "refactor", Description: "clean up"},
		{Type: "fix", Description: "fix qux"},
	}
	groups := groupCommits(commits)

	if len(groups["feat"]) != 2 {
		t.Errorf("feat count = %d, want 2", len(groups["feat"]))
	}
	if len(groups["fix"]) != 2 {
		t.Errorf("fix count = %d, want 2", len(groups["fix"]))
	}
	if len(groups["refactor"]) != 1 {
		t.Errorf("refactor count = %d, want 1", len(groups["refactor"]))
	}
	if len(groups["chore"]) != 0 {
		t.Errorf("chore count = %d, want 0", len(groups["chore"]))
	}

	// Verify order within a bucket is preserved.
	if groups["feat"][0].Description != "add foo" {
		t.Errorf("feat[0] = %q, want %q", groups["feat"][0].Description, "add foo")
	}
	if groups["feat"][1].Description != "add baz" {
		t.Errorf("feat[1] = %q, want %q", groups["feat"][1].Description, "add baz")
	}
}
