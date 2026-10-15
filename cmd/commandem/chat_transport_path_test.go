package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestChatTransportPathCanonicalizesAncestorsWithoutCreatingState(t *testing.T) {
	t.Run("relative-refused", func(t *testing.T) {
		for _, path := range []string{"", ".", filepath.Join("relative", "vendor-state")} {
			if resolved, err := chatTransportPath(path); err == nil || resolved != "" {
				t.Fatalf("relative path admitted: resolved=%q err=%v", resolved, err)
			}
		}
	})

	t.Run("dangling-symlink-refused", func(t *testing.T) {
		root := t.TempDir()
		missingTarget := filepath.Join(root, "missing-target")
		alias := filepath.Join(root, "alias")
		if err := os.Symlink(missingTarget, alias); err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(alias)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("dangling-link treatment not established: info=%v err=%v", info, err)
		}
		if _, err := filepath.EvalSymlinks(alias); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("link target was not witnessed absent: %v", err)
		}
		if resolved, err := chatTransportPath(filepath.Join(alias, "vendor-state")); err == nil || resolved != "" {
			t.Fatalf("unresolved existing symlink admitted: resolved=%q err=%v", resolved, err)
		}
		if _, err := os.Lstat(missingTarget); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("path resolution created or changed the missing target: %v", err)
		}
	})

	t.Run("non-directory-ancestor-refused", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "regular-file")
		if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(file, "vendor-state")
		if _, err := os.Lstat(path); !errors.Is(err, syscall.ENOTDIR) {
			t.Fatalf("non-directory treatment not established: %v", err)
		}
		if resolved, err := chatTransportPath(path); err == nil || resolved != "" {
			t.Fatalf("non-directory ancestor admitted: resolved=%q err=%v", resolved, err)
		}
		if data, err := os.ReadFile(file); err != nil || string(data) != "fixture" {
			t.Fatalf("resolution modified the existing file: %v", err)
		}
	})

	t.Run("multiple-missing-components-use-physical-ancestor", func(t *testing.T) {
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		realParent := filepath.Join(root, "real-parent")
		if err := os.Mkdir(realParent, 0700); err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(root, "alias")
		// A relative target exercises ancestor resolution, not just path cleanup.
		if err := os.Symlink(filepath.Base(realParent), alias); err != nil {
			t.Fatal(err)
		}
		selected := filepath.Join(alias, "missing", "vendor-state")
		expected := filepath.Join(realParent, "missing", "vendor-state")
		if _, err := os.Lstat(selected); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("missing suffix treatment not established: %v", err)
		}
		resolved, err := chatTransportPath(selected)
		if err != nil || resolved != expected {
			t.Fatalf("missing suffix did not retain physical ancestor: resolved=%q want=%q err=%v", resolved, expected, err)
		}
		entries, err := os.ReadDir(realParent)
		if err != nil || len(entries) != 0 {
			t.Fatalf("identity resolution created provider state: entries=%v err=%v", entries, err)
		}
	})

	t.Run("retargeted-ancestor-changes-namespace", func(t *testing.T) {
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		first, second := filepath.Join(root, "first"), filepath.Join(root, "second")
		for _, parent := range []string{first, second} {
			if err := os.Mkdir(parent, 0700); err != nil {
				t.Fatal(err)
			}
		}
		alias := filepath.Join(root, "alias")
		if err := os.Symlink(first, alias); err != nil {
			t.Fatal(err)
		}
		selected := filepath.Join(alias, "vendor-state")
		before, err := chatTransportPath(selected)
		if err != nil || before != filepath.Join(first, "vendor-state") {
			t.Fatalf("first namespace incorrect: resolved=%q err=%v", before, err)
		}
		if err := os.Remove(alias); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(second, alias); err != nil {
			t.Fatal(err)
		}
		after, err := chatTransportPath(selected)
		if err != nil || after != filepath.Join(second, "vendor-state") || after == before {
			t.Fatalf("changed physical namespace collapsed: before=%q after=%q err=%v", before, after, err)
		}
	})
}
