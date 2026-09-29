package collabsync

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func localMarkdownRuntimeFixture(t *testing.T) (*OperationsStore, *LocalMarkdownAdapter, Binding, Capabilities) {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "shared-markdown")
	adapter, err := NewLocalMarkdownAdapter(root)
	if err != nil {
		t.Fatal(err)
	}
	binding := Binding{
		ID:             "local-markdown-binding",
		Connection:     ConnectionRef{Provider: LocalMarkdownProvider, Account: "folder-account", Profile: "focused"},
		LocalProjectID: "project-commandem", RemoteContainer: root,
		Direction: DirectionBoth, Authority: AuthorityLocalPrimary,
		Mapping: LocalMarkdownMapping(),
	}
	caps := LocalMarkdownCapabilities()
	clock := &fakeClock{now: time.Date(2026, 9, 29, 8, 0, 0, 0, time.UTC)}
	store := NewOperationsStore(filepath.Join(dir, "operations.json"), clock)
	if err := store.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile}, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	return store, adapter, binding, caps
}

func TestLocalMarkdownAdapterRunsThroughReviewedOutboxAndTypedPull(t *testing.T) {
	store, adapter, binding, caps := localMarkdownRuntimeFixture(t)
	source := testCommentSource()
	source.Mentions = []MentionRef{{ID: "mention-1", Author: AuthorRef{Kind: AuthorHuman, ID: "owner"}}}
	source.Attachments = []AttachmentRef{{ID: "attachment-1", Name: "evidence.txt", Digest: "sha256:evidence"}}
	preview, err := store.Preview(source, binding.ID, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	privacyInput := allowedPrivacyInput(source.Visibility)
	privacyInput.ProviderRetention = RetentionLocalFilesystem
	review, err := ReviewOutbound(preview, caps.EvidenceRevision, privacyInput)
	if err != nil || !review.Allowed {
		t.Fatalf("review=%+v err=%v", review, err)
	}
	queued, created, err := store.EnqueueReviewed(preview, caps.EvidenceRevision, review, review.Digest)
	if err != nil || !created {
		t.Fatalf("enqueue created=%v err=%v", created, err)
	}
	delivered, found, err := store.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, RetryPolicy{})
	if err != nil || !found || delivered.ID != queued.ID {
		t.Fatalf("delivery=%+v found=%v err=%v", delivered, found, err)
	}
	durable, _, err := store.Load()
	if err != nil || len(durable.CapabilityOutbox) != 1 || durable.CapabilityOutbox[0].State != DeliveryDone || durable.CapabilityOutbox[0].Result == nil {
		t.Fatalf("durable delivery=%+v err=%v", durable.CapabilityOutbox, err)
	}
	result := durable.CapabilityOutbox[0].Result
	files, err := filepath.Glob(filepath.Join(adapter.Root(), "comments", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files=%v err=%v", files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	metadata, body, managed, err := parseLocalMarkdown(raw)
	if err != nil || !managed || body != source.Body || metadata.SourceID != source.ID || metadata.BindingID != binding.ID || len(metadata.Mentions) != 1 || len(metadata.Attachments) != 1 {
		t.Fatalf("round trip metadata=%+v body=%q managed=%v err=%v", metadata, body, managed, err)
	}

	added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 10, adapter)
	if err != nil || len(added) != 1 || added[0].Change.Source.Body != source.Body || added[0].Change.Source.Provenance.RemoteID != result.RemoteID {
		t.Fatalf("first pull=%+v err=%v", added, err)
	}
	state, _, err := store.Load()
	if err != nil || len(state.CapabilityReceipts) != 1 || state.CapabilityReceipts[0].Audit == nil {
		t.Fatalf("receipt state=%+v err=%v", state.CapabilityReceipts, err)
	}
	serialized, _ := json.Marshal(state.CapabilityReceipts[0])
	if strings.Contains(string(serialized), source.Body) || strings.Contains(string(serialized), "evidence.txt") {
		t.Fatalf("content entered receipt: %s", serialized)
	}
	indexInfo, err := os.Stat(filepath.Join(adapter.Root(), localMarkdownIndexName))
	if err != nil || indexInfo.Mode().Perm() != 0o600 {
		t.Fatalf("index mode=%v err=%v", indexInfo.Mode(), err)
	}
	indexRaw, err := os.ReadFile(filepath.Join(adapter.Root(), localMarkdownIndexName))
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{source.Body, "evidence.txt", "mention-1", "attachment-1"} {
		if strings.Contains(string(indexRaw), forbidden) {
			t.Fatalf("content metadata entered Local Markdown sidecar: %s", indexRaw)
		}
	}
}

func TestLocalMarkdownCursorRecognizesRenameEditDeletionAndReplay(t *testing.T) {
	store, adapter, binding, caps := localMarkdownRuntimeFixture(t)
	source := testCommentSource()
	preview, err := store.Preview(source, binding.ID, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	input := allowedPrivacyInput(source.Visibility)
	input.ProviderRetention = RetentionLocalFilesystem
	review, _ := ReviewOutbound(preview, caps.EvidenceRevision, input)
	if _, _, err := store.EnqueueReviewed(preview, caps.EvidenceRevision, review, review.Digest); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, RetryPolicy{}); err != nil {
		t.Fatal(err)
	}
	first, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 1, adapter)
	if err != nil || len(first) != 1 {
		t.Fatalf("first pull=%+v err=%v", first, err)
	}
	files, _ := filepath.Glob(filepath.Join(adapter.Root(), "comments", "*.md"))
	renamed := filepath.Join(adapter.Root(), "comments", "renamed-by-human.md")
	if err := os.Rename(files[0], renamed); err != nil {
		t.Fatal(err)
	}
	if replay, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 1, adapter); err != nil || len(replay) != 0 {
		t.Fatalf("rename created an event: %+v err=%v", replay, err)
	}
	raw, _ := os.ReadFile(renamed)
	metadata, _, _, _ := parseLocalMarkdown(raw)
	edited, _ := renderLocalMarkdown(metadata, "Edited outside Commandem")
	if err := os.WriteFile(renamed, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 1, adapter)
	if err != nil || len(changed) != 1 || changed[0].Change.Source.Body != "Edited outside Commandem" || changed[0].Change.EventID == first[0].Change.EventID {
		t.Fatalf("edited pull=%+v err=%v", changed, err)
	}
	if err := os.Remove(renamed); err != nil {
		t.Fatal(err)
	}
	deleted, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 1, adapter)
	if err != nil || len(deleted) != 1 || !deleted[0].Change.Source.Tombstone || deleted[0].Change.Source.Body != "" {
		t.Fatalf("deletion pull=%+v err=%v", deleted, err)
	}
	if replay, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 1, adapter); err != nil || len(replay) != 0 {
		t.Fatalf("tombstone replay=%+v err=%v", replay, err)
	}
	state, _, _ := store.Load()
	found := false
	for _, tombstone := range state.CapabilityTombstones {
		if tombstone.BindingID == binding.ID && tombstone.State == TombstoneObserved {
			found = true
		}
	}
	if !found {
		t.Fatalf("observed tombstone missing: %+v", state.CapabilityTombstones)
	}
}

func TestLocalMarkdownFailsClosedOnCrossAccountAndSymlinkArtifacts(t *testing.T) {
	_, adapter, binding, _ := localMarkdownRuntimeFixture(t)
	if err := adapter.ensureRoot(); err != nil {
		t.Fatal(err)
	}
	metadata := localMarkdownFrontmatter{
		SchemaVersion: localMarkdownSchemaVersion, BindingID: binding.ID,
		Provider: LocalMarkdownProvider, Account: "other-account",
		RemoteID: localMarkdownRemoteID(binding.ID, ArtifactComment, "hostile"),
		Kind:     ArtifactComment, SourceID: "hostile", SourceRevision: "r1",
		Target:     TargetRef{Kind: TargetProject, ProjectID: binding.LocalProjectID, ObjectID: binding.LocalProjectID},
		Visibility: VisibilityProject,
	}
	raw, _ := renderLocalMarkdown(metadata, "must not cross accounts")
	path := filepath.Join(adapter.Root(), "comments", "hostile.md")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	capabilityBinding := CapabilityBinding{ID: binding.ID, Capability: CollaborationCapability, Provider: binding.Connection.Provider, Account: binding.Connection.Account, Profile: binding.Connection.Profile, RemoteContainer: binding.RemoteContainer, PullEnabled: true, Credential: CredentialReference{Profile: binding.Connection.Profile}}
	if _, err := adapter.PullCapability(context.Background(), CapabilityPullRequest{Binding: capabilityBinding, Limit: 10}); err == nil || strings.Contains(err.Error(), "must not cross accounts") {
		t.Fatalf("cross-account artifact error=%v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(target, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.PullCapability(context.Background(), CapabilityPullRequest{Binding: capabilityBinding, Limit: 10}); err == nil || !strings.Contains(err.Error(), "symbolic links") {
		t.Fatalf("symlink artifact error=%v", err)
	}
}

func TestLocalMarkdownCapabilitiesAreTruthfulAndComplete(t *testing.T) {
	caps := LocalMarkdownCapabilities()
	if err := ValidateCapabilities(caps); err != nil {
		t.Fatal(err)
	}
	if caps.Provider != LocalMarkdownProvider || caps.Resources[ArtifactNote].Operations[OperationReply].Support != "" || caps.Resources[ArtifactComment].Features[FeaturePrivateResources].Support != SupportSupported {
		t.Fatalf("capabilities=%+v", caps)
	}
	for kind, resource := range caps.Resources {
		if resource.Features[FeatureWatchers].Support != SupportSupported {
			t.Fatalf("%s watcher capability=%+v", kind, resource.Features[FeatureWatchers])
		}
		webhooks := resource.Features[FeatureWebhooks]
		if webhooks.Support != SupportUnsupported || strings.Contains(webhooks.Reason, "poll") {
			t.Fatalf("%s webhook capability=%+v", kind, webhooks)
		}
	}
	if err := ValidateBinding(Binding{ID: "local", Connection: ConnectionRef{Provider: LocalMarkdownProvider, Account: "folder", Profile: "focused"}, LocalProjectID: "project", RemoteContainer: "/tmp/folder", Direction: DirectionBoth, Authority: AuthorityLocalPrimary, Mapping: LocalMarkdownMapping()}); err != nil {
		t.Fatal(err)
	}
}
