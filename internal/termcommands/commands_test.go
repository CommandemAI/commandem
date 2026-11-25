package termcommands

import (
	"path/filepath"
	"testing"
	"time"
)

func TestPrivateCommandsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "commands.json")
	if err := Change(path, "Demo", "status", "git status", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	items, err := List(path, "Demo")
	if err != nil || len(items) != 1 || items[0].Command != "git status" {
		t.Fatalf("items=%v err=%v", items, err)
	}
	used := time.Now().UTC().Truncate(time.Second)
	if err := NoteUsed(path, "Demo", "status", used); err != nil {
		t.Fatal(err)
	}
	items, err = List(path, "Demo")
	if err != nil || len(items) != 1 || items[0].LastUsedAt == nil || !items[0].LastUsedAt.Equal(used) {
		t.Fatal("last-used timestamp was not recorded")
	}
	if err := Change(path, "Demo", "status", "", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	items, err = List(path, "Demo")
	if err != nil || len(items) != 0 {
		t.Fatalf("items=%v err=%v", items, err)
	}
}
