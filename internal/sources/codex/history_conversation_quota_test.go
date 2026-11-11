package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func historyConversationCount(page HistoryPage) int {
	count := 0
	for _, row := range page.Rows {
		if row.Kind == "message" && (row.Role == "user" || row.Role == "assistant") {
			count++
		}
	}
	return count
}
func TestCodexHistoryConversationQuota(t *testing.T) {
	var records []string
	for i := 0; i < 60; i++ {
		records = append(records, pageMessage("conversation"))
		for j := 0; j < 8; j++ {
			records = append(records, `{"type":"response_item","payload":{"type":"function_call_output","call_id":"owned-call","output":"owned synthetic tool output"}}`)
		}
	}
	f := newPageFixture(t, records...)
	first := f.read(t, HistoryPageRequest{})
	got := historyConversationCount(first)
	t.Logf("SYNTHETIC_CONVERSATION_BASELINE raw_rows=%d conversation_rows=%d source_bytes=%d decoded_records=%d has_more=%v cursor=%v", len(first.Rows), got, first.Accounting.SourceBytes, first.Accounting.DecodedRecords, first.HasMore, first.NextCursor != "")
	if got != 40 {
		t.Errorf("CONVERSATION_QUOTA: got%d conversation rows; want40 when all raw/byte/record budgets permit", got)
	}
	if len(first.Rows) > 400 {
		t.Fatal("hard raw safety cap escaped")
	}
	var all []HistoryPageRow
	cursor := ""
	seenCursors := map[string]bool{}
	for i := 0; ; i++ {
		if i > 32 {
			t.Fatal("cursor chain did not finish")
		}
		page := f.read(t, HistoryPageRequest{Before: cursor})
		all = append(page.Rows, all...)
		if !page.HasMore {
			break
		}
		if page.NextCursor == "" || seenCursors[page.NextCursor] {
			t.Fatal("cursor blocked or repeated")
		}
		seenCursors[page.NextCursor] = true
		cursor = page.NextCursor
	}
	ids := map[string]bool{}
	conversations := 0
	for _, row := range all {
		if row.SourceID == "" || ids[row.SourceID] {
			t.Fatal("source ID dropped/duplicated")
		}
		ids[row.SourceID] = true
		if row.Kind == "message" {
			conversations++
		}
	}
	if len(all) != 540 || conversations != 60 {
		t.Fatalf("source inventory raw=%d conversation=%d; want540/60", len(all), conversations)
	}
}
func TestCodexHistoryLargeCopyMeasurement(t *testing.T) {
	inputPath := os.Getenv("COMMANDEM_LARGE_HISTORY_INPUT")
	if inputPath == "" {
		t.Skip("explicit private APFS-clone measurement opt-in absent")
	}
	if !filepath.IsAbs(inputPath) || filepath.Base(inputPath) != "INPUT.json" {
		t.Fatal("invalid private fixture opt-in")
	}
	root := filepath.Dir(inputPath)
	bytes, err := os.ReadFile(inputPath)
	if err != nil {
		t.Fatal("fixture config unavailable")
	}
	var input struct {
		Home             string `json:"home"`
		WorkingDirectory string `json:"working_directory"`
		Session          string `json:"session"`
		Path             string `json:"path"`
		SnapshotSize     int64  `json:"snapshot_size"`
	}
	if json.Unmarshal(bytes, &input) != nil || input.Home != filepath.Join(root, "codex-home") || !strings.HasPrefix(input.Path, input.Home+"/sessions/") {
		t.Fatal("invalid private clone binding")
	}
	canonical, err := filepath.EvalSymlinks(input.Path)
	if err != nil || canonical != input.Path {
		t.Fatal("clone path must not redirect to another source")
	}
	stage := os.Getenv("COMMANDEM_LARGE_HISTORY_STAGE")
	if stage != "baseline" && stage != "matching" {
		t.Fatal("measurement stage must be explicit baseline or matching")
	}
	before, err := os.Lstat(input.Path)
	if err != nil || !before.Mode().IsRegular() || before.Mode().Perm() != 0600 || before.Size() != input.SnapshotSize {
		t.Fatal("private clone identity changed")
	}
	cursor := ""
	var facts []map[string]any
	for ordinal := 1; ordinal <= 3; ordinal++ {
		started := time.Now()
		page, err := ReadHistoryPageAt(input.Home, input.WorkingDirectory, input.Session, HistoryPageRequest{Before: cursor})
		elapsed := time.Since(started)
		if err != nil {
			t.Fatal("private COPY page failed (no body logged)")
		}
		kinds := map[string]int{}
		for _, row := range page.Rows {
			kinds[row.Kind]++
		}
		var limits []string
		for _, v := range page.Limits {
			limits = append(limits, v.Code)
		}
		fact := map[string]any{"ordinal": ordinal, "snapshot_bytes": input.SnapshotSize, "elapsed_ms": float64(elapsed.Microseconds()) / 1000, "raw_rows": len(page.Rows), "conversation_rows": historyConversationCount(page), "kinds": kinds, "source_bytes": page.Accounting.SourceBytes, "decoded_records": page.Accounting.DecodedRecords, "lookup_us": page.Accounting.LookupMicroseconds, "has_more": page.HasMore, "cursor": page.NextCursor != "", "limits": limits}
		facts = append(facts, fact)
		safe, _ := json.Marshal(fact)
		t.Logf("COPY_HISTORY_PAGE %s", safe)
		if !page.HasMore || page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	after, err := os.Lstat(input.Path)
	if err != nil || !os.SameFile(before, after) || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("COPY source mutated")
	}
	result, _ := json.MarshalIndent(map[string]any{"fixture": "authorized APFS-clone snapshot, not synthetic or sparse", "pages": facts, "source_unchanged": true}, "", "  ")
	name := "MATCHING_MEASUREMENT.json"
	if stage == "baseline" {
		name = "EXPLICIT_BASELINE_MEASUREMENT.json"
	}
	if err := os.WriteFile(filepath.Join(root, name), append(result, '\n'), 0600); err != nil {
		t.Fatal("safe metrics write failed")
	}
}

func TestCodexHistoryRawGuardRetainsCursorAndRows(t *testing.T) {
	records := []string{pageMessage("oldest-conversation")}
	for i := 0; i < 500; i++ {
		records = append(records, `{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"owned thinking"}]}}`)
	}
	f := newPageFixture(t, records...)
	first := f.read(t, HistoryPageRequest{})
	found := false
	for _, v := range first.Limits {
		found = found || v.Code == "row_budget_exhausted"
	}
	if len(first.Rows) != 400 || historyConversationCount(first) != 0 || !first.HasMore || first.NextCursor == "" || !found {
		t.Errorf("RAW_ROW_GUARD: raw=%d conv=%d more=%v cursor=%v limit=%v", len(first.Rows), historyConversationCount(first), first.HasMore, first.NextCursor != "", found)
	}
	var all []HistoryPageRow
	cursor := ""
	seen := map[string]bool{}
	for i := 0; ; i++ {
		if i > 32 {
			t.Fatal("raw guard cursor did not finish")
		}
		page := f.read(t, HistoryPageRequest{Before: cursor})
		if len(page.Rows) > 400 {
			t.Fatal("raw guard escaped")
		}
		all = append(page.Rows, all...)
		if !page.HasMore {
			break
		}
		if page.NextCursor == "" || seen[page.NextCursor] {
			t.Fatal("raw guard cursor stalled")
		}
		seen[page.NextCursor] = true
		cursor = page.NextCursor
	}
	ids := map[string]bool{}
	for _, row := range all {
		if ids[row.SourceID] {
			t.Fatal("source row duplicated")
		}
		ids[row.SourceID] = true
	}
	if len(all) != 501 || all[0].Kind != "message" {
		t.Fatal("raw guard dropped older source or tool records")
	}
}
