package launcher

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Mission m-f3cedb8a: a coordinator lane's floor must let its Bash write the
// claude cwd file, the lane worktrees, the repo's git common dir and the
// SwiftPM and Go caches, and must still keep ~/.ssh unwritable.
func TestCoordinatorFloorRoots(t *testing.T) {
	real := t.TempDir()
	real, _ = filepath.EvalSymlinks(real)
	home := filepath.Join(real, "home")
	for _, d := range []string{".ssh", "Code/worktrees", "Code/Commandem/.git", "Library/org.swift.swiftpm", "Library/Caches/org.swift.swiftpm", "Library/Caches/go-build", "go/pkg/mod"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// A symlinked home spelling must resolve to the real path.
	link := filepath.Join(real, "homelink")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOCACHE", "")
	t.Setenv("GOMODCACHE", "")
	f := &Floor{}
	if err := f.AddCoordinatorRoots(link, filepath.Join(link, "Code/Commandem/.git")); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Code/worktrees", "Code/Commandem/.git", "Library/org.swift.swiftpm", "Library/Caches/org.swift.swiftpm", "Library/Caches/go-build", "go/pkg/mod"} {
		if !slices.Contains(f.Roots, filepath.Join(home, want)) {
			t.Errorf("roots %v missing %s", f.Roots, want)
		}
	}
	tmp, _ := filepath.EvalSymlinks("/tmp")
	found := false
	for _, p := range f.AllowPatterns {
		if strings.Contains(p, tmp+"/claude-") {
			found = true
		}
	}
	if !found {
		t.Errorf("allow patterns %v missing %s/claude-*", f.AllowPatterns, tmp)
	}
	// Control: ~/.ssh stays outside every root.
	ssh := filepath.Join(home, ".ssh")
	for _, r := range f.Roots {
		if r == home || strings.HasPrefix(ssh+"/", r+"/") {
			t.Errorf("root %s exposes ~/.ssh", r)
		}
	}
	// A git dir under ~/.ssh is refused, not granted.
	if err := (&Floor{}).AddCoordinatorRoots(link, filepath.Join(link, ".ssh")); err == nil {
		t.Error("git common dir under ~/.ssh was accepted")
	}
}

// Mission m-f3cedb8a: a primary-checkout floor gets the repository's own
// worktrees, never the whole ~/Code/worktrees, and refuses a root in ~/.ssh.
func TestPrimaryCheckoutFloorRoots(t *testing.T) {
	real, _ := filepath.EvalSymlinks(t.TempDir())
	home := filepath.Join(real, "home")
	for _, d := range []string{".ssh", "Code/worktrees/proj-a", "Code/worktrees/other-1", "Code/proj/.git"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GOCACHE", "")
	t.Setenv("GOMODCACHE", "")
	f := &Floor{}
	if err := f.AddPrimaryCheckoutRoots(home, filepath.Join(home, "Code/proj/.git"), []string{filepath.Join(home, "Code/worktrees/proj-a")}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Code/worktrees/proj-a", "Code/proj/.git"} {
		if !slices.Contains(f.Roots, filepath.Join(home, want)) {
			t.Errorf("roots %v missing %s", f.Roots, want)
		}
	}
	for _, r := range f.Roots {
		if r == filepath.Join(home, "Code/worktrees") || r == filepath.Join(home, "Code/worktrees/other-1") {
			t.Errorf("primary floor granted %s", r)
		}
	}
	if err := (&Floor{}).AddPrimaryCheckoutRoots(home, "", []string{filepath.Join(home, ".ssh")}); err == nil {
		t.Error("worktree under ~/.ssh was accepted")
	}
}
