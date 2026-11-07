package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAuditSyncUnlinkPreservesOtherMachinesSharedState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	orig := syncableFiles
	syncableFiles = []string{"agents.json"}
	defer func() { syncableFiles = orig }()
	local, other, shared := t.TempDir(), t.TempDir(), t.TempDir()
	dest := filepath.Join(shared, "agents.json")
	if err := os.WriteFile(dest, []byte("shared history"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{local, other} {
		if err := os.Symlink(dest, filepath.Join(dir, "agents.json")); err != nil {
			t.Fatal(err)
		}
	}
	if code := syncUnlink(local, shared); code != 0 {
		t.Fatalf("unlink exit=%d", code)
	}
	for _, path := range []string{dest, filepath.Join(local, "agents.json"), filepath.Join(other, "agents.json")} {
		b, err := os.ReadFile(path)
		if err != nil || string(b) != "shared history" {
			t.Errorf("unlink lost state at %s: %q %v", path, b, err)
		}
	}
	if _, err := os.Readlink(filepath.Join(local, "agents.json")); err == nil {
		t.Fatal("local machine still linked")
	}
}
