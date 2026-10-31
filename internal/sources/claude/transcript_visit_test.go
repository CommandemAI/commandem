package claude

import (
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
