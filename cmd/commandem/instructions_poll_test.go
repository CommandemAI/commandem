package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/instructions"
)

// The stream-tick pass baselines silently, then records a later outside edit.
func TestInstructionPassRecordsOutsideEdit(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	dir := filepath.Join(root, "proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	reg := filepath.Join(root, "support", "projects")
	if err := os.MkdirAll(reg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(reg, "proj.toml"), []byte("name = \"proj\"\nworking_dir = \""+dir+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	claude := filepath.Join(dir, "CLAUDE.md")
	if err := os.WriteFile(claude, []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runInstructionPass()
	if n := len(instructions.ReadEvents(instructions.DefaultPaths())); n != 0 {
		t.Fatalf("baseline pass raised %d events", n)
	}
	if err := os.WriteFile(claude, []byte("a\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(3 * time.Second)
	_ = os.Chtimes(claude, later, later)
	runInstructionPass()
	evs := instructions.ReadEvents(instructions.DefaultPaths())
	if len(evs) != 1 || evs[0].File != "CLAUDE.md" || evs[0].Alert {
		t.Fatalf("events = %+v", evs)
	}
}
