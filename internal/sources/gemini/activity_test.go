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
