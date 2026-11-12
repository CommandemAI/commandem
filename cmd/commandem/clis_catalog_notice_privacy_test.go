package main

// Existing CLI API, expected GREEN before and after private declaration copy.
import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestClisCatalogKeepsInternalSessionCopyPrivate(t *testing.T) {
	var out, diagnostics bytes.Buffer
	if code := runClisCatalog([]string{"clis", "--catalog", "--json"}, &out, &diagnostics); code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("INSTRUMENT_INVALID catalog dispatch code=%d", code)
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(out.Bytes(), &envelope) != nil || len(envelope) != 2 || envelope["schema_version"] == nil || envelope["catalog"] == nil {
		t.Fatal("CATALOG_PUBLIC_ENVELOPE_CHANGED")
	}
	var version int
	if json.Unmarshal(envelope["schema_version"], &version) != nil || version != 1 {
		t.Fatal("CATALOG_PUBLIC_VERSION_CHANGED")
	}
	var entries []map[string]json.RawMessage
	if json.Unmarshal(envelope["catalog"], &entries) != nil || len(entries) == 0 {
		t.Fatal("INSTRUMENT_INVALID catalog entries")
	}
	sawAntigravity := false
	for _, entry := range entries {
		if len(entry) != 4 || entry["id"] == nil || entry["label"] == nil || entry["summary"] == nil || entry["models"] == nil {
			t.Fatal("CATALOG_PRIVATE_DECLARATION_FIELD_EXPOSED")
		}
		var id string
		if json.Unmarshal(entry["id"], &id) != nil || id == "" {
			t.Fatal("INSTRUMENT_INVALID catalog identity")
		}
		if id == "antigravity" {
			sawAntigravity = true
		}
		var models map[string]json.RawMessage
		if json.Unmarshal(entry["models"], &models) != nil || len(models) != 3 || models["static"] == nil || models["discover_cmd"] == nil || models["effort_levels"] == nil {
			t.Fatal("CATALOG_PUBLIC_MODEL_SHAPE_CHANGED")
		}
	}
	if !sawAntigravity {
		t.Fatal("INSTRUMENT_INVALID known catalog declaration absent")
	}
}
