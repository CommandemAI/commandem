package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTranscript builds a .jsonl where `bulk` KB of settled history precedes
// a compaction boundary, followed by a small live tail.
func writeLiveCtxTranscript(t *testing.T, bulkKB int, withBoundary bool, tailLines int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	var b strings.Builder
	filler := strings.Repeat("x", 1000)
	for i := 0; i < bulkKB; i++ {
		line, _ := json.Marshal(map[string]any{
			"type": "assistant",
			"message": map[string]any{
				"role": "assistant", "content": filler,
			},
		})
		b.Write(line)
		b.WriteByte('\n')
	}
	if withBoundary {
		line, _ := json.Marshal(map[string]any{
			"type":             "system",
			"isCompactSummary": true,
			"message": map[string]any{
				"role": "assistant", "content": "summary of the dropped window",
			},
		})
		b.Write(line)
		b.WriteByte('\n')
	}
	for i := 0; i < tailLines; i++ {
		line, _ := json.Marshal(map[string]any{
			"type":    "user",
			"message": map[string]any{"role": "user", "content": "hello"},
		})
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The defect this whole measure exists for: a big FILE with a small LIVE
// context must read as small. Gating on file size refused to resume a 1MB
// conversation inside a 254MB transcript.
func TestLiveContextIgnoresSettledHistory(t *testing.T) {
	path := writeLiveCtxTranscript(t, 2000, true, 5) // ~2MB history, tiny tail
	st, _ := os.Stat(path)
	live := LiveContextBytes(path, 32<<20)

	if st.Size() < 1<<20 {
		t.Fatalf("fixture too small to be meaningful: %d bytes", st.Size())
	}
	if live > 8<<10 {
		t.Errorf("live=%d bytes, want a small tail -- settled history leaked in", live)
	}
	if live >= st.Size()/10 {
		t.Errorf("live=%d vs file=%d: measure is tracking file size", live, st.Size())
	}
}

// No compaction yet: everything IS live, so the measure must not understate
// (that direction would let a genuinely huge context past the ceiling).
func TestLiveContextWithoutBoundaryIsWholeFile(t *testing.T) {
	path := writeLiveCtxTranscript(t, 200, false, 0)
	st, _ := os.Stat(path)
	if live := LiveContextBytes(path, 32<<20); live != st.Size() {
		t.Errorf("live=%d, want the whole file %d", live, st.Size())
	}
}

// Only the NEWEST boundary counts -- an older one must not make the live
// window look bigger than it is.
func TestLiveContextUsesNewestBoundary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	first := writeLiveCtxTranscript(t, 100, true, 3)
	second := writeLiveCtxTranscript(t, 100, true, 2)
	a, _ := os.ReadFile(first)
	b, _ := os.ReadFile(second)
	if err := os.WriteFile(path, append(a, b...), 0o600); err != nil {
		t.Fatal(err)
	}
	live := LiveContextBytes(path, 32<<20)
	if live > 8<<10 {
		t.Errorf("live=%d, want only the tail after the LAST boundary", live)
	}
}

// Beyond the scan window the answer must degrade upward (conservative), never
// report a small live context it did not actually verify.
func TestLiveContextBeyondScanWindowIsConservative(t *testing.T) {
	// The boundary must sit BEYOND the scan window, so a long live tail
	// pushes it out of reach -- that is the case where the measure cannot
	// verify anything and must round UP.
	path := writeLiveCtxTranscript(t, 10, true, 4000)
	st, _ := os.Stat(path)
	const tinyScan = 64 << 10
	live := LiveContextBytes(path, tinyScan)
	// Must report the WHOLE FILE, not the window. Reporting the window
	// understates by definition, and since the window (32MB in production)
	// is smaller than the resume ceiling (150MB), an understated answer
	// would wave through the pathological sessions the ceiling exists to
	// stop. Unverifiable has to mean "assume the worst".
	if live != st.Size() {
		t.Errorf("live=%d, want the whole file %d when no boundary is visible", live, st.Size())
	}
	if live <= tinyScan {
		t.Errorf("live=%d collapsed to the scan window -- the gate would pass a huge session", live)
	}
}

// The gate's actual contract, stated end to end: a huge file with a small
// live context RESUMES, and a huge file we cannot verify does NOT.
func TestLiveContextDrivesTheGateCorrectly(t *testing.T) {
	const ceiling = int64(150 << 20)

	compacted := writeLiveCtxTranscript(t, 2000, true, 5)
	if live := LiveContextBytes(compacted, 32<<20); live > ceiling {
		t.Errorf("compacted session measured %d, would be refused", live)
	}
	// Same shape, but the boundary is out of scan range: must NOT be
	// silently admitted on an unverified small number.
	unverifiable := writeLiveCtxTranscript(t, 10, true, 4000)
	st, _ := os.Stat(unverifiable)
	if live := LiveContextBytes(unverifiable, 4<<10); live != st.Size() {
		t.Errorf("unverifiable session measured %d, want the full %d", live, st.Size())
	}
}

func TestLiveContextMissingFile(t *testing.T) {
	if got := LiveContextBytes(filepath.Join(t.TempDir(), "nope.jsonl"), 1<<20); got != 0 {
		t.Errorf("missing file -> %d, want 0", got)
	}
}

// A bounded scan that finds no boundary must report the whole file -- correct,
// but it means a caller with a SMALL threshold rejects a session whose live
// context is actually tiny, just because the boundary sits beyond the window.
// This pins the property the two-pass caller (agents.liveSizeOf) relies on:
// widening the window resolves it rather than staying pessimistic forever.
func TestWiderScanResolvesADistantBoundary(t *testing.T) {
	// Boundary early, then a long live tail: invisible to a small window.
	path := writeLiveCtxTranscript(t, 5, true, 3000)
	st, _ := os.Stat(path)

	narrow := LiveContextBytes(path, 16<<10)
	if narrow != st.Size() {
		t.Fatalf("narrow scan = %d, want the conservative whole file %d", narrow, st.Size())
	}
	wide := LiveContextBytes(path, 64<<20)
	if wide >= st.Size() {
		t.Errorf("wide scan = %d, want it to find the boundary and report less than %d",
			wide, st.Size())
	}
	if wide <= 0 {
		t.Errorf("wide scan = %d, want the real live tail", wide)
	}
}
