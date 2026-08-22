package registry

import (
	"os"
	"path/filepath"
	"testing"
)

// setHome points support.Dir() at a temp dir so the group registry
// (GroupsDir = ~/Library/Application Support/commandem/groups) writes
// under the test sandbox.
func setHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

func TestGroupSaveLoadRoundTrip(t *testing.T) {
	setHome(t)

	// No groups yet -> empty, not an error.
	if gs, err := LoadGroups(); err != nil || len(gs) != 0 {
		t.Fatalf("LoadGroups (empty) = %v, %v; want nil, nil", gs, err)
	}

	path, err := SaveGroup(Group{
		Name: "Personal", Emoji: "⭐", Description: "personal stack",
		Members: []string{"polaris", "beacon"},
	})
	if err != nil {
		t.Fatalf("SaveGroup: %v", err)
	}
	if filepath.Base(path) != "personal.toml" {
		t.Errorf("group file = %q, want personal.toml", filepath.Base(path))
	}

	gs, err := LoadGroups()
	if err != nil || len(gs) != 1 {
		t.Fatalf("LoadGroups = %v, %v; want 1 group", gs, err)
	}
	g := gs[0]
	if g.Name != "Personal" || g.Emoji != "⭐" || g.Description != "personal stack" {
		t.Errorf("group metadata round-trip mismatch: %+v", g)
	}
	if len(g.Members) != 2 || g.Members[0] != "polaris" || g.Members[1] != "beacon" {
		t.Errorf("members round-trip mismatch (order matters): %+v", g.Members)
	}
}

func TestSaveGroupDedupsMembers(t *testing.T) {
	setHome(t)
	if _, err := SaveGroup(Group{Name: "g", Members: []string{"a", "A", "b", "a"}}); err != nil {
		t.Fatal(err)
	}
	g, ok, err := FindGroup("g")
	if err != nil || !ok {
		t.Fatalf("FindGroup: %v, %v", ok, err)
	}
	if len(g.Members) != 2 || g.Members[0] != "a" || g.Members[1] != "b" {
		t.Errorf("dedup failed (first occurrence wins): %+v", g.Members)
	}
}

func TestAddMemberSingleParentMoves(t *testing.T) {
	setHome(t)
	if _, err := SaveGroup(Group{Name: "Old"}); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveGroup(Group{Name: "New"}); err != nil {
		t.Fatal(err)
	}
	if moved, err := AddMember("Old", "polaris"); err != nil || moved != "" {
		t.Fatalf("AddMember(Old) = %q, %v; want \"\", nil", moved, err)
	}
	// Re-adding to a different group must MOVE it, reporting the source.
	moved, err := AddMember("New", "polaris")
	if err != nil {
		t.Fatalf("AddMember(New): %v", err)
	}
	if moved != "Old" {
		t.Errorf("movedFrom = %q, want Old", moved)
	}
	// Old no longer lists it; New does; single-parent holds.
	if g, _, _ := GroupOf("polaris"); g != "New" {
		t.Errorf("GroupOf(polaris) = %q, want New", g)
	}
	old, _, _ := FindGroup("Old")
	if len(old.Members) != 0 {
		t.Errorf("Old should be empty after move, got %+v", old.Members)
	}
}

func TestAddMemberIdempotentSameGroup(t *testing.T) {
	setHome(t)
	if _, err := SaveGroup(Group{Name: "g"}); err != nil {
		t.Fatal(err)
	}
	_, _ = AddMember("g", "p")
	moved, err := AddMember("g", "p") // again
	if err != nil || moved != "" {
		t.Fatalf("re-add same group = %q, %v; want \"\", nil", moved, err)
	}
	g, _, _ := FindGroup("g")
	if len(g.Members) != 1 {
		t.Errorf("duplicate member added: %+v", g.Members)
	}
}

func TestAddMemberUnknownGroupErrors(t *testing.T) {
	setHome(t)
	if _, err := AddMember("nope", "p"); err == nil {
		t.Error("AddMember to a nonexistent group should error")
	}
}

func TestRemoveMemberAndGroupMap(t *testing.T) {
	setHome(t)
	if _, err := SaveGroup(Group{Name: "g", Members: []string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	if err := RemoveMember("g", "A"); err != nil { // case-insensitive
		t.Fatalf("RemoveMember: %v", err)
	}
	m, err := GroupMap()
	if err != nil {
		t.Fatal(err)
	}
	if _, in := m["a"]; in {
		t.Error("a should be removed from the group map")
	}
	if m["b"] != "g" {
		t.Errorf("GroupMap[b] = %q, want g", m["b"])
	}
}

func TestRenameGroupPreservesData(t *testing.T) {
	setHome(t)
	if _, err := SaveGroup(Group{Name: "Old", Emoji: "⭐", Description: "d", Members: []string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	if err := RenameGroup("Old", "New"); err != nil {
		t.Fatalf("RenameGroup: %v", err)
	}
	if _, ok, _ := FindGroup("Old"); ok {
		t.Error("old name still resolves after rename")
	}
	g, ok, _ := FindGroup("New")
	if !ok || g.Emoji != "⭐" || g.Description != "d" || len(g.Members) != 2 {
		t.Errorf("rename lost metadata/members: %+v", g)
	}
	// Renaming onto an existing different group must fail.
	if _, err := SaveGroup(Group{Name: "Taken"}); err != nil {
		t.Fatal(err)
	}
	if err := RenameGroup("New", "Taken"); err == nil {
		t.Error("rename onto an existing group should error")
	}
}

func TestUpdateGroupMeta(t *testing.T) {
	setHome(t)
	if _, err := SaveGroup(Group{Name: "G", Members: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateGroupMeta("G", "🎮", "games"); err != nil {
		t.Fatalf("UpdateGroupMeta: %v", err)
	}
	g, _, _ := FindGroup("G")
	if g.Emoji != "🎮" || g.Description != "games" || len(g.Members) != 1 {
		t.Errorf("meta update wrong (or lost members): %+v", g)
	}
}

func TestUpdateTags(t *testing.T) {
	setHome(t)
	dir := Dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	toml := "name = \"proj\"\nworking_dir = \"/tmp/proj\"\ncheck_command = \"x\"\ntags = [\"a\"]\n"
	if err := os.WriteFile(filepath.Join(dir, "proj.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpdateTags("proj", []string{"b", "B", "c"}); err != nil {
		t.Fatalf("UpdateTags: %v", err)
	}
	cfgs, _ := Load()
	var got []string
	for _, c := range cfgs {
		if c.Name == "proj" {
			got = c.Tags
		}
	}
	// Case-insensitive dedup, first wins: [b c]; the old "a" is replaced.
	if len(got) != 2 || got[0] != "b" || got[1] != "c" {
		t.Errorf("tags = %v, want [b c]", got)
	}
	if err := UpdateTags("nope", []string{"x"}); err == nil {
		t.Error("UpdateTags on an unregistered project should error")
	}
}

func TestDeleteGroupLeavesNoFile(t *testing.T) {
	setHome(t)
	if _, err := SaveGroup(Group{Name: "Temp", Members: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	path, err := DeleteGroup("Temp")
	if err != nil {
		t.Fatalf("DeleteGroup: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("group file still present after delete: %v", err)
	}
	if _, err := DeleteGroup("Temp"); err == nil {
		t.Error("deleting a missing group should error")
	}
}

func TestGroupRoadmapSource(t *testing.T) {
	setHome(t)
	if _, err := SaveGroup(Group{Name: "Portfolios", Members: []string{"origin", "fork"}}); err != nil {
		t.Fatalf("SaveGroup: %v", err)
	}

	// No source set yet -> no member shares.
	if src, shared, err := RoadmapSourceFor("fork"); err != nil || shared || src != "" {
		t.Fatalf("RoadmapSourceFor(no source) = %q,%v,%v; want \"\",false,nil", src, shared, err)
	}

	// Setting a member as source round-trips on disk.
	if err := SetGroupRoadmapSource("Portfolios", "origin"); err != nil {
		t.Fatalf("SetGroupRoadmapSource: %v", err)
	}
	if g, ok, _ := FindGroup("Portfolios"); !ok || g.RoadmapSource != "origin" {
		t.Fatalf("RoadmapSource after set = %q (ok=%v); want origin", g.RoadmapSource, ok)
	}

	// A non-source member shares the source; the source edits its own (no cycle).
	if src, shared, err := RoadmapSourceFor("fork"); err != nil || !shared || src != "origin" {
		t.Fatalf("RoadmapSourceFor(fork) = %q,%v,%v; want origin,true,nil", src, shared, err)
	}
	if src, shared, _ := RoadmapSourceFor("origin"); shared || src != "" {
		t.Fatalf("RoadmapSourceFor(origin) = %q,%v; want \"\",false", src, shared)
	}

	// A non-member is unaffected; a non-member source is refused.
	if _, shared, _ := RoadmapSourceFor("unrelated"); shared {
		t.Fatalf("RoadmapSourceFor(unrelated) shared=true; want false")
	}
	if err := SetGroupRoadmapSource("Portfolios", "stranger"); err == nil {
		t.Fatalf("SetGroupRoadmapSource(non-member) = nil; want error")
	}

	// Clearing restores independent roadmaps.
	if err := SetGroupRoadmapSource("Portfolios", ""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if _, shared, _ := RoadmapSourceFor("fork"); shared {
		t.Fatalf("after clear, fork still shared; want not shared")
	}
}
