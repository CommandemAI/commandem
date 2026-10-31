package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVisitTranscriptReportsIncompleteScan(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.jsonl")
	body := `{"type":"user","message":{"role":"user","content":"readable turn"}}` + "\n" + strings.Repeat("x", 8*1024*1024) + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	seen := 0
	err := VisitTranscript(path, func(turn Turn) { seen++ })
	if seen != 1 || err == nil {
		t.Fatalf("seen=%d error=%v, want one callback followed by scan failure", seen, err)
	}
}

func TestVisitTranscriptSkippingOversizedContextStopsAfterCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.jsonl")
	if err := os.WriteFile(path, []byte(strings.Repeat(`{"type":"user","message":{"role":"user","content":"one"}}`+"\n", 2)), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seen := 0
	_, err := VisitTranscriptSkippingOversizedContext(ctx, path, func(Turn) { seen++; cancel() })
	if !errors.Is(err, context.Canceled) || seen != 1 {
		t.Fatalf("seen=%d error=%v", seen, err)
	}
}
