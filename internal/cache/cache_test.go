package cache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
)

func TestRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	orig := os.Getenv("HOME")
	// Point HOME at the temp dir so support.Dir() resolves there.
	t.Setenv("HOME", tmp)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	defer func() { _ = os.Setenv("HOME", orig) }()

	e := &Entry{
		Projects: []project.Project{
			{Name: "alpha", WorkingDir: "/tmp/alpha",
				Git:        &project.GitStatus{Branch: "main", Dirty: true},
				VSCodeOpen: true},
			{Name: "bravo", WorkingDir: "/tmp/bravo"},
		},
	}

	if err := Write(e); err != nil {
		t.Fatalf("Write: %v", err)
	}

	got := Read(10 * time.Second)
	if got == nil {
		t.Fatal("Read returned nil for a fresh cache")
	}
	if len(got.Projects) != 2 {
		t.Fatalf("expected 2 projects, got %d", len(got.Projects))
	}
	if got.Projects[0].Name != "alpha" {
		t.Errorf("expected project name 'alpha', got %q", got.Projects[0].Name)
	}
	if got.Projects[0].Git == nil || got.Projects[0].Git.Branch != "main" {
		t.Error("merged Git round-trip mismatch")
	}
	if !got.Projects[0].VSCodeOpen {
		t.Error("VSCodeOpen round-trip mismatch")
	}
}

func TestReadMissingFile(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	got := Read(10 * time.Second)
	if got != nil {
		t.Error("Read should return nil for a missing file")
	}
}

func TestReadExpired(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	e := &Entry{
		Projects: []project.Project{{Name: "stale"}},
	}
	if err := Write(e); err != nil {
		t.Fatalf("Write: %v", err)
	}

	// Read with a zero maxAge so the just-written cache is expired.
	got := Read(0)
	if got != nil {
		t.Error("Read should return nil for an expired cache")
	}
}

func TestReadFresh(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	e := &Entry{
		Projects: []project.Project{{Name: "fresh"}},
	}
	if err := Write(e); err != nil {
		t.Fatalf("Write: %v", err)
	}

	got := Read(1 * time.Minute)
	if got == nil {
		t.Fatal("Read should return a fresh cache entry")
	}
	if got.Projects[0].Name != "fresh" {
		t.Errorf("expected 'fresh', got %q", got.Projects[0].Name)
	}
}

// --- ReadLast + quarantine (2026-10-13 stale-first-paint fix) ---

// TestReadLastIgnoresAge is the behavior ReadLast exists for: an entry
// written an hour ago (well past Read's 5s floor elsewhere in the
// codebase) is still returned. Revert ReadLast to call Read(0) internally
// to see this go red.
func TestReadLastIgnoresAge(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	// Write directly (bypassing Write's forced now-stamp) with an
	// hour-old timestamp.
	e := Entry{SchemaVersion: CurrentSchemaVersion, Projects: []project.Project{{Name: "old"}}, Timestamp: time.Now().Add(-1 * time.Hour)}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), data, 0o644); err != nil {
		t.Fatal(err)
	}

	got, ok := ReadLast()
	if !ok {
		t.Fatal("ReadLast should return the hour-old entry")
	}
	if got.Projects[0].Name != "old" {
		t.Errorf("expected 'old', got %q", got.Projects[0].Name)
	}

	// Read with any ordinary maxAge must still correctly report a miss for
	// the same file (ReadLast's no-TTL behavior must not leak into Read).
	if Read(10*time.Second) != nil {
		t.Error("Read(10s) should still treat the hour-old entry as expired")
	}
}

// TestReadLastMissingFileFallsBack: no file at all -> ok=false, no error,
// nothing quarantined (a missing file is not corruption). This is the
// "falls back to today's behavior" contract at the cache layer.
func TestReadLastMissingFileFallsBack(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	if _, ok := ReadLast(); ok {
		t.Error("ReadLast should report false for a missing file")
	}
	if _, err := os.Stat(Path() + ".corrupt"); err == nil {
		t.Error("a missing file must never produce a .corrupt quarantine file")
	}
}

// TestReadLastQuarantinesCorruptFile: unparseable JSON is renamed to
// "<name>.corrupt" (the bytes survive for recovery) rather than silently
// discarded, and ReadLast reports a clean miss. Revert readEntry's
// json.Unmarshal error branch to skip the QuarantineCorrupt call to see
// this go red.
func TestReadLastQuarantinesCorruptFile(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte("{not valid json at all")
	if err := os.WriteFile(p, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, ok := ReadLast(); ok {
		t.Error("ReadLast should report false for a corrupt file")
	}

	quarantined, err := os.ReadFile(p + ".corrupt")
	if err != nil {
		t.Fatalf("corrupt file was not quarantined: %v", err)
	}
	if string(quarantined) != string(corrupt) {
		t.Errorf("quarantined bytes = %q, want the original corrupt bytes %q", quarantined, corrupt)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("original corrupt path should no longer exist after quarantine, stat err = %v", err)
	}
}

// TestReadDoesNotQuarantineUnlikeReadLast: Read's corrupt-file handling is
// UNCHANGED by the ReadLast addition -- it still leaves the file in place
// (TestReadFileConditions in coverage_hardening_test.go pins this too).
// Quarantine-on-corrupt is deliberately scoped to the new, cold ReadLast
// path only; this test exists so a future refactor that merges the two
// read paths (tempting, since the logic looks similar) gets caught if it
// silently changes Read's long-standing hot-path contract.
func TestReadDoesNotQuarantineUnlikeReadLast(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	if Read(time.Hour) != nil {
		t.Error("Read should report a miss for a corrupt file")
	}
	if _, err := os.Stat(p + ".corrupt"); err == nil {
		t.Error("Read must NOT quarantine a corrupt file (that contract belongs to ReadLast only)")
	}
	if _, err := os.Stat(p); err != nil {
		t.Errorf("Read should preserve the corrupt file in place: %v", err)
	}
}

// TestReadLastQuarantinesOversizedFile: a file over the sanity bound is
// treated as corruption (quarantined, never parsed) even though it would
// otherwise be valid-looking JSON -- the "bounded size" requirement.
// Temporarily lowers maxEntryBytes (a var, not a const, for exactly this)
// instead of writing a genuinely 50MB fixture.
func TestReadLastQuarantinesOversizedFile(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	old := maxEntryBytes
	maxEntryBytes = 16
	defer func() { maxEntryBytes = old }()

	e := Entry{SchemaVersion: CurrentSchemaVersion, Projects: []project.Project{{Name: "way too big for the bound"}}, Timestamp: time.Now()}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) <= int(maxEntryBytes) {
		t.Fatalf("fixture (%d bytes) must exceed the lowered bound (%d) for this test to mean anything", len(data), maxEntryBytes)
	}
	if err := os.WriteFile(Path(), data, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, ok := ReadLast(); ok {
		t.Error("ReadLast should refuse an oversized file")
	}
	if _, err := os.Stat(Path() + ".corrupt"); err != nil {
		t.Fatalf("oversized file was not quarantined: %v", err)
	}
}
