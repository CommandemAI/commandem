//go:build darwin

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWatermarkPhysicalSelectionPreservesLiteralLinkParent(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, "workspace")
	external := filepath.Join(home, "external")
	for _, p := range []string{root, filepath.Join(external, "nested")} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{filepath.Join(root, "x"), filepath.Join(external, "x")} {
		if err := os.WriteFile(p, []byte("owned fixture\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(external, "nested"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	// Never filepath.Join this literal: that would erase the treatment.
	literal := root + "/link/../x"
	resolved, err := watermarkPhysicalPath(literal)
	if err != nil || resolved != filepath.Join(external, "x") {
		t.Fatal("selection cleaned before following the link")
	}
	plain, err := watermarkPhysicalPath(filepath.Join(root, "x"))
	if err != nil || plain != filepath.Join(root, "x") {
		t.Fatal("plain selected file changed identity")
	}
}
