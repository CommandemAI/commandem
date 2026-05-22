package support

import (
	"path/filepath"
	"testing"
)

// os.UserHomeDir() honors $HOME on darwin/unix, so the whole package
// is testable via a temp HOME (the same override the store tests use).
func TestDirAndPathHonorHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	wantBase := filepath.Join(home, "Library", "Application Support", "polaris")
	if got := Dir(); got != wantBase {
		t.Errorf("Dir() = %q, want %q", got, wantBase)
	}
	if got := Path("agents.json"); got != filepath.Join(wantBase, "agents.json") {
		t.Errorf("Path(agents.json) = %q", got)
	}
	if got := Path("a", "b", "c"); got != filepath.Join(wantBase, "a", "b", "c") {
		t.Errorf("Path(a,b,c) = %q", got)
	}
	if got := Path(); got != wantBase {
		t.Errorf("Path() with no parts = %q, want %q", got, wantBase)
	}
	if got := LogDir(); got != filepath.Join(home, "Library", "Logs") {
		t.Errorf("LogDir() = %q", got)
	}
}

// Variadic Path must not alias or mutate a caller-provided slice (the
// implementation prepends base via append to a fresh slice).
func TestPathDoesNotMutateCallerSlice(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	parts := []string{"x", "y"}
	_ = Path(parts...)
	if parts[0] != "x" || parts[1] != "y" || len(parts) != 2 {
		t.Errorf("caller slice mutated: %v", parts)
	}
}

// TestDirIsUnderExpectedBase verifies the returned path ends with the
// polaris-specific suffix regardless of the home dir value.
func TestDirIsUnderExpectedBase(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	dir := Dir()
	want := filepath.Join("Library", "Application Support", "polaris")
	// Use Rel to confirm the relative path from home to dir is exactly the suffix.
	rel, err := filepath.Rel(home, dir)
	if err != nil {
		t.Fatalf("Rel(%q, %q): %v", home, dir, err)
	}
	if rel != want {
		t.Errorf("Dir() relative to HOME = %q, want %q", rel, want)
	}
}

// TestLogDirIsUnderExpectedBase verifies the log directory path.
func TestLogDirIsUnderExpectedBase(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	ld := LogDir()
	rel, err := filepath.Rel(home, ld)
	if err != nil {
		t.Fatalf("Rel: %v", err)
	}
	if rel != filepath.Join("Library", "Logs") {
		t.Errorf("LogDir() relative to HOME = %q, want Library/Logs", rel)
	}
}

// TestPathConsistentWithDir verifies that Path("x") ==
// filepath.Join(Dir(), "x") -- the two must agree.
func TestPathConsistentWithDir(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := Dir()
	if dir == "" {
		t.Fatal("Dir() returned empty")
	}
	got := Path("state.json")
	want := filepath.Join(dir, "state.json")
	if got != want {
		t.Errorf("Path(state.json) = %q, want %q (Dir()=%q)", got, want, dir)
	}
}

// TestPathNestedParts verifies that multi-part paths build correctly.
func TestPathNestedParts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	got := Path("projects", "polaris", "polaris.toml")
	want := filepath.Join(home, "Library", "Application Support", "polaris",
		"projects", "polaris", "polaris.toml")
	if got != want {
		t.Errorf("nested Path = %q, want %q", got, want)
	}
}

// TestDirIsAbsolute verifies the returned path is absolute (not
// relative), which is a safety invariant callers depend on.
func TestDirIsAbsolute(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := Dir()
	if dir == "" {
		t.Fatal("Dir() empty")
	}
	if !filepath.IsAbs(dir) {
		t.Errorf("Dir() = %q is not absolute", dir)
	}
}

// TestPathIsAbsolute verifies Path() returns an absolute path.
func TestPathIsAbsolute(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p := Path("foo")
	if p == "" {
		t.Fatal("Path() empty")
	}
	if !filepath.IsAbs(p) {
		t.Errorf("Path(foo) = %q is not absolute", p)
	}
}

// TestLogDirIsAbsolute verifies LogDir() returns an absolute path.
func TestLogDirIsAbsolute(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ld := LogDir()
	if ld == "" {
		t.Fatal("LogDir() empty")
	}
	if !filepath.IsAbs(ld) {
		t.Errorf("LogDir() = %q is not absolute", ld)
	}
}
