package gemini

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestCwdActivity_ScanFindsFreshestPerCwd mirrors codex's: two projects,
// one with two session files (a newer and an older) -- Scan must report
// the freshest mtime per resolved cwd.
func TestCwdActivity_ScanFindsFreshestPerCwd(t *testing.T) {
	home := t.TempDir()
	wdA := filepath.Join(home, "Code", "a")
	wdB := filepath.Join(home, "Code", "b")

	setupProject := func(name, cwd string) string {
		hist := filepath.Join(home, ".gemini", "history", name)
		if err := os.MkdirAll(hist, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(hist, ".project_root"), []byte(cwd+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		chats := filepath.Join(home, ".gemini", "tmp", name, "chats")
		if err := os.MkdirAll(chats, 0o755); err != nil {
			t.Fatal(err)
		}
		return chats
	}
	writeSession := func(chats, name string, mtime time.Time) {
		path := filepath.Join(chats, name)
		if err := os.WriteFile(path, []byte(`{"sessionId":"s","kind":"chat"}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}

	older := time.Date(2026, 6, 20, 9, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 6, 20, 11, 0, 0, 0, time.UTC)

	chatsA := setupProject("proja", wdA)
	writeSession(chatsA, "session-1.jsonl", older)
	writeSession(chatsA, "session-2.jsonl", newer) // freshest for A

	chatsB := setupProject("projb", wdB)
	writeSession(chatsB, "session-1.jsonl", older)

	got := NewCwdActivity().Scan(filepath.Join(home, ".gemini"))

	if gotA := got[filepath.Clean(wdA)]; !gotA.Equal(newer) {
		t.Errorf("A activity = %v, want freshest %v", gotA, newer)
	}
	if gotB := got[filepath.Clean(wdB)]; !gotB.Equal(older) {
		t.Errorf("B activity = %v, want %v", gotB, older)
	}
}

// TestCwdActivity_CachedSecondScanNoReread: a project's ".project_root"
// marker is resolved once per project NAME, never per session file -- so a
// project with many session files (and an actively-growing one) must cost
// exactly one marker read total, no matter how many times Scan runs.
func TestCwdActivity_CachedSecondScanNoReread(t *testing.T) {
	home := t.TempDir()
	wd := filepath.Join(home, "Code", "proj")
	hist := filepath.Join(home, ".gemini", "history", "myproj")
	if err := os.MkdirAll(hist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hist, ".project_root"), []byte(wd+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	chats := filepath.Join(home, ".gemini", "tmp", "myproj", "chats")
	if err := os.MkdirAll(chats, 0o755); err != nil {
		t.Fatal(err)
	}
	sessPath := filepath.Join(chats, "session-1.jsonl")
	if err := os.WriteFile(sessPath, []byte(`{"sessionId":"s"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	reads := 0
	countingRead := func(dir string) string {
		reads++
		return readProjectRoot(dir)
	}

	c := NewCwdActivity()
	root := filepath.Join(home, ".gemini")
	first := c.scan(root, filepath.WalkDir, countingRead)
	if reads != 1 {
		t.Fatalf("first scan performed %d marker reads, want 1", reads)
	}
	if first[filepath.Clean(wd)].IsZero() {
		t.Fatalf("first scan missing cwd entry: %+v", first)
	}

	// A second, actively-written session file appears (the common live-chat
	// case); the marker must still not be re-read.
	if err := os.WriteFile(filepath.Join(chats, "session-2.jsonl"), []byte(`{"sessionId":"s2"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	second := c.scan(root, filepath.WalkDir, countingRead)
	if reads != 1 {
		t.Errorf("second scan performed %d marker reads, want still 1 (project-cached)", reads)
	}
	if second[filepath.Clean(wd)].IsZero() {
		t.Fatalf("second scan lost the cached cwd entry: %+v", second)
	}
}

// --- Disk persistence (coordinator follow-up, 2026-10-13): mirrors
// codex's activity_test.go additions exactly -- see that file's comment
// for the full trigger. ---

// TestLoadCwdActivity_PersistedCacheSurvivesAcrossProcesses: a FRESH
// CwdActivity (simulating a new `commandem status` process) seeded from
// the persisted cache a PRIOR process wrote must not re-read a project's
// ".project_root" marker it already knows the cwd of.
func TestLoadCwdActivity_PersistedCacheSurvivesAcrossProcesses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	wd := filepath.Join(home, "Code", "proj")
	hist := filepath.Join(home, ".gemini", "history", "myproj")
	if err := os.MkdirAll(hist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hist, ".project_root"), []byte(wd+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	chats := filepath.Join(home, ".gemini", "tmp", "myproj", "chats")
	if err := os.MkdirAll(chats, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chats, "session-1.jsonl"), []byte(`{"sessionId":"s"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, ".gemini")

	first := LoadCwdActivity()
	got1 := first.Scan(root)
	if got1[filepath.Clean(wd)].IsZero() {
		t.Fatalf("process 1 scan missing cwd entry: %+v", got1)
	}
	if err := first.SaveIfDirty(); err != nil {
		t.Fatalf("SaveIfDirty: %v", err)
	}
	if _, err := os.Stat(cachePath()); err != nil {
		t.Fatalf("cache file not written after SaveIfDirty: %v", err)
	}

	reads := 0
	countingRead := func(dir string) string {
		reads++
		return readProjectRoot(dir)
	}
	second := LoadCwdActivity()
	got2 := second.scan(root, filepath.WalkDir, countingRead)
	if reads != 0 {
		t.Errorf("process 2 performed %d marker reads, want 0 (seeded from the persisted cache)", reads)
	}
	if got2[filepath.Clean(wd)].IsZero() {
		t.Fatalf("process 2 scan missing cwd entry: %+v", got2)
	}
}

// TestLoadCwdActivity_CorruptCacheIsQuarantinedAndRebuilt mirrors codex's.
func TestLoadCwdActivity_CorruptCacheIsQuarantinedAndRebuilt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	p := cachePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("not json{{{"), 0o644); err != nil {
		t.Fatal(err)
	}

	c := LoadCwdActivity()

	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Errorf(".corrupt quarantine file missing: %v", err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("corrupt file should have been renamed away by quarantine, stat err = %v", err)
	}

	wd := filepath.Join(home, "Code", "proj")
	hist := filepath.Join(home, ".gemini", "history", "myproj")
	if err := os.MkdirAll(hist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hist, ".project_root"), []byte(wd+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	chats := filepath.Join(home, ".gemini", "tmp", "myproj", "chats")
	if err := os.MkdirAll(chats, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chats, "session-1.jsonl"), []byte(`{"sessionId":"s"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := c.Scan(filepath.Join(home, ".gemini"))
	if got[filepath.Clean(wd)].IsZero() {
		t.Fatalf("scan after quarantine missing cwd entry: %+v", got)
	}
	if err := c.SaveIfDirty(); err != nil {
		t.Fatalf("SaveIfDirty after quarantine: %v", err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Errorf("rebuilt cache file missing after SaveIfDirty: %v", err)
	}
}

// TestCwdActivity_RecreatedProjectWithDifferentIdentityIsReread: a
// project's ".project_root" marker is replaced with DIFFERENT content of
// a DIFFERENT SIZE (unlike codex's append-only rollouts, a static marker
// has no "grows only" invariant, so any size difference -- not just a
// shrink -- signals a replacement) must be re-read, not served the stale
// cached cwd.
func TestCwdActivity_RecreatedProjectWithDifferentIdentityIsReread(t *testing.T) {
	home := t.TempDir()
	wdOld := filepath.Join(home, "Code", "old-project-name")
	wdNew := filepath.Join(home, "Code", "new")
	if len(wdNew) == len(wdOld) {
		t.Fatal("test fixture bug: old/new cwd strings must differ in length")
	}

	hist := filepath.Join(home, ".gemini", "history", "myproj")
	if err := os.MkdirAll(hist, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(hist, ".project_root")
	if err := os.WriteFile(marker, []byte(wdOld+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	chats := filepath.Join(home, ".gemini", "tmp", "myproj", "chats")
	if err := os.MkdirAll(chats, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chats, "session-1.jsonl"), []byte(`{"sessionId":"s"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, ".gemini")

	c := NewCwdActivity()
	first := c.Scan(root)
	if first[filepath.Clean(wdOld)].IsZero() {
		t.Fatalf("first scan missing old cwd: %+v", first)
	}

	// The project directory is torn down and a DIFFERENT project with the
	// SAME NAME but a DIFFERENT cwd is created in its place.
	if err := os.WriteFile(marker, []byte(wdNew+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	second := c.Scan(root)
	if second[filepath.Clean(wdNew)].IsZero() {
		t.Errorf("second scan did not re-read the recreated marker: missing new cwd %q, got %+v", wdNew, second)
	}
}
