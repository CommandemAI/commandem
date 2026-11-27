package claude

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const sibID = "11111111-2222-3333-4444-555555555555"

func putSession(t *testing.T, home, cwd, id, body string) string {
	t.Helper()
	dir := filepath.Join(home, "projects", EncodePath(cwd))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFindInHomesLocatesSessionUnderSiblingOnly(t *testing.T) {
	root := t.TempDir()
	a, b, c := filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(root, "c")
	cwd := "/work/proj"
	want := putSession(t, b, cwd, sibID, "{}\n")
	got := FindInHomes([]string{a, b, c}, []string{cwd}, sibID)
	if len(got) != 1 || got[0].Home != b || got[0].Path != want {
		t.Fatalf("got %+v, want one match in %s at %s", got, b, want)
	}
	if got := FindInHomes([]string{a, c}, []string{cwd}, sibID); len(got) != 0 {
		t.Fatalf("no sibling holds it, got %+v", got)
	}
	if got := FindInHomes([]string{b}, []string{cwd}, "../escape"); len(got) != 0 {
		t.Fatalf("invalid id must match nothing, got %+v", got)
	}
}

func TestCarryOverCopiesAndKeepsOriginal(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "old"), filepath.Join(root, "new")
	cwd := "/work/proj"
	p := putSession(t, src, cwd, sibID, "line1\n")
	loc := SessionLocation{Home: src, Path: p, WorkingDir: cwd}
	out, err := CarryOver(loc, dst, cwd)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "line1\n" {
		t.Fatalf("copy content = %q", b)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("original must remain: %v", err)
	}
	if _, ok := SessionPathAt(dst, cwd, sibID); !ok {
		t.Fatal("target account cannot see the carried session")
	}
	// Idempotent when identical.
	if _, err := CarryOver(loc, dst, cwd); err != nil {
		t.Fatalf("identical target must be accepted: %v", err)
	}
}

func TestCarryOverRefusesDifferentExistingTarget(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "old"), filepath.Join(root, "new")
	cwd := "/work/proj"
	p := putSession(t, src, cwd, sibID, "mine\n")
	other := putSession(t, dst, cwd, sibID, "different\n")
	_, err := CarryOver(SessionLocation{Home: src, Path: p, WorkingDir: cwd}, dst, cwd)
	if !errors.Is(err, ErrCarryConflict) {
		t.Fatalf("err = %v, want ErrCarryConflict", err)
	}
	if b, _ := os.ReadFile(other); string(b) != "different\n" {
		t.Fatal("existing target was overwritten")
	}
}
