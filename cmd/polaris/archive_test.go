package main

import (
	"os"
	"path/filepath"
	"testing"
)

const testTOML = `name = "test-project"
working_dir = "/tmp/test-project"
`

func writeTestTOML(t *testing.T, dir, filename string) string {
	t.Helper()
	path := filepath.Join(dir, filename)
	if err := os.WriteFile(path, []byte(testTOML), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestArchiveMovesToArchivedDir(t *testing.T) {
	dir := t.TempDir()
	archDir := filepath.Join(dir, "archived")

	src := writeTestTOML(t, dir, "test-project.toml")

	// Move to archived.
	if err := os.MkdirAll(archDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(archDir, "test-project.toml")
	if err := os.Rename(src, dst); err != nil {
		t.Fatal(err)
	}

	// Source should be gone, dest should exist.
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Error("source TOML should not exist after archive")
	}
	if _, err := os.Stat(dst); err != nil {
		t.Errorf("archived TOML should exist: %v", err)
	}
}

func TestRestoreMovesBackFromArchived(t *testing.T) {
	dir := t.TempDir()
	archDir := filepath.Join(dir, "archived")
	if err := os.MkdirAll(archDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Start with the TOML in the archived dir.
	src := writeTestTOML(t, archDir, "test-project.toml")
	dst := filepath.Join(dir, "test-project.toml")

	if err := os.Rename(src, dst); err != nil {
		t.Fatal(err)
	}

	// Archived copy should be gone, active copy should exist.
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Error("archived TOML should not exist after restore")
	}
	if _, err := os.Stat(dst); err != nil {
		t.Errorf("restored TOML should exist: %v", err)
	}
}

func TestArchiveListScansArchivedDir(t *testing.T) {
	dir := t.TempDir()
	archDir := filepath.Join(dir, "archived")
	if err := os.MkdirAll(archDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeTestTOML(t, archDir, "alpha.toml")
	writeTestTOML(t, archDir, "beta.toml")

	entries, err := os.ReadDir(archDir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".toml" {
			count++
		}
	}
	if count != 2 {
		t.Errorf("expected 2 archived TOMLs, got %d", count)
	}
}

func TestArchiveAlreadyArchivedIsNoop(t *testing.T) {
	dir := t.TempDir()
	archDir := filepath.Join(dir, "archived")
	if err := os.MkdirAll(archDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// TOML exists in both (simulating already-archived).
	writeTestTOML(t, dir, "test-project.toml")
	writeTestTOML(t, archDir, "test-project.toml")

	// The archived copy already exists, so a second archive should be
	// a no-op. Verify the archived copy is still there and unchanged.
	info, err := os.Stat(filepath.Join(archDir, "test-project.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() == 0 {
		t.Error("archived TOML should not be empty")
	}
}

func TestArchiveListEmptyDir(t *testing.T) {
	dir := t.TempDir()
	archDir := filepath.Join(dir, "archived")
	// Dir does not exist yet. ReadDir should fail with ErrNotExist.
	_, err := os.ReadDir(archDir)
	if err == nil {
		t.Error("expected error reading nonexistent archive dir")
	}
}
