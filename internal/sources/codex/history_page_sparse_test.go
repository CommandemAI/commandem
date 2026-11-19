package codex

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func pageToolOutput(callID string, bytes int) string {
	b, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{
		"type": "function_call_output", "call_id": callID, "output": strings.Repeat("o", bytes)}})
	return string(b)
}

// Owner report 2026-11-17: older history in a long Codex tab added one or two
// lines per scroll. Their rollout is mostly tool output, so a default page hit
// its 1 MiB scan budget after two to five messages. This synthetic rollout has
// more than 30 MiB of tool output between messages (never a real rollout).
func TestHistoryPageSparseConversationFillsAPageFromOneRead(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	var records []string
	for i := 0; i < 60; i++ {
		records = append(records, pageMessage(fmt.Sprintf("message %02d", i)))
		records = append(records, pageToolOutput(fmt.Sprintf("call-%02d", i), 700*1024))
	}
	f := newPageFixture(t, records...)
	p := f.read(t, HistoryPageRequest{Representation: HistoryPageResponseItems})
	messages := 0
	for _, row := range p.Rows {
		if row.Kind == "message" {
			messages++
		}
	}
	if messages < 20 {
		t.Fatalf("one default read returned %d messages from %d source bytes (limits %+v); want at least 20", messages, p.Accounting.SourceBytes, p.Limits)
	}
	if len(p.Rows) > pageMaxRawRows {
		t.Fatalf("page exceeded the raw row cap: %d", len(p.Rows))
	}
	if !p.HasMore || p.NextCursor == "" {
		t.Fatal("older source remains, so the page must carry a cursor")
	}
}

func TestHistoryPageExplicitByteBudgetIsNeverExtended(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	var records []string
	for i := 0; i < 8; i++ {
		records = append(records, pageMessage(fmt.Sprintf("message %02d", i)), pageToolOutput(fmt.Sprintf("c%d", i), 700*1024))
	}
	f := newPageFixture(t, records...)
	p := f.read(t, HistoryPageRequest{Representation: HistoryPageResponseItems, MaxBytes: pageDefaultBytes})
	if p.Accounting.SourceBytes > int64(pageDefaultBytes)+4096 {
		t.Fatalf("explicit budget extended: %d bytes", p.Accounting.SourceBytes)
	}
}
