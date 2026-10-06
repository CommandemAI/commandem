package collabsync

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

type nativeSavedCommentDeliveryFixture615 struct {
	root    string
	native  *NativeStore
	ops     *OperationsStore
	binding CapabilityBinding
	request NativeSavedLocalMarkdownCommentDeliveryRequest
	source  Source
}

// Create the selected Comment through the native Add/Edit APIs and the saved
// destination through real reviewed setup. Validated Update adds portable
// metadata and unrelated native history; an unrelated reviewed operation stays
// queued so inventory equality also covers existing durable collaboration work.
func nativeSavedCommentDeliveryFixture(t *testing.T) nativeSavedCommentDeliveryFixture615 {
	t.Helper()
	root, ops, binding, savedRequest := savedCommentStoredFixture615(t)
	native := NewNativeStore(filepath.Join(root, "support", "native-comments.json"))
	view, err := native.ReadThread(savedRequest.Source.Target)
	if err != nil || !view.Exists || len(view.Comments) != 1 {
		t.Fatal("real native Comment fixture was not created", err)
	}
	created := view.Comments[0].CreatedAt
	native.now = func() time.Time { return created.Add(time.Second) }
	entry, err := native.EditComment(savedRequest.Source.Target, savedRequest.Source.ID, "Current native Comment with stored metadata.", AuthorRef{Kind: AuthorHuman, ID: "fixture-owner"})
	if err != nil {
		t.Fatal(err)
	}
	actor := AuthorRef{Kind: AuthorProviderUser, ID: "fixture-reviewer", Provider: "fixture-service", Account: "fixture-account"}
	if err := native.Update(func(state *NativeState) error {
		for i := range state.Threads {
			if state.Threads[i].ID == entry.ThreadID {
				state.Threads[i].Target.DisplayPath = "Stored project label"
				state.Threads[i].Resolved = true
				state.Threads[i].Watchers = []AuthorRef{{Kind: AuthorAgent, ID: "fixture-watcher"}}
			}
		}
		for i := range state.Comments {
			if state.Comments[i].ID == entry.ID {
				state.Comments[i].Mentions = []MentionRef{{ID: "stored-mention", Label: "Stored reviewer label", Author: actor}}
				state.Comments[i].Attachments = []AttachmentRef{{ID: "stored-attachment", Name: "fixture-evidence.txt", MediaType: "text/plain", SizeBytes: 84, Digest: "sha256:fixture-evidence"}}
				state.Comments[i].Reactions = []ReactionRef{{Key: "eyes", Actor: actor}}
			}
		}
		author := AuthorRef{Kind: AuthorHuman, ID: "fixture-owner"}
		revision := NoteRevision{ID: "unrelated-note-revision", DocumentID: "unrelated-note", Body: "Unrelated native Note must remain exact.", Author: author, CreatedAt: created, Provenance: Provenance{Origin: OriginLocal}}
		revision.BodyHash = digestString(revision.Body)
		state.Notes = append(state.Notes, NoteDocument{ID: revision.DocumentID, Target: savedRequest.Source.Target, Title: "Unrelated native Note", CurrentRevision: revision.ID, Visibility: VisibilityProject, CreatedBy: author, CreatedAt: created})
		state.NoteRevisions = append(state.NoteRevisions, revision)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := native.AddComment(TargetRef{Kind: TargetMission, ProjectID: binding.LocalProject, ObjectID: "m-12345678"}, CommentMutation{Body: "Unrelated native Comment must remain exact.", Author: AuthorRef{Kind: AuthorHuman, ID: "fixture-owner"}, Visibility: VisibilityProject}); err != nil {
		t.Fatal(err)
	}
	view, err = native.ReadThread(savedRequest.Source.Target)
	if err != nil {
		t.Fatal(err)
	}
	for _, current := range view.Comments {
		if current.ID == entry.ID {
			entry = current
		}
	}
	source, err := SourceFromComment(view.Thread, entry)
	if err != nil {
		t.Fatal(err)
	}
	unrelatedRequest := savedRequest
	unrelatedRequest.BindingID = "unrelated-saved-destination"
	unrelatedRequest.Source.ID, unrelatedRequest.Source.Revision = "unrelated-queued-comment", "unrelated-queued-revision"
	unrelatedRequest.Source.Body = "Unrelated queued content must remain exact."
	unrelatedBinding, found := capabilityBinding(savedCommentDeliveryState615(t, ops), CollaborationCapability, unrelatedRequest.BindingID)
	if !found {
		t.Fatal("real unrelated saved binding was not created")
	}
	unrelatedRequest.ContractDigest = unrelatedBinding.ContractDigest
	unrelatedPlan, err := InspectSavedLocalMarkdownComment(ops, unrelatedRequest)
	if err != nil {
		t.Fatal(err)
	}
	if _, created, err := ops.EnqueueReviewed(unrelatedPlan.Preview, unrelatedBinding.CapabilityRevision, unrelatedPlan.Review, unrelatedPlan.Review.Digest); err != nil || !created {
		t.Fatal("unrelated reviewed outbox fixture was not created", err)
	}
	return nativeSavedCommentDeliveryFixture615{
		root: root, native: native, ops: ops, binding: binding, source: source,
		request: NativeSavedLocalMarkdownCommentDeliveryRequest{
			SchemaVersion: NativeSavedLocalMarkdownCommentDeliverySchemaVersion,
			BindingID:     binding.ID, ContractDigest: binding.ContractDigest,
			NativeSource: NativeSourceCaptureRequest{SchemaVersion: NativeSourceCaptureSchemaVersion, ArtifactKind: ArtifactComment, ArtifactID: entry.ID, Target: savedRequest.Source.Target, ExpectedRevision: entry.Revision, PrivacyMode: privacy.ModeStandard},
			Acknowledged: true,
		},
	}
}

func nativeSavedCommentDeliveryRefusal615(t *testing.T, native *NativeStore, ops *OperationsStore, request NativeSavedLocalMarkdownCommentDeliveryRequest) error {
	t.Helper()
	capture, plan, err := InspectNativeSavedLocalMarkdownCommentDelivery(native, ops, request)
	if err == nil || !reflect.DeepEqual(capture, NativeSourceCapture{}) || !reflect.DeepEqual(plan, SavedLocalMarkdownCommentDeliveryPlan{}) {
		t.Fatal("refused native delivery preview returned success, partial capture or partial plan", err)
	}
	return err
}

func nativeSavedCommentDeliveryJSON615(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestNativeSavedLocalMarkdownCommentDeliveryRealStoresExactMetadataReadOnly(t *testing.T) {
	fixture := nativeSavedCommentDeliveryFixture(t)
	before := savedCommentTree615(t, fixture.root)
	for _, mode := range []privacy.Mode{"", privacy.ModeStandard, privacy.ModeStrict} {
		t.Run(string(mode), func(t *testing.T) {
			request := fixture.request
			request.NativeSource.PrivacyMode = mode
			request.NativeSource.Target.DisplayPath = "Caller label cannot replace stored metadata"
			capture, plan, err := InspectNativeSavedLocalMarkdownCommentDelivery(fixture.native, fixture.ops, request)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(capture.Source, fixture.source) || !reflect.DeepEqual(plan.Inspection.Request.Source, fixture.source) || !reflect.DeepEqual(plan.Inspection.Binding, fixture.binding) {
				t.Fatal("composition substituted stored Comment metadata or saved configuration")
			}
			directCapture, err := InspectNativeSource(fixture.native, request.NativeSource)
			if err != nil || !reflect.DeepEqual(capture, directCapture) || capture.SourceDigest != nativeSourceJSONDigest609(t, fixture.source) || capture.StateDigest != nativeSourceBytesDigest609(nativeSourceRead609(t, fixture.native)) {
				t.Fatal("separate capture proof does not identify the exact native read", err)
			}
			directPlan, err := InspectSavedLocalMarkdownCommentDelivery(fixture.ops, SavedLocalMarkdownCommentRequest{
				SchemaVersion: SavedLocalMarkdownCommentSchemaVersion, BindingID: request.BindingID, ContractDigest: request.ContractDigest,
				Source: fixture.source, PrivacyMode: mode, Acknowledged: request.Acknowledged, PrivateSyncEnabled: request.PrivateSyncEnabled,
			})
			if err != nil || !reflect.DeepEqual(plan, directPlan) || !plan.Inspection.Review.Allowed || plan.Inspection.ApplyAvailable {
				t.Fatal("composition changed the existing saved delivery review or approval", err)
			}
			savedCommentAssertTree615(t, fixture.root, before)
		})
	}
}

func TestNativeSavedLocalMarkdownCommentDeliveryCaptureAndPlanOwnSeparateSources(t *testing.T) {
	fixture := nativeSavedCommentDeliveryFixture(t)
	before := savedCommentTree615(t, fixture.root)
	capture, plan, err := InspectNativeSavedLocalMarkdownCommentDelivery(fixture.native, fixture.ops, fixture.request)
	if err != nil {
		t.Fatal(err)
	}
	planBefore := nativeSavedCommentDeliveryJSON615(t, plan)
	capture.Source.Body = "Returned capture only"
	capture.Source.Target.DisplayPath = "Returned capture label only"
	capture.Source.Mentions[0].Label = "Returned capture mention only"
	capture.Source.Mentions[0].Author.ID = "capture-only-author"
	capture.Source.Attachments[0].Name = "capture-only.txt"
	capture.Source.Reactions[0].Actor.Account = "capture-only-account"
	if !bytes.Equal(planBefore, nativeSavedCommentDeliveryJSON615(t, plan)) {
		t.Fatal("mutating returned capture changed the independently owned delivery plan")
	}
	fresh, freshPlan, err := InspectNativeSavedLocalMarkdownCommentDelivery(fixture.native, fixture.ops, fixture.request)
	if err != nil || !reflect.DeepEqual(fresh.Source, fixture.source) || !bytes.Equal(planBefore, nativeSavedCommentDeliveryJSON615(t, freshPlan)) {
		t.Fatal("returned capture mutation changed stored native content or a subsequent preview", err)
	}
	freshBefore := nativeSavedCommentDeliveryJSON615(t, fresh)
	freshPlan.Inspection.Request.Source.Mentions[0].Author.ID = "plan-only-author"
	freshPlan.Inspection.Request.Source.Attachments[0].Name = "plan-only.txt"
	freshPlan.Inspection.Request.Source.Reactions[0].Key = "plan-only-reaction"
	if !bytes.Equal(freshBefore, nativeSavedCommentDeliveryJSON615(t, fresh)) {
		t.Fatal("mutating returned plan changed the independently owned capture")
	}
	savedCommentAssertTree615(t, fixture.root, before)
}

func TestNativeSavedLocalMarkdownCommentDeliveryExactSelectorsRefuseWithoutPartialOutput(t *testing.T) {
	fixture := nativeSavedCommentDeliveryFixture(t)
	before := savedCommentTree615(t, fixture.root)
	for _, test := range []struct {
		name   string
		change func(*NativeSavedLocalMarkdownCommentDeliveryRequest)
	}{
		{"outer schema", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) { r.SchemaVersion++ }},
		{"native schema", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) { r.NativeSource.SchemaVersion++ }},
		{"wrong revision", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) {
			r.NativeSource.ExpectedRevision = "absent-native-revision"
		}},
		{"padded revision", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) { r.NativeSource.ExpectedRevision += " " }},
		{"missing artifact", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) {
			r.NativeSource.ArtifactID = "absent-native-comment"
		}},
		{"case substituted artifact", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) {
			r.NativeSource.ArtifactID = strings.ToUpper(r.NativeSource.ArtifactID)
		}},
		{"padded artifact", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) { r.NativeSource.ArtifactID += " " }},
		{"wrong kind", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) {
			r.NativeSource.ArtifactKind = "unsupported-kind"
		}},
		{"wrong target kind", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) { r.NativeSource.Target.Kind = TargetMission }},
		{"wrong target project", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) {
			r.NativeSource.Target.ProjectID = "other-project"
		}},
		{"wrong target object", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) {
			r.NativeSource.Target.ObjectID = "other-object"
		}},
		{"absent binding", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) { r.BindingID = "absent-binding" }},
		{"padded binding", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) { r.BindingID += " " }},
		{"empty binding", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) { r.BindingID = "" }},
		{"wrong contract", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) {
			r.ContractDigest = "sha256:" + strings.Repeat("0", 64)
		}},
		{"empty contract", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) { r.ContractDigest = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := fixture.request
			test.change(&request)
			err := nativeSavedCommentDeliveryRefusal615(t, fixture.native, fixture.ops, request)
			if strings.Contains(err.Error(), fixture.source.Body) || strings.Contains(err.Error(), fixture.native.Path()) || strings.Contains(err.Error(), fixture.binding.RemoteContainer) || strings.Contains(err.Error(), request.NativeSource.ArtifactID) {
				t.Fatal("refusal echoed content, paths or a selected artifact identity")
			}
			savedCommentAssertTree615(t, fixture.root, before)
		})
	}
	if _, _, err := InspectNativeSavedLocalMarkdownCommentDelivery(fixture.native, fixture.ops, fixture.request); err != nil {
		t.Fatal("healthy exact-selector opposite control refused", err)
	}
	savedCommentAssertTree615(t, fixture.root, before)
}

func TestNativeSavedLocalMarkdownCommentDeliveryIneligibleStoredShapesRefuse(t *testing.T) {
	for _, name := range []string{"Note", "reply", "tombstone", "provider origin", "legacy origin", "saved project mismatch", "push disabled"} {
		t.Run(name, func(t *testing.T) {
			fixture := nativeSavedCommentDeliveryFixture(t)
			request := fixture.request
			switch name {
			case "Note":
				request.NativeSource.ArtifactKind, request.NativeSource.ArtifactID, request.NativeSource.ExpectedRevision = ArtifactNote, "unrelated-note", "unrelated-note-revision"
			case "reply":
				entry, err := fixture.native.AddComment(request.NativeSource.Target, CommentMutation{Body: "Real native reply", ParentID: request.NativeSource.ArtifactID, Author: AuthorRef{Kind: AuthorHuman, ID: "fixture-owner"}, Visibility: VisibilityProject})
				if err != nil {
					t.Fatal(err)
				}
				request.NativeSource.ArtifactID, request.NativeSource.ExpectedRevision = entry.ID, entry.Revision
			case "tombstone":
				entry, err := fixture.native.DeleteComment(request.NativeSource.Target, request.NativeSource.ArtifactID, AuthorRef{Kind: AuthorHuman, ID: "fixture-owner"})
				if err != nil {
					t.Fatal(err)
				}
				request.NativeSource.ExpectedRevision = entry.Revision
			case "provider origin", "legacy origin":
				if err := fixture.native.Update(func(state *NativeState) error {
					for i := range state.Comments {
						if state.Comments[i].ID == request.NativeSource.ArtifactID {
							origin := OriginProvider
							if name == "legacy origin" {
								origin = OriginLegacy
							}
							state.Comments[i].Provenance = Provenance{Origin: origin, Provider: "fixture-service", Account: "fixture-account", RemoteID: "fixture-remote-comment"}
						}
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			case "saved project mismatch":
				savedRequest := SavedLocalMarkdownCommentRequest{BindingID: request.BindingID, ContractDigest: request.ContractDigest}
				binding := fixture.binding
				savedCommentRewriteContract615(t, &binding, &savedRequest, func(contract *Binding) { contract.LocalProjectID = "other-saved-project" })
				mutateSavedCommentDeliveryBinding615(t, fixture.ops, request.BindingID, func(stored *CapabilityBinding) { *stored = binding })
				request.ContractDigest = binding.ContractDigest
			case "push disabled":
				// A disabled binding is invalid durable state. Use a valid
				// pull-only contract to reach the saved preview eligibility gate.
				binding := fixture.binding
				savedRequest := SavedLocalMarkdownCommentRequest{BindingID: request.BindingID, ContractDigest: request.ContractDigest}
				savedCommentRewriteContract615(t, &binding, &savedRequest, func(contract *Binding) { contract.Direction = DirectionPull })
				binding.PushEnabled, binding.PullEnabled = false, true
				mutateSavedCommentDeliveryBinding615(t, fixture.ops, request.BindingID, func(stored *CapabilityBinding) { *stored = binding })
				request.ContractDigest = binding.ContractDigest
			}
			if name != "Note" {
				if _, err := InspectNativeSource(fixture.native, request.NativeSource); err != nil {
					t.Fatal("ineligible delivery control is not otherwise a valid stored native capture", err)
				}
			}
			before := savedCommentTree615(t, fixture.root)
			err := nativeSavedCommentDeliveryRefusal615(t, fixture.native, fixture.ops, request)
			if name == "push disabled" && err.Error() != "saved Local Markdown Comment preview requires credential-free push-only local-primary configuration" {
				t.Fatal("valid pull-only binding did not reach the saved delivery eligibility gate", err)
			}
			savedCommentAssertTree615(t, fixture.root, before)
		})
	}
}

func TestNativeSavedLocalMarkdownCommentDeliveryStrictInvalidStateNeverRecovers(t *testing.T) {
	for _, name := range []string{"native missing", "native corrupt", "native old schema", "native future schema", "native invalid current history", "native unknown field", "operations missing", "operations corrupt", "operations old schema", "operations future schema", "operations invalid current state", "operations temporary artifact"} {
		t.Run(name, func(t *testing.T) {
			fixture := nativeSavedCommentDeliveryFixture(t)
			switch name {
			case "native missing", "operations missing":
				path := fixture.native.Path()
				if name == "operations missing" {
					path = fixture.ops.Path()
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "native corrupt", "operations corrupt":
				path := fixture.native.Path()
				if name == "operations corrupt" {
					path = fixture.ops.Path()
				}
				if err := os.WriteFile(path, []byte("{synthetic-corruption-control"), 0600); err != nil {
					t.Fatal(err)
				}
			case "native old schema", "native future schema", "native invalid current history", "native unknown field":
				var state NativeState
				if err := json.Unmarshal(nativeSourceRead609(t, fixture.native), &state); err != nil {
					t.Fatal(err)
				}
				if name == "native old schema" {
					state.SchemaVersion = NativeStoreSchemaVersion - 1
				} else if name == "native future schema" {
					state.SchemaVersion = NativeStoreSchemaVersion + 1
				} else if name == "native invalid current history" {
					for i := range state.CommentRevisions {
						if state.CommentRevisions[i].ID == fixture.request.NativeSource.ExpectedRevision {
							state.CommentRevisions[i].Body = "Current revision disagrees with stored Comment"
						}
					}
				}
				raw := nativeSavedCommentDeliveryJSON615(t, state)
				if name == "native unknown field" {
					raw = append([]byte(`{"unrecognized_native_field":true,`), raw[1:]...)
				}
				if err := os.WriteFile(fixture.native.Path(), raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "operations old schema", "operations future schema", "operations invalid current state":
				state := savedCommentDeliveryState615(t, fixture.ops)
				if name == "operations old schema" {
					state.SchemaVersion = OperationsStoreSchemaVersion - 1
				} else if name == "operations future schema" {
					state.SchemaVersion = OperationsStoreSchemaVersion + 1
				} else {
					state.CapabilityBindings = append(state.CapabilityBindings, state.CapabilityBindings[0])
				}
				if err := os.WriteFile(fixture.ops.Path(), nativeSavedCommentDeliveryJSON615(t, state), 0600); err != nil {
					t.Fatal(err)
				}
			case "operations temporary artifact":
				if err := os.WriteFile(fixture.ops.Path()+".tmp", []byte("Retained unrelated temporary evidence"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before := savedCommentTree615(t, fixture.root)
			nativeSavedCommentDeliveryRefusal615(t, fixture.native, fixture.ops, fixture.request)
			savedCommentAssertTree615(t, fixture.root, before)
		})
	}
}

func TestNativeSavedLocalMarkdownCommentDeliveryPrivacyPrecedesSelectorsAndStores(t *testing.T) {
	incognitoError := "Incognito refuses native saved Local Markdown Comment delivery preview"
	for _, name := range []string{"nil stores", "invalid schema and selector", "invalid UTF-8", "corrupt existing stores", "absent stores"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			var native *NativeStore
			var ops *OperationsStore
			request := NativeSavedLocalMarkdownCommentDeliveryRequest{NativeSource: NativeSourceCaptureRequest{PrivacyMode: privacy.ModeIncognito}}
			switch name {
			case "invalid schema and selector":
				request.SchemaVersion, request.NativeSource.SchemaVersion = -1, -1
				request.BindingID, request.ContractDigest, request.NativeSource.ArtifactKind = "invalid selected binding", "invalid digest", "invalid kind"
			case "invalid UTF-8":
				request.BindingID, request.NativeSource.ArtifactID = string([]byte{0xff}), string([]byte{0xfe})
				request.NativeSource.Target.DisplayPath = string([]byte{0xff})
			case "corrupt existing stores", "absent stores":
				native = NewNativeStore(filepath.Join(root, "native.json"))
				ops = NewOperationsStore(filepath.Join(root, "operations.json"), nil)
				if name == "corrupt existing stores" {
					for _, path := range []string{native.Path(), ops.Path()} {
						if err := os.WriteFile(path, []byte("{synthetic-corruption-control"), 0600); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			before := savedCommentTree615(t, root)
			if err := nativeSavedCommentDeliveryRefusal615(t, native, ops, request); err.Error() != incognitoError {
				t.Fatalf("Incognito did not precede all validation and store access: %v", err)
			}
			savedCommentAssertTree615(t, root, before)
		})
	}
	for _, mode := range []privacy.Mode{"unsupported-control-a", "unsupported-control-b", privacy.Mode(string([]byte{0xff}))} {
		request := NativeSavedLocalMarkdownCommentDeliveryRequest{NativeSource: NativeSourceCaptureRequest{PrivacyMode: mode}}
		if err := nativeSavedCommentDeliveryRefusal615(t, nil, nil, request); err.Error() != "native saved Local Markdown Comment delivery preview privacy mode is unsupported" {
			t.Fatal("unknown privacy mode did not use one fixed non-echoing diagnostic", err)
		}
	}
}

func TestNativeSavedLocalMarkdownCommentDeliveryRequestHasOnePrivacyAuthority(t *testing.T) {
	allowed := map[string]bool{"SchemaVersion": true, "BindingID": true, "ContractDigest": true, "NativeSource": true, "Acknowledged": true, "PrivateSyncEnabled": true}
	typeOf := reflect.TypeOf(NativeSavedLocalMarkdownCommentDeliveryRequest{})
	if typeOf.NumField() != len(allowed) {
		t.Fatal("native delivery request gained an unreviewed Source, privacy or destination override")
	}
	for i := 0; i < typeOf.NumField(); i++ {
		if !allowed[typeOf.Field(i).Name] {
			t.Fatal("native delivery request accepts an unreviewed override", typeOf.Field(i).Name)
		}
	}
	for _, test := range []struct {
		name   string
		change func(*NativeSavedLocalMarkdownCommentDeliveryRequest)
		want   string
	}{
		{"schema", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) { r.SchemaVersion++ }, "native saved Local Markdown Comment delivery preview request schema is unsupported"},
		{"binding", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) { r.BindingID = "" }, "native saved Local Markdown Comment delivery preview requires exact binding identity and stored contract digest"},
		{"contract", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) { r.ContractDigest = "" }, "native saved Local Markdown Comment delivery preview requires exact binding identity and stored contract digest"},
		{"Note", func(r *NativeSavedLocalMarkdownCommentDeliveryRequest) { r.NativeSource.ArtifactKind = ArtifactNote }, "native saved Local Markdown Comment delivery preview requires a Comment selector"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := nativeSavedCommentDeliveryFixture(t)
			request := fixture.request
			test.change(&request)
			if err := nativeSavedCommentDeliveryRefusal615(t, nil, nil, request); err.Error() != test.want {
				t.Fatal("selector validation did not precede store access", err)
			}
		})
	}
}

func TestNativeSavedLocalMarkdownCommentDeliveryDeniedOutboundReviewIsNotApproval(t *testing.T) {
	for _, name := range []string{"private default", "unacknowledged scan", "credential scan"} {
		t.Run(name, func(t *testing.T) {
			fixture := nativeSavedCommentDeliveryFixture(t)
			request := fixture.request
			if name == "private default" {
				if err := fixture.native.Update(func(state *NativeState) error {
					for i := range state.Threads {
						if sameTargetIdentity(state.Threads[i].Target, request.NativeSource.Target) {
							state.Threads[i].Visibility = VisibilityPrivate
						}
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			} else {
				body := "Synthetic scan-shape control: 000-00-0000."
				if name == "credential scan" {
					body = "Synthetic credential control: ghp_" + strings.Repeat("x", 36)
				} else {
					request.Acknowledged = false
				}
				entry, err := fixture.native.EditComment(request.NativeSource.Target, request.NativeSource.ArtifactID, body, AuthorRef{Kind: AuthorHuman, ID: "fixture-owner"})
				if err != nil {
					t.Fatal(err)
				}
				request.NativeSource.ExpectedRevision = entry.Revision
			}
			before := savedCommentTree615(t, fixture.root)
			capture, plan, err := InspectNativeSavedLocalMarkdownCommentDelivery(fixture.native, fixture.ops, request)
			if err != nil || plan.Inspection.Review.Allowed || capture.Source.ID != request.NativeSource.ArtifactID {
				t.Fatal("denied outbound review was hidden, changed into approval or denied local capture", err)
			}
			directPlan, err := InspectSavedLocalMarkdownCommentDelivery(fixture.ops, SavedLocalMarkdownCommentRequest{SchemaVersion: SavedLocalMarkdownCommentSchemaVersion, BindingID: request.BindingID, ContractDigest: request.ContractDigest, Source: capture.Source, PrivacyMode: request.NativeSource.PrivacyMode, Acknowledged: request.Acknowledged, PrivateSyncEnabled: request.PrivateSyncEnabled})
			if err != nil || !reflect.DeepEqual(plan, directPlan) {
				t.Fatal("composition changed the existing denied-review behavior", err)
			}
			if _, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), fixture.ops, plan, plan.Digest); err == nil {
				t.Fatal("denied outbound review became an applicable delivery approval")
			}
			savedCommentAssertTree615(t, fixture.root, before)
			if name == "private default" {
				request.PrivateSyncEnabled = true
				if _, allowed, err := InspectNativeSavedLocalMarkdownCommentDelivery(fixture.native, fixture.ops, request); err != nil || !allowed.Inspection.Review.Allowed {
					t.Fatal("explicit private-sync opposite control remained denied", err)
				}
				savedCommentAssertTree615(t, fixture.root, before)
			}
		})
	}
}

func TestNativeSavedLocalMarkdownCommentDeliveryCaptureIsPointInTimeAndApplyUsesSnapshot(t *testing.T) {
	fixture := nativeSavedCommentDeliveryFixture(t)
	before := savedCommentTree615(t, fixture.root)
	capture, plan, err := InspectNativeSavedLocalMarkdownCommentDelivery(fixture.native, fixture.ops, fixture.request)
	if err != nil {
		t.Fatal(err)
	}
	savedCommentAssertTree615(t, fixture.root, before)
	captureBefore, planBefore := nativeSavedCommentDeliveryJSON615(t, capture), nativeSavedCommentDeliveryJSON615(t, plan)
	for _, approval := range []string{capture.SourceDigest, capture.StateDigest} {
		if _, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), fixture.ops, plan, approval); err == nil {
			t.Fatal("a separate native capture digest was accepted as saved delivery approval")
		}
		savedCommentAssertTree615(t, fixture.root, before)
	}
	next, err := fixture.native.EditComment(fixture.request.NativeSource.Target, fixture.request.NativeSource.ArtifactID, "Later native Comment must require a new preview.", AuthorRef{Kind: AuthorHuman, ID: "fixture-owner"})
	if err != nil {
		t.Fatal(err)
	}
	afterEdit := savedCommentTree615(t, fixture.root)
	nativeSavedCommentDeliveryRefusal615(t, fixture.native, fixture.ops, fixture.request)
	request := fixture.request
	request.NativeSource.ExpectedRevision = next.Revision
	current, currentPlan, err := InspectNativeSavedLocalMarkdownCommentDelivery(fixture.native, fixture.ops, request)
	if err != nil || current.Source.Revision != next.Revision || current.SourceDigest == capture.SourceDigest || current.StateDigest == capture.StateDigest || currentPlan.Digest == plan.Digest {
		t.Fatal("fresh preview did not discriminate a later native revision", err)
	}
	if !bytes.Equal(captureBefore, nativeSavedCommentDeliveryJSON615(t, capture)) || !bytes.Equal(planBefore, nativeSavedCommentDeliveryJSON615(t, plan)) {
		t.Fatal("later native edit changed returned capture or approved snapshot")
	}
	savedCommentAssertTree615(t, fixture.root, afterEdit)
	result, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), fixture.ops, plan, plan.Digest)
	if err != nil || result.State != DeliveryDone || !result.Created {
		t.Fatal("existing apply did not deliver the originally reviewed snapshot", err)
	}
	files, err := filepath.Glob(filepath.Join(fixture.binding.RemoteContainer, "comments", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatal("approved snapshot did not create exactly one managed Comment", files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil || !bytes.Contains(raw, []byte(capture.Source.Body)) || bytes.Contains(raw, []byte(current.Source.Body)) {
		t.Fatal("existing apply silently substituted later native content", err)
	}
	if entry := savedCommentTree615(t, fixture.root)[filepath.Join("support", "native-comments.json")]; !reflect.DeepEqual(entry, afterEdit[filepath.Join("support", "native-comments.json")]) {
		t.Fatal("applying the snapshot rewrote current native state")
	}
	if entry := savedCommentTree615(t, fixture.binding.RemoteContainer)["unrelated.md"]; !reflect.DeepEqual(entry, before[filepath.Join("destination", "unrelated.md")]) {
		t.Fatal("snapshot delivery changed unrelated destination content")
	}
}
