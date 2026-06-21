package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/example-org/private-repo/internal/registry"
)

// registerForTest writes a real registry TOML under the (HOME-redirected)
// registry dir so resolveConfig/cmdArchive operate on actual state, not a
// stand-in. Returns the active TOML path.
func registerForTest(t *testing.T, name, workingDir string) string {
	t.Helper()
	regDir := registry.Dir()
	if regDir == "" {
		t.Fatal("registry.Dir() empty (HOME not redirected?)")
	}
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(regDir, registry.Slug(name)+".toml")
	toml := fmt.Sprintf("name = %q\nworking_dir = %q\n", name, workingDir)
	if err := os.WriteFile(path, []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestArchiveRoundTrip drives the REAL cmdArchive: archive moves the active
// TOML into projects/archived/, --restore moves it back. (The prior tests
// only exercised os.Rename and would pass even if cmdArchive were broken.)
func TestArchiveRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wd := t.TempDir()
	active := registerForTest(t, "archtest", wd)

	if code := cmdArchive([]string{"archtest"}); code != 0 {
		t.Fatalf("archive returned exit %d, want 0", code)
	}
	if _, err := os.Stat(active); !os.IsNotExist(err) {
		t.Error("active TOML should be gone after archive")
	}
	archived := filepath.Join(registry.ArchiveDir(), registry.Slug("archtest")+".toml")
	if _, err := os.Stat(archived); err != nil {
		t.Fatalf("archived TOML should exist: %v", err)
	}

	// Restore (flags BEFORE the positional: cmdArchive's inner stdlib flag
	// parser stops at the first non-flag).
	if code := cmdArchive([]string{"--restore", "archtest"}); code != 0 {
		t.Fatalf("restore returned exit %d, want 0", code)
	}
	if _, err := os.Stat(active); err != nil {
		t.Errorf("active TOML should be restored: %v", err)
	}
	if _, err := os.Stat(archived); !os.IsNotExist(err) {
		t.Error("archived TOML should be gone after restore")
	}
}

// Archiving an already-archived project is a no-op (exit 0, archived copy
// untouched), not an error.
func TestArchiveAlreadyArchivedNoop(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wd := t.TempDir()
	registerForTest(t, "dup", wd)
	if code := cmdArchive([]string{"dup"}); code != 0 {
		t.Fatalf("first archive returned %d", code)
	}
	// Re-create the active TOML, then archive again -> should report
	// already-archived (0) and leave the archived copy in place.
	registerForTest(t, "dup", wd)
	if code := cmdArchive([]string{"dup"}); code != 0 {
		t.Fatalf("second archive returned %d, want 0 (already archived)", code)
	}
	archived := filepath.Join(registry.ArchiveDir(), registry.Slug("dup")+".toml")
	if _, err := os.Stat(archived); err != nil {
		t.Errorf("archived copy should still exist: %v", err)
	}
}

// --list returns 0 and doesn't error on an empty/missing archive dir.
func TestArchiveListEmpty(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if code := cmdArchive([]string{"--list"}); code != 0 {
		t.Errorf("archive --list on empty archive returned %d, want 0", code)
	}
}
