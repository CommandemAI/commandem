package codex

import (
	"encoding/json"
	"testing"
)

// Owner report 2026-11-18: after a reload every loaded Codex message showed the
// reload time. The rollout's own records carry their event time; it must reach
// the display rows. The fixture events are days old.

func timedMessage(ts, role, text string) string {
	kind := "input_text"
	if role == "assistant" {
		kind = "output_text"
	}
	b, _ := json.Marshal(map[string]any{"timestamp": ts, "type": "response_item", "payload": map[string]any{
		"type": "message", "role": role, "content": []map[string]string{{"type": kind, "text": text}}}})
	return string(b)
}

func TestPageRowsCarryTheRecordsOwnTimestamp(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	old1, old2 := "2026-11-10T09:15:00.250Z", "2026-11-10T09:16:30.000Z"
	f := newPageFixture(t,
		timedMessage(old1, "user", "an old question"),
		timedMessage(old2, "assistant", "an old answer"),
		pageMessage("a record with no timestamp"))
	p := f.read(t, HistoryPageRequest{Representation: HistoryPageResponseItems})
	if len(p.Rows) != 3 {
		t.Fatalf("rows = %d", len(p.Rows))
	}
	if p.Rows[0].Timestamp != old1 || p.Rows[1].Timestamp != old2 {
		t.Fatalf("page rows did not carry the event times: %q %q", p.Rows[0].Timestamp, p.Rows[1].Timestamp)
	}
	if p.Rows[2].Timestamp != "" {
		t.Fatalf("a record without a timestamp must stay empty, never now: %q", p.Rows[2].Timestamp)
	}
}

func TestLegacyHistoryMessagesCarryTheRecordsOwnTimestamp(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	old1, old2 := "2026-11-10T09:15:00.250Z", "2026-11-10T09:16:30.000Z"
	f := newPageFixture(t, timedMessage(old1, "user", "an old question"), timedMessage(old2, "assistant", "an old answer"))
	h, err := ReadHistoryAt(f.home, "/fixture/pages", "synthetic-pages")
	if err != nil || len(h.Messages) != 2 {
		t.Fatalf("history: %v %d", err, len(h.Messages))
	}
	if h.Messages[0].Timestamp != old1 || h.Messages[1].Timestamp != old2 {
		t.Fatalf("messages did not carry the event times: %q %q", h.Messages[0].Timestamp, h.Messages[1].Timestamp)
	}
}
