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

const commentInventory615Project = "p-ci615"

var commentInventory615Limits = []string{
	"Explicit local current Comment selectors only; no provider or outbound authorization.",
	"Private rows excluded unless explicitly included; returned metadata remains sensitive local data.",
	"Format bounds: entries 256, compact payload 1 MiB, source 8 MiB; no elapsed-time guarantee.",
	"State digest is file correlation only; recapture exact current Source before later use.",
}

// A frozen test-local wire shape, independent of the candidate renderer. It
// determines payload edges and expected selectors, never production eligibility.
type commentInventory615WireRow struct {
	Kind       ArtifactKind `json:"kind"`
	ID         string       `json:"id"`
	Target     TargetRef    `json:"target"`
	Revision   string       `json:"revision"`
	Visibility Visibility   `json:"visibility"`
}

type commentInventory615Wire struct {
	SchemaVersion       int                          `json:"schema_version"`
	NativeSchemaVersion int                          `json:"native_schema_version"`
	ProjectID           string                       `json:"project_id"`
	IncludePrivate      bool                         `json:"include_private"`
	StateDigest         string                       `json:"state_digest"`
	Comments            []commentInventory615WireRow `json:"comments"`
	Limits              []string                     `json:"limits"`
}

func commentInventory615JSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal("INVALID fixture JSON", err)
	}
	return raw
}

func commentInventory615Request() NativeCommentInventoryRequest {
	return NativeCommentInventoryRequest{SchemaVersion: 1, ProjectID: commentInventory615Project}
}

func commentInventory615Target(kind TargetKind, project, object string) TargetRef {
	return TargetRef{Kind: kind, ProjectID: project, ObjectID: object, DisplayPath: "DISPLAY_PATH_CANARY_615"}
}

func commentInventory615Entry(id, revision, thread, body string) CommentEntry {
	return CommentEntry{ID: id, Revision: revision, ThreadID: thread, Body: body,
		Author:     AuthorRef{Kind: AuthorHuman, ID: "AUTHOR_CANARY_615"},
		CreatedAt:  time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC),
		Provenance: Provenance{Origin: OriginProvider, Provider: "fixture", Account: "local", RemoteID: "PROVENANCE_CANARY_615"}}
}

func commentInventory615Store(t *testing.T, state NativeState) (string, *NativeStore) {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	store := NewNativeStore(filepath.Join(root, "COMMENT_INVENTORY_PATH_CANARY_615.json"))
	commentInventory615Set(t, store, state)
	return root, store
}

func commentInventory615Set(t *testing.T, store *NativeStore, state NativeState) {
	t.Helper()
	if err := ValidateNativeState(state); err != nil {
		t.Fatal("INVALID typed fixture", err)
	}
	if err := store.Update(func(current *NativeState) error { *current = state; return nil }); err != nil {
		t.Fatal("INVALID fixture Update", err)
	}
	raw := commentInventory615Raw(t, store)
	var persisted NativeState
	if len(raw) > 8<<20 || decodeBindingRemovalJSON(raw, &persisted) != nil || ValidateNativeState(persisted) != nil || persisted.SchemaVersion != 2 {
		t.Fatal("INVALID persisted fixture: strict globally-valid current state required")
	}
	info, err := os.Stat(store.Path())
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("INVALID owned file mode", err)
	}
}

func commentInventory615Raw(t *testing.T, store *NativeStore) []byte {
	t.Helper()
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal("INVALID fixture read", err)
	}
	return raw
}

func commentInventory615Fixture(t *testing.T) (string, *NativeStore, map[string]commentInventory615WireRow, map[string]string) {
	t.Helper()
	project := commentInventory615Target(TargetProject, commentInventory615Project, commentInventory615Project)
	shared := commentInventory615Target(TargetMission, commentInventory615Project, "m-61500001")
	private := commentInventory615Target(TargetCampaign, commentInventory615Project, "c-61500002")
	foreign := commentInventory615Target(TargetProject, "p-ci615-other", "p-ci615-other")
	canonical, err := StableThreadID(project)
	if err != nil {
		t.Fatal("INVALID canonical fixture", err)
	}
	decoy, err := StableThreadID(shared)
	if err != nil {
		t.Fatal("INVALID decoy fixture", err)
	}
	state := NativeState{SchemaVersion: 2, Threads: []CommentThread{
		{ID: canonical, Target: project, Visibility: VisibilityProject},
		{ID: "legacy-thread-ci615-shared", Target: shared, Visibility: VisibilityShared, Resolved: true},
		{ID: "legacy-thread-ci615-private", Target: private, Visibility: VisibilityPrivate},
		{ID: "foreign-thread", Target: foreign, Visibility: VisibilityShared},
		{ID: decoy, Target: shared, Visibility: VisibilityPrivate},
	}}
	state.Comments = []CommentEntry{
		commentInventory615Entry("c-private-looking-public", "r-public-current", canonical, "UNGUESSABLE_CURRENT_PUBLIC_615"),
		commentInventory615Entry("c-z-noncanonical", "r-shared-current", "legacy-thread-ci615-shared", "UNGUESSABLE_CURRENT_SHARED_615"),
		commentInventory615Entry("c-nohistory", "r-nohistory-current", canonical, "UNGUESSABLE_NOHISTORY_615"),
		commentInventory615Entry("c-project-looking-private", "r-private-current", "legacy-thread-ci615-private", "PRIVATE_CURRENT_615"),
		commentInventory615Entry("c-foreign", "r-foreign-current", "foreign-thread", "FOREIGN_BODY_CANARY_615"),
		commentInventory615Entry("c-tombstone", "r-tombstone-current", canonical, ""),
	}
	state.Comments[5].Tombstone = true
	state.Comments[0].Provenance.RemoteID = "private-PROVENANCE_CANARY_615"
	state.Comments[3].Provenance.RemoteID = "project-PROVENANCE_CANARY_615"
	state.Comments[0].Mentions = []MentionRef{{ID: "MENTION_CANARY_615", Label: "MENTION_CANARY_615", Author: AuthorRef{Kind: AuthorHuman, ID: "mentioned-owner"}}}
	state.Comments[0].Attachments = []AttachmentRef{{ID: "ATTACHMENT_CANARY_615", Name: "ATTACHMENT_CANARY_615.txt", MediaType: "text/plain", SizeBytes: 42, Digest: "sha256:fixture"}}
	state.Comments[0].Reactions = []ReactionRef{{Key: "eyes", Actor: AuthorRef{Kind: AuthorHuman, ID: "REACTION_CANARY_615"}}}
	for _, entry := range state.Comments {
		if entry.ID == "c-nohistory" {
			continue
		}
		revision := CommentRevision{ID: entry.Revision, CommentID: entry.ID, Body: entry.Body, Author: entry.Author, CreatedAt: entry.CreatedAt, Tombstone: entry.Tombstone}
		if entry.ID == "c-private-looking-public" || entry.ID == "c-tombstone" {
			oldID, oldBody := "c-history-lookalike", "HISTORY_ONLY_615"
			if entry.Tombstone {
				oldID, oldBody = "r-tombstone-old", "TOMBSTONE_HISTORY_615"
			}
			state.CommentRevisions = append(state.CommentRevisions, CommentRevision{ID: oldID, CommentID: entry.ID, Body: oldBody, Author: entry.Author, CreatedAt: entry.CreatedAt.Add(-time.Second)})
			revision.ParentRevision = oldID
		}
		state.CommentRevisions = append(state.CommentRevisions, revision)
	}
	// Reuse an existing typed Note fixture builder only for a forbidden lookalike.
	note, revision := inventory615Note("note-comment-lookalike", project, "NOTE_TITLE_CANARY_615")
	revision.Body, revision.BodyHash = "NOTE_BODY_CANARY_615", digestString("NOTE_BODY_CANARY_615")
	state.Notes, state.NoteRevisions = []NoteDocument{note}, []NoteRevision{revision}
	// Expected rows are copied from the frozen table, not computed by repeating
	// the implementation's thread join or privacy predicate.
	publicTarget := TargetRef{Kind: TargetProject, ProjectID: "p-ci615", ObjectID: "p-ci615"}
	sharedTarget := TargetRef{Kind: TargetMission, ProjectID: "p-ci615", ObjectID: "m-61500001"}
	privateTarget := TargetRef{Kind: TargetCampaign, ProjectID: "p-ci615", ObjectID: "c-61500002"}
	want := map[string]commentInventory615WireRow{
		"c-private-looking-public":  {Kind: ArtifactComment, ID: "c-private-looking-public", Target: publicTarget, Revision: "r-public-current", Visibility: VisibilityProject},
		"c-z-noncanonical":          {Kind: ArtifactComment, ID: "c-z-noncanonical", Target: sharedTarget, Revision: "r-shared-current", Visibility: VisibilityShared},
		"c-nohistory":               {Kind: ArtifactComment, ID: "c-nohistory", Target: publicTarget, Revision: "r-nohistory-current", Visibility: VisibilityProject},
		"c-project-looking-private": {Kind: ArtifactComment, ID: "c-project-looking-private", Target: privateTarget, Revision: "r-private-current", Visibility: VisibilityPrivate},
	}
	bodies := map[string]string{
		"c-private-looking-public":  "UNGUESSABLE_CURRENT_PUBLIC_615",
		"c-z-noncanonical":          "UNGUESSABLE_CURRENT_SHARED_615",
		"c-nohistory":               "UNGUESSABLE_NOHISTORY_615",
		"c-project-looking-private": "PRIVATE_CURRENT_615",
	}
	root, store := commentInventory615Store(t, state)
	return root, store, want, bodies
}

func commentInventory615Healthy(t *testing.T, root string, store *NativeStore, request NativeCommentInventoryRequest) NativeCommentInventory {
	t.Helper()
	before := preservation609Inventory(t, root)
	raw := commentInventory615Raw(t, store)
	got, err := InspectNativeCommentInventory(store, request)
	if err != nil {
		t.Fatal("healthy Comment inventory refused", err)
	}
	if got.SchemaVersion != 1 || got.NativeSchemaVersion != 2 || got.ProjectID != request.ProjectID || got.IncludePrivate != request.IncludePrivate || got.Comments == nil || got.StateDigest != preservation609Digest(raw) || !reflect.DeepEqual(got.Limits, commentInventory615Limits) {
		t.Fatal("wrong inventory identity, original-byte correlation, ownership or limits")
	}
	preservation609Unchanged(t, root, before)
	return got
}

func commentInventory615Refuse(t *testing.T, root string, store *NativeStore, request NativeCommentInventoryRequest, cause string) {
	t.Helper()
	before := preservation609Inventory(t, root)
	got, err := InspectNativeCommentInventory(store, request)
	if err == nil || !reflect.DeepEqual(got, NativeCommentInventory{}) || (cause != "" && err.Error() != cause) {
		t.Fatal("wrong refusal or partial inventory", err)
	}
	for _, forbidden := range []string{"CANARY_615", "UNGUESSABLE_", "PRIVATE_CURRENT_615", "HOSTILE_IMPORT_615"} {
		if strings.Contains(err.Error(), forbidden) {
			t.Fatal("refusal leaked imported content")
		}
	}
	preservation609Unchanged(t, root, before)
}

func commentInventory615DecodeWire(t *testing.T, got NativeCommentInventory) commentInventory615Wire {
	t.Helper()
	raw := commentInventory615JSON(t, got)
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || len(top) != 7 {
		t.Fatal("inventory wire is not exact seven-field object")
	}
	for _, key := range []string{"schema_version", "native_schema_version", "project_id", "include_private", "state_digest", "comments", "limits"} {
		if top[key] == nil {
			t.Fatal("missing inventory field", key)
		}
	}
	var rows []map[string]json.RawMessage
	if json.Unmarshal(top["comments"], &rows) != nil {
		t.Fatal("invalid row array")
	}
	for _, row := range rows {
		if len(row) != 5 {
			t.Fatal("row is not exact five-field object")
		}
		for _, key := range []string{"kind", "id", "target", "revision", "visibility"} {
			if row[key] == nil {
				t.Fatal("missing row field", key)
			}
		}
		var target map[string]json.RawMessage
		if json.Unmarshal(row["target"], &target) != nil || len(target) != 3 {
			t.Fatal("target includes presentation or lacks durable tuple")
		}
	}
	for _, forbidden := range []string{"CANARY_615", "UNGUESSABLE_", "PRIVATE_CURRENT_615", "HISTORY_ONLY_615", "TOMBSTONE_HISTORY_615", `"body"`, `"thread_id"`, `"parent_id"`, `"title"`, `"author"`, `"provenance"`, `"display_path"`} {
		if bytes.Contains(raw, []byte(forbidden)) {
			t.Fatal("inventory returned content or forbidden metadata")
		}
	}
	var wire commentInventory615Wire
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	return wire
}

func TestNativeCommentInventoryStoredThreadPrivacySelectorsAndOwnership(t *testing.T) {
	root, store, expected, bodies := commentInventory615Fixture(t)
	// Existing exact Source capture is a prerequisite/currentness oracle, never
	// the privacy oracle. The expected sets below are the frozen independent table.
	for _, id := range []string{"c-private-looking-public", "c-z-noncanonical", "c-project-looking-private"} {
		row := expected[id]
		capture, err := InspectNativeSource(store, NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: row.Kind, ArtifactID: row.ID, Target: row.Target, ExpectedRevision: row.Revision})
		if err != nil || capture.Source.Body != bodies[id] {
			t.Fatal("INVALID Source prerequisite", err)
		}
	}
	for _, mode := range []privacy.Mode{"", privacy.ModeStandard, privacy.ModeStrict} {
		for _, include := range []bool{false, true} {
			t.Run(fmt.Sprintf("mode_%s/include_private_%t", mode, include), func(t *testing.T) {
				request := commentInventory615Request()
				request.PrivacyMode, request.IncludePrivate = mode, include
				got := commentInventory615Healthy(t, root, store, request)
				wire := commentInventory615DecodeWire(t, got)
				if !include {
					for _, row := range wire.Comments {
						if row.ID == "c-project-looking-private" {
							t.Fatal("PRIVATE_ROW_LEAK: default inventory disclosed c-project-looking-private")
						}
					}
				}
				ids := []string{"c-nohistory", "c-private-looking-public", "c-z-noncanonical"}
				if include {
					ids = []string{"c-nohistory", "c-private-looking-public", "c-project-looking-private", "c-z-noncanonical"}
				}
				if len(wire.Comments) != len(ids) {
					t.Fatal("PRIVATE_ROW_LEAK_OR_ELIGIBLE_ROW_LOSS", include)
				}
				for i, id := range ids {
					row := wire.Comments[i]
					if !reflect.DeepEqual(row, expected[id]) {
						t.Fatal("wrong exact current selector, order or stored-thread privacy", id)
					}
					// Consume the actual returned wire row; do not reuse fixture selectors.
					selector := NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: row.Kind, ArtifactID: row.ID, Target: row.Target, ExpectedRevision: row.Revision}
					before := preservation609Inventory(t, root)
					capture, err := InspectNativeSource(store, selector)
					if err != nil || capture.Source.Body != bodies[id] || capture.Source.ID != row.ID || capture.Source.Revision != row.Revision || !sameTargetIdentity(capture.Source.Target, row.Target) || capture.Source.Visibility != row.Visibility || capture.StateDigest != got.StateDigest {
						t.Fatal("consumed selector did not recapture current Source", err)
					}
					selector.ExpectedRevision = "stale-current-revision"
					if _, err := InspectNativeSource(store, selector); err == nil {
						t.Fatal("stale selector accepted")
					}
					selector.ExpectedRevision, selector.Target.ObjectID = row.Revision, "wrong-target"
					if _, err := InspectNativeSource(store, selector); err == nil {
						t.Fatal("wrong-target selector accepted")
					}
					preservation609Unchanged(t, root, before)
				}
				original := commentInventory615JSON(t, got)
				got.Comments[0].ID, got.Comments[0].Target.ProjectID, got.Limits[0] = "caller-mutated", "caller-mutated", "caller-mutated"
				again := commentInventory615Healthy(t, root, store, request)
				if !bytes.Equal(original, commentInventory615JSON(t, again)) {
					t.Fatal("returned data aliases a later call")
				}
			})
		}
	}
	for _, project := range []string{"P-ci615", " p-ci615", "p-ci615 ", "p-ci615-\u00e9", "p-ci615-e\u0301"} {
		request := commentInventory615Request()
		request.ProjectID = project
		if got := commentInventory615Healthy(t, root, store, request); len(got.Comments) != 0 {
			t.Fatal("exact project mismatch admitted rows")
		}
	}
}

func TestNativeCommentInventoryReplyResolvedAndExactUTF8Ordering(t *testing.T) {
	state := NativeState{SchemaVersion: 2, Threads: []CommentThread{{ID: "legacy-thread", Target: commentInventory615Target(TargetMission, commentInventory615Project, "m-61500001"), Visibility: VisibilityShared, Resolved: true}}}
	ids := []string{"c-z", "c-\u00e9", "c-e\u0301"}
	for _, id := range ids {
		state.Comments = append(state.Comments, commentInventory615Entry(id, "r-"+id, "legacy-thread", "BODY_CANARY_615"))
	}
	state.Comments[1].ParentID = state.Comments[0].ID
	root, store := commentInventory615Store(t, state)
	got := commentInventory615DecodeWire(t, commentInventory615Healthy(t, root, store, commentInventory615Request()))
	sort.Strings(ids)
	if len(got.Comments) != len(ids) {
		t.Fatal("resolved/reply/no-history row silently excluded")
	}
	for i, id := range ids {
		if got.Comments[i].ID != id {
			t.Fatal("exact UTF-8 byte ordering changed")
		}
	}
}

func TestNativeCommentInventoryPrivacyAndRequestBeforeStore(t *testing.T) {
	for _, test := range []struct {
		request NativeCommentInventoryRequest
		cause   string
	}{
		{NativeCommentInventoryRequest{PrivacyMode: privacy.ModeIncognito}, "Incognito refuses persistent native Comment inventory"},
		{NativeCommentInventoryRequest{PrivacyMode: " SECRET_CANARY_615 "}, "native Comment inventory privacy mode is unsupported"},
		{NativeCommentInventoryRequest{SchemaVersion: 2, ProjectID: commentInventory615Project}, "native Comment inventory request schema is unsupported"},
		{NativeCommentInventoryRequest{SchemaVersion: 1, ProjectID: " "}, "native Comment inventory requires an exact project identity"},
		{NativeCommentInventoryRequest{SchemaVersion: 1, ProjectID: string([]byte{0xff})}, "native Comment inventory requires an exact project identity"},
	} {
		if err := ValidateNativeCommentInventoryRequest(test.request); err == nil || err.Error() != test.cause {
			t.Fatal("request validation cause/order changed", err)
		}
		got, err := InspectNativeCommentInventory(nil, test.request)
		if err == nil || err.Error() != test.cause || !reflect.DeepEqual(got, NativeCommentInventory{}) {
			t.Fatal("store access preceded request/privacy validation", err)
		}
	}
}

func TestNativeCommentInventoryEmptyUnavailableAndStrictGlobalState(t *testing.T) {
	request := commentInventory615Request()
	root := t.TempDir()
	store := NewNativeStore(filepath.Join(root, "MISSING_CANARY_615.json"))
	commentInventory615Refuse(t, root, store, request, "native Comment inventory: native-source capture requires readable existing native state")
	commentInventory615Set(t, store, NativeState{SchemaVersion: 2})
	if got := commentInventory615Healthy(t, root, store, request); len(got.Comments) != 0 || !bytes.Contains(commentInventory615JSON(t, got), []byte(`"comments":[]`)) {
		t.Fatal("valid empty state not explicit []")
	}
	for _, change := range []struct {
		name string
		raw  func(NativeState, []byte) []byte
	}{
		{"malformed", func(_ NativeState, _ []byte) []byte { return []byte(`{"HOSTILE_IMPORT_615":`) }},
		{"future schema", func(s NativeState, _ []byte) []byte { s.SchemaVersion = 3; return commentInventory615JSON(t, s) }},
		{"old schema", func(s NativeState, _ []byte) []byte { s.SchemaVersion = 1; return commentInventory615JSON(t, s) }},
		{"duplicate member", func(state NativeState, _ []byte) []byte {
			// Store persistence is indented. Independently encode typed state
			// compactly and prove this mutation changes exactly one member.
			compact := commentInventory615JSON(t, state)
			needle := []byte(`"schema_version":2`)
			if bytes.Count(compact, needle) != 1 {
				t.Fatal("INVALID duplicate-member fixture needle")
			}
			return bytes.Replace(compact, needle, []byte(`"schema_version":2,"schema_version":2`), 1)
		}},
		{"duplicate ID", func(s NativeState, _ []byte) []byte {
			s.Comments = append(s.Comments, s.Comments[0])
			return commentInventory615JSON(t, s)
		}},
		{"missing referenced thread", func(s NativeState, _ []byte) []byte {
			s.Comments[0].ThreadID = "ABSENT_CANARY_615"
			return commentInventory615JSON(t, s)
		}},
		{"invalid unrelated foreign", func(s NativeState, _ []byte) []byte {
			for i := range s.Comments {
				if s.Comments[i].ID == "c-foreign" {
					s.Comments[i].Author.Kind = "HOSTILE_IMPORT_615"
				}
			}
			return commentInventory615JSON(t, s)
		}},
		{"current history mismatch", func(s NativeState, _ []byte) []byte {
			for i := range s.CommentRevisions {
				if s.CommentRevisions[i].ID == "r-public-current" {
					s.CommentRevisions[i].Body = "HOSTILE_IMPORT_615"
				}
			}
			return commentInventory615JSON(t, s)
		}},
	} {
		t.Run(change.name, func(t *testing.T) {
			root, store, _, _ := commentInventory615Fixture(t)
			raw := commentInventory615Raw(t, store)
			var state NativeState
			if decodeBindingRemovalJSON(raw, &state) != nil {
				t.Fatal("INVALID original fixture")
			}
			changed := change.raw(state, raw)
			if bytes.Equal(changed, raw) {
				t.Fatal("INVALID no-op refusal fixture")
			}
			if err := os.WriteFile(store.Path(), changed, 0600); err != nil {
				t.Fatal(err)
			}
			cause := "native Comment inventory state is invalid"
			switch change.name {
			case "malformed", "duplicate member":
				cause = "native Comment inventory state JSON is invalid or unsupported"
			case "future schema", "old schema":
				cause = "native Comment inventory requires the current native schema"
			}
			commentInventory615Refuse(t, root, store, request, cause)
		})
	}
	for _, kind := range []string{"directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "NONREGULAR_CANARY_615")
			if kind == "directory" {
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			} else {
				outside := filepath.Join(t.TempDir(), "outside.json")
				if err := os.WriteFile(outside, []byte(`{"schema_version":2}`), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, path); err != nil {
					t.Fatal(err)
				}
			}
			commentInventory615Refuse(t, root, NewNativeStore(path), request, "native Comment inventory: native-source capture requires regular native state")
		})
	}
}

func TestNativeCommentInventoryEligibleCountBoundaries(t *testing.T) {
	state := NativeState{SchemaVersion: 2, Threads: []CommentThread{
		{ID: "project-thread", Target: commentInventory615Target(TargetProject, commentInventory615Project, commentInventory615Project), Visibility: VisibilityProject},
		{ID: "private-thread", Target: commentInventory615Target(TargetMission, commentInventory615Project, "m-count"), Visibility: VisibilityPrivate},
		{ID: "foreign-thread", Target: commentInventory615Target(TargetProject, "foreign", "foreign"), Visibility: VisibilityShared},
	}}
	for i := 0; i < 256; i++ {
		state.Comments = append(state.Comments, commentInventory615Entry(fmt.Sprintf("count-%03d", i), fmt.Sprintf("r-%03d", i), "project-thread", "BODY_CANARY_615"))
	}
	state.Comments = append(state.Comments, commentInventory615Entry("private-count", "r-private", "private-thread", "PRIVATE_CURRENT_615"), commentInventory615Entry("foreign-count", "r-foreign", "foreign-thread", "FOREIGN_BODY_CANARY_615"))
	dead := commentInventory615Entry("tombstone-count", "r-dead", "project-thread", "")
	dead.Tombstone = true
	state.Comments = append(state.Comments, dead)
	root, store := commentInventory615Store(t, state)
	request := commentInventory615Request()
	if got := commentInventory615Healthy(t, root, store, request); len(got.Comments) != 256 {
		t.Fatal("256 eligible rows refused or excluded rows consumed count")
	}
	request.IncludePrivate = true
	commentInventory615Refuse(t, root, store, request, "native Comment inventory exceeds the entry limit")
	request.IncludePrivate = false
	state.Comments = append(state.Comments, commentInventory615Entry("count-256", "r-256", "project-thread", "BODY_CANARY_615"))
	commentInventory615Set(t, store, state)
	commentInventory615Refuse(t, root, store, request, "native Comment inventory exceeds the entry limit")
}

func TestNativeCommentInventoryCompactPayloadBoundaries(t *testing.T) {
	const limit = 1 << 20
	target := TargetRef{Kind: TargetMission, ProjectID: commentInventory615Project, ObjectID: "m-payload"}
	row := commentInventory615WireRow{Kind: ArtifactComment, ID: "payload-comment", Target: target, Revision: "r-payload", Visibility: VisibilityProject}
	wire := commentInventory615Wire{SchemaVersion: 1, NativeSchemaVersion: 2, ProjectID: commentInventory615Project, StateDigest: "sha256:" + strings.Repeat("0", 64), Comments: []commentInventory615WireRow{row}, Limits: append([]string(nil), commentInventory615Limits...)}
	padding := limit - len(commentInventory615JSON(t, wire))
	if padding <= 0 {
		t.Fatal("INVALID payload edge construction")
	}
	for _, extra := range []int{0, 1} {
		t.Run(fmt.Sprint(extra), func(t *testing.T) {
			padded := row
			padded.Target.ObjectID += strings.Repeat("x", padding+extra)
			wire.Comments = []commentInventory615WireRow{padded}
			if len(commentInventory615JSON(t, wire)) != limit+extra {
				t.Fatal("INVALID independent payload edge")
			}
			state := NativeState{SchemaVersion: 2, Threads: []CommentThread{{ID: "payload-thread", Target: padded.Target, Visibility: VisibilityProject}}, Comments: []CommentEntry{commentInventory615Entry(padded.ID, padded.Revision, "payload-thread", "BODY_CANARY_615")}}
			root, store := commentInventory615Store(t, state)
			if extra == 0 {
				got := commentInventory615Healthy(t, root, store, commentInventory615Request())
				if len(commentInventory615JSON(t, got)) != limit {
					t.Fatal("actual compact payload differs from frozen edge")
				}
			} else {
				commentInventory615Refuse(t, root, store, commentInventory615Request(), "native Comment inventory exceeds the encoded byte limit")
			}
		})
	}
}

func TestNativeCommentInventorySourceByteBoundAndFormattingDigest(t *testing.T) {
	root, store := commentInventory615Store(t, NativeState{SchemaVersion: 2})
	request := commentInventory615Request()
	raw := commentInventory615Raw(t, store)
	first := commentInventory615Healthy(t, root, store, request)
	const limit = 8 << 20
	padded := append(append([]byte(nil), raw...), bytes.Repeat([]byte(" "), limit-len(raw))...)
	if err := os.WriteFile(store.Path(), padded, 0600); err != nil {
		t.Fatal(err)
	}
	second := commentInventory615Healthy(t, root, store, request)
	if first.StateDigest == second.StateDigest || second.StateDigest != preservation609Digest(padded) || !reflect.DeepEqual(first.Comments, second.Comments) {
		t.Fatal("raw-byte digest collapsed formatting or changed selectors")
	}
	if err := os.WriteFile(store.Path(), append(padded, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	commentInventory615Refuse(t, root, store, request, "native Comment inventory: native-source capture state exceeds the byte limit")
}
