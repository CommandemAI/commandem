package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/journal"
)

// Stronger than matching refusal wording behind the nil default binding: these
// cases have a standard synthetic subject and an enabled FAKE receiver, so a
// removed process fence actually reaches the receiver. No production wiring.
func TestJournalCurrentProcessMarkersBlockFakeReceiver(t *testing.T) {
	for _, key := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(key, func(t *testing.T) {
			journalCLIFixture(t)
			w, guards, factories := journalFakeBindings(t, map[string]string{"one": "standard"})
			t.Setenv(key, "1")
			code, out, _ := journalCapture(t, "mark", "--run", "one", "--seen", "--json")
			if code != 1 || out != "" || w.batch != 0 || *guards != 0 || *factories != 0 {
				t.Fatalf("process marker reached fake consumer: exit=%d batch=%d guards=%d factories=%d", code, w.batch, *guards, *factories)
			}
			journalAssertAbsent(t)
		})
	}
}

func TestJournalCurrentRunHeaderHealthyRequestedHeader(t *testing.T) {
	limits := journalRunReadLimits{Bytes: 4096, RecordBytes: 1024, Records: 2}
	rows, err := journalReadLiveHeaders(strings.NewReader(`{"schema_version":2,"runs":[{"run_id":"one","project":"Harbor Desk"}]}`), map[string]bool{"one": true}, limits)
	if err != nil || len(rows) != 1 || rows["one"] == nil || rows["one"].Project != "Harbor Desk" {
		t.Fatal("healthy exact requested header refused")
	}
}

// Every input is finite and <3 KiB. Removing parser caps cannot leave a live
// child or a growing reader. Existing schema/count test covers the other caps.
func TestJournalCurrentRunHeaderByteAndRecordBounds(t *testing.T) {
	for _, tc := range []struct {
		name          string
		bytes, record int64
		payload       int
	}{
		{"total-bytes", 80, 1024, 160}, {"one-record", 8192, 1024, 2048},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := `{"schema_version":2,"runs":[],"unknown":"` + strings.Repeat("x", tc.payload) + `"}`
			limits := journalRunReadLimits{Bytes: tc.bytes, RecordBytes: tc.record, Records: 4}
			if _, err := journalReadLiveHeaders(strings.NewReader(input), nil, limits); err == nil {
				t.Fatal("finite oversized input passed parser bound")
			}
		})
	}
}

func TestJournalCurrentRunHeaderSchemaAndCountCeilings(t *testing.T) {
	for _, tc := range []struct{ name, input string }{
		{"schema", `{"schema_version":99,"runs":[]}`},
		{"records", `{"schema_version":2,"runs":[{"run_id":"one"},{"run_id":"two"},{"run_id":"three"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := journalReadLiveHeaders(strings.NewReader(tc.input), nil, journalRunReadLimits{Bytes: 4096, RecordBytes: 1024, Records: 2}); err == nil {
				t.Fatal("future schema or excessive record count accepted")
			}
		})
	}
}

func journalShape(t *testing.T, row journalEventRow) map[string]json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		t.Fatal("row is not JSON")
	}
	return fields
}
func TestJournalCurrentOrdinaryEnvelopeAddressingShape(t *testing.T) {
	row := journalEventRow{Ref: journal.Ref{Segment: "2026-11.jsonl", Offset: 17}, Event: journal.Event{V: 1, ID: "ordinary", Type: journal.OwnerSeen}}
	f := journalShape(t, row)
	var e journal.Event
	var ref journal.Ref
	if json.Unmarshal(f["event"], &e) != nil || e.ID != "ordinary" || json.Unmarshal(f["ref"], &ref) != nil || ref.Offset != 17 {
		t.Fatal("ordinary envelope/addressing shape changed")
	}
}
func TestJournalCurrentNewerEnvelopeAddressingShape(t *testing.T) {
	row := journalEventRow{Ref: journal.Ref{Segment: "2026-11.jsonl", Offset: 17}, Event: journal.Event{V: 2, Raw: json.RawMessage(`{"v":2,"id":"future","future_field":"synthetic"}`)}, Newer: true}
	f := journalShape(t, row)
	var e map[string]any
	var ref journal.Ref
	var newer bool
	if json.Unmarshal(f["event"], &e) != nil || e["future_field"] != "synthetic" || json.Unmarshal(f["ref"], &ref) != nil || ref.Offset != 17 || json.Unmarshal(f["newer"], &newer) != nil || !newer {
		t.Fatal("newer raw envelope/addressing fields lost")
	}
}
