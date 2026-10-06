package collabsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

type nativeSourceFixtureData609 struct {
	store    *NativeStore
	document NoteDocument
	revision NoteRevision
	thread   CommentThread
	entry    CommentEntry
}

// Use actual native Update/Add/Edit APIs, including immutable Note history and
// a real current Comment revision. Rich metadata is added with validated Update.
func nativeSourceFixture609(t *testing.T) nativeSourceFixtureData609 {
	t.Helper()
	created := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	author := AuthorRef{Kind: AuthorHuman, ID: "fixture-owner"}
	mentioned := AuthorRef{Kind: AuthorProviderUser, ID: "fixture-provider-user", Provider: "fixture_service", Account: "fixture_account"}
	target := TargetRef{Kind: TargetMission, ProjectID: "project-commandem", ObjectID: "m-db5d3c91", DisplayPath: "Stored project / stored Mission"}
	store := NewNativeStore(filepath.Join(t.TempDir(), "native.json"))
	store.now = func() time.Time { return created }
	base := NoteRevision{ID: "note-revision-base", DocumentID: "note-fixture", Body: "Earlier native Note", BodyHash: digestString("Earlier native Note"), Author: author, CreatedAt: created, Provenance: Provenance{Origin: OriginLocal}}
	current := NoteRevision{
		ID: "note-revision-current", DocumentID: base.DocumentID, ParentRevision: base.ID,
		Body: "Current native Note", BodyHash: digestString("Current native Note"), Author: author, CreatedAt: created.Add(time.Second),
		Provenance:  Provenance{Origin: OriginLegacy, Provider: "fixture_legacy", Account: "local", RemoteID: "legacy-note-record"},
		Mentions:    []MentionRef{{ID: "note-mention", Label: "note reviewer", Author: mentioned}},
		Attachments: []AttachmentRef{{ID: "note-attachment", Name: "note-evidence.txt", MediaType: "text/plain", SizeBytes: 42, Digest: "sha256:note-evidence"}},
	}
	document := NoteDocument{ID: base.DocumentID, Target: target, Title: "Stored Note title", CurrentRevision: current.ID, Visibility: VisibilityPrivate, CreatedBy: author, CreatedAt: created}
	if err := store.Update(func(state *NativeState) error {
		state.Notes = append(state.Notes, document)
		state.NoteRevisions = append(state.NoteRevisions, base, current)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	parent, err := store.AddComment(target, CommentMutation{Body: "Parent native Comment", Author: author, Visibility: VisibilityProject})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := store.AddComment(target, CommentMutation{Body: "Earlier native reply", ParentID: parent.ID, Author: author, Visibility: VisibilityProject})
	if err != nil {
		t.Fatal(err)
	}
	entry, err = store.EditComment(target, entry.ID, "Current native reply", author)
	if err != nil {
		t.Fatal(err)
	}
	fixture := nativeSourceFixtureData609{store: store, document: document, revision: current, entry: entry}
	if err := store.Update(func(state *NativeState) error {
		for i := range state.Threads {
			if state.Threads[i].ID != entry.ThreadID {
				continue
			}
			state.Threads[i].Resolved = true
			state.Threads[i].Watchers = []AuthorRef{{Kind: AuthorAgent, ID: "fixture-watcher"}}
			fixture.thread = state.Threads[i]
		}
		for i := range state.Comments {
			if state.Comments[i].ID != entry.ID {
				continue
			}
			state.Comments[i].Mentions = []MentionRef{{ID: "comment-mention", Label: "comment reviewer", Author: mentioned}}
			state.Comments[i].Attachments = []AttachmentRef{{ID: "comment-attachment", Name: "comment-evidence.txt", MediaType: "text/plain", SizeBytes: 84, Digest: "sha256:comment-evidence"}}
			state.Comments[i].Reactions = []ReactionRef{{Key: "eyes", Actor: mentioned}}
			state.Comments[i].Provenance = Provenance{Origin: OriginProvider, Provider: "fixture_service", Account: "fixture_account", RemoteID: "remote-comment-record"}
			fixture.entry = state.Comments[i]
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func (f nativeSourceFixtureData609) request(kind ArtifactKind) NativeSourceCaptureRequest {
	request := NativeSourceCaptureRequest{SchemaVersion: NativeSourceCaptureSchemaVersion, ArtifactKind: kind, Target: f.document.Target}
	if kind == ArtifactNote {
		request.ArtifactID, request.ExpectedRevision = f.document.ID, f.document.CurrentRevision
	} else {
		request.ArtifactID, request.ExpectedRevision = f.entry.ID, f.entry.Revision
	}
	return request
}

func (f nativeSourceFixtureData609) expected(kind ArtifactKind) Source {
	if kind == ArtifactNote {
		return Source{Kind: kind, ID: f.document.ID, Target: f.document.Target, Revision: f.revision.ID, Title: f.document.Title, Body: f.revision.Body, Visibility: f.document.Visibility, Mentions: f.revision.Mentions, Attachments: f.revision.Attachments, Tombstone: f.revision.Tombstone, Provenance: f.revision.Provenance}
	}
	return Source{Kind: kind, ID: f.entry.ID, Target: f.thread.Target, Revision: f.entry.Revision, Body: f.entry.Body, Visibility: f.thread.Visibility, ParentID: f.entry.ParentID, Mentions: f.entry.Mentions, Attachments: f.entry.Attachments, Reactions: f.entry.Reactions, Resolved: f.thread.Resolved, Tombstone: f.entry.Tombstone, Provenance: f.entry.Provenance}
}

func nativeSourceBytesDigest609(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func nativeSourceJSONDigest609(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return nativeSourceBytesDigest609(raw)
}

func nativeSourceRead609(t *testing.T, store *NativeStore) []byte {
	t.Helper()
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestNativeSourceCaptureCurrentKindsMetadataAndDirectProof(t *testing.T) {
	fixture := nativeSourceFixture609(t)
	before := nativeSourceRead609(t, fixture.store)
	for _, kind := range []ArtifactKind{ArtifactNote, ArtifactComment} {
		for _, mode := range []privacy.Mode{"", privacy.ModeStandard, privacy.ModeStrict} {
			t.Run(string(kind)+"/"+string(mode), func(t *testing.T) {
				request := fixture.request(kind)
				request.PrivacyMode = mode
				// Presentation labels must not redirect or replace stored metadata.
				request.Target.DisplayPath = "Caller title / unrelated display path"
				capture, err := InspectNativeSource(fixture.store, request)
				if err != nil {
					t.Fatal(err)
				}
				want := fixture.expected(kind)
				if capture.SchemaVersion != NativeSourceCaptureSchemaVersion || capture.NativeSchemaVersion != NativeStoreSchemaVersion || !reflect.DeepEqual(capture.Source, want) {
					t.Fatalf("capture does not preserve the current native Source: got=%+v want=%+v", capture.Source, want)
				}
				if capture.SourceDigest != nativeSourceJSONDigest609(t, want) || capture.StateDigest != nativeSourceBytesDigest609(before) {
					t.Fatal("capture proof does not match independent typed Source and exact file-byte hashes")
				}
			})
		}
	}
	if !reflect.DeepEqual(before, nativeSourceRead609(t, fixture.store)) {
		t.Fatal("current-source inspection changed native bytes")
	}
}

func TestNativeSourceCaptureSuppliedSourceCannotForgeNativeExistence(t *testing.T) {
	fixture := nativeSourceFixture609(t)
	if _, exists := reflect.TypeOf(NativeSourceCaptureRequest{}).FieldByName("Source"); exists {
		t.Fatal("native capture request unexpectedly accepts a supplied Source")
	}
	for _, kind := range []ArtifactKind{ArtifactNote, ArtifactComment} {
		t.Run(string(kind), func(t *testing.T) {
			forged := fixture.expected(kind)
			forged.ID, forged.Body = "absent-but-internally-valid", "Caller-invented body"
			// Existing projection accepts a self-consistent supplied record;
			// that is the witness for the native-existence gap, not a bug fix.
			if _, err := PreviewProjection(forged, testBinding(kind), testCapabilities(), OperationEdit); err != nil {
				t.Fatalf("supplied-source witness did not reach projection: %v", err)
			}
			request := fixture.request(kind)
			request.ArtifactID = forged.ID
			capture, err := InspectNativeSource(fixture.store, request)
			if err == nil || !reflect.DeepEqual(capture, NativeSourceCapture{}) {
				t.Fatal("absent supplied-source identity returned a native capture")
			}
			capture, err = InspectNativeSource(fixture.store, fixture.request(kind))
			if err != nil || capture.Source.Body != fixture.expected(kind).Body || capture.Source.Body == forged.Body {
				t.Fatal("healthy opposite did not retain authoritative native content")
			}
		})
	}
}

func TestNativeSourceCaptureExactSelectorsAndStaleRevisionRefuse(t *testing.T) {
	fixture := nativeSourceFixture609(t)
	for _, kind := range []ArtifactKind{ArtifactNote, ArtifactComment} {
		t.Run(string(kind), func(t *testing.T) {
			cases := map[string]func(*NativeSourceCaptureRequest){
				"foreign-kind":     func(r *NativeSourceCaptureRequest) { r.Target.Kind = TargetCampaign },
				"foreign-project":  func(r *NativeSourceCaptureRequest) { r.Target.ProjectID = "project-other" },
				"foreign-object":   func(r *NativeSourceCaptureRequest) { r.Target.ObjectID = "m-00000000" },
				"case-folding":     func(r *NativeSourceCaptureRequest) { r.ArtifactID = strings.ToUpper(r.ArtifactID) },
				"prefix":           func(r *NativeSourceCaptureRequest) { r.ArtifactID = r.ArtifactID[:len(r.ArtifactID)-1] },
				"trimmed-id":       func(r *NativeSourceCaptureRequest) { r.ArtifactID = " " + r.ArtifactID },
				"stale-revision":   func(r *NativeSourceCaptureRequest) { r.ExpectedRevision = "older-or-invented-revision" },
				"trimmed-revision": func(r *NativeSourceCaptureRequest) { r.ExpectedRevision += " " },
			}
			for name, change := range cases {
				t.Run(name, func(t *testing.T) {
					request := fixture.request(kind)
					change(&request)
					capture, err := InspectNativeSource(fixture.store, request)
					if err == nil || !reflect.DeepEqual(capture, NativeSourceCapture{}) {
						t.Fatal("inexact selector returned content or success")
					}
				})
			}
			if _, err := InspectNativeSource(fixture.store, fixture.request(kind)); err != nil {
				t.Fatalf("healthy exact selector refused: %v", err)
			}
		})
	}
}

func TestNativeSourceCaptureSnapshotDoesNotClaimFutureCurrentness(t *testing.T) {
	for _, kind := range []ArtifactKind{ArtifactNote, ArtifactComment} {
		t.Run(string(kind), func(t *testing.T) {
			fixture := nativeSourceFixture609(t)
			request := fixture.request(kind)
			before := nativeSourceRead609(t, fixture.store)
			captured, err := InspectNativeSource(fixture.store, request)
			if err != nil {
				t.Fatal(err)
			}
			updated := request
			if kind == ArtifactNote {
				next := fixture.revision
				next.ID, next.ParentRevision, next.Body = "note-revision-newer", next.ID, "Newer native Note"
				next.BodyHash = digestString(next.Body)
				if err := fixture.store.Update(func(state *NativeState) error {
					state.NoteRevisions = append(state.NoteRevisions, next)
					for i := range state.Notes {
						if state.Notes[i].ID == request.ArtifactID {
							state.Notes[i].CurrentRevision = next.ID
						}
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				updated.ExpectedRevision = next.ID
			} else {
				next, err := fixture.store.EditComment(request.Target, request.ArtifactID, "Newer native Comment", AuthorRef{Kind: AuthorHuman, ID: "fixture-owner"})
				if err != nil {
					t.Fatal(err)
				}
				updated.ExpectedRevision = next.Revision
			}
			stale, err := InspectNativeSource(fixture.store, request)
			if err == nil || !reflect.DeepEqual(stale, NativeSourceCapture{}) {
				t.Fatal("prior expected revision remained acceptable after native update")
			}
			current, err := InspectNativeSource(fixture.store, updated)
			if err != nil || current.Source.Revision != updated.ExpectedRevision || current.SourceDigest == captured.SourceDigest || current.StateDigest == captured.StateDigest {
				t.Fatal("updated-current opposite did not distinguish new native content")
			}
			if captured.Source.Body != fixture.expected(kind).Body || captured.StateDigest != nativeSourceBytesDigest609(before) || captured.SourceDigest != nativeSourceJSONDigest609(t, captured.Source) {
				t.Fatal("later native update changed an independently owned captured snapshot")
			}
		})
	}
}

func TestNativeSourceCaptureOwnsPortableReferenceSlices(t *testing.T) {
	fixture := nativeSourceFixture609(t)
	for _, kind := range []ArtifactKind{ArtifactNote, ArtifactComment} {
		t.Run(string(kind), func(t *testing.T) {
			first, err := InspectNativeSource(fixture.store, fixture.request(kind))
			if err != nil {
				t.Fatal(err)
			}
			second, err := InspectNativeSource(fixture.store, fixture.request(kind))
			if err != nil {
				t.Fatal(err)
			}
			first.Source.Mentions[0].Label = "returned-only mention"
			first.Source.Mentions[0].Author.ID = "returned-only author"
			first.Source.Attachments[0].Name = "returned-only attachment"
			if kind == ArtifactComment {
				first.Source.Reactions[0].Key = "returned-only reaction"
				first.Source.Reactions[0].Actor.Account = "returned-only account"
			}
			third, err := InspectNativeSource(fixture.store, fixture.request(kind))
			if err != nil || !reflect.DeepEqual(second, third) || !reflect.DeepEqual(second.Source, fixture.expected(kind)) {
				t.Fatal("caller mutation crossed capture ownership or changed native content")
			}
			if nativeSourceJSONDigest609(t, first.Source) == first.SourceDigest {
				t.Fatal("caller mutation unexpectedly retained the original Source proof")
			}
		})
	}
}

func TestNativeSourceCaptureCurrentTombstonesKeepRecordedMetadata(t *testing.T) {
	fixture := nativeSourceFixture609(t)
	note := fixture.revision
	note.ID, note.ParentRevision, note.Body, note.Tombstone = "note-revision-deleted", note.ID, "", true
	note.BodyHash = digestString(note.Body)
	if err := fixture.store.Update(func(state *NativeState) error {
		state.NoteRevisions = append(state.NoteRevisions, note)
		for i := range state.Notes {
			if state.Notes[i].ID == fixture.document.ID {
				state.Notes[i].CurrentRevision = note.ID
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	comment, err := fixture.store.DeleteComment(fixture.thread.Target, fixture.entry.ID, AuthorRef{Kind: AuthorHuman, ID: "fixture-owner"})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []ArtifactKind{ArtifactNote, ArtifactComment} {
		request := fixture.request(kind)
		want := fixture.expected(kind)
		want.Body, want.Tombstone = "", true
		if kind == ArtifactNote {
			request.ExpectedRevision, want.Revision = note.ID, note.ID
		} else {
			request.ExpectedRevision, want.Revision = comment.Revision, comment.Revision
		}
		capture, err := InspectNativeSource(fixture.store, request)
		if err != nil || !reflect.DeepEqual(capture.Source, want) || capture.SourceDigest != nativeSourceJSONDigest609(t, want) {
			t.Fatalf("current %s tombstone lost recorded Source metadata: %v", kind, err)
		}
	}
}

func TestNativeSourceCaptureResolvesActualThreadAndOptionalCommentHistory(t *testing.T) {
	fixture := nativeSourceFixture609(t)
	originalID := fixture.thread.ID
	fixture.thread.ID = "validated-imported-thread"
	if err := fixture.store.Update(func(state *NativeState) error {
		for i := range state.Threads {
			if state.Threads[i].ID == originalID {
				state.Threads[i].ID = fixture.thread.ID
			}
		}
		for i := range state.Comments {
			if state.Comments[i].ThreadID == originalID {
				state.Comments[i].ThreadID = fixture.thread.ID
			}
		}
		// NativeState intentionally supports valid current entries without
		// immutable CommentRevisions; capture must not invent that requirement.
		state.CommentRevisions = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	capture, err := InspectNativeSource(fixture.store, fixture.request(ArtifactComment))
	if err != nil || !reflect.DeepEqual(capture.Source, fixture.expected(ArtifactComment)) {
		t.Fatalf("validated imported thread/current-only Comment refused: %v", err)
	}
}

func TestNativeSourceCaptureTypedDigestDistinguishesInt64AboveFloatPrecision(t *testing.T) {
	fixture := nativeSourceFixture609(t)
	request := fixture.request(ArtifactNote)
	setSize := func(size int64) {
		t.Helper()
		if err := fixture.store.Update(func(state *NativeState) error {
			for i := range state.NoteRevisions {
				if state.NoteRevisions[i].ID == request.ExpectedRevision {
					state.NoteRevisions[i].Attachments[0].SizeBytes = size
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	setSize(1 << 53)
	first, err := InspectNativeSource(fixture.store, request)
	if err != nil {
		t.Fatal(err)
	}
	setSize((1 << 53) + 1)
	second, err := InspectNativeSource(fixture.store, request)
	if err != nil {
		t.Fatal(err)
	}
	if first.Source.Attachments[0].SizeBytes != 1<<53 || second.Source.Attachments[0].SizeBytes != (1<<53)+1 || first.SourceDigest == second.SourceDigest || first.StateDigest == second.StateDigest {
		t.Fatal("capture collapsed distinct native int64 values")
	}
	if first.SourceDigest != nativeSourceJSONDigest609(t, first.Source) || second.SourceDigest != nativeSourceJSONDigest609(t, second.Source) {
		t.Fatal("capture did not hash direct typed Source JSON")
	}
	firstJSON, _ := json.Marshal(first.Source)
	secondJSON, _ := json.Marshal(second.Source)
	if rawDigest(firstJSON) != rawDigest(secondJSON) {
		t.Fatal("float64 digest witness did not expose the known distinction loss")
	}
}

func TestNativeSourceCaptureExactStateDigestBindsFormattingAndUnmappedMetadata(t *testing.T) {
	fixture := nativeSourceFixture609(t)
	request := fixture.request(ArtifactComment)
	first, err := InspectNativeSource(fixture.store, request)
	if err != nil {
		t.Fatal(err)
	}
	raw := nativeSourceRead609(t, fixture.store)
	var state NativeState
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	compact, err := json.Marshal(state)
	if err != nil || reflect.DeepEqual(raw, compact) {
		t.Fatal("formatting control did not create distinct bytes")
	}
	if err := os.WriteFile(fixture.store.Path(), compact, 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := InspectNativeSource(fixture.store, request)
	if err != nil || second.SourceDigest != first.SourceDigest || second.StateDigest == first.StateDigest || second.StateDigest != nativeSourceBytesDigest609(compact) {
		t.Fatal("exact-state proof did not distinguish equivalent JSON formatting")
	}
	if err := fixture.store.Update(func(state *NativeState) error {
		for i := range state.Threads {
			if state.Threads[i].ID == fixture.thread.ID {
				state.Threads[i].Watchers = append(state.Threads[i].Watchers, AuthorRef{Kind: AuthorAgent, ID: "additional-native-watcher"})
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	third, err := InspectNativeSource(fixture.store, request)
	if err != nil || third.SourceDigest != second.SourceDigest || third.StateDigest == second.StateDigest {
		t.Fatal("full-state proof failed to bind metadata absent from Source")
	}
}

func TestNativeSourceCaptureKeepsFakeMarkdownProjectionAndOutboundPrivacyIndependent(t *testing.T) {
	fixture := nativeSourceFixture609(t)
	fake := NewAdversarialFakeAdapter(AdversarialFakeCapabilities())
	markdown, err := NewLocalMarkdownAdapter(filepath.Join(t.TempDir(), "uncreated-markdown"))
	if err != nil {
		t.Fatal(err)
	}
	for _, adapter := range []struct {
		name    string
		adapter interface {
			Describe(context.Context, ConnectionRef) (Capabilities, error)
		}
		connection ConnectionRef
		container  string
	}{
		{name: "fake", adapter: fake, connection: ConnectionRef{Provider: "adversarial_fake", Account: "fixture-account", Profile: "fixture-profile"}, container: "fixture-container"},
		{name: "markdown", adapter: markdown, connection: ConnectionRef{Provider: LocalMarkdownProvider, Account: "local", Profile: "fixture-profile"}, container: markdown.Root()},
	} {
		t.Run(adapter.name, func(t *testing.T) {
			caps, err := adapter.adapter.Describe(context.Background(), adapter.connection)
			if err != nil {
				t.Fatal(err)
			}
			mapping := LocalMarkdownMapping()
			for kind, resource := range caps.Resources {
				kindMapping := mapping.Kinds[kind]
				kindMapping.RemoteKind = resource.RemoteKinds[0]
				mapping.Kinds[kind] = kindMapping
			}
			binding := Binding{ID: "native-capture-compatibility", Connection: adapter.connection, LocalProjectID: fixture.document.Target.ProjectID, RemoteContainer: adapter.container, Direction: DirectionBoth, Authority: AuthorityLocalPrimary, Mapping: mapping}
			for _, kind := range []ArtifactKind{ArtifactNote, ArtifactComment} {
				capture, err := InspectNativeSource(fixture.store, fixture.request(kind))
				if err != nil {
					t.Fatal(err)
				}
				operation := OperationCreate
				if kind == ArtifactComment {
					operation = OperationReply
				}
				preview, err := PreviewProjection(capture.Source, binding, caps, operation)
				if err != nil || preview.Blocked || preview.SourceID != capture.Source.ID || preview.SourceRevision != capture.Source.Revision || !sameTargetIdentity(preview.Target, capture.Source.Target) {
					t.Fatalf("captured %s projection was incompatible: %v", kind, err)
				}
				input := allowedPrivacyInput(capture.Source.Visibility)
				input.ProviderPosture = privacy.StatusLocal
				if adapter.name == "markdown" {
					input.ProviderRetention = RetentionLocalFilesystem
				}
				review, err := ReviewOutbound(preview, caps.EvidenceRevision, input)
				if err != nil || !review.Allowed {
					t.Fatalf("eligible captured %s projection refused by existing outbound review: %v", kind, err)
				}
				localOnly := input
				localOnly.SyncPosture = ""
				denied, err := ReviewOutbound(preview, caps.EvidenceRevision, localOnly)
				if err != nil || denied.Allowed {
					t.Fatal("capture incorrectly authorized local-only outbound projection")
				}
				incognito := input
				incognito.PrivacyMode = privacy.ModeIncognito
				denied, err = ReviewOutbound(preview, caps.EvidenceRevision, incognito)
				if err != nil || denied.Allowed {
					t.Fatal("capture bypassed existing Incognito outbound policy")
				}
				strict := input
				strict.PrivacyMode, strict.ProviderPosture = privacy.ModeStrict, privacy.StatusTrainingEligible
				denied, err = ReviewOutbound(preview, caps.EvidenceRevision, strict)
				if err != nil || denied.Allowed {
					t.Fatal("local capture bypassed Strict provider-posture review")
				}
				if kind == ArtifactNote {
					privateDefault := input
					privateDefault.PrivateSyncEnabled = false
					denied, err = ReviewOutbound(preview, caps.EvidenceRevision, privateDefault)
					if err != nil || denied.Allowed {
						t.Fatal("captured private Note bypassed explicit private-sync opt-in")
					}
				}
			}
		})
	}
	if fake.PushCount() != 0 || fake.PushMutationCount() != 0 {
		t.Fatal("capture/projection compatibility invoked fake delivery")
	}
	if _, err := os.Stat(markdown.Root()); !os.IsNotExist(err) {
		t.Fatal("capture/projection compatibility created the Markdown destination")
	}
}
