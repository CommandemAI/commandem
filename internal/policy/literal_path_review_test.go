package policy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalResourceFollowsLinkBeforeParent(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(outside, "subdir"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "subdir"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	literal := "link/../new.txt"
	if got, err := LocalResource(root, literal); err == nil {
		t.Errorf("outside literal was classified as %q", got)
	}
	if err := os.MkdirAll(filepath.Join(root, "inside", "subdir"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "inside", "subdir"), filepath.Join(root, "local")); err != nil {
		t.Fatal(err)
	}
	if got, err := LocalResource(root, "local/../new.txt"); err != nil || got != "inside/new.txt" {
		t.Errorf("inside literal resource=%q error=%v", got, err)
	}
	if got, err := LocalResource(root, "fresh/child/new.txt"); err != nil || got != "fresh/child/new.txt" {
		t.Errorf("new-parent healthy=%q error=%v", got, err)
	}
}
