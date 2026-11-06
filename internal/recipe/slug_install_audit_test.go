package recipe

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAuditRecipeSaveUserRejectsTraversal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir, err := userDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../../victim", "../escape", "..", ".", "", "folder/name", `folder\name`} {
		if err := SaveUser(name, "fixture"); err == nil {
			t.Errorf("unsafe name %q accepted", name)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.md")); !os.IsNotExist(err) {
		t.Fatal("recipe escaped its directory")
	}
	if err := SaveUser("valid_recipe", "fixture"); err != nil {
		t.Fatalf("safe existing name rejected: %v", err)
	}
}
