package collabsync

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

const catalog615Query = "needle.*[x]"
const catalog615BodyCanary = "CATALOG_BODY_CANARY"

func catalog615Request() NativeCatalogRequest {
	return NativeCatalogRequest{SchemaVersion: 1, ProjectID: "catalog-project", Query: catalog615Query}
}

func catalog615Target(project string) TargetRef {
	return TargetRef{Kind: TargetProject, ProjectID: project, ObjectID: project, DisplayPath: "DISPLAY_PATH_CANARY"}
}

func catalog615Note(state *NativeState, id, project, title, body string, visibility Visibility, tombstone bool) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	author := AuthorRef{Kind: AuthorHuman, ID: "synthetic-catalog-owner"}
	state.Notes = append(state.Notes, NoteDocument{ID: id, Target: catalog615Target(project), Title: title,
		CurrentRevision: id + "-r1", Visibility: visibility, CreatedBy: author, CreatedAt: at})
	state.NoteRevisions = append(state.NoteRevisions, NoteRevision{ID: id + "-r1", DocumentID: id,
		Body: body, BodyHash: digestString(body), Author: author, CreatedAt: at, Tombstone: tombstone,
		Provenance: Provenance{Origin: OriginLocal, Account: "PROVENANCE_CANARY"}})
}

func catalog615Store(t *testing.T, state NativeState) (string, *NativeStore) {
	t.Helper()
	root := t.TempDir()
	store := NewNativeStore(filepath.Join(root, "CATALOG_PATH_CANARY.json"))
	if err := store.Update(func(current *NativeState) error { *current = state; return nil }); err != nil {
		t.Fatalf("INVALID synthetic store Update fixture: %v", err)
	}
	return root, store
}

func catalog615Read(t *testing.T, root string, store *NativeStore, request NativeCatalogRequest) NativeCatalogInspection {
	t.Helper()
	before := preservation609Inventory(t, root)
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal("INVALID synthetic read fixture")
	}
	got, err := InspectNativeCatalog(store, request)
	if err != nil {
		t.Fatalf("valid synthetic catalog refused: %v", err)
	}
	preservation609Unchanged(t, root, before)
	if got.SchemaVersion != 1 || got.NativeSchemaVersion != NativeStoreSchemaVersion || got.ProjectID != request.ProjectID || got.IncludePrivate != request.IncludePrivate || got.Matches == nil || got.StateDigest != preservation609Digest(raw) {
		t.Fatal("catalog envelope, explicit empty slice or exact raw digest differs")
	}
	return got
}

func catalog615Refuse(t *testing.T, root string, store *NativeStore, request NativeCatalogRequest) {
	t.Helper()
	before := preservation609Inventory(t, root)
	got, err := InspectNativeCatalog(store, request)
	if err == nil || !reflect.DeepEqual(got, NativeCatalogInspection{}) {
		t.Fatal("refusal became empty success or partial result")
	}
	for _, canary := range []string{catalog615Query, catalog615BodyCanary, "CATALOG_PATH_CANARY", "PROVENANCE_CANARY", "DISPLAY_PATH_CANARY", "IMPORTED_FIELD_CANARY"} {
		if strings.Contains(err.Error(), canary) {
			t.Fatal("refusal echoed imported content")
		}
	}
	preservation609Unchanged(t, root, before)
}

func TestNativeCatalogCurrentLiteralSelectorsAndOwnedResults(t *testing.T) {
	state := emptyNativeState()
	catalog615Note(&state, "body-note", "catalog-project", "Unrelated current title", catalog615Query+catalog615BodyCanary, VisibilityProject, false)
	catalog615Note(&state, "title-note", "catalog-project", catalog615Query, "Unrelated body", VisibilityShared, false)
	catalog615Note(&state, "old-only-note", "catalog-project", "No current match", "No current match", VisibilityProject, false)
	old := state.NoteRevisions[len(state.NoteRevisions)-1]
	old.ID, old.Body, old.BodyHash = "old-note-r0", catalog615Query, digestString(catalog615Query)
	state.NoteRevisions[len(state.NoteRevisions)-1].ParentRevision = old.ID
	state.NoteRevisions = append(state.NoteRevisions, old)
	catalog615Note(&state, "metadata-only-note", "catalog-project", "No title match", "No body match", VisibilityProject, false)
	state.NoteRevisions[len(state.NoteRevisions)-1].Provenance.Account = catalog615Query
	catalog615Note(&state, "private-note", "catalog-project", "Private unrelated title", catalog615Query, VisibilityPrivate, false)
	catalog615Note(&state, "deleted-note", "catalog-project", catalog615Query, catalog615Query, VisibilityProject, true)
	catalog615Note(&state, "foreign-note", "catalog-project-other", catalog615Query, catalog615Query, VisibilityProject, false)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// A validated legacy thread need not have the derived StableThreadID.
	state.Threads = []CommentThread{{ID: "legacy-noncanonical-thread", Target: catalog615Target("catalog-project"), Visibility: VisibilityShared}}
	state.Comments = []CommentEntry{{ID: "comment-current", ThreadID: "legacy-noncanonical-thread", Revision: "comment-r1", Body: catalog615Query + catalog615BodyCanary,
		Author: AuthorRef{Kind: AuthorHuman, ID: "synthetic-comment-owner"}, CreatedAt: at, Provenance: Provenance{Origin: OriginLocal}}}

	privateTarget := TargetRef{Kind: TargetMission, ProjectID: "catalog-project", ObjectID: "m-bf5eb082"}
	state.Threads = append(state.Threads,
		CommentThread{ID: "private-legacy-thread", Target: privateTarget, Visibility: VisibilityPrivate},
		CommentThread{ID: "foreign-legacy-thread", Target: catalog615Target("catalog-project-other"), Visibility: VisibilityProject})
	for _, item := range []struct {
		id, thread, body string
		deleted          bool
	}{
		{"private-comment", "private-legacy-thread", catalog615Query, false},
		{"foreign-comment", "foreign-legacy-thread", catalog615Query, false},
		{"deleted-comment", "legacy-noncanonical-thread", catalog615Query, true},
		{"metadata-comment", "legacy-noncanonical-thread", "No body match", false},
		{"old-history-comment", "legacy-noncanonical-thread", "No current match", false},
	} {
		state.Comments = append(state.Comments, CommentEntry{ID: item.id, ThreadID: item.thread, Revision: item.id + "-r1", Body: item.body,
			Author: AuthorRef{Kind: AuthorHuman, ID: "synthetic-comment-owner"}, CreatedAt: at, Tombstone: item.deleted,
			Provenance: Provenance{Origin: OriginLocal, Account: catalog615Query}})
	}
	state.CommentRevisions = []CommentRevision{
		{ID: "old-history-comment-r0", CommentID: "old-history-comment", Body: catalog615Query, Author: AuthorRef{Kind: AuthorHuman, ID: "synthetic-comment-owner"}, CreatedAt: at},
		{ID: "old-history-comment-r1", CommentID: "old-history-comment", ParentRevision: "old-history-comment-r0", Body: "No current match", Author: AuthorRef{Kind: AuthorHuman, ID: "synthetic-comment-owner"}, CreatedAt: at},
	}
	root, store := catalog615Store(t, state)
	request := catalog615Request()
	got := catalog615Read(t, root, store, request)
	want := []NativeCatalogEntry{
		{Kind: ArtifactComment, ID: "comment-current", Target: TargetRef{Kind: TargetProject, ProjectID: "catalog-project", ObjectID: "catalog-project"}, Revision: "comment-r1", Visibility: VisibilityShared, MatchFields: []string{"body"}},
		{Kind: ArtifactNote, ID: "body-note", Target: TargetRef{Kind: TargetProject, ProjectID: "catalog-project", ObjectID: "catalog-project"}, Revision: "body-note-r1", Title: "Unrelated current title", Visibility: VisibilityProject, MatchFields: []string{"body"}},
		{Kind: ArtifactNote, ID: "title-note", Target: TargetRef{Kind: TargetProject, ProjectID: "catalog-project", ObjectID: "catalog-project"}, Revision: "title-note-r1", Title: catalog615Query, Visibility: VisibilityShared, MatchFields: []string{"title"}},
	}
	if !reflect.DeepEqual(got.Matches, want) {
		t.Fatalf("current literal selectors differ: %+v", got.Matches)
	}
	for _, row := range got.Matches {
		capture, err := InspectNativeSource(store, NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: row.Kind, ArtifactID: row.ID, Target: row.Target, ExpectedRevision: row.Revision})
		if err != nil || capture.Source.Body == "" {
			t.Fatal("catalog selector did not recapture current actual Source")
		}
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, omitted := range []string{catalog615BodyCanary, "PROVENANCE_CANARY", "DISPLAY_PATH_CANARY", `"body":`, `"snippet":`, `"query":`, `"provenance":`, `"author":`, `"display_path":`} {
		if bytes.Contains(encoded, []byte(omitted)) {
			t.Fatalf("catalog emitted excluded content field %q", omitted)
		}
	}
	got.Matches[0].ID = "caller mutation"
	got.Matches[0].Target.ProjectID = "caller mutation"
	got.Matches[0].MatchFields[0] = "caller mutation"
	got.Limits[0] = "caller mutation"
	again := catalog615Read(t, root, store, request)
	againJSON, _ := json.Marshal(again)
	if !bytes.Equal(encoded, againJSON) {
		t.Fatal("caller mutation changed fresh result")
	}
	for _, query := range []string{"NEEDLE.*[x]", "needleZZx", "unmatched", " " + catalog615Query + " "} {
		request.Query = query
		if got := catalog615Read(t, root, store, request); len(got.Matches) != 0 {
			t.Fatal("literal case-sensitive untrimmed query matched a lookalike")
		}
	}
	request = catalog615Request()
	request.IncludePrivate = true
	request.PrivacyMode = privacy.ModeStrict
	if got := catalog615Read(t, root, store, request); len(got.Matches) != 5 || !got.IncludePrivate {
		t.Fatal("explicit local private inclusion differs")
	}
	// New current revision must make the previously returned Note selector stale.
	if err := store.Update(func(current *NativeState) error {
		for i := range current.Notes {
			if current.Notes[i].ID == "body-note" {
				var prior NoteRevision
				found := false
				for _, revision := range current.NoteRevisions {
					if revision.ID == current.Notes[i].CurrentRevision && revision.DocumentID == current.Notes[i].ID {
						prior, found = revision, true
					}
				}
				if !found {
					return fmt.Errorf("INVALID fixture missing exact current revision")
				}
				prior.ID = "body-note-r2"
				prior.ParentRevision = current.Notes[i].CurrentRevision
				prior.Body = "New current unrelated body"
				prior.BodyHash = digestString(prior.Body)
				current.NoteRevisions = append(current.NoteRevisions, prior)
				current.Notes[i].CurrentRevision = prior.ID
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	row := want[1]
	if _, err := InspectNativeSource(store, NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: row.Kind, ArtifactID: row.ID, Target: row.Target, ExpectedRevision: row.Revision}); err == nil {
		t.Fatal("stale catalog revision recaptured")
	}
}

func TestNativeCatalogEmptyPrivacyAndQueryAdmission(t *testing.T) {
	root := t.TempDir()
	missing := NewNativeStore(filepath.Join(root, "CATALOG_PATH_CANARY.json"))
	request := catalog615Request()
	catalog615Refuse(t, root, missing, request)
	_, store := catalog615Store(t, emptyNativeState())
	if got := catalog615Read(t, filepath.Dir(store.Path()), store, request); len(got.Matches) != 0 {
		t.Fatal("valid empty state not empty")
	}
	for _, mode := range []privacy.Mode{"", privacy.ModeStandard, privacy.ModeStrict} {
		request.PrivacyMode = mode
		request.Query = strings.Repeat("é", NativeCatalogMaxQueryBytes/2)
		catalog615Read(t, filepath.Dir(store.Path()), store, request)
	}
	for _, tc := range []NativeCatalogRequest{
		{SchemaVersion: 99, ProjectID: "catalog-project", Query: catalog615Query},
		{SchemaVersion: 1, ProjectID: " ", Query: catalog615Query},
		{SchemaVersion: 1, ProjectID: "catalog-project", Query: " \n\t"},
		{SchemaVersion: 1, ProjectID: "catalog-project", Query: string([]byte{0xff})},
		{SchemaVersion: 1, ProjectID: "catalog-project", Query: strings.Repeat("x", NativeCatalogMaxQueryBytes+1)},
		{SchemaVersion: 1, ProjectID: "catalog-project", Query: catalog615Query, PrivacyMode: "IMPORTED_FIELD_CANARY"},
	} {
		validation := ValidateNativeCatalogRequest(tc)
		if validation == nil {
			t.Fatal("invalid request passed pure validation")
		}
		if _, err := InspectNativeCatalog(nil, tc); err == nil || err.Error() != validation.Error() {
			t.Fatal("invalid request did not refuse before nil-store access")
		}
		catalog615Refuse(t, root, missing, tc)
		catalog615Refuse(t, filepath.Dir(store.Path()), store, tc)
	}
	request = catalog615Request()
	request.PrivacyMode = privacy.ModeIncognito
	request.IncludePrivate = true
	if got, err := InspectNativeCatalog(nil, request); err == nil || err.Error() != "Incognito refuses persistent native catalog inspection" || !reflect.DeepEqual(got, NativeCatalogInspection{}) {
		t.Fatal("Incognito did not refuse before nil store")
	}
}

func TestNativeCatalogInvalidStateAndRecoveryOpposite(t *testing.T) {
	const corruptCopy = `{"schema_version":2,"notes":["IMPORTED_FIELD_CANARY"]`
	for name, raw := range map[string]string{
		"malformed":        corruptCopy,
		"future":           `{"schema_version":3}`,
		"duplicate":        `{"schema_version":2,"schema_version":2}`,
		"casealias":        `{"Schema_Version":2}`,
		"unknown":          `{"schema_version":2,"IMPORTED_FIELD_CANARY":true}`,
		"unrelatedinvalid": `{"schema_version":2,"threads":[{"id":"unrelated","target":{"kind":"project","project_id":"other","object_id":"other"},"visibility":"IMPORTED_FIELD_CANARY"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			store := NewNativeStore(filepath.Join(root, "CATALOG_PATH_CANARY.json"))
			if err := os.WriteFile(store.Path(), []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			catalog615Refuse(t, root, store, catalog615Request())
		})
	}
	root := t.TempDir()
	statePath := filepath.Join(root, "native.json")
	if err := os.WriteFile(statePath, []byte(corruptCopy), 0o600); err != nil {
		t.Fatal(err)
	}
	before := preservation609Inventory(t, root)
	store := NewNativeStore(statePath)
	_, report, err := store.Load()
	if err != nil || report.QuarantinedPath == "" || reflect.DeepEqual(before, preservation609Inventory(t, root)) {
		t.Fatal("INVALID recovering Load known-writer opposite did not quarantine corrupt copy")
	}
}

func TestNativeCatalogRowAndEncodedBounds(t *testing.T) {
	state := emptyNativeState()
	for i := 0; i < NativeCatalogMaxMatches; i++ {
		catalog615Note(&state, fmt.Sprintf("note-%03d", i), "catalog-project", "Title", catalog615Query, VisibilityProject, false)
	}
	root, store := catalog615Store(t, state)
	if got := catalog615Read(t, root, store, catalog615Request()); len(got.Matches) != NativeCatalogMaxMatches {
		t.Fatal("exact match limit refused/truncated")
	}
	if err := store.Update(func(current *NativeState) error {
		catalog615Note(current, "note-over-limit", "catalog-project", "Title", catalog615Query, VisibilityProject, false)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	catalog615Refuse(t, root, store, catalog615Request())
	one := emptyNativeState()
	catalog615Note(&one, "one-note", "catalog-project", "", catalog615Query, VisibilityProject, false)
	root, store = catalog615Store(t, one)
	initial := catalog615Read(t, root, store, catalog615Request())
	raw, err := json.Marshal(initial)
	if err != nil {
		t.Fatal(err)
	}
	// Title's omitempty removes its key at zero length; seed a nonempty title
	// before computing exact serialized fill, so no framing bytes are guessed.
	if err := store.Update(func(current *NativeState) error { current.Notes[0].Title = "x"; return nil }); err != nil {
		t.Fatal(err)
	}
	initial = catalog615Read(t, root, store, catalog615Request())
	raw, err = json.Marshal(initial)
	if err != nil {
		t.Fatal(err)
	}
	fill := NativeCatalogMaxEncodedBytes - len(raw)
	if fill < 0 {
		t.Fatal("INVALID envelope already exceeds budget")
	}
	if err := store.Update(func(current *NativeState) error { current.Notes[0].Title += strings.Repeat("x", fill); return nil }); err != nil {
		t.Fatal(err)
	}
	exact := catalog615Read(t, root, store, catalog615Request())
	exactRaw, _ := json.Marshal(exact)
	if len(exactRaw) != NativeCatalogMaxEncodedBytes {
		t.Fatal("INVALID encoded-bound fixture did not hit exact limit")
	}
	if err := store.Update(func(current *NativeState) error { current.Notes[0].Title += "x"; return nil }); err != nil {
		t.Fatal(err)
	}
	catalog615Refuse(t, root, store, catalog615Request())
}

func TestNativeCatalogFileAndStaticNonregularBounds(t *testing.T) {
	root := t.TempDir()
	store := NewNativeStore(filepath.Join(root, "native.json"))
	base := []byte(`{"schema_version":2}`)
	exact := append(base, bytes.Repeat([]byte(" "), nativeSourceCaptureMaxFileBytes-len(base))...)
	if err := os.WriteFile(store.Path(), exact, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog615Read(t, root, store, catalog615Request())
	if err := os.WriteFile(store.Path(), append(exact, ' '), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog615Refuse(t, root, store, catalog615Request())
	if err := os.Remove(store.Path()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(store.Path(), 0o700); err != nil {
		t.Fatal(err)
	}
	catalog615Refuse(t, root, store, catalog615Request())
	if err := os.Remove(store.Path()); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "target.json")
	if err := os.WriteFile(target, base, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, store.Path()); err != nil {
		t.Fatal(err)
	}
	catalog615Refuse(t, root, store, catalog615Request())
}
