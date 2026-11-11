package claude

import (
	"encoding/json"
	"testing"
)

// Harness-authored user-role records are not conversation. Meta, sidechain and
// compaction-summary records and injected task-notification / system-reminder
// text must not render as the user's messages; real typed messages and
// operator notes stay.
func TestHistoryPageDropsHarnessAuthoredUserRecords(t *testing.T) {
	rec := func(extra map[string]any, text string) string {
		m := map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}}
		for k, v := range extra {
			m[k] = v
		}
		b, _ := json.Marshal(m)
		return string(b)
	}
	home, _ := claudePageFixture(t,
		rec(nil, "real question"),
		rec(map[string]any{"isMeta": true}, "meta caveat"),
		rec(map[string]any{"isSidechain": true}, "subagent prompt"),
		rec(map[string]any{"isCompactSummary": true}, "This session is being continued summary"),
		rec(nil, "<task-notification>bg done</task-notification>"),
		rec(nil, "<system-reminder>remember</system-reminder>"),
		rec(nil, "[operator] please stop"),
	)
	page, err := ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Rows: 40})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range page.Rows {
		got = append(got, r.Text)
	}
	if len(got) != 2 || got[0] != "real question" || got[1] != "[operator] please stop" {
		t.Fatalf("rows = %q, want only the typed message and the operator note", got)
	}
}

// A run of records with no displayable row must not produce an empty page the
// client has to re-request: one request walks past it to the next rows.
func TestHistoryPageWalksPastEmptyRuns(t *testing.T) {
	records := []string{claudePageMessage("older-question")}
	for i := 0; i < 9000; i++ { // more than one page window of non-display records
		records = append(records, `{"type":"progress"}`)
	}
	records = append(records, claudePageMessage("newest-question"))
	home, _ := claudePageFixture(t, records...)
	first, err := ReadDisplayHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Rows: 1})
	if err != nil || len(first.Rows) != 1 || first.Rows[0].Text != "newest-question" || !first.HasMore {
		t.Fatalf("first: %+v err=%v", first, err)
	}
	older, err := ReadDisplayHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Rows: 1, Before: first.NextCursor})
	if err != nil || len(older.Rows) != 1 || older.Rows[0].Text != "older-question" {
		t.Fatalf("one older request must cross the empty run: rows=%d err=%v", len(older.Rows), err)
	}
}
