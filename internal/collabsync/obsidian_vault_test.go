package collabsync

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func obsidianFixture(t *testing.T) string {
	t.Helper()
	vault := filepath.Join(t.TempDir(), "vault")
	if err := os.MkdirAll(filepath.Join(vault, ".obsidian"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vault, "personal.md"), []byte("Unrelated [[note]]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vault, ".obsidian", "workspace.json"), []byte(`{"untouched":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return vault
}

func TestObsidianInspectionAndPreviewAreReadOnly(t *testing.T) {
	vault := obsidianFixture(t)
	before, _ := os.ReadDir(vault)
	inspection, err := InspectObsidianVault(vault)
	if err != nil || inspection.Transport != LocalMarkdownProvider || filepath.Base(inspection.ManagedDirectory) != ObsidianManagedFolder {
		t.Fatalf("inspection=%+v err=%v", inspection, err)
	}
	request := localMarkdownWriteRequest("")
	request.ObsidianVault = vault
	plan, err := PrepareLocalMarkdownWrite(request)
	if err != nil || !plan.Review.Allowed || plan.Request.Directory != inspection.ManagedDirectory || plan.Request.ObsidianVault == "" {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
	after, _ := os.ReadDir(vault)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("inspection/preview created a namespace")
	}
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), nil)
	if _, err := ApplyLocalMarkdownWrite(context.Background(), store, plan, "wrong"); err == nil {
		t.Fatal("wrong approval accepted")
	}
	if _, err := os.Stat(inspection.ManagedDirectory); !os.IsNotExist(err) {
		t.Fatal("rejected approval created vault files")
	}
	if _, err := os.Stat(store.path); !os.IsNotExist(err) {
		t.Fatal("rejected approval created operations state")
	}
	if !strings.Contains(strings.Join(inspection.Limitations, " "), "outside Commandem") {
		t.Fatal("cloud-replication limitation missing")
	}
}

func TestObsidianReviewedRoundTripPreservesUnrelatedFilesAndRenameIdentity(t *testing.T) {
	vault := obsidianFixture(t)
	request := localMarkdownWriteRequest("")
	request.ObsidianVault = vault
	request.Source.Body = "Portable **Markdown**, [[existing note]], and Unicode λ."
	plan, err := PrepareLocalMarkdownWrite(request)
	if err != nil {
		t.Fatal(err)
	}
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), nil)
	result, err := ApplyLocalMarkdownWrite(context.Background(), store, plan, plan.Review.Digest)
	if err != nil || result.State != DeliveryDone {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	replay, err := ApplyLocalMarkdownWrite(context.Background(), store, plan, plan.Review.Digest)
	if err != nil || replay.Created || replay.OperationID != result.OperationID {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	state, _, err := store.Load()
	if err != nil || len(state.CapabilityBindings) != 1 {
		t.Fatal("reviewed vault write did not persist one exact binding", err)
	}
	adapter, err := NewConfiguredMarkdownAdapter(state.CapabilityBindings[0])
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.RunCollaborationPullPage(context.Background(), plan.Preview.BindingID, 10, adapter)
	if err != nil || len(first) != 1 || first[0].Change.Source.Body != request.Source.Body {
		t.Fatalf("pull=%+v err=%v", first, err)
	}
	files, _ := filepath.Glob(filepath.Join(adapter.Root(), "comments", "*.md"))
	if len(files) != 1 {
		t.Fatalf("files=%v", files)
	}
	renamed := filepath.Join(adapter.Root(), "comments", "human-renamed.md")
	if err := os.Rename(files[0], renamed); err != nil {
		t.Fatal(err)
	}
	if changed, err := store.RunCollaborationPullPage(context.Background(), plan.Preview.BindingID, 10, adapter); err != nil || len(changed) != 0 {
		t.Fatalf("rename=%+v err=%v", changed, err)
	}
	raw, _ := os.ReadFile(renamed)
	metadata, _, managed, err := parseLocalMarkdown(raw)
	if err != nil || !managed {
		t.Fatal("managed frontmatter lost")
	}
	edited, _ := renderLocalMarkdown(metadata, "Edited in a file editor")
	if err := os.WriteFile(renamed, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := store.RunCollaborationPullPage(context.Background(), plan.Preview.BindingID, 10, adapter)
	if err != nil || len(changed) != 1 || changed[0].Change.Source.Body != "Edited in a file editor" || changed[0].Change.RemoteID != first[0].Change.RemoteID {
		t.Fatalf("edit=%+v err=%v", changed, err)
	}
	for name, want := range map[string]string{"personal.md": "Unrelated [[note]]", ".obsidian/workspace.json": `{"untouched":true}`} {
		raw, err := os.ReadFile(filepath.Join(vault, name))
		if err != nil || string(raw) != want {
			t.Fatalf("unrelated file %s changed", name)
		}
	}
}

func TestObsidianRefusesMissingSettingsRetargetAndSymlinkNamespace(t *testing.T) {
	if _, err := InspectObsidianVault(t.TempDir()); err == nil {
		t.Fatal("ordinary folder claimed as an existing vault")
	}
	vault := obsidianFixture(t)
	request := localMarkdownWriteRequest(filepath.Join(t.TempDir(), "elsewhere"))
	request.ObsidianVault = vault
	if _, err := PrepareLocalMarkdownWrite(request); err == nil {
		t.Fatal("retargeted directory accepted")
	}
	request.Directory = ""
	plan, err := PrepareLocalMarkdownWrite(request)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(vault, ".obsidian"), filepath.Join(vault, "settings-removed")); err != nil {
		t.Fatal(err)
	}
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), nil)
	if _, err := ApplyLocalMarkdownWrite(context.Background(), store, plan, plan.Review.Digest); err == nil {
		t.Fatal("vanished vault evidence accepted")
	}
	if _, err := os.Stat(store.path); !os.IsNotExist(err) {
		t.Fatal("stale vault apply created operations state")
	}
	vault = obsidianFixture(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(vault, ObsidianManagedFolder)); err != nil {
		t.Fatal(err)
	}
	if _, err := NewObsidianVaultAdapter(vault); err == nil {
		t.Fatal("symlink namespace accepted")
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 0 {
		t.Fatal("outside directory was mutated")
	}
}

func obsidianUnrelatedBytes(t *testing.T, vault string) map[string][]byte {
	t.Helper()
	result := map[string][]byte{}
	for _, name := range []string{"personal.md", ".obsidian/workspace.json"} {
		raw, err := os.ReadFile(filepath.Join(vault, name))
		if err != nil {
			t.Fatal(err)
		}
		result[name] = raw
	}
	return result
}

func assertObsidianUnrelatedBytes(t *testing.T, vault string, before map[string][]byte) {
	t.Helper()
	for name, raw := range before {
		assertMarkdownIntegrityBytes(t, filepath.Join(vault, name), raw)
	}
}

func obsidianRuntimeStore(t *testing.T, adapter *LocalMarkdownAdapter) (*OperationsStore, Binding, Capabilities) {
	t.Helper()
	binding := Binding{
		ID: "obsidian-runtime-binding", Connection: ConnectionRef{Provider: LocalMarkdownProvider, Account: "fixture-local", Profile: "fixture-profile"},
		LocalProjectID: "project-commandem", RemoteContainer: adapter.Root(),
		Direction: DirectionBoth, Authority: AuthorityLocalPrimary, Mapping: LocalMarkdownMapping(),
	}
	caps := LocalMarkdownCapabilities()
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), nil)
	if err := store.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile}, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	return store, binding, caps
}

func enqueueObsidianFixtureSource(t *testing.T, store *OperationsStore, binding Binding, caps Capabilities, source Source, operation Operation) OutboxOperation {
	t.Helper()
	input := allowedPrivacyInput(source.Visibility)
	input.ProviderRetention = RetentionLocalFilesystem
	queued, created, err := enqueueConformanceSource(store, source, binding.ID, caps, operation, input)
	if err != nil || !created {
		t.Fatalf("fixture enqueue created=%v err=%v", created, err)
	}
	return queued
}

func deliverObsidianFixtureOperation(t *testing.T, store *OperationsStore, adapter *LocalMarkdownAdapter, operation OutboxOperation) {
	t.Helper()
	delivered, found, err := store.RunCapabilityPush(context.Background(), CollaborationCapability, operation.ID, adapter, RetryPolicy{})
	if err != nil || !found || delivered.ID != operation.ID {
		t.Fatalf("fixture delivery=%+v found=%v err=%v", delivered, found, err)
	}
	state, _, err := store.Load()
	durable := conformanceOperationFor(state, operation.ID)
	if err != nil || durable == nil || durable.State != DeliveryDone || durable.Result == nil || durable.IdempotencyKey != operation.IdempotencyKey {
		t.Fatalf("fixture durable delivery=%+v err=%v", durable, err)
	}
}

func pullObsidianFixtureSource(t *testing.T, store *OperationsStore, adapter *LocalMarkdownAdapter, binding Binding, want Source) InboxEvent {
	t.Helper()
	added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 1, adapter)
	if err != nil || len(added) != 1 {
		t.Fatalf("real vault pull=%+v err=%v", added, err)
	}
	got := added[0].Change.Source
	wantRemote := localMarkdownRemoteID(binding.ID, want.Kind, want.ID)
	if got.ID != want.ID || got.Kind != want.Kind || got.Body != want.Body || got.ParentID != want.ParentID || !reflect.DeepEqual(got.Attachments, want.Attachments) || got.Provenance != (Provenance{Origin: OriginProvider, Provider: binding.Connection.Provider, Account: binding.Connection.Account, RemoteID: wantRemote}) || added[0].Change.RemoteID != wantRemote {
		t.Fatalf("real vault source=%+v, want identity/body/parent/references from %+v", got, want)
	}
	return added[0]
}

// These controls use real files and two independently constructed adapters
// and stores. They prove sequential writers and durable pagination/restart,
// not compare-and-swap protection for simultaneous edits of the same file.
func TestObsidianTwoWritersRealPullPreservesRepliesReferencesAndRestart(t *testing.T) {
	vault := obsidianFixture(t)
	unrelated := obsidianUnrelatedBytes(t, vault)
	firstAdapter, err := NewObsidianVaultAdapter(vault)
	if err != nil {
		t.Fatal(err)
	}
	firstStore, binding, caps := obsidianRuntimeStore(t, firstAdapter)
	parent := testCommentSource()
	parent.ID, parent.Revision, parent.Body = "comment-vault-parent", "parent-r1", "Parent **Markdown** λ."
	parent.Attachments = []AttachmentRef{{ID: "attachment-parent", Name: "parent-evidence.txt", Digest: "sha256:parent-reference", SizeBytes: 23}}
	deliverObsidianFixtureOperation(t, firstStore, firstAdapter, enqueueObsidianFixtureSource(t, firstStore, binding, caps, parent, OperationCreate))

	secondAdapter, err := NewObsidianVaultAdapter(vault)
	if err != nil || secondAdapter == firstAdapter || secondAdapter.Root() != firstAdapter.Root() {
		t.Fatalf("independent vault adapter=%+v err=%v", secondAdapter, err)
	}
	secondStore, secondBinding, _ := obsidianRuntimeStore(t, secondAdapter)
	if !reflect.DeepEqual(secondBinding, binding) {
		t.Fatal("second writer changed the reviewed binding")
	}
	pullObsidianFixtureSource(t, secondStore, secondAdapter, binding, parent)
	reply := parent
	reply.ID, reply.Revision, reply.ParentID, reply.Body = "comment-vault-reply", "reply-r1", parent.ID, "Reply preserves [[reference]] and Unicode δ."
	reply.Attachments = []AttachmentRef{{ID: "attachment-reply", Name: "reply-evidence.txt", Digest: "sha256:reply-reference", MediaType: "text/plain", SizeBytes: 17}}
	queued := enqueueObsidianFixtureSource(t, secondStore, binding, caps, reply, OperationReply)
	files, err := filepath.Glob(filepath.Join(firstAdapter.Root(), "comments", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("offline enqueue wrote a reply file: files=%v err=%v", files, err)
	}
	secondStore = NewOperationsStore(secondStore.Path(), nil)
	secondAdapter, err = NewObsidianVaultAdapter(vault)
	if err != nil {
		t.Fatal(err)
	}
	deliverObsidianFixtureOperation(t, secondStore, secondAdapter, queued)
	pullObsidianFixtureSource(t, secondStore, secondAdapter, binding, reply)

	parentEvent := pullObsidianFixtureSource(t, firstStore, firstAdapter, binding, parent)
	firstStore = NewOperationsStore(firstStore.Path(), nil)
	firstAdapter, err = NewObsidianVaultAdapter(vault)
	if err != nil {
		t.Fatal(err)
	}
	replyEvent := pullObsidianFixtureSource(t, firstStore, firstAdapter, binding, reply)
	if parentEvent.ID == replyEvent.ID || replyEvent.Change.Source.ParentID != parentEvent.Change.Source.ID {
		t.Fatal("paged restart lost distinct parent/reply identities")
	}
	firstStore = NewOperationsStore(firstStore.Path(), nil)
	if replay, err := firstStore.RunCollaborationPullPage(context.Background(), binding.ID, 1, firstAdapter); err != nil || len(replay) != 0 {
		t.Fatalf("reopened real pull replay=%+v err=%v", replay, err)
	}
	state, _, err := firstStore.Load()
	if err != nil || len(state.CapabilityInbox) != 2 || len(state.CapabilityReceipts) != 1 {
		t.Fatalf("restart duplicated inbox or first-writer receipt: %+v err=%v", state, err)
	}
	if _, err := os.Stat(filepath.Join(firstAdapter.Root(), "attachments")); !os.IsNotExist(err) {
		t.Fatalf("attachment-reference fixture unexpectedly created binary storage: %v", err)
	}
	assertObsidianUnrelatedBytes(t, vault, unrelated)
}

func TestObsidianExistingAdapterRefusesMissingVaultAndRecoversWithoutQueueDrift(t *testing.T) {
	vault := obsidianFixture(t)
	unrelated := obsidianUnrelatedBytes(t, vault)
	adapter, err := NewObsidianVaultAdapter(vault)
	if err != nil {
		t.Fatal(err)
	}
	store, binding, caps := obsidianRuntimeStore(t, adapter)
	parent := testCommentSource()
	parent.ID = "comment-vault-recovery-parent"
	deliverObsidianFixtureOperation(t, store, adapter, enqueueObsidianFixtureSource(t, store, binding, caps, parent, OperationCreate))
	pullObsidianFixtureSource(t, store, adapter, binding, parent)
	reply := parent
	reply.ID, reply.Revision, reply.ParentID, reply.Body = "comment-vault-recovery-reply", "reply-r1", parent.ID, "Reviewed reply remains queued during missing vault evidence."
	queued := enqueueObsidianFixtureSource(t, store, binding, caps, reply, OperationReply)
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	durable := conformanceOperationFor(state, queued.ID)
	capabilityBinding, found := capabilityBinding(state, CollaborationCapability, binding.ID)
	if !found || durable == nil || durable.State != DeliveryQueued {
		t.Fatal("fixture queued request is missing")
	}
	paths := []string{store.Path(), filepath.Join(adapter.Root(), localMarkdownIndexName), filepath.Join(adapter.Root(), "comments", localMarkdownRemoteID(binding.ID, parent.Kind, parent.ID)+".md")}
	before := map[string][]byte{}
	for _, path := range paths {
		before[path], err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	settings := filepath.Join(vault, ".obsidian")
	pausedSettings := filepath.Join(vault, "fixture-settings-paused")
	if err := os.Rename(settings, pausedSettings); err != nil {
		t.Fatal(err)
	}
	if added, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 1, adapter); err == nil || len(added) != 0 {
		t.Fatalf("existing adapter accepted a vanished vault: added=%+v err=%v", added, err)
	}
	// Deliver the exact already-reviewed request directly at the adapter
	// boundary. Its refusal must leave the runtime's queued operation intact;
	// the shared runtime delivers that same operation after scope restoration.
	request := CapabilityPushRequest{Binding: capabilityBinding, Payload: durable.Payload, PreviewDigest: durable.PreviewDigest, ReviewDigest: durable.ReviewDigest, IdempotencyKey: durable.IdempotencyKey}
	if _, err := adapter.PushCapability(context.Background(), request); err == nil {
		t.Fatal("existing adapter wrote after its vault evidence vanished")
	}
	if _, err := NewObsidianVaultAdapter(vault); err == nil {
		t.Fatal("reopened adapter accepted missing settings")
	}
	for path, raw := range before {
		assertMarkdownIntegrityBytes(t, path, raw)
	}
	if err := os.Rename(pausedSettings, settings); err != nil {
		t.Fatal(err)
	}
	store = NewOperationsStore(store.Path(), nil)
	adapter, err = NewObsidianVaultAdapter(vault)
	if err != nil {
		t.Fatal(err)
	}
	deliverObsidianFixtureOperation(t, store, adapter, queued)
	pullObsidianFixtureSource(t, store, adapter, binding, reply)
	if replay, err := store.RunCollaborationPullPage(context.Background(), binding.ID, 1, adapter); err != nil || len(replay) != 0 {
		t.Fatalf("recovered pull replay=%+v err=%v", replay, err)
	}
	state, _, err = store.Load()
	if err != nil || len(state.CapabilityOutbox) != 2 || len(state.CapabilityInbox) != 2 || len(state.CapabilityReceipts) != 2 {
		t.Fatalf("scope recovery duplicated durable identities: %+v err=%v", state, err)
	}
	assertObsidianUnrelatedBytes(t, vault, unrelated)
}
