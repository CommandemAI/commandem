package sandbox

import (
	"os"
	"path/filepath"
	"testing"
)

func TestApprovedRootsRejectRetargetedPath(t *testing.T) {
	fixture := t.TempDir()
	original := filepath.Join(fixture, "approved")
	sibling := filepath.Join(fixture, "sibling")
	for _, dir := range []string{original, sibling} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	roots, err := (WritableRootInputs{Project: original}).Canonical()
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateApprovedRoots(roots); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(original, original+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sibling, original); err != nil {
		t.Skipf("cannot create synthetic redirect: %v", err)
	}
	if err := ValidateApprovedRoots(roots); err == nil {
		t.Fatal("the redirected root remained eligible")
	}
	if Available() {
		if _, _, err := WrapWithApprovedRoots("/usr/bin/touch", nil, nil, roots, nil, false); err == nil {
			t.Fatal("the redirected root entered the Seatbelt profile")
		}
	}
}
