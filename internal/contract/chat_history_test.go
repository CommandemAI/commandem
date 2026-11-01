package contract

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/chathistorywire"
)

func historyEventSchema(t *testing.T) map[string]any {
	t.Helper()
	data, err := GenerateSchema(PayloadSpec{ID: "chat_event", Type: reflect.TypeOf(ChatEvent{})})
	if err != nil {
		t.Fatalf("acyclic history event schema: %v", err)
	}
	var schema map[string]any
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	return schema
}

func historyEventInstance(t *testing.T, rows []chathistorywire.HistoryRow) map[string]any {
	t.Helper()
	event := ChatEvent{Event: "history_page", HistoryPage: &chathistorywire.HistoryPage{
		SchemaVersion: 1, Provider: "codex", Account: "work", Session: "synthetic-history",
		Representation: "response_item", SourceCurrent: true, Rows: rows,
		NextCursor: "opaque-earlier-boundary", HasMore: true, BodyPreviewLimited: true,
		Limits: []chathistorywire.HistoryLimit{{Code: "synthetic_limit", Offset: 42}},
		Accounting: chathistorywire.HistoryAccounting{LookupUnbounded: true,
			LookupMicroseconds: 1, SourceBytes: 42, MetadataBytes: 3, WitnessBytes: 4,
			DiscoveryBytes: 5, DecodedRecords: 2},
	}}
	data, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	var instance map[string]any
	if err := json.Unmarshal(data, &instance); err != nil {
		t.Fatal(err)
	}
	return instance
}

func TestHistoryPageSchemaPreservesTypedRowsAndMetadata(t *testing.T) {
	schema := historyEventSchema(t)
	page := schema["properties"].(map[string]any)["history_page"].(map[string]any)
	properties := page["properties"].(map[string]any)
	rows := properties["rows"].(map[string]any)
	row := rows["items"].(map[string]any)
	rowProperties := row["properties"].(map[string]any)
	if len(rowProperties) != 17 || rowProperties["source_id"].(map[string]any)["type"] != "string" ||
		rowProperties["history_partial"].(map[string]any)["type"] != "boolean" {
		t.Fatal("schema lost the typed historical display subset")
	}
	if _, recursive := rowProperties["history_page"]; recursive {
		t.Fatal("history row recursively contains a history page")
	}
	for _, name := range []string{"stepCount", "earlierSteps"} {
		property, ok := rowProperties[name].(map[string]any)
		if !ok || property["type"] != "integer" {
			t.Fatalf("optional %s count is not an integer", name)
		}
		if required, ok := row["required"].([]any); ok {
			for _, field := range required {
				if field == name {
					t.Fatalf("legacy history rows now require %s", name)
				}
			}
		}
	}
	for _, tc := range []struct {
		name string
		rows []chathistorywire.HistoryRow
	}{
		{"empty-page-array", []chathistorywire.HistoryRow{}},
		{"counted-reasoning-and-omission", []chathistorywire.HistoryRow{
			{Event: "history_activity", Role: "assistant", Historical: true,
				SourceID: "counter", RecordRevision: "fixture-v1", HistoryPartial: true,
				HistoryActivityKind: "thinking", StepCount: 120},
			{Event: "message", Role: "assistant", Text: "Synthetic answer", Historical: true,
				SourceID: "answer", RecordRevision: "fixture-v1", EarlierSteps: 17},
		}},
		{"message-and-activity", []chathistorywire.HistoryRow{
			{Event: "message", Role: "user", Text: "synthetic", Historical: true,
				SourceID: "source-1", RecordRevision: "revision-1", MessageBodyTruncated: true},
			{Event: "history_activity", Tool: "read", ToolID: "call-1", ToolInput: "synthetic",
				FilePath: "synthetic.txt", ToolError: true, Historical: true, SourceID: "source-2",
				RecordRevision: "revision-2", HistoryPartial: true, HistoryActivityKind: "tool_call"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateJSONSchema(historyEventInstance(t, tc.rows), schema); err != nil {
				t.Fatalf("real serialized history shape rejected: %v", err)
			}
		})
	}
}

func TestHistoryPageSchemaRejectsMalformedNestedValues(t *testing.T) {
	schema := historyEventSchema(t)
	for _, kind := range []string{"row-source-id", "accounting-bytes", "missing-rows", "missing-source_id", "missing-record_revision", "missing-historical"} {
		t.Run(kind, func(t *testing.T) {
			instance := historyEventInstance(t, []chathistorywire.HistoryRow{{
				Event: "message", SourceID: "source-1", RecordRevision: "revision-1", Historical: true,
			}})
			page := instance["history_page"].(map[string]any)
			wantPath := ""
			switch kind {
			case "row-source-id":
				page["rows"].([]any)[0].(map[string]any)["source_id"] = true
				wantPath = "history_page.rows[0].source_id"
			case "accounting-bytes":
				page["accounting"].(map[string]any)["source_bytes"] = "not-an-integer"
				wantPath = "history_page.accounting.source_bytes"
			case "missing-rows":
				delete(page, "rows")
				wantPath = `missing required field "rows"`
			default:
				field := strings.TrimPrefix(kind, "missing-")
				delete(page["rows"].([]any)[0].(map[string]any), field)
				wantPath = `missing required field "` + field + `"`
			}
			if err := validateJSONSchema(instance, schema); err == nil || !strings.Contains(err.Error(), wantPath) {
				t.Fatalf("malformed nested %s must fail at %q, got %v", kind, wantPath, err)
			}
		})
	}
}
