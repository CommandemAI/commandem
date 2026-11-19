package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

// Exercise the actual binary with native records, available fake providers and
// no catalog production symbols. No provider, adapter, native app or owner data.
func TestNativeCatalogBinaryCurrentSourceBaseline(t *testing.T) {
	t.Parallel()
	f := newBindingSetupCLI(t)
	if err := os.MkdirAll(f.support, 0o700); err != nil {
		t.Fatal(err)
	}
	store := collabsync.NewNativeStore(filepath.Join(f.support, "collaboration.json"))
	target := collabsync.TargetRef{Kind: collabsync.TargetMission, ProjectID: "catalog-project", ObjectID: "m-bf5eb082", DisplayPath: "Unrelated stored presentation"}
	author := collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "synthetic-catalog-owner"}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	body := "Selected native Note catalog."
	sum := sha256.Sum256([]byte(body))
	note := collabsync.NoteDocument{ID: "catalog-note", Target: target, Title: "Unrelated heading", CurrentRevision: "catalog-note-r1", Visibility: collabsync.VisibilityProject, CreatedBy: author, CreatedAt: at}
	revision := collabsync.NoteRevision{ID: note.CurrentRevision, DocumentID: note.ID, Body: body, BodyHash: "sha256:" + hex.EncodeToString(sum[:]), Author: author, CreatedAt: at, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}}
	if err := store.Update(func(state *collabsync.NativeState) error {
		state.Notes = append(state.Notes, note)
		state.NoteRevisions = append(state.NoteRevisions, revision)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	parent, err := store.AddComment(target, collabsync.CommentMutation{Body: "Unrelated parent Comment.", Author: author, Visibility: collabsync.VisibilityProject})
	if err != nil {
		t.Fatal(err)
	}
	comment, err := store.AddComment(target, collabsync.CommentMutation{Body: "Selected native Comment catalog.", ParentID: parent.ID, Author: author, Visibility: collabsync.VisibilityProject})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(state *collabsync.NativeState) error {
		for i := range state.Threads {
			if state.Threads[i].ID == comment.ThreadID {
				state.Threads[i].ID = "legacy-binary-thread-without-id-convention"
				for j := range state.Comments {
					if state.Comments[j].ThreadID == comment.ThreadID {
						state.Comments[j].ThreadID = state.Threads[i].ID
					}
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := collaborationFileModesTree(t, f.c.home)
	unchanged := func(t *testing.T) {
		t.Helper()
		f.noProvider()
		if after := collaborationFileModesTree(t, f.c.home); !reflect.DeepEqual(before, after) {
			t.Fatal("read-only binary inspection changed synthetic file inventory")
		}
	}
	healthy := t.Run("existing_inventory_and_both_source_captures_healthy", func(t *testing.T) {
		request := collabsync.NativeNoteInventoryRequest{SchemaVersion: 1, ProjectID: target.ProjectID}
		out, diagnostic, code := f.run(bindingSetupJSON(t, request), "sync", "collaboration", "--inspect-native-note-inventory", "-", "--json")
		if code != 0 || diagnostic != "" {
			t.Fatalf("INVALID real healthy inventory: exit=%d diagnostic=%q", code, diagnostic)
		}
		var envelope struct {
			Inventory collabsync.NativeNoteInventory `json:"native_note_inventory"`
		}
		if err := json.Unmarshal([]byte(out), &envelope); err != nil {
			t.Fatal(err)
		}
		if len(envelope.Inventory.Notes) != 1 || envelope.Inventory.Notes[0].ID != note.ID {
			t.Fatal("INVALID real current inventory selectors")
		}
		for _, request := range []collabsync.NativeSourceCaptureRequest{
			{SchemaVersion: 1, ArtifactKind: collabsync.ArtifactNote, ArtifactID: note.ID, Target: target, ExpectedRevision: revision.ID},
			{SchemaVersion: 1, ArtifactKind: collabsync.ArtifactComment, ArtifactID: comment.ID, Target: target, ExpectedRevision: comment.Revision},
		} {
			out, diagnostic, code := f.run(bindingSetupJSON(t, request), "sync", "collaboration", "--inspect-native-source", "-", "--json")
			if code != 0 || diagnostic != "" {
				t.Fatalf("INVALID real healthy %s capture: exit=%d diagnostic=%q", request.ArtifactKind, code, diagnostic)
			}
			var got struct {
				Capture collabsync.NativeSourceCapture `json:"native_source_capture"`
			}
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatal(err)
			}
			want, err := collabsync.InspectNativeSource(store, request)
			if err != nil || !reflect.DeepEqual(got.Capture, want) || want.Source.Body == "" {
				t.Fatalf("INVALID real %s capture differs from persisted source: %v", request.ArtifactKind, err)
			}
		}
		unchanged(t)
	})
	if !healthy {
		return
	}
	t.Run("proposed_catalog_returns_current_note_and_comment_metadata", func(t *testing.T) {
		request := map[string]any{"schema_version": 1, "project_id": target.ProjectID, "privacy_mode": "standard", "query": "Selected native", "include_private": false}
		out, diagnostic, code := f.run(bindingSetupJSON(t, request), "sync", "collaboration", "--inspect-native-catalog", "-", "--json")
		unchanged(t)
		if code != 0 || diagnostic != "" {
			t.Fatalf("optional native catalog binary entrypoint unavailable: exit=%d diagnostic=%q; persisted Note+Comment existing captures healthy", code, diagnostic)
		}
		var response struct {
			Catalog struct {
				Matches []struct {
					Kind     string `json:"kind"`
					ID       string `json:"id"`
					Revision string `json:"revision"`
				} `json:"matches"`
			} `json:"native_catalog"`
		}
		if err := json.Unmarshal([]byte(out), &response); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"note/" + note.ID: revision.ID, "comment/" + comment.ID: comment.Revision}
		if len(response.Catalog.Matches) != len(want) {
			t.Fatalf("binary catalog matches=%d, want exact current Note+Comment selectors", len(response.Catalog.Matches))
		}
		for _, row := range response.Catalog.Matches {
			key := row.Kind + "/" + row.ID
			if revision, ok := want[key]; !ok || revision != row.Revision {
				t.Fatalf("binary catalog returned wrong selector %q", key)
			}
			delete(want, key)
		}
		if len(want) != 0 {
			t.Fatal("binary catalog omitted a current native selector")
		}
	})
}

const catalogBinaryCanary615 = "CATALOG_BODY_CANARY_615"

func newCatalogBinaryFixture615(t *testing.T) (*bindingSetupCLI, *collabsync.NativeStore, collabsync.NativeCatalogRequest) {
	t.Helper()
	f := newBindingSetupCLI(t)
	if err := os.MkdirAll(f.support, 0o700); err != nil {
		t.Fatal(err)
	}
	store := collabsync.NewNativeStore(filepath.Join(f.support, "collaboration.json"))
	author := collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "synthetic-catalog-author"}
	target := collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "catalog-project", ObjectID: "catalog-project", DisplayPath: "CATALOG_DISPLAY_CANARY"}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	body := "Literal [needle]. " + catalogBinaryCanary615
	sum := sha256.Sum256([]byte(body))
	if err := store.Update(func(state *collabsync.NativeState) error {
		state.Notes = append(state.Notes, collabsync.NoteDocument{ID: "binary-private-note", Target: target, Title: "Current heading", CurrentRevision: "binary-private-r1", Visibility: collabsync.VisibilityPrivate, CreatedBy: author, CreatedAt: at})
		state.NoteRevisions = append(state.NoteRevisions, collabsync.NoteRevision{ID: "binary-private-r1", DocumentID: "binary-private-note", Body: body, BodyHash: "sha256:" + hex.EncodeToString(sum[:]), Author: author, CreatedAt: at, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	entry, err := store.AddComment(target, collabsync.CommentMutation{Body: body, Author: author, Visibility: collabsync.VisibilityPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(state *collabsync.NativeState) error {
		for i := range state.Threads {
			if state.Threads[i].ID == entry.ThreadID {
				state.Threads[i].ID = "legacy-private-reference"
				for j := range state.Comments {
					if state.Comments[j].ThreadID == entry.ThreadID {
						state.Comments[j].ThreadID = "legacy-private-reference"
					}
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return f, store, collabsync.NativeCatalogRequest{SchemaVersion: 1, ProjectID: target.ProjectID, Query: "[needle]"}
}

func decodeCatalogBinary615(t *testing.T, out string) collabsync.NativeCatalogInspection {
	t.Helper()
	var wire map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &wire); err != nil || len(wire) != 4 || string(wire["schema_version"]) != "1" || string(wire["action"]) != `"preview"` || string(wire["collaboration_sync"]) != "null" {
		t.Fatal("binary catalog standalone envelope changed")
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(wire["native_catalog"], &payload); err != nil || len(payload) != 7 || payload["query"] != nil {
		t.Fatal("binary catalog echoed query or wrong payload shape")
	}
	var result collabsync.NativeCatalogInspection
	if err := json.Unmarshal(wire["native_catalog"], &result); err != nil || result.SchemaVersion != 1 || result.NativeSchemaVersion != collabsync.NativeStoreSchemaVersion || result.Matches == nil {
		t.Fatal("binary catalog missing typed current rows")
	}
	for _, forbidden := range []string{catalogBinaryCanary615, "CATALOG_DISPLAY_CANARY", `"query":`, `"body":`, `"snippet":`, `"provenance":`, `"author":`, `"display_path":`} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("binary catalog exported excluded data %q", forbidden)
		}
	}
	return result
}

func TestNativeCatalogBinaryPrivateLiteralSelectorsAndNoSideEffects(t *testing.T) {
	t.Parallel()
	f, store, request := newCatalogBinaryFixture615(t)
	inspect := func(r collabsync.NativeCatalogRequest, file bool) (collabsync.NativeCatalogInspection, string) {
		t.Helper()
		raw := bindingSetupJSON(t, r)
		input := "-"
		if file {
			input = filepath.Join(f.c.home, "catalog-request.json")
			f.write(input, raw)
		}
		before := collaborationFileModesTree(t, f.c.home)
		out, diagnostic, code := f.run(raw, "sync", "collaboration", "--inspect-native-catalog", input, "--json", "--dry-run=false")
		if code != 0 || diagnostic != "" {
			t.Fatalf("binary catalog refused: exit=%d diagnostic=%q", code, diagnostic)
		}
		f.noProvider()
		if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
			t.Fatal("binary catalog changed file inventory")
		}
		return decodeCatalogBinary615(t, out), out
	}
	got, _ := inspect(request, false)
	if len(got.Matches) != 0 || got.IncludePrivate {
		t.Fatal("binary default exposed private Note or private-thread Comment")
	}
	request.IncludePrivate = true
	got, stdinOut := inspect(request, false)
	_, fileOut := inspect(request, true)
	if fileOut != stdinOut || len(got.Matches) != 2 || !got.IncludePrivate || got.ProjectID != request.ProjectID {
		t.Fatal("explicit private file/stdin catalog differs")
	}
	state, err := os.ReadFile(store.Path())
	sum := sha256.Sum256(state)
	if err != nil || got.StateDigest != "sha256:"+hex.EncodeToString(sum[:]) {
		t.Fatal("binary catalog state proof differs")
	}
	for _, row := range got.Matches {
		if row.Visibility != collabsync.VisibilityPrivate || row.Target.DisplayPath != "" || row.Target.ProjectID != request.ProjectID || !reflect.DeepEqual(row.MatchFields, []string{"body"}) {
			t.Fatal("binary catalog selector posture changed")
		}
		r := collabsync.NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: row.Kind, ArtifactID: row.ID, Target: row.Target, ExpectedRevision: row.Revision}
		out, diagnostic, code := f.run(bindingSetupJSON(t, r), "sync", "collaboration", "--inspect-native-source", "-", "--json")
		if code != 0 || diagnostic != "" || !strings.Contains(out, catalogBinaryCanary615) {
			t.Fatal("binary catalog's exact selector cannot capture actual Source")
		}
	}
	for _, query := range []string{"needle.*", "[NEEDLE]", "[needle] ", "unmatched", "CATALOG_DISPLAY_CANARY"} {
		r := request
		r.Query = query
		got, _ := inspect(r, false)
		if len(got.Matches) != 0 {
			t.Fatal("binary literal catalog searched regex/case/metadata or trimmed query")
		}
	}
	r := request
	r.ProjectID = "Catalog-project"
	if got, _ := inspect(r, false); len(got.Matches) != 0 {
		t.Fatal("binary catalog normalized exact project identity")
	}
	// A valid explicit catalog selection must not add its union member to old modes.
	out, diagnostic, code := f.run(bindingSetupJSON(t, collabsync.NativeNoteInventoryRequest{SchemaVersion: 1, ProjectID: request.ProjectID}), "sync", "collaboration", "--inspect-native-note-inventory", "-", "--json")
	if code != 0 || diagnostic != "" || strings.Contains(out, `"native_catalog"`) || !strings.Contains(out, `"native_note_inventory"`) {
		t.Fatal("new optional union member changed existing Note inventory")
	}
	f.noProvider()
}

func TestNativeCatalogBinaryStrictRefusalsAndBrokenState(t *testing.T) {
	t.Parallel()
	f, store, request := newCatalogBinaryFixture615(t)
	healthy := bindingSetupJSON(t, request)
	for _, test := range []struct {
		name  string
		raw   []byte
		args  []string
		want  int
		cause string
	}{
		{"query_type", []byte(`{"schema_version":1,"project_id":"catalog-project","query":true}`), nil, 1, "required schema"},
		{"unknown", []byte(`{"schema_version":1,"project_id":"catalog-project","query":"` + catalogBinaryCanary615 + `","extra":true}`), nil, 1, "required schema"},
		{"duplicate", []byte(`{"schema_version":1,"project_id":"catalog-project","query":"x","query":"` + catalogBinaryCanary615 + `"}`), nil, 1, "duplicate"},
		{"unsupported_schema", []byte(`{"schema_version":2,"project_id":"catalog-project","query":"` + catalogBinaryCanary615 + `"}`), nil, 1, "request schema"},
		{"empty_query", []byte(`{"schema_version":1,"project_id":"catalog-project","query":" "}`), nil, 1, "literal query"},
		{"incognito", []byte(`{"schema_version":1,"project_id":"catalog-project","query":"` + catalogBinaryCanary615 + `","privacy_mode":"incognito"}`), nil, 1, "Incognito"},
		{"effect_selector_empty", healthy, []string{"--approve-digest="}, 2, "standalone"},
		{"other_mode", healthy, []string{"--inspect-native-source="}, 2, "standalone"},
	} {
		t.Run(test.name, func(t *testing.T) {
			before := collaborationFileModesTree(t, f.c.home)
			args := append([]string{"sync", "collaboration", "--inspect-native-catalog", "-", "--json"}, test.args...)
			out, diagnostic, code := f.run(test.raw, args...)
			if code != test.want || out != "" || !strings.Contains(diagnostic, test.cause) || strings.Contains(diagnostic, catalogBinaryCanary615) || strings.Contains(diagnostic, f.c.home) {
				t.Fatalf("binary fixed refusal mismatch: exit=%d diagnostic=%q", code, diagnostic)
			}
			f.noProvider()
			if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
				t.Fatal("binary refusal changed files")
			}
		})
	}
	if err := os.WriteFile(store.Path(), []byte(`{"schema_version":2,"secret":"`+catalogBinaryCanary615+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	before := collaborationFileModesTree(t, f.c.home)
	out, diagnostic, code := f.run(healthy, "sync", "collaboration", "--inspect-native-catalog", "-", "--json")
	if code != 1 || out != "" || !strings.Contains(diagnostic, "native catalog state JSON") || strings.Contains(diagnostic, catalogBinaryCanary615) {
		t.Fatal("binary strict state failure recovered, leaked, or became empty success")
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("binary corrupt state refusal wrote recovery files")
	}
	f.noProvider()
}

func TestNativeCatalogBinaryOperandsRefuseWithoutReadingInput(t *testing.T) {
	t.Parallel()
	f, _, _ := newCatalogBinaryFixture615(t)
	missing := filepath.Join(f.c.home, catalogBinaryCanary615)
	for _, tail := range [][]string{{catalogBinaryCanary615}, {"--", "--inspect-native-catalog", catalogBinaryCanary615}} {
		before := collaborationFileModesTree(t, f.c.home)
		args := append([]string{"sync", "collaboration", "--inspect-native-catalog", missing, "--json"}, tail...)
		out, diagnostic, code := f.run([]byte(catalogBinaryCanary615), args...)
		if code != 2 || out != "" || !strings.Contains(diagnostic, "usage:") || strings.Contains(diagnostic, catalogBinaryCanary615) {
			t.Fatalf("binary operands escaped fixed usage refusal: exit=%d diagnostic=%q", code, diagnostic)
		}
		f.noProvider()
		if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
			t.Fatal("operand refusal changed private fixture files")
		}
	}
}

func TestNativeCatalogBinaryWrongTargetRefuses(t *testing.T) {
	t.Parallel()
	f, _, _ := newCatalogBinaryFixture615(t)
	for _, target := range []string{"planning", ""} {
		for _, input := range []string{filepath.Join(f.c.home, catalogBinaryCanary615), ""} {
			name := target + "/file"
			if input == "" {
				name = target + "/explicit_empty"
			}
			t.Run(name, func(t *testing.T) {
				args := []string{"sync"}
				if target != "" {
					args = append(args, target)
				}
				args = append(args, "--inspect-native-catalog="+input, "--json")
				before := collaborationFileModesTree(t, f.c.home)
				out, diagnostic, code := f.run([]byte(catalogBinaryCanary615), args...)
				f.noProvider()
				unchanged := reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home))
				if code != 2 || out != "" || !strings.Contains(diagnostic, "--inspect-native-catalog is only used with sync collaboration") || strings.Contains(diagnostic, catalogBinaryCanary615) || !unchanged {
					t.Fatalf("binary wrongtarget ignored standalone mode: exit=%d stdout_empty=%t unchanged=%t diagnostic=%q", code, out == "", unchanged, diagnostic)
				}
			})
		}
	}
}
