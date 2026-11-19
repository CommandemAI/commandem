package workspace

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
)

func iso(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_WORKSPACE", "")
	t.Setenv("COMMANDEM_ALL_WORKSPACES", "")
}

func projs(names ...string) []project.Project {
	out := make([]project.Project, len(names))
	for i, n := range names {
		out[i] = project.Project{Name: n}
	}
	return out
}

func TestCreateListActivateFilter(t *testing.T) {
	iso(t)
	if err := Create(Workspace{Name: "client-x", Projects: []string{"alpha", "beta"}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	// Duplicate name refused.
	if err := Create(Workspace{Name: "Client-X"}); err == nil {
		t.Error("duplicate workspace name (case-insensitive) should be refused")
	}
	// No active workspace => filter is a pass-through.
	all := projs("alpha", "beta", "gamma")
	if got := FilterProjects(all, nil); len(got) != 3 {
		t.Errorf("no active workspace should pass all through, got %d", len(got))
	}
	// Activate => filter narrows to members only.
	if err := SetActive("client-x"); err != nil {
		t.Fatalf("set active: %v", err)
	}
	got := FilterProjects(all, nil)
	if len(got) != 2 || got[0].Name != "alpha" || got[1].Name != "beta" {
		t.Errorf("active workspace should show only members, got %v", names(got))
	}
	// The env bypass overrides the persisted active.
	t.Setenv("COMMANDEM_ALL_WORKSPACES", "1")
	if got := FilterProjects(all, nil); len(got) != 3 {
		t.Errorf("--all-workspaces bypass should show all, got %d", len(got))
	}
	t.Setenv("COMMANDEM_ALL_WORKSPACES", "")
	// COMMANDEM_WORKSPACE env overrides the persisted active.
	if err := Create(Workspace{Name: "infra", Projects: []string{"gamma"}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_WORKSPACE", "infra")
	if got := FilterProjects(all, nil); len(got) != 1 || got[0].Name != "gamma" {
		t.Errorf("COMMANDEM_WORKSPACE should override persisted active, got %v", names(got))
	}
}

func TestSmartgroupMembership(t *testing.T) {
	iso(t)
	// A smartgroup-only workspace: membership decided by the exprMatch callback.
	if err := Create(Workspace{Name: "dirty-only", Smartgroup: "dirty"}); err != nil {
		t.Fatal(err)
	}
	if err := SetActive("dirty-only"); err != nil {
		t.Fatal(err)
	}
	all := projs("a", "b", "c")
	// exprMatch: only "b" matches.
	got := FilterProjects(all, func(expr string, p project.Project) bool { return p.Name == "b" })
	if len(got) != 1 || got[0].Name != "b" {
		t.Errorf("smartgroup membership should keep only matches, got %v", names(got))
	}
	// A nil exprMatch (facts unavailable) yields no expression members.
	if got := FilterProjects(all, nil); len(got) != 0 {
		t.Errorf("nil exprMatch on a smartgroup-only workspace should match nothing, got %v", names(got))
	}
}

func TestAddRemoveAndDelete(t *testing.T) {
	iso(t)
	Create(Workspace{Name: "w", Projects: []string{"a"}})
	if err := AddProject("w", "b"); err != nil {
		t.Fatal(err)
	}
	if err := AddProject("w", "b"); err != nil { // idempotent
		t.Fatal(err)
	}
	w, _ := Get("w")
	if len(w.Projects) != 2 {
		t.Errorf("add should be idempotent, got %v", w.Projects)
	}
	if err := RemoveProject("w", "a"); err != nil {
		t.Fatal(err)
	}
	w, _ = Get("w")
	if len(w.Projects) != 1 || w.Projects[0] != "b" {
		t.Errorf("remove failed, got %v", w.Projects)
	}
	// Deleting the active workspace clears active.
	SetActive("w")
	if err := Delete("w"); err != nil {
		t.Fatal(err)
	}
	if ActiveName() != "" {
		t.Error("deleting the active workspace should clear active")
	}
	if _, ok := Get("w"); ok {
		t.Error("workspace should be gone after delete")
	}
}

func TestSetActiveUnknownRefused(t *testing.T) {
	iso(t)
	if err := SetActive("nope"); err == nil {
		t.Error("activating a non-existent workspace should error")
	}
}

func names(ps []project.Project) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Name
	}
	return out
}

func TestRenameKeepsMembersAndActivePointer(t *testing.T) {
	iso(t)
	if err := Create(Workspace{Name: "old", Projects: []string{"alpha"}, ScopeMemory: true}); err != nil {
		t.Fatal(err)
	}
	if err := Create(Workspace{Name: "other", Projects: []string{"beta"}}); err != nil {
		t.Fatal(err)
	}
	if err := SetActive("old"); err != nil {
		t.Fatal(err)
	}
	was, err := Rename("OLD", "fresh")
	if err != nil || !was {
		t.Fatalf("rename = (%v, %v), want active true", was, err)
	}
	if _, ok := Get("old"); ok {
		t.Error("old name should be gone")
	}
	w, ok := Get("fresh")
	if !ok || len(w.Projects) != 1 || w.Projects[0] != "alpha" || !w.ScopeMemory {
		t.Errorf("renamed workspace lost fields: %+v", w)
	}
	if _, active, _ := List(); active != "fresh" {
		t.Errorf("active pointer = %q, want fresh", active)
	}
	// Renaming a non-active workspace leaves the pointer alone.
	was, err = Rename("other", "other2")
	if err != nil || was {
		t.Fatalf("rename other = (%v, %v)", was, err)
	}
	if _, active, _ := List(); active != "fresh" {
		t.Errorf("active pointer moved to %q", active)
	}
}

func TestRenameRefusals(t *testing.T) {
	iso(t)
	_ = Create(Workspace{Name: "a", Projects: []string{"x"}})
	_ = Create(Workspace{Name: "b", Projects: []string{"y"}})
	if _, err := Rename("a", "B"); err == nil {
		t.Error("renaming onto an existing name (case-insensitive) must be refused")
	}
	if _, err := Rename("missing", "z"); err == nil {
		t.Error("renaming an unknown workspace must be refused")
	}
	if _, err := Rename("a", "  "); err == nil {
		t.Error("empty new name must be refused")
	}
	// Case-only change of its own name is allowed.
	if _, err := Rename("a", "A"); err != nil {
		t.Errorf("case-only rename refused: %v", err)
	}
}

func TestRenameProjectCarriesMembership(t *testing.T) {
	iso(t)
	_ = Create(Workspace{Name: "demo", Projects: []string{"McBotem", "zeta"}})
	_ = Create(Workspace{Name: "other", Projects: []string{"mcbotem", "AgenticBot"}})
	_ = Create(Workspace{Name: "untouched", Projects: []string{"zeta"}})
	_ = SetActive("demo")

	changed, err := RenameProject("McBotem", "AgenticBot")
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 2 {
		t.Fatalf("changed = %v, want demo and other", changed)
	}
	w, _ := Get("demo")
	if len(w.Projects) != 2 || w.Projects[0] != "AgenticBot" || w.Projects[1] != "zeta" {
		t.Errorf("demo members = %v", w.Projects)
	}
	o, _ := Get("other")
	if len(o.Projects) != 1 || o.Projects[0] != "AgenticBot" {
		t.Errorf("rename onto an existing member must not duplicate: %v", o.Projects)
	}
	// The active workspace still shows the renamed project.
	got := FilterProjects(projs("AgenticBot", "zeta", "beta"), nil)
	if len(got) != 2 || got[0].Name != "AgenticBot" {
		t.Errorf("active workspace lost the renamed project: %v", names(got))
	}
	if c, err := RenameProject("nope", "x"); err != nil || len(c) != 0 {
		t.Errorf("unreferenced rename should be a no-op: %v %v", c, err)
	}
}

func TestStaleMembersReportsOrphanWithCandidate(t *testing.T) {
	iso(t)
	_ = Create(Workspace{Name: "demo", Projects: []string{"McBotem", "alpha", "gone"}})
	ps := []project.Project{
		{Name: "AgenticBot", WorkingDir: "/x/Code/McBotem"},
		{Name: "alpha", WorkingDir: "/x/alpha"},
	}
	got := StaleMembers(ps)
	if len(got) != 2 {
		t.Fatalf("stale = %+v", got)
	}
	by := map[string]StaleMember{}
	for _, s := range got {
		by[s.Member] = s
	}
	if by["McBotem"].Candidate != "AgenticBot" {
		t.Errorf("candidate = %+v", by["McBotem"])
	}
	if by["gone"].Candidate != "" {
		t.Errorf("no candidate expected: %+v", by["gone"])
	}
}
