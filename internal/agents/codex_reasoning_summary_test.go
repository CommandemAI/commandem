package agents

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sources/codex"
)

func TestCodexRealSequenceFixtureMatchesProductionPagedReplay(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "chat-history-real-sequence.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		ResponseItems []json.RawMessage `json:"response_items"`
		WireRows      []ChatEvent       `json:"wire_rows"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.ResponseItems) != 26 || len(fixture.WireRows) != 25 {
		t.Fatal("real-sequence fixture lost its source/projection inventory")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "sessions")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	data.WriteString(`{"type":"session_meta","payload":{"id":"sequence-thread","cwd":"/fixture/sequence"}}` + "\n")
	for _, record := range fixture.ResponseItems {
		if err := json.Compact(&data, record); err != nil {
			t.Fatal(err)
		}
		data.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(dir, "rollout-sequence-thread.jsonl"), data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	page, err := codex.ReadHistoryPageAt(root, "/fixture/sequence", "sequence-thread", codex.HistoryPageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	display := CodexHistoryPageForDisplay(page, "default", "sequence-thread")
	if len(display.Rows) != len(fixture.WireRows) {
		t.Fatalf("production rows = %d, want %d", len(display.Rows), len(fixture.WireRows))
	}
	seen := map[string]bool{}
	for i, row := range display.Rows {
		got, want := historyReplayEvent(row), fixture.WireRows[i]
		if got.SourceID == "" || got.RecordRevision == "" || seen[got.SourceID] {
			t.Fatalf("row %d lost its independent source identity", i)
		}
		seen[got.SourceID] = true
		// Native offsets, scope and revisions differ from surrogate wire IDs.
		// Every display field (including order, text/readability, tool category
		// and correlation) must otherwise equal the Swift fixture's input.
		got.SourceID, got.RecordRevision = "", ""
		want.SourceID, want.RecordRevision = "", ""
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("row %d production replay = %+v, want %+v", i, got, want)
		}
	}
}

func TestCodexPagedReasoningRepeatedSummaryPartProjectsOnce(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "sessions")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// The real source has reasoning records with two equal summary_text parts,
	// no text field and no content. Keep only that shape, with surrogate text.
	const record = `{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"**Waiting for synthetic signal**"},{"type":"summary_text","text":"**Waiting for synthetic signal**"}]}}`
	data := `{"type":"session_meta","payload":{"id":"summary-thread","cwd":"/fixture/summary"}}` + "\n" + record + "\n"
	if err := os.WriteFile(filepath.Join(dir, "rollout-summary-thread.jsonl"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	page, err := codex.ReadHistoryPageAt(root, "/fixture/summary", "summary-thread", codex.HistoryPageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	display := CodexHistoryPageForDisplay(page, "default", "summary-thread")
	if len(display.Rows) != 1 {
		t.Fatalf("display rows = %d, want 1", len(display.Rows))
	}
	event := historyReplayEvent(display.Rows[0])
	if event.Event != "history_activity" || event.HistoryActivityKind != "thinking" || event.Text != "**Waiting for synthetic signal**" || !event.Historical || !event.HistoryPartial || event.SourceID == "" {
		t.Fatalf("reasoning projection = %+v", event)
	}
}

func TestCodexLiveReasoningTextIsMappedOnce(t *testing.T) {
	for _, text := range []string{"synthetic title", "synthetic title\nsynthetic body", "synthetic title\nsynthetic title", ""} {
		t.Run(text, func(t *testing.T) {
			line, err := json.Marshal(map[string]any{"type": "item.completed", "item": map[string]any{
				"id": "reasoning-item", "type": "reasoning", "text": text,
				"summary": []map[string]string{{"type": "summary_text", "text": "summary must not be appended"}},
			}})
			if err != nil {
				t.Fatal(err)
			}
			events, session := (codexAgent{}).MapEvent(line, time.Unix(0, 0))
			if session != "" {
				t.Fatalf("unexpected session = %q", session)
			}
			if text == "" {
				if len(events) != 0 {
					t.Fatalf("blank reasoning emitted %d events", len(events))
				}
				return
			}
			if len(events) != 1 || events[0].Event != "thinking" || events[0].Text != text {
				t.Fatalf("live reasoning = %+v", events)
			}
		})
	}
}
