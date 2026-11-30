package registry

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMissionTrailerHintsNameEachChangedMission(t *testing.T) {
	repo := t.TempDir()
	dir := filepath.Join(repo, ".commandem", "roadmap", "missions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(id, body string) {
		if err := os.WriteFile(filepath.Join(dir, id+".toml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("m-aaaa1111", "a\n")
	write("m-bbbb2222", "b\n")
	before := SnapshotMissionFiles(repo)
	write("m-bbbb2222", "b2\n") // edited
	write("m-cccc3333", "c\n")  // added
	got := MissionTrailerHints(ChangedMissionIDs(before, SnapshotMissionFiles(repo)))
	want := []string{"commit with: Mission: m-bbbb2222", "commit with: Mission: m-cccc3333"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hints = %q, want %q", got, want)
	}
	if n := len(ChangedMissionIDs(before, before)); n != 0 {
		t.Fatalf("unchanged snapshot reported %d changes", n)
	}
}
