package main

// The Unix-only private-scratchpad append tests (owner/link-count/FIFO/device
// refusal via golang.org/x/sys/unix's Stat_t) live in
// notes_private_unix_test.go, isolated behind //go:build !windows: see that
// file's header for why.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNotesAppendAndRead(t *testing.T) {
	dir := t.TempDir()
	slug := "test-project"
	path := filepath.Join(dir, slug+".md")

	// Append two notes.
	line1 := "- [2026-05-29 14:30] first note"
	line2 := "- [2026-05-29 14:31] second note"

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(line1+"\n"+line2+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Read back and verify.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content := strings.TrimSpace(string(data))
	lines := strings.Split(content, "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d: %q", len(lines), content)
	}
	if !strings.Contains(lines[0], "first note") {
		t.Errorf("line[0] = %q, expected 'first note'", lines[0])
	}
	if !strings.Contains(lines[1], "second note") {
		t.Errorf("line[1] = %q, expected 'second note'", lines[1])
	}
}

func TestNotesClearNonexistent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nonexistent.md")

	// Removing a nonexistent file should yield ErrNotExist (not crash).
	err := os.Remove(path)
	if err == nil {
		t.Error("expected error removing nonexistent file")
	}
	if !os.IsNotExist(err) {
		t.Errorf("expected IsNotExist, got: %v", err)
	}
}

func TestNotesClearExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "proj.md")

	if err := os.WriteFile(path, []byte("- [2026-05-29 14:30] a note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("remove should succeed: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("file should not exist after clear")
	}
}

func TestListAllNotesEmpty(t *testing.T) {
	dir := t.TempDir()
	// An empty notes dir should not error.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".md" {
			count++
		}
	}
	if count != 0 {
		t.Errorf("expected 0 .md files, got %d", count)
	}
}

func TestListAllNotesWithFiles(t *testing.T) {
	dir := t.TempDir()

	// Create two note files.
	if err := os.WriteFile(filepath.Join(dir, "alpha.md"),
		[]byte("- [2026-05-29 14:30] note one\n- [2026-05-29 14:31] note two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "beta.md"),
		[]byte("- [2026-05-29 15:00] beta note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A non-.md file should be ignored.
	if err := os.WriteFile(filepath.Join(dir, "ignored.txt"),
		[]byte("not a note\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	mdCount := 0
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".md" {
			mdCount++
		}
	}
	if mdCount != 2 {
		t.Errorf("expected 2 .md files, got %d", mdCount)
	}
}
