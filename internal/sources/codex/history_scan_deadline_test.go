package codex

import (
	"testing"
	"time"
)

func TestCodexHistoryScanDeadlineRetainsCompleteRecordCursor(t *testing.T) {
	f := newPageFixture(t, pageMessage("first"), pageMessage("second"), pageMessage("third"))
	base := time.Unix(1, 0)
	calls := 0
	clock := func() time.Time {
		calls++
		if calls <= 3 {
			return base
		}
		return base.Add(2 * time.Second)
	}
	page, err := readHistoryPageAt(f.home, "/fixture/pages", "synthetic-pages", HistoryPageRequest{}, clock)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, v := range page.Limits {
		found = found || v.Code == "scan_time_budget_exhausted"
	}
	if len(page.Rows) != 1 || !page.HasMore || page.NextCursor == "" || !found {
		t.Fatalf("clock control did not stop at complete record: rows%d more%v cursor%v limit%v", len(page.Rows), page.HasMore, page.NextCursor != "", found)
	}
	next := f.read(t, HistoryPageRequest{Before: page.NextCursor})
	if next.HasMore || len(next.Rows) != 2 || next.Rows[0].Text != "first" || next.Rows[1].Text != "second" {
		t.Fatal("deadline cursor dropped earlier records")
	}
}
