package agents

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/sources/codex"
)

// The display rows sent to the app carry the rollout's own event time. An
// empty ts would be read as "now" by the client, so a row with no source time
// stays empty on purpose and the client shows none.
func TestCodexDisplayRowsKeepTheEventTimestamp(t *testing.T) {
	page := codex.HistoryPage{Representation: codex.HistoryPageResponseItems, Rows: []codex.HistoryPageRow{
		{SourceID: "s1", RecordRevision: "r1", Kind: "message", Role: "user", Text: "old", Timestamp: "2026-11-10T09:15:00.250Z"},
		{SourceID: "s2", RecordRevision: "r2", Kind: "message", Role: "assistant", Text: "untimed"},
	}}
	out := CodexHistoryPageForDisplay(page, "default", "sess")
	if len(out.Rows) != 2 || out.Rows[0].Ts != "2026-11-10T09:15:00.250Z" || out.Rows[1].Ts != "" {
		t.Fatalf("display rows lost the event time: %+v", out.Rows)
	}
}
