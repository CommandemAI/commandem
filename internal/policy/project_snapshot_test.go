package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mission m-9f0d252a: the per-session project [policy] pin mirrors the
// global one (global_snapshot_test.go).
func projectDir(t *testing.T, body string) string {
	t.Helper()
	snapshotEnv(t)
	d := t.TempDir()
	writeProject(t, d, body)
	return d
}

func writeProject(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("[policy]\n"+body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestProjectSnapshotKeepsStartDenyAskAndAddsNew(t *testing.T) {
	d := projectDir(t, "ask = ['make']\ndeny = ['rm']\n")
	s := SnapshotProject(d)
	writeProject(t, d, "ask = ['npm']\n")
	got := s.Load()
	if !hasEntry(got.Ask, "make") || !hasEntry(got.Ask, "npm") || !hasEntry(got.Deny, "rm") {
		t.Fatalf("deleting a rule mid-session must not loosen it; adding one tightens: ask %v deny %v", got.Ask, got.Deny)
	}
}

func TestProjectSnapshotAllowAdditionWaitsRemovalApplies(t *testing.T) {
	d := projectDir(t, "allow = ['git status']\n")
	s := SnapshotProject(d)
	writeProject(t, d, "allow = ['git push']\n")
	got := s.Load()
	if hasEntry(got.Allow, "git push") || hasEntry(got.Allow, "git status") {
		t.Fatalf("allow is the intersection of start and now: %v", got.Allow)
	}
}

func TestProjectSnapshotLiftNeedsStartAndNow(t *testing.T) {
	d := projectDir(t, "")
	s := SnapshotProject(d)
	writeProject(t, d, "unsafe_allow = ['ssh']\n")
	if got := s.Load(); hasEntry(got.UnsafeAllow, "ssh") {
		t.Fatalf("a lift added mid-session must not apply: %v", got.UnsafeAllow)
	}
}

func TestProjectSnapshotTakenOnInvalidFileStaysFailed(t *testing.T) {
	d := projectDir(t, "")
	if err := os.WriteFile(filepath.Join(d, "commandem.toml"), []byte("this is = not [valid toml"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := SnapshotProject(d)
	writeProject(t, d, "allow = ['make']\n")
	got := s.Load()
	if got.readErr == nil || !strings.Contains(got.readErr.Error(), "start a new session") {
		t.Fatalf("a session that started on an invalid project policy must stay failed, naming the fix: %v", got.readErr)
	}
	if hasEntry(got.Allow, "make") {
		t.Fatalf("the later file's allow must not apply: %v", got.Allow)
	}
}

func TestProjectSnapshotUnchangedFileIsTheFile(t *testing.T) {
	d := projectDir(t, "deny = ['rm']\nallow = ['make']\n")
	got := SnapshotProject(d).Load()
	if !hasEntry(got.Deny, "rm") || !hasEntry(got.Allow, "make") {
		t.Fatalf("an unchanged file must load as written: %+v", got)
	}
}
