package codex

import "testing"

func TestHistoryPageReasoningKeepsDistinctPartsAndSourceRecords(t *testing.T) {
	// Exact duplicates are one summary part; differing text, whitespace and
	// repetition inside a part retain their source meaning.
	const record = `{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"synthetic title"},{"type":"summary_text","text":"synthetic body"},{"type":"summary_text","text":" synthetic title "},{"type":"summary_text","text":"repeated\nrepeated"}]}}`
	f := newPageFixture(t, record, record)
	page := f.read(t, HistoryPageRequest{})
	if len(page.Rows) != 2 {
		t.Fatalf("source rows = %d, want 2", len(page.Rows))
	}
	for _, row := range page.Rows {
		if row.Kind != "thinking" || row.Detail == nil || row.Detail.Text != "synthetic title\nsynthetic body\n synthetic title \nrepeated\nrepeated" {
			t.Fatalf("distinct parts changed: %+v", row)
		}
	}
	if page.Rows[0].SourceID == page.Rows[1].SourceID || page.Rows[0].Offset == page.Rows[1].Offset {
		t.Fatal("independent equal-content records lost their source identities")
	}
}
