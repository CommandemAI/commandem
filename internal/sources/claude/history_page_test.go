//go:build darwin || linux

package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func claudePageFixture(t *testing.T, records ...string) (string, string) {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, "projects", EncodePath("/fixture/pages"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "claude-pages.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(records, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return home, path
}
func claudePageMessage(text string) string {
	b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}})
	return string(b)
}
func TestClaudeHistoryPageQuietAndMalformedCursorAdvance(t *testing.T) {
	for _, kind := range []string{"quiet", "malformed"} {
		t.Run(kind, func(t *testing.T) {
			records := []string{claudePageMessage("first-record")}
			quiet := `{"type":"progress"}`
			if kind == "malformed" {
				quiet = `{malformed`
			}
			for i := 0; i < 5000; i++ {
				records = append(records, quiet)
			}
			home, _ := claudePageFixture(t, records...)
			first, err := ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{})
			if err != nil {
				t.Fatal(err)
			}
			if len(first.Rows) != 0 || !first.HasMore || first.NextCursor == "" || first.Accounting.DecodedRecords != 4096 || first.Accounting.SourceBytes > 1<<20 {
				t.Fatalf("non-display page must advance: %+v", first)
			}
			next, err := ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Before: first.NextCursor})
			if err != nil {
				t.Fatal(err)
			}
			if len(next.Rows) != 1 || next.Rows[0].Text != "first-record" || next.HasMore || next.NextCursor != "" {
				t.Fatalf("true first record unreachable: %+v", next)
			}
			if kind == "malformed" {
				found := false
				for _, v := range first.Limits {
					found = found || v.Code == "malformed_record"
				}
				if !found {
					t.Fatal("malformed omission undisclosed")
				}
			}
		})
	}
}
func TestClaudeHistoryPageOversizedRecordDoesNotHideOlderHistory(t *testing.T) {
	home, path := claudePageFixture(t, claudePageMessage("oldest"), claudePageMessage(strings.Repeat("large", 700000)), claudePageMessage("newest"))
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cursor := ""
	seen := map[string]bool{}
	var all []string
	sawOmission := false
	sawEmptyAdvance := false
	pages := 0
	for {
		page, err := ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Before: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if pages > 16 {
			t.Fatal("bounded fragment chain did not finish")
		}
		if page.Accounting.SourceBytes > 1<<20 || page.Accounting.DecodedRecords > 4096 || len(page.Rows) > 40 {
			t.Fatal("per-request bound escaped")
		}
		texts := []string{}
		for _, row := range page.Rows {
			texts = append(texts, row.Text)
		}
		all = append(texts, all...)
		for _, v := range page.Limits {
			if v.Code == "oversized_record" {
				sawOmission = true
			}
		}
		if !page.HasMore {
			break
		}
		if page.NextCursor == "" || seen[page.NextCursor] {
			t.Fatal("oversized fragment stalled or repeated")
		}
		if len(page.Rows) == 0 {
			sawEmptyAdvance = true
		}
		seen[page.NextCursor] = true
		cursor = page.NextCursor
	}
	if strings.Join(all, ",") != "oldest,newest" || !sawOmission || !sawEmptyAdvance {
		t.Fatalf("older history lost or omission hidden: rows%v omission%v empty%v", all, sawOmission, sawEmptyAdvance)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(original) {
		t.Fatal("page read mutated source")
	}
}
func TestClaudeHistoryPageBlockCursorAndClipping(t *testing.T) {
	blocks := []map[string]any{}
	for i := 0; i < 123; i++ {
		blocks = append(blocks, map[string]any{"type": "thinking", "thinking": fmt.Sprintf("block-%03d", i)})
	}
	raw, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": blocks}})
	longThinking, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []map[string]string{{"type": "thinking", "thinking": strings.Repeat("🙂", 2500)}}}})
	home, _ := claudePageFixture(t, string(raw), string(longThinking))
	cursor := ""
	var all []string
	ids := map[string]bool{}
	clipped := false
	for pages := 0; ; pages++ {
		if pages > 8 {
			t.Fatal("block cursor loop")
		}
		page, err := ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Before: cursor})
		if err != nil {
			t.Fatal(err)
		}
		texts := []string{}
		for _, row := range page.Rows {
			if row.SourceID == "" || ids[row.SourceID] || !utf8.ValidString(row.Text) {
				t.Fatal("identity/UTF8 invalid")
			}
			ids[row.SourceID] = true
			if row.Event == "history_activity" && !row.HistoryPartial {
				t.Fatal("activity lifecycle overstated")
			}
			if row.MessageBodyTruncated {
				clipped = true
				if len(row.Text) != 8000 {
					t.Fatal("preview byte cap changed")
				}
			}
			texts = append(texts, row.Text)
		}
		all = append(texts, all...)
		if !page.HasMore {
			break
		}
		if page.NextCursor == "" || page.NextCursor == cursor {
			t.Fatal("multi-block record stalled")
		}
		cursor = page.NextCursor
	}
	if len(all) != 124 || len(ids) != 124 || !clipped {
		t.Fatalf("blocks dropped/duplicated: rows%d ids%d clipped%v", len(all), len(ids), clipped)
	}
	for i := 0; i < 123; i++ {
		if all[i] != fmt.Sprintf("block-%03d", i) {
			t.Fatalf("block%d reordered", i)
		}
	}
}
func TestClaudeHistoryPagePartialRecordEditsRequireRefresh(t *testing.T) {
	blocks := []map[string]string{}
	// Fill the independent raw-record cap, rather than relying on activity
	// rows consuming the conversational quota.
	for i := 0; i < historyPageMaximumRawRows+1; i++ {
		blocks = append(blocks, map[string]string{"type": "thinking", "thinking": fmt.Sprintf("block-%03d", i)})
	}
	raw, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": blocks}})
	home, path := claudePageFixture(t, string(raw))
	first, err := ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if !first.HasMore || first.NextCursor == "" || len(first.Rows) != historyPageMaximumRawRows {
		t.Fatal("fixture must leave part of this record unread")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(data), "block-000", "block-XXX", 1)
	if changed == string(data) {
		t.Fatal("invalid edit fixture")
	}
	if err := os.WriteFile(path, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Before: first.NextCursor})
	failure, ok := err.(*HistoryPageError)
	if !ok || failure.Code != "refresh_required" {
		t.Fatalf("partially consumed record edit accepted: %v", err)
	}
}

func TestClaudeHistoryPagePlainMessageKeepsExistingPreviewRange(t *testing.T) {
	text := strings.Repeat("m", 12000)
	home, _ := claudePageFixture(t, claudePageMessage(text))
	page, err := ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != 1 || page.Rows[0].Text != text || page.Rows[0].MessageBodyTruncated || page.BodyPreviewLimited {
		t.Fatal("new pager prematurely clipped existing message display range")
	}
}

func TestClaudeHistoryPageProfileNameBindsEvenWhenHomeMatches(t *testing.T) {
	var records []string
	for i := 0; i < 41; i++ {
		records = append(records, claudePageMessage(fmt.Sprint(i)))
	}
	home, _ := claudePageFixture(t, records...)
	first, err := ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Account: "work"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ReadHistoryPageAt(home, "/fixture/pages", "claude-pages", HistoryPageRequest{Account: "other", Before: first.NextCursor})
	failure, ok := err.(*HistoryPageError)
	if !ok || failure.Code != "invalid_cursor" {
		t.Fatalf("foreign Profile name accepted a cursor: %v", err)
	}
}
