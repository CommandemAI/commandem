package icloud

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func write(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFindConflicts(t *testing.T) {
	dir := t.TempDir()
	// A real conflicted copy: chat.go + "chat 2.go".
	write(t, filepath.Join(dir, "chat.go"))
	write(t, filepath.Join(dir, "chat 2.go"))
	// Another, deeper, with a multi-digit suffix.
	write(t, filepath.Join(dir, "sub", "main.swift"))
	write(t, filepath.Join(dir, "sub", "main 10.swift"))
	// NOT a conflict: no un-numbered original exists.
	write(t, filepath.Join(dir, "lonely 2.py"))
	// NOT a conflict: inside a skipped dir even though the pattern matches.
	write(t, filepath.Join(dir, "node_modules", "pkg.js"))
	write(t, filepath.Join(dir, "node_modules", "pkg 2.js"))
	// NOT a conflict: inside a .nosync dir.
	write(t, filepath.Join(dir, ".build.nosync", "o.o"))
	write(t, filepath.Join(dir, ".build.nosync", "o 2.o"))
	// NOT a conflict: a normal file with a number but no space-digit pattern.
	write(t, filepath.Join(dir, "v2.go"))

	got, err := FindConflicts(dir)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, c := range got {
		paths = append(paths, c.Path)
	}
	sort.Strings(paths)
	want := []string{
		filepath.Join(dir, "chat 2.go"),
		filepath.Join(dir, "sub", "main 10.swift"),
	}
	if len(paths) != len(want) {
		t.Fatalf("got %v, want %v", paths, want)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Errorf("conflict[%d] = %q, want %q", i, paths[i], want[i])
		}
	}
	// The Original must point at the real file.
	for _, c := range got {
		if _, err := os.Stat(c.Original); err != nil {
			t.Errorf("Original %q should exist: %v", c.Original, err)
		}
	}
}

func TestRemove(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.go"))
	write(t, filepath.Join(dir, "a 2.go"))
	got, _ := FindConflicts(dir)
	if len(got) != 1 {
		t.Fatalf("expected 1 conflict, got %d", len(got))
	}
	if err := Remove(got[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(got[0].Path); !os.IsNotExist(err) {
		t.Error("conflict file should be gone after Remove")
	}
	if _, err := os.Stat(got[0].Original); err != nil {
		t.Error("Remove must not touch the original")
	}
}
