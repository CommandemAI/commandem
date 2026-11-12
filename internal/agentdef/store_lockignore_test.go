package agentdef

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The lock file stays on disk (unlinking it under a waiter would break mutual
// exclusion), so the store hides it from git instead of leaving untracked noise.
func TestProjectLockFilesAreGitignored(t *testing.T) {
	repo := t.TempDir()
	store := OpenProject(repo)
	def := New("Lock Probe")
	data, err := EncodeWithSchemaRef(def, FormatTOML)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveProjectFormat(def.Slug, data, FormatTOML); err != nil {
		t.Fatal(err)
	}
	ignore, err := os.ReadFile(filepath.Join(store.Dir(), ".gitignore"))
	if err != nil || !strings.Contains(string(ignore), "*.lck") {
		t.Fatalf("expected a .gitignore covering *.lck, got %q (%v)", ignore, err)
	}
	// A hand-written .gitignore is never overwritten.
	custom := []byte("custom\n")
	if err := os.WriteFile(filepath.Join(store.Dir(), ".gitignore"), custom, 0o644); err != nil {
		t.Fatal(err)
	}
	def2 := New("Lock Probe Two")
	data2, _ := EncodeWithSchemaRef(def2, FormatTOML)
	if err := store.SaveProjectFormat(def2.Slug, data2, FormatTOML); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(store.Dir(), ".gitignore")); string(got) != string(custom) {
		t.Fatalf("existing .gitignore was modified: %q", got)
	}
}
