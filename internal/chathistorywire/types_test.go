package chathistorywire

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestHistoryPageEmptyRowsRemainArray(t *testing.T) {
	data, err := json.Marshal(HistoryPage{Rows: []HistoryRow{}})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fields["rows"], []byte("[]")) {
		t.Fatalf("rows = %s, want explicit []", fields["rows"])
	}
}
