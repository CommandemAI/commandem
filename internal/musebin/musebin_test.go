package musebin

import (
	"os"
	"path/filepath"
	"testing"
)

func fake(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "muse")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPathExplicitOverrideWinsAndNeverFallsBack(t *testing.T) {
	good := fake(t, t.TempDir())
	t.Setenv("COMMANDEM_MUSE_BIN", good)
	if Path() != good {
		t.Fatalf("Path = %q", Path())
	}
	t.Setenv("COMMANDEM_MUSE_BIN", filepath.Join(t.TempDir(), "absent"))
	t.Setenv("PATH", filepath.Dir(good))
	if Path() != "" {
		t.Fatal("an invalid explicit override must refuse, not fall back to PATH")
	}
	t.Setenv("COMMANDEM_MUSE_BIN", "relative/muse")
	if Path() != "" {
		t.Fatal("a relative override must be refused")
	}
}

func TestPathFindsPathThenFallbackDirs(t *testing.T) {
	t.Setenv("COMMANDEM_MUSE_BIN", "")
	onPath := fake(t, t.TempDir())
	t.Setenv("PATH", filepath.Dir(onPath))
	t.Setenv("COMMANDEM_MUSE_FALLBACK_DIRS", "")
	if Path() != onPath {
		t.Fatalf("Path = %q, want PATH hit", Path())
	}
	t.Setenv("PATH", t.TempDir())
	if Path() != "" {
		t.Fatal("empty fallback list must not find a real install")
	}
	dir := t.TempDir()
	want := fake(t, dir)
	t.Setenv("COMMANDEM_MUSE_FALLBACK_DIRS", dir)
	if Path() != want {
		t.Fatalf("Path = %q, want fallback hit %q", Path(), want)
	}
}
