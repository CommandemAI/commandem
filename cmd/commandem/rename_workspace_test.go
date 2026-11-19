package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workspace"
)

// Owner report 2026-11-19: renaming a workspace member made it vanish from the
// active workspace because workspaces.json kept the old name.
func TestRenameCarriesWorkspaceAndGroupMembership(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_WORKSPACE", "")
	t.Setenv("COMMANDEM_ALL_WORKSPACES", "")
	cfg := registerQuickProject(t, "wsold")
	if _, err := registry.SaveGroup(registry.Group{Name: "grp", Members: []string{cfg.Name}}); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Create(workspace.Workspace{Name: "demo", Projects: []string{cfg.Name}}); err != nil {
		t.Fatal(err)
	}
	if err := workspace.SetActive("demo"); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "rename", "wsold", "wsnew"); code != 0 {
		t.Fatalf("rename: %d %s", code, out)
	}
	w, _ := workspace.Get("demo")
	if len(w.Projects) != 1 || w.Projects[0] != "wsnew" {
		t.Fatalf("workspace members = %v", w.Projects)
	}
	groups, _ := registry.LoadGroups()
	if len(groups) != 1 || groups[0].Members[0] != "wsnew" {
		t.Fatalf("group members = %+v", groups)
	}
	if _, out := execVerb(t, "ls"); !strings.Contains(out, "wsnew") {
		t.Errorf("ls with the workspace active lost the project:\n%s", out)
	}
}
