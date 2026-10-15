package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrivateExportPreservesExistingStudy(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "dataset.json")
	if err := os.WriteFile(old, []byte("existing evidence"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writePrivate(root, []byte("replacement")); err == nil {
		t.Fatal("accepted an existing evidence directory")
	}
	got, err := os.ReadFile(old)
	if err != nil || string(got) != "existing evidence" {
		t.Fatalf("modified old evidence: %v", err)
	}
}

func TestPrivateExportUsesNewDirectory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "run")
	data := []byte("{\"research_ready\":false}\n")
	if err := writePrivate(root, data); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(root, "dataset.json")
	got, err := os.ReadFile(f)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("export content: %v", err)
	}
	if runtime.GOOS != "windows" {
		for path, want := range map[string]os.FileMode{root: 0o700, f: 0o600} {
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != want {
				t.Fatalf("private permissions: %v", err)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(root, "dataset.json.tmp")); !os.IsNotExist(err) {
		t.Fatalf("unfinished export left behind: %v", err)
	}
}

func TestReadFrozenRejectsDirectoryAndOversize(t *testing.T) {
	root := t.TempDir()
	if _, err := readFrozen(root); err == nil {
		t.Fatal("accepted directory input")
	}
	path := filepath.Join(root, "oversize.json")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxSnapshotBytes + 1); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := readFrozen(path); err == nil {
		t.Fatal("accepted oversized snapshot")
	}
}
