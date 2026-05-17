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
