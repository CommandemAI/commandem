package platformimport

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func portableRequestFixture() PortablePreviewRequest {
	return PortablePreviewRequest{Format: PortablePreviewRequestFormat, SchemaVersion: 1,
		SourceRoot: "/selected-source", ArtifactPath: "portable.json", ArchiveRoot: "/private-archive",
		Origin:   Origin{Platform: "cursor", OwnerID: "selected-owner", WorkspaceID: "selected-workspace"},
		Mappings: []PortablePreviewMapping{{ItemID: "chat-1", ProjectID: "selected-project"}}}
}

func portableRequestJSON(t *testing.T, request PortablePreviewRequest) []byte {
	t.Helper()
	data, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func expectPortableRequestError(t *testing.T, err error, code string) {
	t.Helper()
	var refusal *ValidationError
	if !errors.As(err, &refusal) || refusal.Code != "request_"+code || refusal.Field != "/request" {
		t.Fatalf("expected request_%s at /request, got %v", code, err)
	}
}

func TestPortablePreviewRequestHealthyAndSelectionCopy(t *testing.T) {
	request := portableRequestFixture()
	actual, err := DecodePortablePreviewRequest(portableRequestJSON(t, request))
	if err != nil || !reflect.DeepEqual(actual, request) {
		t.Fatalf("strict healthy request failed: %v", err)
	}
	selection := actual.Selection()
	if selection.Origin != actual.Origin || len(selection.Mappings) != 1 || selection.Mappings[0].ItemID != "chat-1" {
		t.Fatal("request mapping did not convert into explicit existing Selection")
	}
	selection.Mappings[0].ProjectID = "changed-copy"
	if actual.Mappings[0].ProjectID != request.Mappings[0].ProjectID {
		t.Fatal("Selection shares request mapping storage")
	}
	t.Log("delivery: exact request format/fields admitted with nonexistent lexical roots; existing Selection is detached, no filesystem admission inferred")
}

func TestPortablePreviewRequestStrictWireControls(t *testing.T) {
	valid := portableRequestJSON(t, portableRequestFixture())
	for _, test := range []struct {
		name, code string
		data       []byte
	}{
		{"duplicate", "duplicate_field", bytes.Replace(valid, []byte(`"schema_version":1`), []byte(`"schema_version":1,"schema_version":1`), 1)},
		{"unknown", "unknown_field", append([]byte(`{"unknown-canary":"body-canary",`), valid[1:]...)},
		{"wrong_case", "unknown_field", bytes.Replace(valid, []byte(`"source_root"`), []byte(`"Source_Root"`), 1)},
		{"missing", "missing_field", bytes.Replace(valid, []byte(`"format":"`+PortablePreviewRequestFormat+`",`), nil, 1)},
		{"null_root", "null_field", bytes.Replace(valid, []byte(`"source_root":"/selected-source"`), []byte(`"source_root":null`), 1)},
		{"null_mappings", "null_field", bytes.Replace(valid, []byte(`"mappings":[{"item_id":"chat-1","project_id":"selected-project"}]`), []byte(`"mappings":null`), 1)},
		{"wrong_type", "type", bytes.Replace(valid, []byte(`"schema_version":1`), []byte(`"schema_version":"1"`), 1)},
		{"trailing_document", "json", append(append([]byte{}, valid...), []byte(` {}`)...)},
		{"unicode_escape", "unicode", bytes.Replace(valid, []byte(`"owner_id":"selected-owner"`), []byte(`"owner_id":"\ud800"`), 1)},
		{"unicode_bytes", "unicode", []byte{'{', '"', 0xff, '"', ':', '0', '}'}},
		{"too_deep_unknown", "depth", []byte(`{"unknown":` + strings.Repeat("[", MaxDepth) + "0" + strings.Repeat("]", MaxDepth) + "}")},
	} {
		t.Run(test.name, func(t *testing.T) {
			actual, err := DecodePortablePreviewRequest(test.data)
			expectPortableRequestError(t, err, test.code)
			if !reflect.DeepEqual(actual, PortablePreviewRequest{}) {
				t.Fatal("invalid request returned partial private input")
			}
			if strings.Contains(err.Error(), "canary") {
				t.Fatal("strict request diagnostic leaked imported keys or values")
			}
		})
	}
	t.Log("delivery: strict decoder rejected malformed/ambiguous wire inputs before selected reads; diagnostics retained categorical codes only")
}

func TestPortablePreviewRequestSemanticControls(t *testing.T) {
	for _, test := range []struct {
		name, code string
		mutate     func(*PortablePreviewRequest)
	}{
		{"wrong_format", "format", func(r *PortablePreviewRequest) { r.Format = "other" }},
		{"future_schema", "format", func(r *PortablePreviewRequest) { r.SchemaVersion++ }},
		{"relative_source", "path", func(r *PortablePreviewRequest) { r.SourceRoot = "relative" }},
		{"unclean_archive", "path", func(r *PortablePreviewRequest) { r.ArchiveRoot += "/." }},
		{"artifact_traversal", "path", func(r *PortablePreviewRequest) { r.ArtifactPath = "../outside.json" }},
		{"artifact_url", "path", func(r *PortablePreviewRequest) { r.ArtifactPath = "https://example.invalid/export.json" }},
		{"long_root", "path", func(r *PortablePreviewRequest) { r.SourceRoot = "/" + strings.Repeat("x", 4096) }},
		{"deep_artifact_path", "path", func(r *PortablePreviewRequest) {
			r.ArtifactPath = strings.Repeat("nested/", MaxDepth) + "portable.json"
		}},
		{"empty_origin", "identity", func(r *PortablePreviewRequest) { r.Origin.OwnerID = "" }},
		{"long_origin", "identity", func(r *PortablePreviewRequest) { r.Origin.Platform = strings.Repeat("x", 257) }},
		{"empty_mapping", "count", func(r *PortablePreviewRequest) { r.Mappings = []PortablePreviewMapping{} }},
		{"duplicate_mapping", "mapping", func(r *PortablePreviewRequest) { r.Mappings = append(r.Mappings, r.Mappings[0]) }},
		{"bad_item", "identity", func(r *PortablePreviewRequest) { r.Mappings[0].ItemID = "bad/item" }},
		{"long_project", "identity", func(r *PortablePreviewRequest) { r.Mappings[0].ProjectID = strings.Repeat("x", 257) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := portableRequestFixture()
			test.mutate(&request)
			_, err := DecodePortablePreviewRequest(portableRequestJSON(t, request))
			expectPortableRequestError(t, err, test.code)
		})
	}
}

func TestPortablePreviewRequestExactBounds(t *testing.T) {
	request := portableRequestFixture()
	request.SourceRoot = "/" + strings.Repeat("x", 4095)
	request.Mappings = make([]PortablePreviewMapping, MaxEntries)
	for index := range request.Mappings {
		request.Mappings[index] = PortablePreviewMapping{ItemID: "item-" + strconv.Itoa(index), ProjectID: strings.Repeat("p", 256)}
	}
	raw := portableRequestJSON(t, request)
	exact := append(append([]byte{}, raw...), bytes.Repeat([]byte(" "), PortablePreviewRequestLimit-len(raw))...)
	if _, err := DecodePortablePreviewRequest(exact); err != nil {
		t.Fatalf("exact wire/path/count/label bounds failed: %v", err)
	}
	_, err := DecodePortablePreviewRequest(append(exact, ' '))
	expectPortableRequestError(t, err, "bytes")
	request.Mappings = append(request.Mappings, PortablePreviewMapping{ItemID: "one-over", ProjectID: "project"})
	_, err = DecodePortablePreviewRequest(portableRequestJSON(t, request))
	expectPortableRequestError(t, err, "count")
	t.Log("delivery: exact 512KiB wire, 4096-byte lexical root, 256 mappings and 256-byte project labels admitted; one-over wire/count refused")
}
