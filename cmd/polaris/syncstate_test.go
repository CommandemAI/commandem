package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSyncableFilesList(t *testing.T) {
	// Verify the list is non-empty and contains expected entries.
	if len(syncableFiles) == 0 {
		t.Fatal("syncableFiles is empty")
	}
	found := map[string]bool{}
	for _, f := range syncableFiles {
		found[f] = true
	}
	if !found["state.json"] {
		t.Error("syncableFiles missing state.json")
	}
	if !found["agents.json"] {
		t.Error("syncableFiles missing agents.json")
	}
	if !found["notes/"] {
		t.Error("syncableFiles missing notes/")
	}
}

func TestICloudSyncDir(t *testing.T) {
	dir := iCloudSyncDir()
	if dir == "" {
		t.Skip("could not resolve home dir")
	}
	// Should contain the expected iCloud path components.
	if !filepath.IsAbs(dir) {
		t.Errorf("expected absolute path, got %q", dir)
	}
	if filepath.Base(dir) != "polaris-state" {
		t.Errorf("expected dir to end with polaris-state, got %q", filepath.Base(dir))
	}
}

func TestSyncSetupCreatesSymlinks(t *testing.T) {
	supportDir := t.TempDir()
	icloudDir := t.TempDir()

	// Create a source file in the support dir.
	if err := os.WriteFile(filepath.Join(supportDir, "state.json"), []byte(`{"test":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(supportDir, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(supportDir, "notes", "foo.md"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Temporarily override syncableFiles to just the two we created.
	origFiles := syncableFiles
	syncableFiles = []string{"state.json", "notes/"}
	defer func() { syncableFiles = origFiles }()

	code := syncSetup(supportDir, icloudDir)
	if code != 0 {
		t.Fatalf("syncSetup returned %d, want 0", code)
	}

	// Verify symlink for state.json.
	target, err := os.Readlink(filepath.Join(supportDir, "state.json"))
	if err != nil {
		t.Fatalf("state.json is not a symlink: %v", err)
	}
	if target != filepath.Join(icloudDir, "state.json") {
		t.Errorf("symlink target = %q, want %q", target, filepath.Join(icloudDir, "state.json"))
	}

	// Verify the file content was copied to iCloud.
	data, err := os.ReadFile(filepath.Join(icloudDir, "state.json"))
	if err != nil {
		t.Fatalf("read iCloud state.json: %v", err)
	}
	if string(data) != `{"test":1}` {
		t.Errorf("iCloud state.json content = %q, want %q", string(data), `{"test":1}`)
	}

	// Verify notes dir symlink.
	target, err = os.Readlink(filepath.Join(supportDir, "notes"))
	if err != nil {
		t.Fatalf("notes is not a symlink: %v", err)
	}
	if target != filepath.Join(icloudDir, "notes") {
		t.Errorf("notes symlink target = %q, want %q", target, filepath.Join(icloudDir, "notes"))
	}

	// Verify notes content was copied.
	data, err = os.ReadFile(filepath.Join(icloudDir, "notes", "foo.md"))
	if err != nil {
		t.Fatalf("read iCloud notes/foo.md: %v", err)
	}
	if string(data) != "hello" {
		t.Errorf("notes/foo.md content = %q, want %q", string(data), "hello")
	}
}

func TestSyncStatusDetectsLinked(t *testing.T) {
	supportDir := t.TempDir()
	icloudDir := t.TempDir()

	origFiles := syncableFiles
	syncableFiles = []string{"state.json"}
	defer func() { syncableFiles = origFiles }()

	// Create the iCloud file and symlink.
	if err := os.WriteFile(filepath.Join(icloudDir, "state.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(icloudDir, "state.json"), filepath.Join(supportDir, "state.json")); err != nil {
		t.Fatal(err)
	}

	// syncStatus should return 0 (it prints to stdout; we just verify no error).
	code := syncStatus(supportDir, icloudDir)
	if code != 0 {
		t.Fatalf("syncStatus returned %d, want 0", code)
	}
}

func TestSyncUnlinkCopiesBack(t *testing.T) {
	supportDir := t.TempDir()
	icloudDir := t.TempDir()

	origFiles := syncableFiles
	syncableFiles = []string{"state.json"}
	defer func() { syncableFiles = origFiles }()

	// Set up the linked state.
	if err := os.WriteFile(filepath.Join(icloudDir, "state.json"), []byte(`{"synced":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(icloudDir, "state.json"), filepath.Join(supportDir, "state.json")); err != nil {
		t.Fatal(err)
	}

	code := syncUnlink(supportDir, icloudDir)
	if code != 0 {
		t.Fatalf("syncUnlink returned %d, want 0", code)
	}

	// Verify it's no longer a symlink.
	_, err := os.Readlink(filepath.Join(supportDir, "state.json"))
	if err == nil {
		t.Fatal("state.json is still a symlink after unlink")
	}

	// Verify the file was copied back.
	data, err := os.ReadFile(filepath.Join(supportDir, "state.json"))
	if err != nil {
		t.Fatalf("read local state.json: %v", err)
	}
	if string(data) != `{"synced":true}` {
		t.Errorf("local state.json content = %q, want %q", string(data), `{"synced":true}`)
	}
}

func TestCopyFile(t *testing.T) {
	src := filepath.Join(t.TempDir(), "src.txt")
	dst := filepath.Join(t.TempDir(), "sub", "dst.txt")

	if err := os.WriteFile(src, []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := copyFile(src, dst); err != nil {
		t.Fatalf("copyFile: %v", err)
	}

	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read dst: %v", err)
	}
	if string(data) != "content" {
		t.Errorf("dst content = %q, want %q", string(data), "content")
	}
}

func TestCopyDir(t *testing.T) {
	srcDir := filepath.Join(t.TempDir(), "src")
	dstDir := filepath.Join(t.TempDir(), "dst")

	if err := os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "sub", "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := copyDir(srcDir, dstDir); err != nil {
		t.Fatalf("copyDir: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dstDir, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "a" {
		t.Errorf("a.txt = %q, want %q", string(data), "a")
	}

	data, err = os.ReadFile(filepath.Join(dstDir, "sub", "b.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "b" {
		t.Errorf("sub/b.txt = %q, want %q", string(data), "b")
	}
}
