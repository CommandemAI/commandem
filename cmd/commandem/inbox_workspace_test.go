package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/snapshot"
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

func activateWorkspace(t *testing.T, w workspace.Workspace) {
	t.Helper()
	if err := workspace.Create(w); err != nil {
		t.Fatal(err)
	}
	if err := workspace.SetActive(w.Name); err != nil {
		t.Fatal(err)
	}
}

// Review 6: a scoped "nothing needs you" must disclose what the workspace hid.
func TestInboxDisclosesWhatTheWorkspaceHid(t *testing.T) {
	roleFixture(t, "")
	activateWorkspace(t, workspace.Workspace{Name: "focus", Projects: []string{"in-ws"}})
	ctx, n := withInboxHiddenCounter(context.Background())
	items := []inboxItem{{Kind: "approval", Project: "out-1"}, {Kind: "review", Project: "out-2"}, {Kind: "run", Project: "n1:remote", Node: "n1"}}
	got := scopeInboxToWorkspace(ctx, items)
	if len(got) != 0 || *n != 3 {
		t.Fatalf("kept %d hidden %d, want 0 kept 3 hidden (remote-node items are not members either)", len(got), *n)
	}
	res := waitingResult{OutOfWorkspace: 3}
	p := nextPayload(res, "")
	if p["out_of_workspace"] != 3 || p["line"] != "Nothing waiting in this workspace (3 more in other workspaces)." {
		t.Fatalf("payload = %v / %v", p["out_of_workspace"], p["line"])
	}
	if l := nextLineWithHidden("1 of 2: why", 2, 3); l != "1 of 2: why (3 more in other workspaces)" {
		t.Fatalf("line = %q", l)
	}
	if inboxHiddenSuffix(0) != "" || inboxHiddenSuffix(2) == "" {
		t.Fatal("plain inbox suffix wrong")
	}
	if p := nextPayload(waitingResult{}, ""); p["out_of_workspace"] != 0 || p["line"] != "Nothing is waiting on you." {
		t.Fatalf("no-workspace payload changed: %v %v", p["out_of_workspace"], p["line"])
	}
}

// A smartgroup workspace whose snapshot cannot be read keeps only explicit
// members (fail closed); with the snapshot it adds the expression's matches.
func TestInboxSmartgroupWorkspaceFailsClosed(t *testing.T) {
	roleFixture(t, "")
	activateWorkspace(t, workspace.Workspace{Name: "sg", Projects: []string{"explicit"}, Smartgroup: "dirty"})
	items := []inboxItem{{Project: "explicit"}, {Project: "by-expr"}, {Project: "outside"}}
	old := inboxSnapshotFetch
	defer func() { inboxSnapshotFetch = old }()
	inboxSnapshotFetch = func(context.Context) (*snapshot.Snapshot, error) { return nil, errors.New("boom") }
	if got := scopeInboxToWorkspace(context.Background(), items); len(got) != 1 || got[0].Project != "explicit" {
		t.Fatalf("snapshot failure leaked: %+v", got)
	}
	inboxSnapshotFetch = func(context.Context) (*snapshot.Snapshot, error) {
		return &snapshot.Snapshot{Projects: []project.Project{{Name: "by-expr"}}}, nil
	}
	if got := scopeInboxToWorkspace(context.Background(), items); len(got) != 2 {
		t.Fatalf("expression match missing: %+v", got)
	}
}

// A theater workspace shows exactly the projects whose Campaign declares that
// theater, and hides (and counts) the rest.
func TestInboxTheaterWorkspaceScopesToTheaterMembers(t *testing.T) {
	dir := roleFixture(t, "")
	manifest := "name = \"role-fixture\"\n\n[[campaign]]\ntitle = \"Web\"\ntheater = \"web\"\n"
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "role-fixture", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	activateWorkspace(t, workspace.Workspace{Name: "th", Theater: "web"})
	ctx, n := withInboxHiddenCounter(context.Background())
	got := scopeInboxToWorkspace(ctx, []inboxItem{{Project: "role-fixture"}, {Project: "other"}, {Project: ""}})
	if len(got) != 2 || got[0].Project != "role-fixture" || *n != 1 {
		t.Fatalf("got %+v hidden %d, want role-fixture and the project-less item, 1 hidden", got, *n)
	}
}
