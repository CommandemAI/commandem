package main

import (
	"context"
	"testing"

	"github.com/CommandemAI/commandem/internal/workspace"
)

// CLAUDE.md: no surface may leak an out-of-workspace project. The inbox (and
// inbox --next, which walks it) had no workspace filter while snapshot.Fetch did.
func TestInboxIsScopedToTheActiveWorkspace(t *testing.T) {
	roleFixture(t, "")
	items := []inboxItem{{Kind: "approval", Project: "in-ws"}, {Kind: "review", Project: "out-of-ws"}, {Kind: "reminder", Project: ""}}
	if got := scopeInboxToWorkspace(context.Background(), items); len(got) != 3 {
		t.Fatalf("no workspace active: %d items, want all 3", len(got))
	}
	if err := workspace.Create(workspace.Workspace{Name: "focus", Projects: []string{"in-ws"}}); err != nil {
		t.Fatal(err)
	}
	if err := workspace.SetActive("focus"); err != nil {
		t.Fatal(err)
	}
	got := scopeInboxToWorkspace(context.Background(), items)
	if len(got) != 2 || got[0].Project != "in-ws" || got[1].Project != "" {
		t.Fatalf("scoped = %+v, want in-ws and the project-less item only", got)
	}
	t.Setenv("COMMANDEM_ALL_WORKSPACES", "1")
	if got := scopeInboxToWorkspace(context.Background(), items); len(got) != 3 {
		t.Fatalf("--all-workspaces bypass: %d items, want 3", len(got))
	}
}
