package claude

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAggregateStreamedMessageUsesEachInputBucketMaximum(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	body := `{"type":"assistant","requestId":"r","timestamp":"2026-11-05T12:00:00Z","message":{"id":"m","usage":{"input_tokens":10,"output_tokens":1}}}` + "\n" +
		`{"type":"assistant","requestId":"r","timestamp":"2026-11-05T12:00:01Z","message":{"id":"m","usage":{"cache_read_input_tokens":20,"cache_creation_input_tokens":3,"output_tokens":2}}}` + "\n" +
		`{"type":"assistant","requestId":"other","timestamp":"2026-11-05T12:00:02Z","message":{"id":"m","usage":{"input_tokens":4,"output_tokens":1}}}` + "\n"
	p := filepath.Join(dir, "s.jsonl")
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	all, win, err := AggregateWindowFrom(dir, time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]Stats{"all": all, "window": win} {
		if got.InputTokens != 37 || got.OutputTokens != 3 || got.AssistantMessages != 2 {
			t.Errorf("%s: %+v, want input37/output3/messages2", name, got)
		}
	}
	// Bypass only the in-memory record cache, so the corrected disk form must
	// preserve these same aggregates on a later invocation.
	recordMu.Lock()
	delete(recordCache, p)
	recordMu.Unlock()
	got, err := AggregateFrom(dir)
	if err != nil || got.InputTokens != 37 {
		t.Fatalf("disk round trip %+v %v", got, err)
	}
}

func TestRecordsIgnorePreBucketMaximumDiskCache(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	p := filepath.Join(dir, "one.jsonl")
	body := `{"type":"assistant","requestId":"r","message":{"id":"m","usage":{"input_tokens":5,"output_tokens":2}}}` + "\n"
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	cacheDir := transcriptCacheDir()
	legacy := sidecarPath(cacheDir, p, "rec2")
	saveSidecar(legacy, cachedRecords{ModNano: info.ModTime().UnixNano(), Size: info.Size(), Msgs: []CachedMsg{{Assistant: true, In: 777, Out: 2}}})
	before, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}
	got, err := AggregateFrom(dir)
	if err != nil || got.InputTokens != 5 || got.AssistantMessages != 1 {
		t.Fatalf("legacy cache reused: %+v %v", got, err)
	}
	after, err := os.ReadFile(legacy)
	if err != nil || string(after) != string(before) {
		t.Fatal("legacy evidence was modified")
	}
}
