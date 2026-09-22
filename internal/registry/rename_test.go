package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenameProjectPreservesRoadmapAndComments(t *testing.T) {
	setHome(t)
	pdir := Dir()
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	// An entry with a comment, an agent field, and a roadmap mission -- exactly
	// the content Register() would drop but a line edit must keep.
	body := `# my notes
name = "Old Name"
working_dir = "~/Code/old"
agent = "codex"

[[phase]]
title = "Ship it"
status = "now"
`
	old := filepath.Join(pdir, Slug("Old Name")+".toml")
	if err := os.WriteFile(old, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := RenameProject("Old Name", "New Name"); err != nil {
		t.Fatalf("RenameProject: %v", err)
	}

	// Old file gone, new slug present.
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("old entry still present: %v", err)
	}
	newPath := filepath.Join(pdir, Slug("New Name")+".toml")
	got, err := os.ReadFile(newPath)
	if err != nil {
		t.Fatalf("read new entry: %v", err)
	}
	s := string(got)
	if !strings.Contains(s, `name = "New Name"`) {
		t.Errorf("name not updated:\n%s", s)
	}
	for _, want := range []string{"# my notes", `agent = "codex"`, "[[phase]]", `title = "Ship it"`} {
		if !strings.Contains(s, want) {
			t.Errorf("lost %q on rename:\n%s", want, s)
		}
	}
}

func TestRenameProjectUpdatesGroupMembership(t *testing.T) {
	setHome(t)
	pdir := Dir()
	_ = os.MkdirAll(pdir, 0o755)
	_ = os.WriteFile(filepath.Join(pdir, Slug("Alpha")+".toml"),
		[]byte("name = \"Alpha\"\nworking_dir = \"~/Code/a\"\n"), 0o644)

	if _, err := SaveGroup(Group{Name: "Team", Members: []string{"Alpha", "Beta"}}); err != nil {
		t.Fatal(err)
	}
	if err := RenameProject("Alpha", "Alpha2"); err != nil {
		t.Fatalf("RenameProject: %v", err)
	}
	g, ok, err := FindGroup("Team")
	if err != nil || !ok {
		t.Fatalf("FindGroup: %v ok=%v", err, ok)
	}
	joined := strings.Join(g.Members, ",")
	if strings.Contains(joined, "Alpha,") || joined == "Alpha" || strings.Contains(joined, ",Alpha") {
		t.Errorf("old name still in group: %v", g.Members)
	}
	if !contains(g.Members, "Alpha2") {
		t.Errorf("new name not in group: %v", g.Members)
	}
}

func TestRenameProjectRejectsCollisionAndMissing(t *testing.T) {
	setHome(t)
	pdir := Dir()
	_ = os.MkdirAll(pdir, 0o755)
	_ = os.WriteFile(filepath.Join(pdir, Slug("One")+".toml"), []byte("name = \"One\"\nworking_dir = \"~/1\"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(pdir, Slug("Two")+".toml"), []byte("name = \"Two\"\nworking_dir = \"~/2\"\n"), 0o644)

	if err := RenameProject("One", "Two"); err == nil {
		t.Error("expected collision error renaming One -> Two")
	}
	if err := RenameProject("Ghost", "Whatever"); err == nil {
		t.Error("expected error renaming a missing project")
	}
}

func TestSetProjectIconSetAndClear(t *testing.T) {
	setHome(t)
	pdir := Dir()
	_ = os.MkdirAll(pdir, 0o755)
	path := filepath.Join(pdir, Slug("Iconic")+".toml")
	_ = os.WriteFile(path, []byte("# keep me\nname = \"Iconic\"\nworking_dir = \"~/i\"\n\n[[phase]]\ntitle = \"P\"\n"), 0o644)

	if err := SetProjectIcon("Iconic", "🚀"); err != nil {
		t.Fatalf("set: %v", err)
	}
	got, _ := os.ReadFile(path)
	s := string(got)
	if !strings.Contains(s, `icon_emoji = "🚀"`) {
		t.Errorf("icon not set:\n%s", s)
	}
	for _, want := range []string{"# keep me", "[[phase]]"} {
		if !strings.Contains(s, want) {
			t.Errorf("lost %q:\n%s", want, s)
		}
	}
	if err := SetProjectIcon("Iconic", ""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	got, _ = os.ReadFile(path)
	if strings.Contains(string(got), "icon_emoji") {
		t.Errorf("icon not cleared:\n%s", string(got))
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
