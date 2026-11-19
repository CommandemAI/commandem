package collabsync

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

const (
	inventory615Project = "inventory-project-615"
	inventory615Body    = "INVENTORY_BODY_CANARY_615"
	inventory615Title   = "INVENTORY_TITLE_CANARY_615"
	inventory615Display = "INVENTORY_DISPLAY_CANARY_615"
	inventory615Path    = "INVENTORY_PATH_CANARY_615.json"
)

func inventory615Request(project string) NativeNoteInventoryRequest {
	return NativeNoteInventoryRequest{SchemaVersion: 1, ProjectID: project}
}

func inventory615Store(t *testing.T) (string, *NativeStore) {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal("cannot protect owned inventory fixture")
	}
	store := NewNativeStore(filepath.Join(root, inventory615Path))
	store.now = func() time.Time { return time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC) }
	return root, store
}

func inventory615Note(id string, target TargetRef, title string) (NoteDocument, NoteRevision) {
	at := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	author := AuthorRef{Kind: AuthorHuman, ID: "inventory-fixture-owner"}
	revision := NoteRevision{
		ID: id + "-revision-0", DocumentID: id, Body: inventory615Body + " " + id,
		Author: author, CreatedAt: at, Provenance: Provenance{Origin: OriginLocal},
	}
	revision.BodyHash = digestString(revision.Body)
	document := NoteDocument{
		ID: id, Target: target, Title: title, CurrentRevision: revision.ID,
		Visibility: VisibilityPrivate, CreatedBy: author, CreatedAt: at,
	}
	return document, revision
}

// These fixtures use the real validated store Update API. There is no public
// Note Create/Edit/Delete verb; this is store CRUD, not CLI CRUD evidence.
func inventory615Add(t *testing.T, store *NativeStore, id string, target TargetRef, title string) {
	t.Helper()
	document, revision := inventory615Note(id, target, title)
	if err := store.Update(func(state *NativeState) error {
		state.Notes = append(state.Notes, document)
		state.NoteRevisions = append(state.NoteRevisions, revision)
		return nil
	}); err != nil {
		t.Fatal("cannot create actual owned native Note fixture")
	}
}

func inventory615Revise(t *testing.T, store *NativeStore, id, nextID, body string, tombstone bool) {
	t.Helper()
	if err := store.Update(func(state *NativeState) error {
		document, revision, found := currentNote(*state, id)
		if !found {
			return fmt.Errorf("owned Note fixture is missing")
		}
		revision.ParentRevision, revision.ID = revision.ID, nextID
		revision.Body, revision.BodyHash = body, digestString(body)
		revision.CreatedAt = revision.CreatedAt.Add(time.Second)
		revision.Tombstone = tombstone
		state.NoteRevisions = append(state.NoteRevisions, revision)
		for i := range state.Notes {
			if state.Notes[i].ID == document.ID {
				state.Notes[i].CurrentRevision = revision.ID
				return nil
			}
		}
		return fmt.Errorf("owned Note fixture disappeared")
	}); err != nil {
		t.Fatal("cannot revise actual owned native Note fixture")
	}
}

func inventory615TitleUpdate(t *testing.T, store *NativeStore, id, title string) {
	t.Helper()
	if err := store.Update(func(state *NativeState) error {
		for i := range state.Notes {
			if state.Notes[i].ID == id {
				state.Notes[i].Title = title
				return nil
			}
		}
		return fmt.Errorf("owned Note title fixture is missing")
	}); err != nil {
		t.Fatal("cannot update owned Note title fixture")
	}
}

func inventory615JSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal("cannot encode owned inventory fixture")
	}
	return raw
}

func inventory615Read(t *testing.T, store *NativeStore) []byte {
	t.Helper()
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal("cannot read owned inventory fixture")
	}
	return raw
}

func inventory615Healthy(t *testing.T, root string, store *NativeStore, request NativeNoteInventoryRequest) NativeNoteInventory {
	t.Helper()
	before := preservation609Inventory(t, root)
	raw := inventory615Read(t, store)
	inventory, err := InspectNativeNoteInventory(store, request)
	if err != nil {
		t.Fatal("healthy owned inventory fixture refused")
	}
	if inventory.SchemaVersion != 1 || inventory.NativeSchemaVersion != 2 || inventory.ProjectID != request.ProjectID || inventory.Notes == nil || inventory.StateDigest != preservation609Digest(raw) {
		t.Fatal("inventory envelope or original-byte proof differs")
	}
	preservation609Unchanged(t, root, before)
	return inventory
}

func inventory615Refusal(t *testing.T, root string, store *NativeStore, request NativeNoteInventoryRequest, expected string) {
	t.Helper()
	before := preservation609Inventory(t, root)
	inventory, err := InspectNativeNoteInventory(store, request)
	if err == nil || !reflect.DeepEqual(inventory, NativeNoteInventory{}) {
		t.Fatal("inventory accepted a refusal or returned partial content")
	}
	if expected != "" && err.Error() != expected {
		t.Fatal("inventory refusal did not retain its fixed cause")
	}
	for _, canary := range []string{
		inventory615Body, inventory615Title, inventory615Display, inventory615Path,
		preservation609BodyCanary, preservation609IDCanary, preservation609RevisionCanary,
		preservation609ProjectCanary, preservation609ObjectCanary, preservation609ModeCanary,
		preservation609MemberCanary, preservation609EnumCanary, preservation609PathCanary,
		"HOSTILE_IMPORT_CANARY_615",
	} {
		if strings.Contains(err.Error(), canary) {
			t.Fatal("inventory refusal exposed imported fixture content")
		}
	}
	preservation609Unchanged(t, root, before)
}

func TestNativeNoteInventoryEmptyAndMissingAreDistinct(t *testing.T) {
	root, store := inventory615Store(t)
	request := inventory615Request(inventory615Project)
	inventory615Refusal(t, root, store, request, "native Note inventory: native-source capture requires readable existing native state")
	if err := store.Update(func(*NativeState) error { return nil }); err != nil {
		t.Fatal("cannot create actual empty current native state")
	}
	for _, mode := range []privacy.Mode{"", privacy.ModeStandard, privacy.ModeStrict} {
		request.PrivacyMode = mode
		inventory := inventory615Healthy(t, root, store, request)
		if len(inventory.Notes) != 0 || !bytes.Contains(inventory615JSON(t, inventory), []byte(`"notes":[]`)) {
			t.Fatal("known empty state was not an explicit empty inventory")
		}
	}
}

func TestNativeNoteInventoryExactProjectTargetsSortAndOwnedRows(t *testing.T) {
	root, store := inventory615Store(t)
	project := "Inventory-\u00e9"
	targets := []TargetRef{
		{Kind: TargetMission, ProjectID: project, ObjectID: "legacy-mission-identity", DisplayPath: inventory615Display},
		{Kind: TargetProject, ProjectID: project, ObjectID: project, DisplayPath: inventory615Display},
		{Kind: TargetCampaign, ProjectID: project, ObjectID: "c-a1234567", DisplayPath: inventory615Display},
	}
	ids := []string{"note-z", "note-\u00e9", "note-e\u0301"}
	expectedRows := make(map[string]NativeNoteInventoryEntry)
	for i, target := range targets {
		id := ids[i]
		inventory615Add(t, store, id, target, inventory615Title+id)
		target.DisplayPath = ""
		expectedRows[id] = NativeNoteInventoryEntry{ID: id, Target: target, CurrentRevision: id + "-revision-0", Title: inventory615Title + id, Visibility: VisibilityPrivate}
	}
	for i, other := range []string{"Inventory-e\u0301", "inventory-\u00e9", " Inventory-\u00e9 ", project + "-other"} {
		id := fmt.Sprintf("foreign-note-%d", i)
		inventory615Add(t, store, id, TargetRef{Kind: TargetProject, ProjectID: other, ObjectID: other, DisplayPath: inventory615Display}, inventory615Title)
		inventory := inventory615Healthy(t, root, store, inventory615Request(other))
		if len(inventory.Notes) != 1 || inventory.Notes[0].ID != id {
			t.Fatal("exact Unicode/case/space project control did not discriminate")
		}
	}
	inventory := inventory615Healthy(t, root, store, inventory615Request(project))
	sort.Strings(ids)
	if len(inventory.Notes) != len(ids) {
		t.Fatal("inventory crossed exact project boundary")
	}
	for i, id := range ids {
		if !reflect.DeepEqual(inventory.Notes[i], expectedRows[id]) || inventory.Notes[i].Target.DisplayPath != "" {
			t.Fatal("inventory changed exact identity, title, target, ordering or omitted metadata")
		}
	}
	raw := inventory615JSON(t, inventory)
	for _, omitted := range []string{inventory615Body, inventory615Display, "inventory-fixture-owner", `"body"`, `"created_by"`, `"provenance"`, `"mentions"`, `"attachments"`, `"display_path"`} {
		if bytes.Contains(raw, []byte(omitted)) {
			t.Fatal("compact inventory returned non-inventory native metadata")
		}
	}
	inventory.Notes[0].ID = "mutated-caller-id"
	inventory.Notes[0].Target.ProjectID = "mutated-caller-project"
	inventory.Notes[0].Title = "mutated-caller-title"
	again := inventory615Healthy(t, root, store, inventory615Request(project))
	if !bytes.Equal(raw, inventory615JSON(t, again)) {
		t.Fatal("caller mutation changed later independently owned inventory")
	}
}

func TestNativeNoteInventoryActualRevisionsAndTombstonesRemainExplicit(t *testing.T) {
	root, store := inventory615Store(t)
	id := "inventory-current-note"
	target := TargetRef{Kind: TargetMission, ProjectID: inventory615Project, ObjectID: "m-a1234567", DisplayPath: inventory615Display}
	inventory615Add(t, store, id, target, "Original stored title")
	first := inventory615Healthy(t, root, store, inventory615Request(inventory615Project))
	inventory615Revise(t, store, id, "inventory-revision-1", "Newer actual Note body", false)
	inventory615TitleUpdate(t, store, id, "Updated stored title")
	second := inventory615Healthy(t, root, store, inventory615Request(inventory615Project))
	if len(second.Notes) != 1 || second.Notes[0].CurrentRevision != "inventory-revision-1" || second.Notes[0].Title != "Updated stored title" || second.Notes[0].Tombstone {
		t.Fatal("inventory did not select the actual current revision and document title")
	}
	inventory615Revise(t, store, id, "inventory-revision-2", "", true)
	third := inventory615Healthy(t, root, store, inventory615Request(inventory615Project))
	if len(third.Notes) != 1 || third.Notes[0].CurrentRevision != "inventory-revision-2" || !third.Notes[0].Tombstone {
		t.Fatal("current tombstone was silently omitted or replaced by historical state")
	}
	if first.Notes[0].CurrentRevision != id+"-revision-0" || first.Notes[0].Title != "Original stored title" || first.Notes[0].Tombstone || second.Notes[0].Tombstone || first.StateDigest == second.StateDigest || second.StateDigest == third.StateDigest {
		t.Fatal("later actual edits changed prior snapshots or their point-in-time proofs")
	}
	// A current-live revision with a historical tombstone is the opposite of
	// selecting any historical deletion marker rather than the current one.
	inventory615Revise(t, store, id, "inventory-revision-3", "Current live Note after tombstone", false)
	fourth := inventory615Healthy(t, root, store, inventory615Request(inventory615Project))
	if len(fourth.Notes) != 1 || fourth.Notes[0].CurrentRevision != "inventory-revision-3" || fourth.Notes[0].Tombstone || !third.Notes[0].Tombstone {
		t.Fatal("historical tombstone replaced the current marker or changed a prior snapshot")
	}
	var state NativeState
	if err := json.Unmarshal(inventory615Read(t, store), &state); err != nil || len(state.Notes) != 1 || len(state.NoteRevisions) != 4 || state.NoteRevisions[0].Body == "" {
		t.Fatal("actual revision fixture did not retain immutable history")
	}
	wantHistory := map[string]struct {
		body, parent string
		tombstone    bool
	}{
		id + "-revision-0":     {inventory615Body + " " + id, "", false},
		"inventory-revision-1": {"Newer actual Note body", id + "-revision-0", false},
		"inventory-revision-2": {"", "inventory-revision-1", true},
		"inventory-revision-3": {"Current live Note after tombstone", "inventory-revision-2", false},
	}
	for _, revision := range state.NoteRevisions {
		want, found := wantHistory[revision.ID]
		if !found || revision.Body != want.body || revision.ParentRevision != want.parent || revision.Tombstone != want.tombstone {
			t.Fatal("actual update altered earlier revision content or parent identity")
		}
	}
}

func TestNativeNoteInventoryRowCapturesCompleteTypedSourceAndStaleOpposite(t *testing.T) {
	fixture := nativeSourceFixture609(t)
	root := filepath.Dir(fixture.store.Path())
	fixture.revision.ParentRevision, fixture.revision.ID = fixture.revision.ID, "inventory-rich-int64-revision"
	fixture.revision.CreatedAt = fixture.revision.CreatedAt.Add(time.Second)
	fixture.document.CurrentRevision = fixture.revision.ID
	fixture.revision.Attachments = []AttachmentRef{
		{ID: "adjacent-inventory-attachment-1", Name: "first.txt", MediaType: "text/plain", SizeBytes: 9007199254740993, Digest: "sha256:inventory-first"},
		{ID: "adjacent-inventory-attachment-2", Name: "second.txt", MediaType: "text/plain", SizeBytes: 9007199254740994, Digest: "sha256:inventory-second"},
	}
	if err := fixture.store.Update(func(state *NativeState) error {
		for i := range state.Notes {
			if state.Notes[i].ID == fixture.document.ID {
				state.NoteRevisions = append(state.NoteRevisions, fixture.revision)
				state.Notes[i].CurrentRevision = fixture.revision.ID
				return nil
			}
		}
		return fmt.Errorf("owned rich Note revision is missing")
	}); err != nil {
		t.Fatal("cannot prepare actual typed rich Note source fixture")
	}
	request := inventory615Request(fixture.document.Target.ProjectID)
	inventory := inventory615Healthy(t, root, fixture.store, request)
	if len(inventory.Notes) != 1 {
		t.Fatal("rich fixture inventory has an unexpected row count")
	}
	row := inventory.Notes[0]
	selector := NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: ArtifactNote, ArtifactID: row.ID, Target: row.Target, ExpectedRevision: row.CurrentRevision}
	before := preservation609Inventory(t, root)
	capture, err := InspectNativeSource(fixture.store, selector)
	if err != nil || !reflect.DeepEqual(capture.Source, fixture.expected(ArtifactNote)) || capture.SourceDigest != nativeSourceJSONDigest609(t, capture.Source) || capture.StateDigest != inventory.StateDigest {
		t.Fatal("inventory row did not produce complete exact typed current Source")
	}
	if selector.Target.DisplayPath != "" || capture.Source.Target.DisplayPath != fixture.document.Target.DisplayPath || capture.Source.Attachments[0].SizeBytes != 9007199254740993 || capture.Source.Attachments[1].SizeBytes != 9007199254740994 {
		t.Fatal("presentation or adjacent Int64 metadata changed during source selection")
	}
	preservation609Unchanged(t, root, before)
	inventory615Revise(t, fixture.store, row.ID, "inventory-rich-new-revision", "Later rich Note body", false)
	before = preservation609Inventory(t, root)
	stale, staleErr := InspectNativeSource(fixture.store, selector)
	if staleErr == nil || staleErr.Error() != "native-source capture expected revision is stale" || !reflect.DeepEqual(stale, NativeSourceCapture{}) {
		t.Fatal("old inventory selector did not become stale after actual revision update")
	}
	preservation609Unchanged(t, root, before)
	current := inventory615Healthy(t, root, fixture.store, request)
	selector.ExpectedRevision = current.Notes[0].CurrentRevision
	before = preservation609Inventory(t, root)
	newCapture, err := InspectNativeSource(fixture.store, selector)
	if err != nil || newCapture.Source.Body != "Later rich Note body" || newCapture.Source.Revision != "inventory-rich-new-revision" || !reflect.DeepEqual(newCapture.Source.Attachments, fixture.revision.Attachments) || newCapture.SourceDigest == capture.SourceDigest || newCapture.StateDigest == inventory.StateDigest {
		t.Fatal("new-current consumer opposite did not distinguish actual Note revision")
	}
	preservation609Unchanged(t, root, before)
	if inventory.Notes[0].CurrentRevision != row.CurrentRevision || capture.Source.Body != fixture.revision.Body {
		t.Fatal("later update changed an earlier independently owned snapshot")
	}
	capture.Source.Attachments[0].SizeBytes = 1
	if newCapture.Source.Attachments[0].SizeBytes != 9007199254740993 {
		t.Fatal("separate Source captures shared caller-mutable attachments")
	}
}

func TestNativeNoteInventoryStateDigestBindsOriginalFormatting(t *testing.T) {
	root, store := inventory615Store(t)
	inventory615Add(t, store, "formatting-note", TargetRef{Kind: TargetProject, ProjectID: inventory615Project, ObjectID: inventory615Project}, inventory615Title)
	request := inventory615Request(inventory615Project)
	first := inventory615Healthy(t, root, store, request)
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, inventory615Read(t, store), "", "    "); err != nil {
		t.Fatal("cannot reformat owned native fixture")
	}
	formatted := append(pretty.Bytes(), '\n')
	preservation609Write(t, store.Path(), formatted)
	second := inventory615Healthy(t, root, store, request)
	if !reflect.DeepEqual(first.Notes, second.Notes) || first.StateDigest == second.StateDigest || second.StateDigest != preservation609Digest(formatted) {
		t.Fatal("inventory rows and exact original-byte proof were conflated")
	}
}

func TestNativeNoteInventoryStrictJSONAndSchemaRefusals(t *testing.T) {
	invalidJSON := "native Note inventory state JSON is invalid or unsupported"
	wrongSchema := "native Note inventory requires the current native schema"
	cases := []struct {
		name     string
		mutate   func([]byte) []byte
		expected string
	}{
		{"malformed", func([]byte) []byte { return []byte(`{"HOSTILE_IMPORT_CANARY_615":`) }, invalidJSON},
		{"array root", func(raw []byte) []byte { return append(append([]byte{'['}, raw...), ']') }, invalidJSON},
		{"null root", func([]byte) []byte { return []byte(`null`) }, invalidJSON},
		{"duplicate root", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"schema_version":2`), []byte(`"schema_version":2,"schema_version":2`), 1)
		}, invalidJSON},
		{"escaped duplicate root", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"schema_version":2`), []byte(`"schema_version":2,"sche\u006da_version":2`), 1)
		}, invalidJSON},
		{"duplicate nested", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"title":"synthetic note title"`), []byte(`"title":"synthetic note title","title":"HOSTILE_IMPORT_CANARY_615"`), 1)
		}, invalidJSON},
		{"case alias root", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"schema_version"`), []byte(`"Schema_Version"`), 1)
		}, invalidJSON},
		{"case alias nested", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"title"`), []byte(`"Title"`), 1)
		}, invalidJSON},
		{"unknown member", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"schema_version":2`), []byte(`"schema_version":2,"HOSTILE_IMPORT_CANARY_615":true`), 1)
		}, invalidJSON},
		{"trailing object", func(raw []byte) []byte { return append(raw, []byte(` {}`)...) }, invalidJSON},
		{"invalid UTF8", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(preservation609IDCanary), []byte{0xff}, 1)
		}, invalidJSON},
		{"unpaired high surrogate", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(preservation609IDCanary), []byte(`\ud800HOSTILE_IMPORT_CANARY_615`), 1)
		}, invalidJSON},
		{"unpaired low surrogate", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(preservation609IDCanary), []byte(`\udc00HOSTILE_IMPORT_CANARY_615`), 1)
		}, invalidJSON},
		{"excess nesting", func([]byte) []byte {
			return []byte(`{"schema_version":2,"notes":` + strings.Repeat("[", 65) + "null" + strings.Repeat("]", 65) + "}")
		}, invalidJSON},
		{"fractional schema spelling", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"schema_version":2`), []byte(`"schema_version":2.0`), 1)
		}, invalidJSON},
		{"old schema", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"schema_version":2`), []byte(`"schema_version":1`), 1)
		}, wrongSchema},
		{"future schema", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"schema_version":2`), []byte(`"schema_version":3`), 1)
		}, wrongSchema},
		{"missing schema", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"schema_version":2,`), nil, 1)
		}, wrongSchema},
		{"null schema", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"schema_version":2`), []byte(`"schema_version":null`), 1)
		}, wrongSchema},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, store := preservation609Fixture(t)
			healthy := inventory615Read(t, store)
			mutated := tc.mutate(healthy)
			if bytes.Equal(mutated, healthy) {
				t.Fatal("strict JSON refusal mutation was not delivered")
			}
			preservation609Write(t, store.Path(), mutated)
			inventory615Refusal(t, root, store, inventory615Request(preservation609ProjectCanary), tc.expected)
			preservation609Write(t, store.Path(), healthy)
			inventory615Healthy(t, root, store, inventory615Request(preservation609ProjectCanary))
		})
	}
}

func TestNativeNoteInventoryWholeStateValidationPrecedesProjectFiltering(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*NativeState)
	}{
		{"foreign invalid thread", func(state *NativeState) {
			state.Threads[0].Target.ProjectID = "unselected-foreign-project"
			state.Threads[0].Visibility = Visibility(preservation609EnumCanary)
		}},
		{"foreign dangling comment", func(state *NativeState) {
			state.Threads[0].Target.ProjectID = "unselected-foreign-project"
			state.Comments[0].ThreadID = preservation609IDCanary + "-absent-thread"
		}},
		{"foreign invalid author", func(state *NativeState) {
			state.Threads[0].Target.ProjectID = "unselected-foreign-project"
			state.Comments[0].Author.Kind = AuthorKind(preservation609EnumCanary)
		}},
		{"foreign invalid Note hash", func(state *NativeState) {
			state.Notes[0].Target.ProjectID = "unselected-foreign-project"
			state.NoteRevisions[0].BodyHash = preservation609BodyCanary
		}},
		{"foreign dangling current revision", func(state *NativeState) {
			state.Notes[0].Target.ProjectID = "unselected-foreign-project"
			state.Notes[0].CurrentRevision = preservation609RevisionCanary + "-absent"
		}},
		{"foreign duplicate document", func(state *NativeState) {
			state.Notes[0].Target.ProjectID = "unselected-foreign-project"
			state.Notes = append(state.Notes, state.Notes[0])
		}},
		{"foreign duplicate revision", func(state *NativeState) {
			state.Notes[0].Target.ProjectID = "unselected-foreign-project"
			state.NoteRevisions = append(state.NoteRevisions, state.NoteRevisions[0])
		}},
		{"foreign cyclic revision", func(state *NativeState) {
			state.Notes[0].Target.ProjectID = "unselected-foreign-project"
			state.NoteRevisions[0].ParentRevision = state.NoteRevisions[0].ID
		}},
		{"foreign invalid attachment", func(state *NativeState) {
			state.Notes[0].Target.ProjectID = "unselected-foreign-project"
			state.NoteRevisions[0].Attachments = []AttachmentRef{{ID: preservation609IDCanary, Name: inventory615Title, Digest: preservation609BodyCanary, SizeBytes: -1}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, store := preservation609Fixture(t)
			state := preservation609State()
			tc.mutate(&state)
			if ValidateNativeState(state) == nil {
				t.Fatal("whole-state invalidity control was not delivered")
			}
			preservation609Write(t, store.Path(), inventory615JSON(t, state))
			inventory615Refusal(t, root, store, inventory615Request(preservation609ProjectCanary), "native Note inventory state is invalid")
		})
	}
}

func TestNativeNoteInventoryPrivacyAndRequestRefusalsPrecedeStoreAccess(t *testing.T) {
	root, store := inventory615Store(t)
	// A directory and absent parents are non-readable persistent-state controls.
	// The fixed privacy cause, including with malformed selectors, discriminates
	// early privacy refusal without claiming syscall tracing.
	if err := os.Mkdir(store.Path(), 0o700); err != nil {
		t.Fatal("cannot create owned nonregular privacy control")
	}
	stores := []*NativeStore{nil, store, NewNativeStore(filepath.Join(root, "absent", "nested", inventory615Path))}
	for i, candidate := range stores {
		t.Run(fmt.Sprintf("incognito store %d", i), func(t *testing.T) {
			request := NativeNoteInventoryRequest{SchemaVersion: -1, ProjectID: string([]byte{0xff}), PrivacyMode: privacy.Mode(" INCOGNITO ")}
			if err := ValidateNativeNoteInventoryRequest(request); err == nil || err.Error() != "Incognito refuses persistent native Note inventory" {
				t.Fatal("request privacy did not precede schema and identity validation")
			}
			inventory615Refusal(t, root, candidate, request, "Incognito refuses persistent native Note inventory")
		})
	}
	cases := []struct {
		name     string
		request  NativeNoteInventoryRequest
		expected string
	}{
		{"unknown privacy first", NativeNoteInventoryRequest{SchemaVersion: -1, PrivacyMode: privacy.Mode(preservation609ModeCanary)}, "native Note inventory privacy mode is unsupported"},
		{"wrong request schema", NativeNoteInventoryRequest{SchemaVersion: 2, ProjectID: inventory615Project}, "native Note inventory request schema is unsupported"},
		{"missing request schema", NativeNoteInventoryRequest{ProjectID: inventory615Project}, "native Note inventory request schema is unsupported"},
		{"empty project", inventory615Request(""), "native Note inventory requires an exact project identity"},
		{"blank project", inventory615Request(" \t\n"), "native Note inventory requires an exact project identity"},
		{"invalid UTF8 project", inventory615Request(string([]byte{0xff})), "native Note inventory requires an exact project identity"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateNativeNoteInventoryRequest(tc.request); err == nil || err.Error() != tc.expected {
				t.Fatal("pure request validator did not produce the fixed refusal")
			}
			inventory615Refusal(t, root, nil, tc.request, tc.expected)
		})
	}
	for _, mode := range []privacy.Mode{"", privacy.ModeStandard, privacy.ModeStrict, " STANDARD ", " STRICT "} {
		request := inventory615Request(" Exact project \u00e9 ")
		request.PrivacyMode = mode
		if err := ValidateNativeNoteInventoryRequest(request); err != nil {
			t.Fatal("accepted local privacy or unnormalized exact project control refused")
		}
	}
}

func TestNativeNoteInventoryMissingNonregularAndReadBudgetPreserveArtifacts(t *testing.T) {
	for _, shape := range []string{"missing file", "missing parents", "directory", "symlink regular", "symlink missing", "broken parent"} {
		t.Run(shape, func(t *testing.T) {
			root, store := inventory615Store(t)
			path := store.Path()
			expected := "native Note inventory: native-source capture requires readable existing native state"
			switch shape {
			case "missing parents":
				path = filepath.Join(root, "never-created", "nested", inventory615Path)
			case "directory":
				expected = "native Note inventory: native-source capture requires regular native state"
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal("cannot create owned directory control")
				}
			case "symlink regular":
				expected = "native Note inventory: native-source capture requires regular native state"
				target := filepath.Join(root, "owned-target.json")
				preservation609Write(t, target, preservation609JSON(t, preservation609State()))
				if err := os.Symlink(target, path); err != nil {
					t.Fatal("cannot create owned regular symlink control")
				}
			case "symlink missing":
				expected = "native Note inventory: native-source capture requires regular native state"
				if err := os.Symlink(filepath.Join(root, "absent-target.json"), path); err != nil {
					t.Fatal("cannot create owned missing symlink control")
				}
			case "broken parent":
				preservation609Write(t, path, []byte(inventory615Body))
				path = filepath.Join(path, "child.json")
			}
			inventory615Refusal(t, root, NewNativeStore(path), inventory615Request(inventory615Project), expected)
		})
	}
	root, store := preservation609Fixture(t)
	raw := inventory615Read(t, store)
	raw = append(raw, bytes.Repeat([]byte(" "), (8<<20)-len(raw))...)
	preservation609Write(t, store.Path(), raw)
	inventory615Healthy(t, root, store, inventory615Request(preservation609ProjectCanary))
	preservation609Write(t, store.Path(), append(raw, ' '))
	inventory615Refusal(t, root, store, inventory615Request(preservation609ProjectCanary), "native Note inventory: native-source capture state exceeds the byte limit")
}

func TestNativeNoteInventoryEntryBudgetHasHealthyBoundaryOpposite(t *testing.T) {
	root, store := inventory615Store(t)
	if err := store.Update(func(state *NativeState) error {
		for i := 0; i < 256; i++ {
			id := fmt.Sprintf("budget-note-%03d", i)
			document, revision := inventory615Note(id, TargetRef{Kind: TargetProject, ProjectID: inventory615Project, ObjectID: inventory615Project}, "")
			state.Notes = append(state.Notes, document)
			state.NoteRevisions = append(state.NoteRevisions, revision)
		}
		// Nonmatching rows do not consume the project entry budget.
		document, revision := inventory615Note("budget-foreign-note", TargetRef{Kind: TargetProject, ProjectID: "foreign-project", ObjectID: "foreign-project"}, "")
		state.Notes = append(state.Notes, document)
		state.NoteRevisions = append(state.NoteRevisions, revision)
		return nil
	}); err != nil {
		t.Fatal("cannot create actual entry budget fixture")
	}
	request := inventory615Request(inventory615Project)
	boundary := inventory615Healthy(t, root, store, request)
	if len(boundary.Notes) != 256 || boundary.Notes[0].ID != "budget-note-000" || boundary.Notes[255].ID != "budget-note-255" {
		t.Fatal("256-entry positive was truncated or not deterministically ordered")
	}
	inventory615Add(t, store, "budget-note-256", TargetRef{Kind: TargetProject, ProjectID: inventory615Project, ObjectID: inventory615Project}, "")
	inventory615Refusal(t, root, store, request, "native Note inventory exceeds the entry limit")
	if len(boundary.Notes) != 256 {
		t.Fatal("later budget overflow changed prior owned inventory")
	}
}

func TestNativeNoteInventoryEncodedBudgetHasExactHealthyBoundaryOpposite(t *testing.T) {
	root, store := inventory615Store(t)
	id := "encoded-budget-note"
	inventory615Add(t, store, id, TargetRef{Kind: TargetProject, ProjectID: inventory615Project, ObjectID: inventory615Project}, "")
	request := inventory615Request(inventory615Project)
	base := inventory615Healthy(t, root, store, request)
	title := strings.Repeat("x", (1<<20)-len(inventory615JSON(t, base)))
	inventory615TitleUpdate(t, store, id, title)
	boundary := inventory615Healthy(t, root, store, request)
	if len(inventory615JSON(t, boundary)) != 1<<20 || boundary.Notes[0].Title != title {
		t.Fatal("exact compact byte boundary did not preserve the complete title")
	}
	inventory615TitleUpdate(t, store, id, title+"x")
	inventory615Refusal(t, root, store, request, "native Note inventory exceeds the encoded byte limit")
	if boundary.Notes[0].Title != title {
		t.Fatal("later encoded overflow changed prior independently owned inventory")
	}
}

func TestNativeNoteInventoryDoesNotRecoverWhileSeparateLoadQuarantines(t *testing.T) {
	root, store := inventory615Store(t)
	corrupt := []byte(`{"HOSTILE_IMPORT_CANARY_615":`)
	preservation609Write(t, store.Path(), corrupt)
	inventory615Refusal(t, root, store, inventory615Request(inventory615Project), "native Note inventory state JSON is invalid or unsupported")
	oppositeRoot, oppositeStore := inventory615Store(t)
	preservation609Write(t, oppositeStore.Path(), corrupt)
	before := preservation609Inventory(t, oppositeRoot)
	state, recovery, err := oppositeStore.Load()
	if err != nil || recovery.QuarantinedPath == "" || state.SchemaVersion != NativeStoreSchemaVersion || len(state.Notes) != 0 {
		t.Fatal("separate real Load did not deliver the quarantine opposite")
	}
	if reflect.DeepEqual(before, preservation609Inventory(t, oppositeRoot)) {
		t.Fatal("quarantine preservation witness could not discriminate a write")
	}
	quarantined, err := os.ReadFile(recovery.QuarantinedPath)
	if err != nil || !bytes.Equal(quarantined, corrupt) {
		t.Fatal("separate Load quarantine did not retain the exact original corrupt bytes")
	}
	if !bytes.Equal(inventory615Read(t, store), corrupt) {
		t.Fatal("separate recovery opposite changed the inventory-owned fixture")
	}
}
