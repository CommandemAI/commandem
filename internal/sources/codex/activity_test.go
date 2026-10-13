package codex

import (
	"os"
	"path/filepath"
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
