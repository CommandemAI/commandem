package collabsync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func authorityFixture(t *testing.T, authority AuthorityMode, direction Direction) (*AuthorityEngine, *fakeClock, Binding, Capabilities) {
	t.Helper()
	dir := t.TempDir()
	clock := &fakeClock{now: time.Date(2026, 9, 27, 13, 0, 0, 0, time.UTC)}
	operations := NewOperationsStore(filepath.Join(dir, "operations.json"), clock)
	native := NewNativeStore(filepath.Join(dir, "native.json"))
	binding := testBinding(ArtifactComment)
	binding.Authority = authority
	binding.Direction = direction
	caps := testCapabilities()
	if err := operations.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile, Reference: "AUTHORITY_TEST_KEY"}, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	return NewAuthorityEngine(native, operations), clock, binding, caps
}

func localCommentChange() CanonicalChange {
	source := testCommentSource()
	thread := CommentThread{ID: "thread-authority", Target: source.Target, Visibility: source.Visibility}
	entry := CommentEntry{ID: source.ID, ThreadID: thread.ID, Revision: source.Revision, Body: source.Body, Author: AuthorRef{Kind: AuthorHuman, ID: "owner"}, CreatedAt: time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC), Provenance: source.Provenance}
	return CanonicalChange{Thread: &thread, Comment: &entry}
}

func approvedChange(t *testing.T, engine *AuthorityEngine, binding Binding, change CanonicalChange, caps Capabilities, operation Operation) (PrivacyReviewInput, string) {
	t.Helper()
	source, err := change.Source()
	if err != nil {
		t.Fatal(err)
	}
	preview, err := engine.Operations.Preview(source, binding.ID, caps, operation)
	if err != nil {
		t.Fatal(err)
	}
	input := allowedPrivacyInput(source.Visibility)
	review, err := ReviewOutbound(preview, caps.EvidenceRevision, input)
	if err != nil {
		t.Fatal(err)
	}
	return input, review.Digest
}

func noteChange(id, revision, parent, body string, provenance Provenance) CanonicalChange {
	created := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	document := NoteDocument{ID: id, Target: TargetRef{Kind: TargetMission, ProjectID: "project-commandem", ObjectID: "m-db5d3c91"}, Title: "Authority", CurrentRevision: revision, Visibility: VisibilityProject, CreatedBy: AuthorRef{Kind: AuthorHuman, ID: "owner"}, CreatedAt: created}
	revisionRecord := NoteRevision{ID: revision, DocumentID: id, ParentRevision: parent, Body: body, BodyHash: digestString(body), Author: AuthorRef{Kind: AuthorHuman, ID: "owner"}, CreatedAt: created.Add(time.Minute), Provenance: provenance}
	return CanonicalChange{NoteDocument: &document, NoteRevision: &revisionRecord}
}

func TestLocalPrimaryPersistsBeforeMirrorAndCrashReplayIsIdempotent(t *testing.T) {
	engine, clock, binding, caps := authorityFixture(t, AuthorityLocalPrimary, DirectionPush)
	change := localCommentChange()
	privacyInput, approval := approvedChange(t, engine, binding, change, caps, OperationCreate)
	clock.mu.Lock()
	clock.now = time.Time{}
	clock.mu.Unlock()
	result, err := engine.ApplyLocal(binding.ID, change, caps, OperationCreate, privacyInput, approval)
	if err == nil || !result.Persisted || result.Outbox != nil {
		t.Fatalf("persist-before-enqueue result=%+v err=%v", result, err)
	}
	native, _, _ := engine.Native.Load()
	if len(native.Comments) != 1 {
		t.Fatalf("local content was not durable after mirror failure: %+v", native)
	}
	clock.mu.Lock()
	clock.now = time.Date(2026, 9, 27, 13, 1, 0, 0, time.UTC)
	clock.mu.Unlock()
	result, err = engine.ApplyLocal(binding.ID, change, caps, OperationCreate, privacyInput, approval)
	if err != nil || !result.Persisted || result.Outbox == nil {
		t.Fatalf("crash replay result=%+v err=%v", result, err)
	}
	native, _, _ = engine.Native.Load()
	operations, _, _ := engine.Operations.Load()
	if len(native.Comments) != 1 || len(operations.CapabilityOutbox) != 1 {
		t.Fatalf("replay duplicated state: native=%+v operations=%+v", native, operations)
	}
}

func TestExternalPrimaryOfflineEditStaysDraft(t *testing.T) {
	engine, _, binding, caps := authorityFixture(t, AuthorityExternalPrimary, DirectionBoth)
	change := localCommentChange()
	privacyInput, approval := approvedChange(t, engine, binding, change, caps, OperationCreate)
	result, err := engine.ApplyLocal(binding.ID, change, caps, OperationCreate, privacyInput, approval)
	if err != nil || result.Persisted || result.Draft == nil || result.Outbox != nil {
		t.Fatalf("external draft result=%+v err=%v", result, err)
	}
	native, _, _ := engine.Native.Load()
	operations, _, _ := engine.Operations.Load()
	if len(native.Comments) != 0 || len(operations.CapabilityOutbox) != 0 || len(operations.Drafts) != 1 {
		t.Fatalf("external draft escaped: native=%+v operations=%+v", native, operations)
	}
}

func TestIncognitoLocalChangeCreatesNoNativeDraftReviewOrOutboxState(t *testing.T) {
	for _, authority := range []AuthorityMode{AuthorityLocalPrimary, AuthorityExternalPrimary} {
		t.Run(string(authority), func(t *testing.T) {
			engine, _, binding, caps := authorityFixture(t, authority, DirectionBoth)
			before, err := os.ReadFile(engine.Operations.Path())
			if err != nil {
				t.Fatal(err)
			}
			input := allowedPrivacyInput(VisibilityProject)
			input.PrivacyMode = "incognito"
			result, err := engine.ApplyLocal(binding.ID, localCommentChange(), caps, OperationCreate, input, "")
			if err == nil || result.Persisted || result.Draft != nil || result.Outbox != nil || result.Review == nil {
				t.Fatalf("Incognito result=%+v err=%v", result, err)
			}
			if _, statErr := os.Stat(engine.Native.Path()); !os.IsNotExist(statErr) {
				t.Fatalf("Incognito created native state: %v", statErr)
			}
			after, readErr := os.ReadFile(engine.Operations.Path())
			if readErr != nil || string(after) != string(before) {
				t.Fatalf("Incognito mutated operations state: read=%v", readErr)
			}
		})
	}
}

func TestBidirectionalCommentsMergeByStableEventIdentity(t *testing.T) {
	engine, _, binding, _ := authorityFixture(t, AuthorityBidirectional, DirectionBoth)
	change := localCommentChange()
	change.Comment.Provenance = Provenance{Origin: OriginProvider, Provider: binding.Connection.Provider, Account: binding.Connection.Account, RemoteID: "remote-comment"}
	source, _ := change.Source()
	remote := RemoteChange{EventID: "stable-operation-1", RemoteID: "remote-comment", RemoteRevision: change.Comment.Revision, Source: source}
	events, err := engine.Operations.ApplyPullPage(binding.ID, PullPage{Changes: []RemoteChange{remote}, NextCursor: "c1", Complete: true})
	if err != nil || len(events) != 1 {
		t.Fatalf("pull event=%+v err=%v", events, err)
	}
	first, err := engine.ApplyInbound(events[0].ID, change)
	if err != nil || !first.Applied || first.Merged == nil {
		t.Fatalf("first merge=%+v err=%v", first, err)
	}
	second, err := engine.ApplyInbound(events[0].ID, change)
	if err != nil || !second.Applied || second.Merged.ID != first.Merged.ID {
		t.Fatalf("replay merge=%+v err=%v", second, err)
	}
	native, _, _ := engine.Native.Load()
	operations, _, _ := engine.Operations.Load()
	if len(native.Comments) != 1 || len(operations.Merges) != 1 || operations.CapabilityInbox[0].State != InboxApplied {
		t.Fatalf("merge state native=%+v operations=%+v", native, operations)
	}
}

func TestBidirectionalConcurrentNoteDescendantsCreateVisibleConflict(t *testing.T) {
	engine, _, binding, caps := authorityFixture(t, AuthorityBidirectional, DirectionBoth)
	// The binding fixture maps comments; add the Note mapping/capability used by this test.
	binding.Mapping.Kinds[ArtifactNote] = binding.Mapping.Kinds[ArtifactComment]
	binding.Mapping.Kinds[ArtifactNote] = KindMapping{RemoteKind: "page", Fields: map[Field]string{FieldTitle: "title", FieldBody: "body", FieldVisibility: "visibility"}}
	caps.Resources[ArtifactNote] = ResourceCapability{RemoteKinds: []string{"page"}, Operations: map[Operation]Capability{OperationCreate: {Support: SupportSupported}, OperationEdit: {Support: SupportSupported}}, Fields: map[string]FieldCapability{"title": {Capability: Capability{Support: SupportSupported}}, "body": {Capability: Capability{Support: SupportSupported}}, "visibility": {Capability: Capability{Support: SupportSupported}}}}
	if err := engine.Operations.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile, Reference: "AUTHORITY_TEST_KEY"}, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	base := noteChange("note-1", "r1", "", "base", Provenance{Origin: OriginLocal})
	baseInput, baseApproval := approvedChange(t, engine, binding, base, caps, OperationCreate)
	if _, err := engine.ApplyLocal(binding.ID, base, caps, OperationCreate, baseInput, baseApproval); err != nil {
		t.Fatal(err)
	}
	local := noteChange("note-1", "r2-local", "r1", "local", Provenance{Origin: OriginLocal})
	localInput, localApproval := approvedChange(t, engine, binding, local, caps, OperationEdit)
	if _, err := engine.ApplyLocal(binding.ID, local, caps, OperationEdit, localInput, localApproval); err != nil {
		t.Fatal(err)
	}
	remote := noteChange("note-1", "r2-remote", "r1", "remote", Provenance{Origin: OriginProvider, Provider: binding.Connection.Provider, Account: binding.Connection.Account, RemoteID: "remote-note"})
	source, _ := remote.Source()
	events, err := engine.Operations.ApplyPullPage(binding.ID, PullPage{Changes: []RemoteChange{{EventID: "remote-note-op", RemoteID: "remote-note", RemoteRevision: "r2-remote", Source: source}}, NextCursor: "n1", Complete: true})
	if err != nil {
		t.Fatal(err)
	}
	result, err := engine.ApplyInbound(events[0].ID, remote)
	if err != nil || result.Applied || result.Conflict == nil || result.Conflict.LocalRevision != "r2-local" || result.Conflict.RemoteRevision != "r2-remote" || result.Conflict.BaseRevision != "r1" {
		t.Fatalf("conflict result=%+v err=%v", result, err)
	}
	native, _, _ := engine.Native.Load()
	_, current, _ := currentNote(native, "note-1")
	operations, _, _ := engine.Operations.Load()
	if current.ID != "r2-local" || len(operations.Conflicts) != 1 || operations.CapabilityInbox[0].State != InboxPending {
		t.Fatalf("conflict silently overwrote state: current=%+v operations=%+v", current, operations)
	}
}

func TestAuthorityDirectionCombinationsFailClosed(t *testing.T) {
	engine, _, binding, caps := authorityFixture(t, AuthorityLocalPrimary, DirectionPull)
	if _, err := engine.ApplyLocal(binding.ID, localCommentChange(), caps, OperationCreate, allowedPrivacyInput(VisibilityProject), ""); err == nil || !strings.Contains(err.Error(), "pull-only") {
		t.Fatalf("pull-only local error=%v", err)
	}
	invalid := binding
	invalid.Authority = AuthorityExternalPrimary
	invalid.Direction = DirectionPush
	if err := engine.Operations.SaveBinding(invalid, CredentialReference{Profile: invalid.Connection.Profile}, caps.EvidenceRevision); err == nil || !strings.Contains(err.Error(), "external-primary") {
		t.Fatalf("invalid authority/direction error=%v", err)
	}
}

func TestEmptyAuthorityDefaultsToLocalPrimary(t *testing.T) {
	dir := t.TempDir()
	clock := &fakeClock{now: time.Date(2026, 9, 27, 13, 0, 0, 0, time.UTC)}
	store := NewOperationsStore(filepath.Join(dir, "ops.json"), clock)
	binding := testBinding(ArtifactComment)
	binding.Authority = ""
	if err := store.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile}, testCapabilities().EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	state, _, _ := store.Load()
	runtime, ok := runtimeBinding(state, binding.ID)
	if !ok || runtime.Binding.Authority != AuthorityLocalPrimary {
		t.Fatalf("default authority=%q", runtime.Binding.Authority)
	}
}
