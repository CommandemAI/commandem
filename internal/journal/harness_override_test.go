package journal

import (
	"context"
	"errors"
	"os"
	"testing"
)

// Root admission: harmless protectedJournalRoots seam + protectedDefaultDir RED
// shim that delegates to old defaultDir first, then replace shim with proposal.
// No real owner path is used even against the untreated implementation.
func TestAuditOverridePointingAtProtectedRootDoesNotExemptHarness(t *testing.T) {
	j := fixture(t)
	installSyntheticRoots(t, protectedRootSet{Roots: []string{j.Dir}, NativeKnown: true})
	t.Setenv("COMMANDEM_SNAPSHOT", "1")
	ops := j.fs()
	ops.guard = func(string) error { return nil }
	ops.isDefault = protectedDefaultDir
	// Go-test origin guard disabled ONLY within owned synthetic fixture; harness
	// fence must still return before its first attempted journal filesystem effect.
	ops.mkdirAll = func(string, os.FileMode) error { t.Fatal("missing harness fence reached filesystem"); return nil }
	j.ops = &ops
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, ErrTestOrigin) {
		t.Errorf("override escaped protected namespace harness refusal: %v", err)
	}
}
func TestAuditOwnedIsolatedOverrideRemainsAllowed(t *testing.T) {
	j := enabledFixture(t)
	installSyntheticRoots(t, protectedRootSet{Roots: []string{t.TempDir()}, NativeKnown: true})
	t.Setenv("COMMANDEM_SNAPSHOT", "1")
	if protectedDefaultDir(j.Dir) {
		t.Fatal("owned fixture falsely classified as protected startup namespace")
	}
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatalf("isolated harness refused: %v", err)
	}
}
