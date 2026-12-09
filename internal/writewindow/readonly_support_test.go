package writewindow

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A sandboxed chat cannot create the lease's .lck file (write-windows/ is not
// one of its lane stores), but the pre-commit hook must still read the lease.
// A read-only directory reproduces the refusal: creating the lock file fails
// with a permission error, the same class the Seatbelt profile returns.
func TestCheckAndReadWorkWhenLockFileCannotBeCreated(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	dir := t.TempDir()
	s := New(dir)
	if _, err := s.HoldWithOptions("fixture", "another lane holds it", HoldOptions{TTL: 3600e9}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open("other", "ready for writes"); err != nil {
		t.Fatal(err)
	}
	locks, _ := filepath.Glob(filepath.Join(dir, "*.lck"))
	for _, l := range locks {
		if err := os.Remove(l); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}

	lease, err := s.Check("other")
	if err != nil || lease.State != Open {
		t.Fatalf("Check on an open window must pass without a lock file, got %+v, %v", lease, err)
	}
	if _, err := s.Check("fixture"); !errors.Is(err, ErrHeld) {
		t.Fatalf("Check on a held window must still refuse, got %v", err)
	}
	lease, err = s.Read("fixture")
	if err != nil || lease.State != Held {
		t.Fatalf("Read must report the held lease, got %+v, %v", lease, err)
	}
	// Writes keep their lock requirement: no silent unlocked transition.
	if _, err := s.Release("fixture", "done"); err == nil {
		t.Fatal("a release must still fail when the lock cannot be taken")
	}
}
