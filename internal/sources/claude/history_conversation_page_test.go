package claude

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func claudeConversationToolRecord(t *testing.T, number int) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": fmt.Sprintf("call-%d", number), "name": "Read", "input": map[string]string{"file_path": "fixture.txt"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestClaudeHistoryConversationQuotaIgnoresSavedTools(t *testing.T) {
	records := []string{}
	for i := 0; i < 5; i++ {
		records = append(records, claudePageMessage(fmt.Sprintf("conversation-%d", i)))
		for k := 0; k < 8; k++ {
			records = append(records, claudeConversationToolRecord(t, i*8+k))
		}
	}
	home, _ := claudePageFixture(t, records...)
	cursor := ""
	seen := map[string]bool{}
	conversations := 0
	pages := 0
	for {
		page, err := ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Rows: 2, Before: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		count := 0
		for _, row := range page.Rows {
			if seen[row.SourceID] {
				t.Fatal("duplicate source identity across pages")
			}
			seen[row.SourceID] = true
			if row.Event == "message" {
				count++
				conversations++
			}
		}
		want := 2
		if conversations == 5 {
			want = 1
		}
		if count != want {
			t.Fatalf("conversation quota: got %d conversations in %d raw rows, want %d", count, len(page.Rows), want)
		}
		if page.Accounting.SourceBytes > 1<<20 || page.Accounting.DecodedRecords > 4096 {
			t.Fatal("source budget escaped")
		}
		if !page.HasMore {
			break
		}
		if page.NextCursor == "" || page.NextCursor == cursor || pages > 8 {
			t.Fatal("cursor failed to progress")
		}
		cursor = page.NextCursor
	}
	if conversations != 5 || len(seen) != 45 || pages != 3 {
		t.Fatalf("lost source rows: conversations=%d rows=%d pages=%d", conversations, len(seen), pages)
	}
}

func TestClaudeHistoryConversationQuotaResumesInsideMixedRecord(t *testing.T) {
	blocks := []map[string]any{}
	for i := 0; i < 5; i++ {
		blocks = append(blocks, map[string]any{"type": "text", "text": fmt.Sprintf("message-%d", i)}, map[string]any{"type": "tool_use", "id": fmt.Sprintf("call-%d", i), "name": "Read", "input": map[string]string{}})
	}
	raw, err := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": blocks}})
	if err != nil {
		t.Fatal(err)
	}
	home, _ := claudePageFixture(t, string(raw))
	cursor := ""
	seen := map[string]bool{}
	messages := 0
	for pages := 0; ; pages++ {
		page, err := ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Rows: 2, Before: cursor})
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, row := range page.Rows {
			if seen[row.SourceID] {
				t.Fatal("duplicate block identity")
			}
			seen[row.SourceID] = true
			if row.Event == "message" {
				count++
				messages++
			}
		}
		want := 2
		if messages == 5 {
			want = 1
		}
		if count != want {
			t.Fatalf("mixed record: got %d conversational blocks in %d raw rows, want %d", count, len(page.Rows), want)
		}
		if !page.HasMore {
			break
		}
		if page.NextCursor == "" || page.NextCursor == cursor || pages > 8 {
			t.Fatal("mixed-record cursor stalled")
		}
		cursor = page.NextCursor
	}
	if messages != 5 || len(seen) != 10 {
		t.Fatalf("lost blocks: messages=%d rows=%d", messages, len(seen))
	}
}

func TestClaudeHistoryConversationRawCapKeepsEarlierMessagesReachable(t *testing.T) {
	records := []string{claudePageMessage("oldest")}
	for i := 0; i < 405; i++ {
		records = append(records, claudeConversationToolRecord(t, i))
	}
	records = append(records, claudePageMessage("newest"))
	home, _ := claudePageFixture(t, records...)
	first, err := ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Rows: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Rows) != 400 || !first.HasMore || first.NextCursor == "" {
		t.Fatalf("hard raw cap: rows=%d more=%v", len(first.Rows), first.HasMore)
	}
	limited := false
	for _, v := range first.Limits {
		limited = limited || v.Code == "row_budget_exhausted"
	}
	if !limited {
		t.Fatal("raw safety cap must be disclosed")
	}
	second, err := ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Rows: 2, Before: first.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, row := range append(first.Rows, second.Rows...) {
		if seen[row.SourceID] {
			t.Fatal("duplicate source row")
		}
		seen[row.SourceID] = true
	}
	if len(seen) != 407 || second.HasMore || len(second.Rows) != 7 || second.Rows[0].Text != "oldest" {
		t.Fatalf("earlier conversation lost: total=%d rows=%d more=%v", len(seen), len(second.Rows), second.HasMore)
	}
}

func TestClaudeHistoryConversationTimeCapPreservesMixedRecordCursor(t *testing.T) {
	blocks := []map[string]any{
		{"type": "text", "text": "oldest"},
		{"type": "tool_use", "id": "old-call", "name": "Read", "input": map[string]string{}},
		{"type": "text", "text": "newest"},
		{"type": "tool_use", "id": "new-call", "name": "Read", "input": map[string]string{}},
	}
	raw, err := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": blocks}})
	if err != nil {
		t.Fatal(err)
	}
	home, _ := claudePageFixture(t, string(raw))
	base := time.Unix(1, 0)
	calls := 0
	clock := func() time.Time {
		calls++
		if calls <= 4 {
			return base
		}
		return base.Add(2 * time.Second)
	}
	first, err := readClaudeHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{}, clock)
	if err != nil {
		t.Fatal(err)
	}
	limited := false
	for _, v := range first.Limits {
		limited = limited || v.Code == "scan_time_budget_exhausted"
	}
	if len(first.Rows) != 2 || !first.HasMore || first.NextCursor == "" || !limited {
		t.Fatalf("time guard: rows=%d more=%v cursor=%v limited=%v", len(first.Rows), first.HasMore, first.NextCursor != "", limited)
	}
	second, err := ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Before: first.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Rows) != 2 || second.HasMore || second.Rows[0].Text != "oldest" {
		t.Fatal("deadline lost older blocks")
	}
	seen := map[string]bool{}
	for _, row := range append(first.Rows, second.Rows...) {
		if seen[row.SourceID] {
			t.Fatal("deadline duplicated a block")
		}
		seen[row.SourceID] = true
	}
}
