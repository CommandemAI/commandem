package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/spf13/pflag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

// No future production symbols or flag registration: first convict the real
// current optional entrypoint absence while existing native reads stay healthy.
func TestNativeCatalogCobraCurrentSourceBaseline(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	if err := f.store.Update(func(state *collabsync.NativeState) error {
		for i := range state.Notes {
			if state.Notes[i].ID == f.note.ArtifactID {
				state.Notes[i].Visibility = collabsync.VisibilityProject
			}
		}
		for i := range state.Threads {
			if state.Threads[i].Target.ProjectID == f.note.Target.ProjectID {
				oldID := state.Threads[i].ID
				state.Threads[i].ID = "legacy-noncanonical-thread"
				state.Threads[i].Visibility = collabsync.VisibilityProject
				for j := range state.Comments {
					if state.Comments[j].ThreadID == oldID {
						state.Comments[j].ThreadID = state.Threads[i].ID
					}
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := nativeCaptureInventory615(t, f.support)
	assertUnchanged := func(t *testing.T) {
		t.Helper()
		if after := nativeCaptureInventory615(t, f.support); !reflect.DeepEqual(before, after) {
			t.Fatal("native support inventory changed during read-only inspection")
		}
	}
	healthy := t.Run("existing_inventory_and_both_source_captures_healthy", func(t *testing.T) {
		request := collabsync.NativeNoteInventoryRequest{SchemaVersion: 1, ProjectID: f.note.Target.ProjectID}
		nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
		code, out, diagnostic := nativeCaptureCobra615(t, "sync", "collaboration", "--inspect-native-note-inventory", f.input, "--json")
		if code != 0 || diagnostic != "" {
			t.Fatalf("INVALID healthy inventory: exit=%d diagnostic=%q", code, diagnostic)
		}
		got := nativeNoteInventoryWire615(t, out)
		if len(got.Notes) != 1 || got.Notes[0].ID != f.note.ArtifactID || got.Notes[0].Visibility != collabsync.VisibilityProject {
			t.Fatal("INVALID actual current Note inventory identity")
		}
		for _, request := range []collabsync.NativeSourceCaptureRequest{f.note, f.comment} {
			nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
			code, out, diagnostic := nativeCaptureCobra615(t, "sync", "collaboration", "--inspect-native-source", f.input, "--json")
			if code != 0 || diagnostic != "" {
				t.Fatalf("INVALID healthy %s capture: exit=%d diagnostic=%q", request.ArtifactKind, code, diagnostic)
			}
			var response struct {
				Capture collabsync.NativeSourceCapture `json:"native_source_capture"`
			}
			if err := json.Unmarshal([]byte(out), &response); err != nil {
				t.Fatal(err)
			}
			want, err := collabsync.InspectNativeSource(f.store, request)
			if err != nil || !reflect.DeepEqual(response.Capture, want) || want.Source.Body == "" {
				t.Fatalf("INVALID native %s capture differs from actual stored source: %v", request.ArtifactKind, err)
			}
		}
		assertUnchanged(t)
	})
	if !healthy {
		return
	}
	t.Run("proposed_catalog_returns_current_note_and_comment_metadata", func(t *testing.T) {
		request := map[string]any{"schema_version": 1, "project_id": f.note.Target.ProjectID, "privacy_mode": "standard", "query": "Selected native", "include_private": false}
		nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
		code, out, diagnostic := nativeCaptureCobra615(t, "sync", "collaboration", "--inspect-native-catalog", f.input, "--json")
		assertUnchanged(t)
		if code != 0 || diagnostic != "" {
			t.Fatalf("optional native catalog entrypoint unavailable: exit=%d diagnostic=%q; real native inventory and Note/Comment capture healthy", code, diagnostic)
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
		want := map[string]string{"note/" + f.note.ArtifactID: f.note.ExpectedRevision, "comment/" + f.comment.ArtifactID: f.comment.ExpectedRevision}
		if len(response.Catalog.Matches) != len(want) {
			t.Fatalf("catalog matches=%d, want exactly current Note+Comment", len(response.Catalog.Matches))
		}
		for _, row := range response.Catalog.Matches {
			key := row.Kind + "/" + row.ID
			if revision, ok := want[key]; !ok || revision != row.Revision {
				t.Fatalf("catalog returned wrong current selector %q", key)
			}
			delete(want, key)
		}
		if len(want) != 0 {
			t.Fatal("catalog omitted a selected current native record")
		}
	})
}

const nativeCatalogFlag615 = "--inspect-native-catalog"
const nativeCatalogCanary615 = "PRIVATE_CATALOG_CANARY_615"

func nativeCatalogRequest615(f nativeCaptureFixture615) collabsync.NativeCatalogRequest {
	return collabsync.NativeCatalogRequest{SchemaVersion: 1, ProjectID: f.note.Target.ProjectID, Query: "Selected native"}
}

func nativeCatalogWire615(t *testing.T, out string) collabsync.NativeCatalogInspection {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil || len(envelope) != 4 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != `"preview"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatal("catalog changed the standalone named collaboration envelope")
	}
	var result collabsync.NativeCatalogInspection
	if err := json.Unmarshal(envelope["native_catalog"], &result); err != nil || result.SchemaVersion != 1 || result.NativeSchemaVersion != collabsync.NativeStoreSchemaVersion || result.Matches == nil || len(result.Limits) == 0 {
		t.Fatal("catalog omitted bounded schema/array/limits metadata")
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(envelope["native_catalog"], &payload); err != nil || len(payload) != 7 || payload["query"] != nil {
		t.Fatal("catalog leaked the query or changed its metadata-only shape")
	}
	for _, forbidden := range []string{"Selected native Note.", "Selected native Comment.", "Earlier native", "Stored native presentation", "fixture-author", "fixture-account", "review label", "evidence metadata", "native-note-origin", "native-comment-origin", "unrelated-native-watcher", nativeCatalogCanary615} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("catalog exported non-catalog data: %q", forbidden)
		}
	}
	return result
}

func nativeCatalogInspect615(t *testing.T, f nativeCaptureFixture615, request collabsync.NativeCatalogRequest) (collabsync.NativeCatalogInspection, string) {
	t.Helper()
	nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
	before := nativeCaptureInventory615(t, f.root)
	code, out, diagnostic := nativeCaptureCobra615(t, "sync", "collaboration", nativeCatalogFlag615, f.input, "--json")
	if code != 0 || diagnostic != "" {
		t.Fatalf("catalog refused valid request: exit=%d diagnostic=%q", code, diagnostic)
	}
	nativeCaptureUnchanged615(t, f, before)
	return nativeCatalogWire615(t, out), out
}

func TestNativeCatalogCobraFileStdinPrivateAndSelectorRecapture(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	request := nativeCatalogRequest615(f)
	got, _ := nativeCatalogInspect615(t, f, request)
	if len(got.Matches) != 0 || got.IncludePrivate {
		t.Fatal("default catalog admitted a private Note or private-thread Comment")
	}
	request.IncludePrivate = true
	got, fileOut := nativeCatalogInspect615(t, f, request)
	if len(got.Matches) != 2 || !got.IncludePrivate || got.ProjectID != request.ProjectID {
		t.Fatal("explicit local private inclusion lost exact Note/Comment selectors")
	}
	state, err := os.ReadFile(f.store.Path())
	if err != nil || got.StateDigest != nativeCaptureDigest615(state) {
		t.Fatal("catalog proof did not bind exact stored bytes")
	}
	want := map[collabsync.ArtifactKind]collabsync.NativeSourceCaptureRequest{collabsync.ArtifactNote: f.note, collabsync.ArtifactComment: f.comment}
	for i, row := range got.Matches {
		selector, ok := want[row.Kind]
		if !ok || row.ID != selector.ArtifactID || row.Revision != selector.ExpectedRevision || row.Visibility != collabsync.VisibilityPrivate || row.Target.DisplayPath != "" || !sameCatalogTarget615(row.Target, selector.Target) || !reflect.DeepEqual(row.MatchFields, []string{"body"}) {
			t.Fatal("catalog selector/visibility/body-match provenance differs from actual current record")
		}
		if i > 0 && string(got.Matches[i-1].Kind) >= string(row.Kind) {
			t.Fatal("catalog sort is not exact kind order")
		}
		nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, collabsync.NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: row.Kind, ArtifactID: row.ID, Target: row.Target, ExpectedRevision: row.Revision}))
		code, out, diagnostic := nativeCaptureCobra615(t, "sync", "collaboration", "--inspect-native-source", f.input, "--json")
		if code != 0 || diagnostic != "" || !strings.Contains(out, `"body":"Selected native`) {
			t.Fatal("returned catalog selector cannot drive existing Source capture")
		}
		delete(want, row.Kind)
	}
	if len(want) != 0 {
		t.Fatal("catalog selector missing")
	}
	raw := nativeCaptureJSON615(t, request)
	before := nativeCaptureInventory615(t, f.root)
	withGateStdin(t, string(raw), func() {
		code, out, diagnostic := nativeCaptureCobra615(t, "sync", "collaboration", nativeCatalogFlag615, "-", "--json", "--dry-run=false")
		if code != 0 || diagnostic != "" || out != fileOut {
			t.Fatal("file/stdin catalog bytes differ")
		}
	})
	nativeCaptureUnchanged615(t, f, before)
	nativeCaptureWrite615(t, f.input, raw)
	code, plain, diagnostic := nativeCaptureCobra615(t, "sync", "collaboration", nativeCatalogFlag615, f.input)
	if code != 0 || diagnostic != "" || !strings.Contains(plain, got.StateDigest) || !strings.Contains(plain, f.note.ExpectedRevision) || !strings.Contains(plain, f.comment.ExpectedRevision) || strings.Contains(plain, "Selected Note title") || strings.Contains(plain, request.Query) {
		t.Fatal("plaintext catalog omitted selectors or leaked query/title/body")
	}
}

func sameCatalogTarget615(a, b collabsync.TargetRef) bool {
	return a.Kind == b.Kind && a.ProjectID == b.ProjectID && a.ObjectID == b.ObjectID
}

func TestNativeCatalogCobraLiteralCurrentEligibility(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	request := nativeCatalogRequest615(f)
	request.IncludePrivate = true
	for _, test := range []struct {
		query, project string
		kinds          []collabsync.ArtifactKind
	}{
		{"Earlier native", request.ProjectID, nil},
		{"review label", request.ProjectID, nil},
		{"Stored native presentation", request.ProjectID, nil},
		{"Selected.*native", request.ProjectID, nil},
		{"selected native", request.ProjectID, nil},
		{"Selected native", "Project-fixture", nil},
		{"Selected Note title", request.ProjectID, []collabsync.ArtifactKind{collabsync.ArtifactNote}},
	} {
		t.Run(test.query+"/"+test.project, func(t *testing.T) {
			r := request
			r.Query, r.ProjectID = test.query, test.project
			got, _ := nativeCatalogInspect615(t, f, r)
			if len(got.Matches) != len(test.kinds) {
				t.Fatal("catalog searched history/metadata/regex or normalized identity")
			}
			if len(test.kinds) == 1 && (got.Matches[0].Kind != test.kinds[0] || !reflect.DeepEqual(got.Matches[0].MatchFields, []string{"title"})) {
				t.Fatal("current Note title match not distinguished")
			}
		})
	}
	if err := f.store.Update(func(state *collabsync.NativeState) error {
		for i := range state.NoteRevisions {
			if state.NoteRevisions[i].ID == f.note.ExpectedRevision {
				state.NoteRevisions[i].Tombstone = true
			}
		}

		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.DeleteComment(f.comment.Target, f.comment.ArtifactID, collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-author"}); err != nil {
		t.Fatal(err)
	}
	got, _ := nativeCatalogInspect615(t, f, request)
	if len(got.Matches) != 0 {
		t.Fatal("tombstoned current Note or Comment remained searchable")
	}
}

func TestNativeCatalogCobraStrictRequestAndDiagnostics(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	healthy := nativeCaptureJSON615(t, nativeCatalogRequest615(f))
	for _, test := range []struct {
		name string
		raw  []byte
	}{
		{"unknown", bytes.Replace(healthy, []byte(`{"schema_version":1`), []byte(`{"`+nativeCatalogCanary615+`":true,"schema_version":1`), 1)},
		{"duplicate", bytes.Replace(healthy, []byte(`{"schema_version":1`), []byte(`{"schema_version":1,"schema_version":1`), 1)},
		{"case", bytes.Replace(healthy, []byte(`"query"`), []byte(`"Query"`), 1)},
		{"type", bytes.Replace(healthy, []byte(`{"schema_version":1`), []byte(`{"include_private":"false","schema_version":1`), 1)},
		{"query_type", bytes.Replace(healthy, []byte(`"query":"Selected native"`), []byte(`"query":true`), 1)},
		{"blank", bytes.Replace(healthy, []byte(`Selected native`), []byte(` `), 1)},
		{"query_limit", bytes.Replace(healthy, []byte(`Selected native`), []byte(strings.Repeat("x", 1025)), 1)},
		{"trailing", append(append([]byte(nil), healthy...), []byte(` {"secret":"`+nativeCatalogCanary615+`"}`)...)},
		{"null", []byte(`null`)},
		{"bad_utf8", append(append([]byte(nil), healthy...), 0xff)},
	} {
		t.Run(test.name, func(t *testing.T) {
			nativeCaptureWrite615(t, f.input, test.raw)
			before := nativeCaptureInventory615(t, f.root)
			code, out, diagnostic := nativeCaptureCobra615(t, "sync", "collaboration", nativeCatalogFlag615, f.input, "--json")
			if code != 1 || out != "" || !strings.HasPrefix(diagnostic, "commandem: inspect native catalog:") || strings.Contains(diagnostic, nativeCatalogCanary615) || strings.Contains(diagnostic, "Selected native") {
				t.Fatalf("catalog refusal is not fixed/content-free: exit=%d diagnostic=%q", code, diagnostic)
			}
			nativeCaptureUnchanged615(t, f, before)
		})
	}
	if got := nativeCatalogDiagnostic(errors.New(nativeCatalogCanary615)); got != "native catalog failed validation; no catalog returned" {
		t.Fatal("unknown future diagnostic echoed data")
	}
}

func TestNativeCatalogCobraPrivacyBeforeBrokenState(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	if err := os.Remove(f.store.Path()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(f.store.Path(), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, cause string
		mutate      func(*collabsync.NativeCatalogRequest)
	}{
		{"healthy_request_reaches_nonregular_state", "regular native state", func(r *collabsync.NativeCatalogRequest) {}},
		{"incognito_first", "Incognito", func(r *collabsync.NativeCatalogRequest) { r.PrivacyMode = privacy.ModeIncognito }},
		{"schema_first", "request schema", func(r *collabsync.NativeCatalogRequest) { r.SchemaVersion = 2 }},
		{"project_first", "project identity", func(r *collabsync.NativeCatalogRequest) { r.ProjectID = "" }},
		{"query_first", "literal query", func(r *collabsync.NativeCatalogRequest) { r.Query = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := nativeCatalogRequest615(f)
			test.mutate(&r)
			nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, r))
			before := nativeCaptureInventory615(t, f.root)
			code, out, diagnostic := nativeCaptureCobra615(t, "sync", "collaboration", nativeCatalogFlag615, f.input, "--json")
			if code != 1 || out != "" || !strings.Contains(diagnostic, test.cause) {
				t.Fatalf("catalog refusal ordering: exit=%d diagnostic=%q", code, diagnostic)
			}
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeCatalogCobraChangedFlagsRefuseBeforeInput(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	missing := filepath.Join(f.root, "missing-request.json")
	syncCmd, _, err := newRootCmd().Find([]string{"sync"})
	if err != nil {
		t.Fatal(err)
	}
	var extras []string
	syncCmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if flag.Name == "inspect-native-catalog" || flag.Name == "json" || flag.Name == "dry-run" {
			return
		}
		value := ""
		if flag.Value.Type() == "bool" {
			value = "false"
		}
		extras = append(extras, "--"+flag.Name+"="+value)
	})
	if len(extras) < 30 {
		t.Fatal("changed-flag matrix did not inspect actual sync flags")
	}
	for _, extra := range extras {
		t.Run(extra, func(t *testing.T) {
			before := nativeCaptureInventory615(t, f.root)
			code, out, _ := nativeCaptureCobra615(t, "sync", "collaboration", nativeCatalogFlag615, missing, "--json", extra)
			if code != 2 || out != "" {
				t.Fatalf("unrelated changed flag reached missing input: %s exit=%d", extra, code)
			}
			nativeCaptureUnchanged615(t, f, before)
		})
	}
	code, out, diagnostic := nativeCaptureCobra615(t, "sync", "collaboration", nativeCatalogFlag615, missing, "--json")
	if code != 1 || out != "" || !strings.Contains(diagnostic, "cannot open native catalog input") {
		t.Fatal("sole selected mode did not reach missing input opposite")
	}
}

func TestNativeCatalogCobraEmptyMissingAndNativePathRefusals(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	request := nativeCatalogRequest615(f)
	request.ProjectID = "missing-but-valid-project"
	got, out := nativeCatalogInspect615(t, f, request)
	if len(got.Matches) != 0 || !strings.Contains(out, `"matches":[]`) {
		t.Fatal("valid unmatched project did not remain an explicit empty success")
	}
	nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
	if err := os.Remove(f.store.Path()); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"missing", "symlink", "invalid"} {
		t.Run(state, func(t *testing.T) {
			if state == "symlink" {
				target := filepath.Join(f.root, "other-native-state")
				nativeCaptureWrite615(t, target, []byte(`{"schema_version":2}`))
				if err := os.Symlink(target, f.store.Path()); err != nil {
					t.Fatal(err)
				}
			}
			if state == "invalid" {
				if err := os.Remove(f.store.Path()); err != nil {
					t.Fatal(err)
				}
				nativeCaptureWrite615(t, f.store.Path(), []byte(`{"schema_version":2,"secret":"`+nativeCatalogCanary615+`"}`))
			}
			before := nativeCaptureInventory615(t, f.root)
			code, stdout, diagnostic := nativeCaptureCobra615(t, "sync", "collaboration", nativeCatalogFlag615, f.input, "--json")
			if code != 1 || stdout != "" || !strings.HasPrefix(diagnostic, "commandem: inspect native catalog:") || strings.Contains(diagnostic, nativeCatalogCanary615) || strings.Contains(diagnostic, f.root) {
				t.Fatalf("missing/nonregular/invalid native state became success or leaked: exit=%d diagnostic=%q", code, diagnostic)
			}
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeCatalogCobraOperandsRefuseWithoutReadingInput(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	missing := filepath.Join(f.root, nativeCatalogCanary615)
	for _, test := range []struct {
		name string
		tail []string
	}{
		{"extra_operand", []string{nativeCatalogCanary615}},
		{"delimiter_literal_flag", []string{"--", "--inspect-native-catalog", nativeCatalogCanary615}},
	} {
		t.Run(test.name, func(t *testing.T) {
			before := nativeCaptureInventory615(t, f.root)
			args := append([]string{"sync", "collaboration", nativeCatalogFlag615, missing, "--json"}, test.tail...)
			code, out, diagnostic := nativeCaptureCobra615(t, args...)
			if code != 2 || out != "" || !strings.Contains(diagnostic, "usage:") || strings.Contains(diagnostic, nativeCatalogCanary615) {
				t.Fatalf("operand was read/echoed or not refused by fixed usage: exit=%d diagnostic=%q", code, diagnostic)
			}
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

// Added after initial matching: the shared sync flag must not silently select
// another target. No future guard is called; these exercise real cmdSync.
func TestNativeCatalogCobraWrongTargetRefuses(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	for _, target := range []string{"planning", ""} {
		for _, input := range []string{filepath.Join(f.root, nativeCatalogCanary615), ""} {
			name := target + "/file"
			if input == "" {
				name = target + "/explicit_empty"
			}
			t.Run(name, func(t *testing.T) {
				args := []string{"sync"}
				if target != "" {
					args = append(args, target)
				}
				args = append(args, nativeCatalogFlag615+"="+input, "--json")
				before := nativeCaptureInventory615(t, f.root)
				code, out, diagnostic := nativeCaptureCobra615(t, args...)
				unchanged := reflect.DeepEqual(before, nativeCaptureInventory615(t, f.root))
				if code != 2 || out != "" || !strings.Contains(diagnostic, "--inspect-native-catalog is only used with sync collaboration") || strings.Contains(diagnostic, nativeCatalogCanary615) || !unchanged {
					t.Fatalf("wrong target ignored the standalone mode: exit=%d stdout_empty=%t unchanged=%t diagnostic=%q", code, out == "", unchanged, diagnostic)
				}
			})
		}
	}
}
