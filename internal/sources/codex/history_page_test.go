package codex

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type pageFixture struct {
	home, path string
	offsets    []int64
}

func newPageFixture(t *testing.T, records ...string) pageFixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", home)
	if err := os.Mkdir(filepath.Join(home, "sessions"), 0700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString(`{"type":"session_meta","payload":{"id":"synthetic-pages","cwd":"/fixture/pages"}}` + "\n")
	offsets := make([]int64, len(records))
	for i, r := range records {
		offsets[i] = int64(b.Len())
		b.WriteString(r)
		b.WriteByte('\n')
	}
	path := filepath.Join(home, "sessions", "rollout-synthetic-pages.jsonl")
	if err := os.WriteFile(path, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	return pageFixture{home, path, offsets}
}
func pageMessage(text string) string {
	b, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": []map[string]string{{"type": "input_text", "text": text}}}})
	return string(b)
}
func (f pageFixture) read(t *testing.T, request HistoryPageRequest) HistoryPage {
	t.Helper()
	p, err := ReadHistoryPageAt(f.home, "/fixture/pages", "synthetic-pages", request)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func requirePageCode(t *testing.T, err error, code string) {
	t.Helper()
	var typed *HistoryPageError
	if !errors.As(err, &typed) || typed.Code != code {
		t.Fatalf("error=%v, want %s", err, code)
	}
}

func TestHistoryPageThousandExactlyOnce(t *testing.T) {
	records := make([]string, 1000)
	for i := range records {
		records[i] = pageMessage(fmt.Sprintf("message-%04d", i))
	}
	f := newPageFixture(t, records...)
	before, _ := os.ReadFile(f.path)
	var all []HistoryPageRow
	cursor := ""
	previous := int64(len(before))
	pages := 0
	for {
		p := f.read(t, HistoryPageRequest{Before: cursor})
		pages++
		if p.Representation != HistoryPageResponseItems || len(p.Rows) > 40 || p.Accounting.SourceBytes > pageDefaultBytes || p.Accounting.DecodedRecords > 4096 {
			t.Fatalf("bounds: %+v", p.Accounting)
		}
		all = append(p.Rows, all...)
		if !p.HasMore {
			if p.NextCursor != "" {
				t.Fatal("EOF cursor")
			}
			break
		}
		if p.NextCursor == "" {
			t.Fatalf("incomplete page: %+v", p.Limits)
		}
		c, err := decodeHistoryPageCursor(p.NextCursor)
		if err != nil || c.Boundary >= previous {
			t.Fatalf("progress: %+v %v", c, err)
		}
		previous = c.Boundary
		cursor = p.NextCursor
	}
	if len(all) != 1000 {
		t.Fatalf("union=%d", len(all))
	}
	seen := map[string]bool{}
	for i, row := range all {
		if row.Offset != f.offsets[i] || row.Text != fmt.Sprintf("message-%04d", i) || seen[row.SourceID] {
			t.Fatalf("inventory[%d]=%+v", i, row)
		}
		seen[row.SourceID] = true
	}
	after, _ := os.ReadFile(f.path)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("source changed")
	}
	t.Logf("fixture_bytes=%d canonical_rows=%d pages=%d exact_independent_offset_inventory=true", len(before), len(all), pages)
}

func TestHistoryPageRepeatEqualTextAndAppend(t *testing.T) {
	f := newPageFixture(t, pageMessage("same"), pageMessage("same"), pageMessage("third"), pageMessage("fourth"))
	initial := f.read(t, HistoryPageRequest{Rows: 2})
	req := HistoryPageRequest{Before: initial.NextCursor, Rows: 2}
	first := f.read(t, req)
	repeat := f.read(t, req)
	if !reflect.DeepEqual(first.Rows, repeat.Rows) || len(first.Rows) != 2 || first.Rows[0].SourceID == first.Rows[1].SourceID {
		t.Fatal("repeat/equal text identity")
	}
	// Discriminating admission opposites: source-ID merge preserves two turns;
	// appending repeated pages duplicates them and text dedupe loses one.
	ids := map[string]HistoryPageRow{}
	texts := map[string]bool{}
	for _, r := range append(first.Rows, repeat.Rows...) {
		ids[r.SourceID] = r
		texts[r.Text] = true
	}
	if len(ids) != 2 || len(texts) != 1 || len(append(first.Rows, repeat.Rows...)) != 4 {
		t.Fatal("identity control cannot discriminate")
	}
	file, err := os.OpenFile(f.path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteString(pageMessage("new suffix") + "\n" + `{"unfinished":`)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	after := f.read(t, req)
	if !reflect.DeepEqual(first.Rows, after.Rows) {
		t.Fatal("append invalidated or polluted older page")
	}
	fresh := f.read(t, HistoryPageRequest{Rows: 2})
	if fresh.Rows[len(fresh.Rows)-1].Text != "new suffix" {
		t.Fatal("partial append was decoded or complete suffix omitted")
	}
}

func TestHistoryPageRefusesChangedSource(t *testing.T) {
	for _, kind := range []string{"truncate", "replace", "boundary"} {
		t.Run(kind, func(t *testing.T) {
			f := newPageFixture(t, pageMessage("one"), pageMessage("two"), pageMessage("three"))
			p := f.read(t, HistoryPageRequest{Rows: 1})
			c, _ := decodeHistoryPageCursor(p.NextCursor)
			data, _ := os.ReadFile(f.path)
			switch kind {
			case "truncate":
				if err := os.Truncate(f.path, int64(len(data)-1)); err != nil {
					t.Fatal(err)
				}
			case "replace":
				next := filepath.Join(filepath.Dir(f.path), "replacement")
				if err := os.WriteFile(next, data, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(next, f.path); err != nil {
					t.Fatal(err)
				}
			case "boundary":
				data[c.Boundary-2] = ' '
				if err := os.WriteFile(f.path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := ReadHistoryPageAt(f.home, "/fixture/pages", "synthetic-pages", HistoryPageRequest{Before: p.NextCursor})
			requirePageCode(t, err, "refresh_required")
		})
	}
}

func TestHistoryPageOutsideWitnessRevision(t *testing.T) {
	records := []string{pageMessage("old-marker"), pageMessage(strings.Repeat("padding", 100)), pageMessage("latest")}
	f := newPageFixture(t, records...)
	tail := f.read(t, HistoryPageRequest{Rows: 1})
	request := HistoryPageRequest{Before: tail.NextCursor, Rows: 2}
	old := f.read(t, request)
	data, _ := os.ReadFile(f.path)
	at := strings.Index(string(data), "old-marker")
	data[at] = 'n'
	if err := os.WriteFile(f.path, data, 0600); err != nil {
		t.Fatal(err)
	}
	current := f.read(t, request)
	if old.Rows[0].SourceID != current.Rows[0].SourceID || old.Rows[0].RecordRevision == current.Rows[0].RecordRevision {
		t.Fatal("current edit did not preserve identity/change revision")
	}
	adopted := map[string]HistoryPageRow{old.Rows[0].SourceID: old.Rows[0]}
	adopted[current.Rows[0].SourceID] = current.Rows[0]
	if len(adopted) != 1 || adopted[current.Rows[0].SourceID].Text != "nld-marker" {
		t.Fatal("revision upsert control")
	}
}

func TestHistoryPageBodyLimitIndependentFromOlder(t *testing.T) {
	f := newPageFixture(t, pageMessage(strings.Repeat("x", 256*1024)))
	p := f.read(t, HistoryPageRequest{Representation: HistoryPageResponseItems})
	if p.HasMore || len(p.Rows) != 1 || !p.Rows[0].BodyTruncated || len(p.Rows[0].Text) != 8000 {
		t.Fatalf("large body: %+v", p)
	}
	t.Logf("large_body_source_bytes=%d preview_bytes=%d has_more=%v", p.Accounting.SourceBytes, len(p.Rows[0].Text), p.HasMore)
}

func TestHistoryPageAbsoluteScanLimit(t *testing.T) {
	f := newPageFixture(t, pageMessage(strings.Repeat("x", historyBytes+1024)))
	p := f.read(t, HistoryPageRequest{MaxBytes: historyBytes * 2, Representation: HistoryPageResponseItems})
	if !p.HasMore || p.NextCursor == "" || len(p.Rows) != 0 || p.Accounting.SourceBytes != historyBytes || len(p.Limits) != 1 || p.Limits[0].Code != "oversized_record" {
		t.Fatalf("limit: %+v", p)
	}
	// The body remains omitted, but its bounded fragment must not trap all
	// earlier source bytes behind a permanent no-progress cursor.
	next := f.read(t, HistoryPageRequest{Before: p.NextCursor})
	if next.HasMore || len(next.Rows) != 0 || len(next.Limits) != 1 || next.Limits[0].Code != "oversized_record" {
		t.Fatal("omitted prefix did not reach the source beginning honestly")
	}
}

func TestHistoryPageLargeRecordsKeepSafeCursorProgress(t *testing.T) {
	f := newPageFixture(t, pageMessage(strings.Repeat("a", 600*1024)), pageMessage(strings.Repeat("b", 600*1024)))
	// An explicit budget is never extended; the default one is (sparse test).
	p := f.read(t, HistoryPageRequest{Representation: HistoryPageResponseItems, MaxBytes: pageDefaultBytes})
	if len(p.Rows) != 1 || p.Rows[0].Text[0] != 'b' || !p.HasMore || p.NextCursor == "" {
		t.Fatal("complete-record progress lost at scan budget")
	}
	next := f.read(t, HistoryPageRequest{Before: p.NextCursor})
	if len(next.Rows) != 1 || next.Rows[0].Text[0] != 'a' || next.HasMore {
		t.Fatal("older large record unreachable")
	}
}

func TestHistoryPageActivityAcrossBoundary(t *testing.T) {
	records := []string{
		`{"type":"response_item","payload":{"type":"reasoning","summary":[{"text":"reason"}]}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"call-A","name":"shell","input":"synthetic"}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call-A","output":"result-A"}}`,
		pageMessage("assistant follows"),
	}
	// Activities no longer consume the conversational quota. Preserve the real
	// call/output split at the independent raw-row safety boundary instead.
	for i := 0; i < pageMaxRawRows-2; i++ {
		records = append(records, `{"type":"response_item","payload":{"type":"reasoning","summary":[{"text":"recent filler"}]}}`)
	}
	f := newPageFixture(t, records...)
	newer := f.read(t, HistoryPageRequest{Rows: 2, Representation: HistoryPageResponseItems})
	older := f.read(t, HistoryPageRequest{Rows: 2, Before: newer.NextCursor})
	if len(newer.Rows) != pageMaxRawRows || len(older.Rows) != 2 || newer.Rows[0].Kind != "tool_output" || older.Rows[1].Kind != "tool_call" || older.Rows[0].Kind != "thinking" {
		t.Fatal("source parts lost")
	}
	if newer.Rows[0].Detail.CorrelationID != "call-A" || older.Rows[1].Detail.CorrelationID != "call-A" || !newer.Rows[0].Partial || !older.Rows[1].Partial || newer.Rows[0].Detail.Output != "result-A" {
		t.Fatal("correlation/partial lost")
	}
}

func TestHistoryPageRepresentationDiscoveryAndInvalidCursor(t *testing.T) {
	event := `{"type":"event_msg","payload":{"type":"user_message","message":"same"}}`
	t.Run("modern mirrors", func(t *testing.T) {
		f := newPageFixture(t, event, pageMessage("same"), event, pageMessage("same"))
		p := f.read(t, HistoryPageRequest{})
		if len(p.Rows) != 2 || p.Representation != HistoryPageResponseItems {
			t.Fatal("mirror mode")
		}
	})
	t.Run("legacy", func(t *testing.T) {
		f := newPageFixture(t, event, event)
		p := f.read(t, HistoryPageRequest{})
		if len(p.Rows) != 2 || p.Representation != HistoryPageEvents {
			t.Fatal("legacy mode")
		}
	})
	t.Run("legacy encountering modern", func(t *testing.T) {
		f := newPageFixture(t, pageMessage("modern"), event)
		_, err := ReadHistoryPageAt(f.home, "/fixture/pages", "synthetic-pages", HistoryPageRequest{Representation: HistoryPageEvents})
		requirePageCode(t, err, "unsupported_representation")
	})
	t.Run("invalid", func(t *testing.T) {
		f := newPageFixture(t, pageMessage("a"), pageMessage("b"))
		p := f.read(t, HistoryPageRequest{Rows: 1})
		for _, before := range []string{"garbage", strings.Repeat("A", 4097)} {
			_, err := ReadHistoryPageAt(f.home, "/fixture/pages", "synthetic-pages", HistoryPageRequest{Before: before})
			requirePageCode(t, err, "invalid_cursor")
		}
		_, err := ReadHistoryPageAt(f.home, "/fixture/pages", "synthetic-pages", HistoryPageRequest{Before: p.NextCursor, Representation: HistoryPageEvents})
		requirePageCode(t, err, "invalid_cursor")
	})
}

func TestHistoryPageRecordBudgetMakesCompleteRecordProgress(t *testing.T) {
	records := make([]string, 10000)
	for i := range records {
		records[i] = `{}`
	}
	f := newPageFixture(t, records...)
	p := f.read(t, HistoryPageRequest{Representation: HistoryPageResponseItems})
	if len(p.Rows) != 0 || p.Accounting.DecodedRecords != pageMaxRecords || !p.HasMore || p.NextCursor == "" || len(p.Limits) != 1 || p.Limits[0].Code != "record_budget_exhausted" {
		t.Fatalf("record budget: %+v", p)
	}
	c, _ := decodeHistoryPageCursor(p.NextCursor)
	if c.Boundary != f.offsets[10000-pageMaxRecords] {
		t.Fatal("mid-record boundary")
	}
}

func TestHistoryPageMalformedRecordsDiscloseAndProgress(t *testing.T) {
	for _, bad := range []string{`{"broken":`, string([]byte{0xff, 0xfe})} {
		t.Run(fmt.Sprintf("bad-%x", bad), func(t *testing.T) {
			f := newPageFixture(t, pageMessage("older"), bad, pageMessage("newer"))
			first := f.read(t, HistoryPageRequest{Rows: 1, Representation: HistoryPageResponseItems})
			older := f.read(t, HistoryPageRequest{Rows: 1, Before: first.NextCursor})
			if len(older.Rows) != 1 || older.Rows[0].Text != "older" || !older.HasMore || older.NextCursor == "" || len(older.Limits) != 1 || older.Limits[0].Code != "malformed_record" {
				t.Fatalf("malformed progress: %+v", older)
			}
			next := f.read(t, HistoryPageRequest{Before: older.NextCursor})
			if next.HasMore || len(next.Rows) != 0 {
				t.Fatal("metadata EOF")
			}
		})
	}
}

func TestHistoryPageRequestClampsAndScope(t *testing.T) {
	records := make([]string, 200)
	for i := range records {
		records[i] = pageMessage("same")
	}
	f := newPageFixture(t, records...)
	p := f.read(t, HistoryPageRequest{Rows: 1000, MaxBytes: historyBytes * 2})
	if len(p.Rows) != historyRows || p.Accounting.SourceBytes > historyBytes {
		t.Fatal("unclamped budgets")
	}
	for _, request := range []HistoryPageRequest{{Rows: -1}, {MaxBytes: -1}, {Representation: "unknown"}} {
		_, err := ReadHistoryPageAt(f.home, "/fixture/pages", "synthetic-pages", request)
		code := "invalid_request"
		if request.Representation != "" {
			code = "unsupported_representation"
		}
		requirePageCode(t, err, code)
	}
	other := newPageFixture(t, records...)
	_, err := ReadHistoryPageAt(other.home, "/fixture/pages", "synthetic-pages", HistoryPageRequest{Before: p.NextCursor})
	requirePageCode(t, err, "invalid_cursor")
}
