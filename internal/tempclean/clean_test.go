package tempclean

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mk(t *testing.T, dir, name string, age time.Duration) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFindingsWarnOnEachLimitAndNameTheCleanup(t *testing.T) {
	tmp, clones, gob := t.TempDir(), t.TempDir(), t.TempDir()
	for i := 0; i < 6; i++ {
		mk(t, tmp, "e"+string(rune('a'+i)), 0)
		mk(t, clones, "c"+string(rune('a'+i)), 0)
	}
	if err := os.WriteFile(filepath.Join(gob, "blob"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	r := Scan(Env{TmpDir: tmp, CloneDir: clones, GoBuildDir: gob, Budget: time.Second})
	if got := r.Findings(Thresholds{TmpEntries: 100, Clones: 100, GoBuildBytes: 1 << 40}); len(got) != 0 {
		t.Fatalf("under every limit must be quiet, got %v", got)
	}
	got := r.Findings(Thresholds{TmpEntries: 5, Clones: 5, GoBuildBytes: 1024})
	if len(got) != 3 {
		t.Fatalf("want one finding per exceeded limit, got %v", got)
	}
	for _, want := range []string{"temp folder", "code_sign_clone", "Go build cache"} {
		if !strings.Contains(strings.Join(got, "|"), want) {
			t.Errorf("missing %q in %v", want, got)
		}
	}
	if !strings.Contains(CleanCommand, "--clean-temp") {
		t.Error("warnings must name the doctor cleanup")
	}
}

func TestCleanTempDryRunThenApplyKeepsNewestCloneAndForeignFiles(t *testing.T) {
	tmp, clones := t.TempDir(), t.TempDir()
	oldHome := mk(t, tmp, "commandem-cmd-test-home-1", 48*time.Hour)
	newHome := mk(t, tmp, "commandem-cmd-test-home-2", time.Minute)
	foreign := mk(t, tmp, "SomeOtherApp", 72*time.Hour)
	// a read-only module-cache style tree
	ro := filepath.Join(oldHome, "go", "pkg", "mod", "x")
	if err := os.MkdirAll(ro, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(oldHome, old, old); err != nil {
		t.Fatal(err)
	}
	c1 := mk(t, clones, "new", time.Minute)
	c2 := mk(t, clones, "mid", 30*time.Hour)
	c3 := mk(t, clones, "old", 60*time.Hour)
	e := Env{TmpDir: tmp, CloneDir: clones}
	now := time.Now()

	dry := CleanTemp(e, 24*time.Hour, false, now)
	if len(dry.Items) != 3 {
		t.Fatalf("dry-run plan = %v", dry.Items)
	}
	for _, p := range []string{oldHome, c1, c2, c3} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("dry-run must delete nothing: %v", err)
		}
	}
	done := CleanTemp(e, 24*time.Hour, true, now)
	if len(done.Failed) != 0 {
		t.Fatalf("failed: %v", done.Failed)
	}
	for _, gone := range []string{oldHome, c2, c3} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s should be removed", gone)
		}
	}
	for _, kept := range []string{newHome, foreign, c1} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s must stay: %v", kept, err)
		}
	}
}

func TestRemoveNewOnlyTouchesEntriesAfterSnapshot(t *testing.T) {
	dir := t.TempDir()
	mk(t, dir, "before", time.Hour)
	snap := Snapshot(dir)
	mk(t, dir, "mine", 0)
	if n := RemoveNew(dir, snap); n != 1 {
		t.Fatalf("removed %d", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "before")); err != nil {
		t.Error("pre-existing clone removed")
	}
}

func TestCloneDirForMatchesMacLayout(t *testing.T) {
	got := CloneDirFor("/var/folders/v1/abc/T/")
	if got != "/var/folders/v1/abc/X/com.google.Chrome.code_sign_clone" {
		t.Fatal(got)
	}
}

func TestDefaultEnvHonorsPrivateRootSeam(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_TEMPCLEAN_ROOT", root)
	e := DefaultEnv()
	if e.TmpDir != filepath.Join(root, "tmp") || e.GoBuildDir != filepath.Join(root, "go-build") {
		t.Fatalf("seam ignored: %+v", e)
	}
	if rep := Scan(e); rep.TmpEntries != 0 || rep.Clones != 0 {
		t.Fatalf("private root must scan empty: %+v", rep)
	}
}
