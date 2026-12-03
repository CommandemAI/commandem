package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func writeLaneRegistryProject(t *testing.T, name, dir, tags string) {
	t.Helper()
	regDir := registry.Dir()
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("name = %q\nworking_dir = %q\n%s", name, dir, tags)
	if err := os.WriteFile(filepath.Join(regDir, registry.Slug(name)+".toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The workbench is read from the registry (tag or worktrees/ folder), never
// from the spelling of a name: a project that merely looks like a workbench
// name is a main-checkout lane.
func TestAnnounceWorkbenchIdentityComesFromRegistry(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	writeLaneRegistryProject(t, "Lanebase", filepath.Join(root, "Lanebase"), "")
	writeLaneRegistryProject(t, "Lanebase-claude-4", filepath.Join(root, "worktrees", "lanebase-claude-4"), "tags = [\"agent-worktree\"]\n")
	writeLaneRegistryProject(t, "Lanebase-codex-2", filepath.Join(root, "worktrees", "lanebase-codex-2"), "")
	writeLaneRegistryProject(t, "Lanebase-notes", filepath.Join(root, "Lanebase-notes"), "")
	if id, ok := announceWorkbenchIdentity("Lanebase-claude-4"); !ok || id.Base != "Lanebase" || id.Slot != "claude-4" {
		t.Fatalf("tagged workbench: %+v %v", id, ok)
	}
	if id, ok := announceWorkbenchIdentity("Lanebase-codex-2"); !ok || id.Slot != "codex-2" {
		t.Fatalf("untagged worktrees/ lane: %+v %v", id, ok)
	}
	for _, name := range []string{"Lanebase", "Lanebase-notes", "Unregistered-claude-4"} {
		if id, ok := announceWorkbenchIdentity(name); ok {
			t.Fatalf("%s must stay a main-checkout lane: %+v", name, id)
		}
	}
}
