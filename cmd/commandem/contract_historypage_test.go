package main

import (
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/chathistorywire"
	"github.com/CommandemAI/commandem/internal/contract"
)

// History rows keep the event display subset but must never inherit recursive
// page, approval, or live-turn fields from the full ChatEvent envelope.
func TestHistoryRowMatchesDisplayEventFields(t *testing.T) {
	row := jsonFields(reflect.TypeOf(chathistorywire.HistoryRow{}))
	if len(row) != 17 {
		t.Fatalf("history row has %d JSON fields, want 17 reviewed display fields", len(row))
	}
	for _, name := range []string{"stepCount", "earlierSteps"} {
		field, ok := row[name]
		if !ok || field.kind != reflect.Int || field.tag != name+",omitempty" {
			t.Errorf("optional %s display count = %+v, want integer with omitempty", name, field)
		}
	}
	for _, typ := range []reflect.Type{reflect.TypeOf(agents.ChatEvent{}), reflect.TypeOf(contract.ChatEvent{})} {
		fields := jsonFields(typ)
		for name, want := range row {
			got, ok := fields[name]
			// These are required on every new history row; the existing full
			// event keeps them optional because most live events lack them.
			wantEventTag := want.tag
			switch name {
			case "source_id", "record_revision", "historical":
				if want.tag != name {
					t.Errorf("history row %q must be required", name)
				}
				wantEventTag = name + ",omitempty"
			}
			if !ok || got.tag != wantEventTag || got.kind != want.kind {
				t.Errorf("%s display field %q = %+v, want tag %q / kind %s", typ, name, got, wantEventTag, want.kind)
			}
		}
		page, ok := typ.FieldByName("HistoryPage")
		if !ok || page.Type != reflect.TypeOf((*chathistorywire.HistoryPage)(nil)) {
			t.Errorf("%s must use the shared HistoryPage pointer directly", typ)
		}
	}
	for _, excluded := range []string{"history_page", "confirm_id", "turn_id", "privacy", "notice_category"} {
		if _, ok := row[excluded]; ok {
			t.Errorf("history row contains non-display envelope field %q", excluded)
		}
	}
}
