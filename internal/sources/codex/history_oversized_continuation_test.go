package codex

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestCodexHistoryOversizedRecordContinuesWithExplicitOmission(t *testing.T) {
	const budget = 64 * 1024
	f := newPageFixture(t, pageMessage("oldest"), pageMessage(strings.Repeat("x", 3*budget)), pageMessage("newest"))
	cursor := ""
	seen := map[string]bool{}
	texts := map[string]bool{}
	fragments := 0
	omitted := false
	for ordinal := 0; ; ordinal++ {
		if ordinal > 12 {
			t.Fatal("oversized omission did not reach beginning")
		}
		page := f.read(t, HistoryPageRequest{Before: cursor, Rows: 1, MaxBytes: budget, Representation: HistoryPageResponseItems})
		if page.Accounting.SourceBytes > budget {
			t.Fatal("per-request source budget escaped")
		}
		for _, limit := range page.Limits {
			if limit.Code == "oversized_record" {
				omitted = true
			}
			if limit.Code == "malformed_record" {
				t.Fatal("omitted record fragment was decoded")
			}
		}
		for _, row := range page.Rows {
			if seen[row.SourceID] {
				t.Fatal("source identity duplicated")
			}
			seen[row.SourceID] = true
			if row.Text != "oldest" && row.Text != "newest" {
				t.Fatal("oversized body was reported recovered")
			}
			texts[row.Text] = true
		}
		if !page.HasMore {
			break
		}
		if page.NextCursor == "" || page.NextCursor == cursor {
			t.Fatal("oversized record blocks earlier history")
		}
		raw, err := base64.RawURLEncoding.DecodeString(page.NextCursor)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if json.Unmarshal(raw, &fields) != nil {
			t.Fatal("invalid opaque cursor")
		}
		if fields["d"] == true {
			fragments++
		}
		cursor = page.NextCursor
	}
	if !omitted || fragments < 2 || len(texts) != 2 || len(seen) != 2 {
		t.Fatalf("omission disclosure/inventory: omitted=%v fragments=%d rows=%d", omitted, fragments, len(seen))
	}
}

func TestCodexHistoryOversizedFragmentWitnessRefusesMutation(t *testing.T) {
	const budget = 64 * 1024
	f := newPageFixture(t, pageMessage("oldest"), pageMessage(strings.Repeat("x", 3*budget)))
	page := f.read(t, HistoryPageRequest{MaxBytes: budget, Representation: HistoryPageResponseItems})
	if page.NextCursor == "" {
		t.Fatal("oversized record must make bounded fragment progress")
	}
	cursor, err := decodeHistoryPageCursor(page.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	data[cursor.Boundary-1] = 'y'
	if err := os.WriteFile(f.path, data, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = ReadHistoryPageAt(f.home, "/fixture/pages", "synthetic-pages", HistoryPageRequest{Before: page.NextCursor, MaxBytes: budget})
	requirePageCode(t, err, "refresh_required")
}
