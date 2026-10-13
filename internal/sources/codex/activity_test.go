package codex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCwdActivity_ScanFindsFreshestPerCwd: two cwds, two files each (one
// cwd has a newer rollout than the other) -- Scan must report, per cwd, the
// FRESHEST file's mtime, not the first/last one it happens to walk.
func TestCwdActivity_ScanFindsFreshestPerCwd(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "sessions", "2026", "06", "20")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	wdA := filepath.Join(home, "Code", "a")
	wdB := filepath.Join(home, "Code", "b")

	write := func(name, cwd string, mtime time.Time) {
		content := `{"timestamp":"2026-06-20T10:00:00Z","type":"session_meta","payload":{"id":"x","cwd":"` + cwd + `"}}` + "\n"
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	older := time.Date(2026, 6, 20, 9, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 6, 20, 11, 0, 0, 0, time.UTC)
	write("rollout-a1.jsonl", wdA, older)
	write("rollout-a2.jsonl", wdA, newer) // freshest for A
	write("rollout-b1.jsonl", wdB, older)

	got := NewCwdActivity().Scan(filepath.Join(home, "sessions"))

	if gotA := got[filepath.Clean(wdA)]; !gotA.Equal(newer) {
		t.Errorf("A activity = %v, want freshest %v", gotA, newer)
	}
	if gotB := got[filepath.Clean(wdB)]; !gotB.Equal(older) {
		t.Errorf("B activity = %v, want %v", gotB, older)
	}
}

// TestCwdActivity_CachedSecondScanNoReread is the performance contract this
// feature exists for: codex rollout files on a real corpus run from tens of
// MB into the low GB (measured on the owner's machine: several over 1GB),
// so re-opening every already-known file on every `commandem stream` tick
// would be a real cost, not a theoretical one. A file's cwd (its
// session_meta line) is written once and never changes, so a path once
// read must never be read again -- only re-stat'd for a fresh mtime.
func TestCwdActivity_CachedSecondScanNoReread(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "sessions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	wd := filepath.Join(home, "Code", "proj")
	content := `{"timestamp":"2026-06-20T10:00:00Z","type":"session_meta","payload":{"id":"x","cwd":"` + wd + `"}}` + "\n"
	path := filepath.Join(dir, "rollout.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	reads := 0
	countingRead := func(p string) string {
		reads++
		return readCwd(p)
	}

	c := NewCwdActivity()
	first := c.scan(dir, filepath.WalkDir, countingRead)
	if reads != 1 {
		t.Fatalf("first scan performed %d reads, want 1", reads)
	}
	if first[filepath.Clean(wd)].IsZero() {
		t.Fatalf("first scan missing cwd entry: %+v", first)
	}

	// Simulate the file growing (an active session being appended to): size
	// and mtime change, but the cached cwd must still short-circuit the read.
	if err := os.WriteFile(path, []byte(content+`{"type":"event_msg","payload":{"type":"user_message","message":"more"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	second := c.scan(dir, filepath.WalkDir, countingRead)
	if reads != 1 {
		t.Errorf("second scan performed %d reads, want still 1 (path-cached, not re-read on append)", reads)
	}
	if second[filepath.Clean(wd)].IsZero() {
		t.Fatalf("second scan lost the cached cwd entry: %+v", second)
	}
}

// TestCwdActivity_UnparseableFileCachedToo: a file that never resolves to a
// cwd (malformed / not a session_meta line) must still be cached as a
// miss-by-name, or a directory full of non-codex/junk files would be
// re-opened every tick forever.
func TestCwdActivity_UnparseableFileCachedToo(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "sessions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "garbage.jsonl")
	if err := os.WriteFile(path, []byte("not json\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	reads := 0
	countingRead := func(p string) string {
		reads++
		return readCwd(p)
	}

	c := NewCwdActivity()
	c.scan(dir, filepath.WalkDir, countingRead)
	c.scan(dir, filepath.WalkDir, countingRead)
	if reads != 1 {
		t.Errorf("reads = %d across two scans, want 1 (unparseable file cached as a miss)", reads)
	}
}

// --- Disk persistence (coordinator follow-up, 2026-10-13): a one-shot CLI
// invocation outside the 5s snapshot cache -- `commandem status`, or any
// verb that calls snapshot.Fetch -- paid the FULL cold-scan cost on every
// single invocation, because the in-memory-only cache died with the
// process. That is a real regression against the sub-10ms cold-start
// goal. These tests cover the persisted codex_activity_cache.json. ---

// TestLoadCwdActivity_PersistedCacheSurvivesAcrossProcesses is the
// regression this feature exists for: a FRESH CwdActivity (simulating a
// brand-new `commandem status` process) seeded from the persisted cache
// a PRIOR process wrote must not re-read a file it already knows the cwd
// of -- it should cost a stat(), not a reopen.
func TestLoadCwdActivity_PersistedCacheSurvivesAcrossProcesses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "sessions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	wd := filepath.Join(home, "Code", "proj")
	content := `{"timestamp":"2026-06-20T10:00:00Z","type":"session_meta","payload":{"id":"x","cwd":"` + wd + `"}}` + "\n"
	path := filepath.Join(dir, "rollout.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	// "Process 1": scans, learns the cwd, persists it.
	first := LoadCwdActivity()
	got1 := first.Scan(dir)
	if got1[filepath.Clean(wd)].IsZero() {
		t.Fatalf("process 1 scan missing cwd entry: %+v", got1)
	}
	if err := first.SaveIfDirty(); err != nil {
		t.Fatalf("SaveIfDirty: %v", err)
	}
	if _, err := os.Stat(cachePath()); err != nil {
		t.Fatalf("cache file not written after SaveIfDirty: %v", err)
	}

	// "Process 2": a BRAND NEW CwdActivity, loaded fresh from disk -- must
	// not call readFirst for the path it already knows.
	reads := 0
	countingRead := func(p string) string {
		reads++
		return readCwd(p)
	}
	second := LoadCwdActivity()
	got2 := second.scan(dir, filepath.WalkDir, countingRead)
	if reads != 0 {
		t.Errorf("process 2 performed %d reads, want 0 (seeded entirely from the persisted cache)", reads)
	}
	if got2[filepath.Clean(wd)].IsZero() {
		t.Fatalf("process 2 scan missing cwd entry: %+v", got2)
	}
}

// TestLoadCwdActivity_CorruptCacheIsQuarantinedAndRebuilt: a corrupt
// codex_activity_cache.json must be quarantined to a `.corrupt` sibling
// (store.QuarantineCorrupt), never silently discarded-then-overwritten,
// and LoadCwdActivity must still return a usable (empty) scanner that can
// re-learn and re-persist normally afterward.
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

	c := LoadCwdActivity() // must not panic/error on a corrupt file

	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Errorf(".corrupt quarantine file missing: %v", err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("corrupt file should have been renamed away by quarantine, stat err = %v", err)
	}

	// Rebuilt: a normal scan + save must work from here, proving the
	// corrupt file didn't wedge the cache permanently.
	dir := filepath.Join(home, "sessions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	wd := filepath.Join(home, "Code", "proj")
	content := `{"timestamp":"2026-06-20T10:00:00Z","type":"session_meta","payload":{"id":"x","cwd":"` + wd + `"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "rollout.jsonl"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got := c.Scan(dir)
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

// TestCwdActivity_RecreatedPathWithDifferentIdentityIsReread: a path whose
// file is deleted and replaced by a DIFFERENT, SMALLER file (a different
// session somehow landing at the exact same name) must be re-read, not
// served the stale cached cwd -- the one case the "cwd never changes"
// optimization would otherwise get wrong.
func TestCwdActivity_RecreatedPathWithDifferentIdentityIsReread(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "sessions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	wdOld := filepath.Join(home, "Code", "old-project")
	wdNew := filepath.Join(home, "Code", "new-project")
	path := filepath.Join(dir, "rollout.jsonl")

	oldContent := `{"timestamp":"2026-06-20T10:00:00Z","type":"session_meta","payload":{"id":"x","cwd":"` + wdOld + `"}}` + "\n" +
		strings.Repeat("padding padding padding\n", 50)
	if err := os.WriteFile(path, []byte(oldContent), 0o644); err != nil {
		t.Fatal(err)
	}

	c := NewCwdActivity()
	first := c.Scan(dir)
	if first[filepath.Clean(wdOld)].IsZero() {
		t.Fatalf("first scan missing old cwd: %+v", first)
	}

	// Delete + recreate at the SAME path with a SMALLER file carrying a
	// DIFFERENT cwd. An append-only rollout can never shrink while it's
	// the same session, so a smaller size at the same path is the signal
	// that this is a different file.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	newContent := `{"timestamp":"2026-06-20T11:00:00Z","type":"session_meta","payload":{"id":"y","cwd":"` + wdNew + `"}}` + "\n"
	if len(newContent) >= len(oldContent) {
		t.Fatalf("test fixture bug: new content (%d bytes) must be smaller than old (%d bytes)", len(newContent), len(oldContent))
	}
	if err := os.WriteFile(path, []byte(newContent), 0o644); err != nil {
		t.Fatal(err)
	}

	second := c.Scan(dir)
	if second[filepath.Clean(wdNew)].IsZero() {
		t.Errorf("second scan did not re-read the recreated path: missing new cwd %q, got %+v", wdNew, second)
	}
}
