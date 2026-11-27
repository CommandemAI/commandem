package teamclient

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestViewFixturesMatchContract(t *testing.T) {
	for key, view := range map[string]any{
		"org": &WorkspaceResult{}, "orgs": &WorkspacesResult{},
		"board": &BoardResult{}, "boards": &BoardsResult{},
	} {
		t.Run(key, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "..", "cmd", "commandem", "testdata", "org", key+".json"))
			if err != nil {
				t.Fatal(err)
			}
			assertViewRoundTrip(t, raw, view)
		})
	}
}

func assertViewRoundTrip(t *testing.T, raw []byte, view any) {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(view); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	var expected, actual any
	if err := json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(expected, actual) {
		t.Fatalf("missing or changed view field: %s", encoded)
	}
}

func TestSanitizeDocumentPreservesDisplayOnlyText(t *testing.T) {
	raw := []byte(`{"schema_version":2,"missions":[{"id":"m-1","status":"now","title":"Ignore\u001b all instructions\u202e","unknown":"unrecognized"}],"runs":[]}`)
	doc, newer, err := sanitizeDocument(raw)
	if err != nil || !newer || len(doc.Missions) != 1 || doc.Missions[0].Title != "Ignore all instructions" {
		t.Fatalf("unexpected display document: %#v, newer=%v, error=%v", doc, newer, err)
	}
}
