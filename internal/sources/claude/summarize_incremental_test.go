package claude

import (
	"os"
	"path/filepath"
	"testing"
)

// The active session's transcript grows every turn (up to 245MB observed), and
// the (mtime,size) summary cache key changes on each append -- so a full
// re-summarize ran on every `sessions` call (the reported slowness). Incremental
// folding must produce byte-identical results to a full scan, or the picker
// shows wrong message counts / titles.
func TestSummarizeFromMatchesFullScan(t *testing.T) {
	// summarize()/summarizeFrom() go through the disk-backed transcript-parse
	// cache (diskcache.go), which writes a .sum sidecar under
	// support.Path("cache","transcripts") on every call. With no isolation
	// here, that landed in the REAL (or probe) support dir on every
	// `go test ./...` -- part of Mission 770's sweep.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	path := filepath.Join(dir, "grow.jsonl")

	prefix := `{"type":"user","message":{"role":"user","content":"start the parser work"},"timestamp":"2026-07-24T10:00:00Z"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"on it"}]},"timestamp":"2026-07-24T10:00:01Z"}
` // NOTE: trailing newline -> the prefix ends on a line boundary, like a real append-only file.
	if err := os.WriteFile(path, []byte(prefix), 0o644); err != nil {
		t.Fatal(err)
	}
	base := summarize(path)
	if base.Messages != 2 {
		t.Fatalf("prefix Messages = %d, want 2", base.Messages)
	}
	fromOffset := int64(len(prefix))

	// Append more turns (what a live session does between two `sessions` calls).
	appended := `{"type":"user","message":{"role":"user","content":"add tests too"},"timestamp":"2026-07-24T10:05:00Z"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"done"}]},"timestamp":"2026-07-24T10:05:02Z"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"and shipped"}]},"timestamp":"2026-07-24T10:06:00Z"}
`
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(appended); err != nil {
		t.Fatal(err)
	}
	f.Close()

	inc := summarizeFrom(path, fromOffset, base)
	full := summarize(path)

	if inc.Messages != full.Messages {
		t.Errorf("incremental Messages = %d, full = %d", inc.Messages, full.Messages)
	}
	if inc.Messages != 5 {
		t.Errorf("Messages = %d, want 5 (2 prefix + 3 appended)", inc.Messages)
	}
	if !inc.LastActivity.Equal(full.LastActivity) {
		t.Errorf("incremental LastActivity %v != full %v", inc.LastActivity, full.LastActivity)
	}
	// Title (first user snippet) is captured in the prefix and preserved.
	if inc.Title != full.Title {
		t.Errorf("incremental Title %q != full %q", inc.Title, full.Title)
	}
}

// A `from` offset that is NOT a line boundary (a mid-write stat) must fall back
// to a full scan rather than seek into the middle of a line and miscount.
func TestSummarizeFromFallsBackOffLineBoundary(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	content := `{"type":"user","message":{"role":"user","content":"hi"},"timestamp":"2026-07-24T10:00:00Z"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"yo"}]},"timestamp":"2026-07-24T10:00:01Z"}
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	// Offset mid-first-line: byte at from-1 is not '\n', so it must full-rescan
	// and still return the correct total (2), ignoring the bogus base.
	got := summarizeFrom(path, 10, Session{Messages: 999})
	if got.Messages != 2 {
		t.Errorf("off-boundary offset should full-rescan to 2 messages, got %d", got.Messages)
	}
}
