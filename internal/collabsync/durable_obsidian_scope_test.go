package collabsync

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestDurableObsidianRetryRetainsVaultScope(t *testing.T) {
	vault := obsidianFixture(t)
	clock := &fakeClock{now: time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)}
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), clock)
	request := localMarkdownWriteRequest("")
	request.ObsidianVault = vault
	request.Source.Body = "Original **Markdown** λ."
	initial, err := PrepareLocalMarkdownWrite(request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyLocalMarkdownWrite(context.Background(), store, initial, initial.Review.Digest); err != nil {
		t.Fatal(err)
	}
	request.Source.Revision, request.Source.Body, request.Operation = "next-vault-revision", "Reviewed replacement δ.", OperationEdit
	edit, err := PrepareLocalMarkdownWrite(request)
	if err != nil {
		t.Fatal(err)
	}
	// Model interruption at the existing enqueue/delivery seam without adding
	// a test-only transport error or changing the reviewed destination.
	state, _, err := store.Load()
	if err != nil || len(state.CapabilityBindings) != 1 {
		t.Fatal("expected the exact saved vault binding", err)
	}
	op, _, err := store.EnqueueReviewed(edit.Preview, state.CapabilityBindings[0].CapabilityRevision, edit.Review, edit.Review.Digest)
	if err != nil {
		t.Fatal(err)
	}
	reopened := NewOperationsStore(store.Path(), clock)
	retry, err := PrepareDeliveryRetry(reopened, retryRequest(op.ID))
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(vault, ".obsidian")
	removed := filepath.Join(vault, "config-held")
	if err := os.Rename(config, removed); err != nil {
		t.Fatal(err)
	}
	beforeStore, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	beforeFiles := savedCommentTree615(t, vault)
	if _, err := ApplyDeliveryRetry(context.Background(), reopened, retry, retry.Digest); err == nil {
		t.Fatal("relaunch retry discarded the reviewed Obsidian scope and delivered without its vault configuration")
	}
	afterStore, err := os.ReadFile(store.Path())
	if err != nil || !bytes.Equal(beforeStore, afterStore) {
		t.Fatal("missing-vault refusal changed durable operation bytes", err)
	}
	savedCommentAssertTree615(t, vault, beforeFiles)
	if err := os.Rename(removed, config); err != nil {
		t.Fatal(err)
	}
	result, err := ApplyDeliveryRetry(context.Background(), reopened, retry, retry.Digest)
	if err != nil || result.Delivery.State != DeliveryDone || result.Delivery.OperationID != op.ID {
		t.Fatal("restoring the exact vault did not recover the same reviewed operation", err)
	}
}

func durableVaultSetupFixture(t *testing.T) (string, *OperationsStore, *fakeClock, LocalMarkdownBindingSetupPlan, CapabilityBinding, SavedLocalMarkdownCommentRequest) {
	t.Helper()
	vault := obsidianFixture(t)
	clock := &fakeClock{now: time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)}
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), clock)
	request := BindingSetupRequestFixture(t)
	request.Directory, request.ObsidianVault = "", vault
	plan, err := PrepareLocalMarkdownBindingSetup(request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyLocalMarkdownBindingSetup(store, plan, plan.Digest); err != nil {
		t.Fatal(err)
	}
	state, _, err := InspectOperationsState(store)
	if err != nil || len(state.CapabilityBindings) != 1 {
		t.Fatal("configuration did not persist one binding", err)
	}
	binding := state.CapabilityBindings[0]
	_, comment := savedCommentFixture615(t)
	comment.BindingID, comment.ContractDigest = binding.ID, binding.ContractDigest
	comment.Source.Target = TargetRef{Kind: TargetProject, ProjectID: binding.LocalProject, ObjectID: binding.LocalProject}
	comment.Source.Body = "Exact **Markdown** λ.\r\n[[reference]] remains portable."
	comment.Source.Attachments = []AttachmentRef{{ID: "vault-reference", Name: "fixture.txt", Digest: "sha256:fixture-reference", SizeBytes: 17}}
	return vault, store, clock, plan, binding, comment
}

func TestConfiguredObsidianSetupIsDurableConfigurationOnly(t *testing.T) {
	vault := obsidianFixture(t)
	request := BindingSetupRequestFixture(t)
	request.Directory, request.ObsidianVault = "", vault
	before := savedCommentTree615(t, vault)
	plan, err := PrepareLocalMarkdownBindingSetup(request)
	if err != nil {
		t.Fatal(err)
	}
	if plan.FileMode != "obsidian_vault" || plan.Request.Directory != "" || plan.Request.ObsidianVault != filepath.Dir(plan.Binding.RemoteContainer) || plan.Binding.Connection.Provider != ObsidianVaultFilesProvider || plan.CapabilityEvidence != ObsidianVaultFilesEvidenceRevision || !reflect.DeepEqual(plan.Binding.Mapping, ObsidianVaultFilesMapping()) {
		t.Fatal("review does not bind explicit durable vault configuration")
	}
	savedCommentAssertTree615(t, vault, before)
	store := BindingSetupStoreFixture(t)
	first, err := ApplyLocalMarkdownBindingSetup(store, plan, plan.Digest)
	if err != nil || !first.Created {
		t.Fatal("exact configuration was not created", err)
	}
	state, _, err := InspectOperationsState(store)
	if err != nil || len(state.CapabilityBindings) != 1 || len(state.Checkpoints) != 1 || len(state.CapabilityOutbox) != 0 || len(state.CapabilityInbox) != 0 || len(state.CapabilityReviews) != 0 || len(state.CapabilityReceipts) != 0 {
		t.Fatal("configuration introduced content or delivery state", err)
	}
	savedCommentAssertTree615(t, vault, before)
	reopened := NewOperationsStore(store.Path(), store.clock)
	bytesBefore := BindingSetupReadStoreBytes(t, store)
	replay, err := ApplyLocalMarkdownBindingSetup(reopened, plan, plan.Digest)
	if err != nil || replay.Created || !bytes.Equal(bytesBefore, BindingSetupReadStoreBytes(t, store)) {
		t.Fatal("configuration replay changed durable bytes", err)
	}
	adapter, err := NewConfiguredMarkdownAdapter(state.CapabilityBindings[0])
	if err != nil || adapter.Root() != plan.Binding.RemoteContainer || adapter.vaultRoot != plan.Request.ObsidianVault {
		t.Fatal("reopened constructor lost the exact reviewed vault", err)
	}
	savedCommentAssertTree615(t, vault, before)
}

func TestConfiguredObsidianSetupRefusesSelectionAndEvidenceChanges(t *testing.T) {
	for _, name := range []string{"no selection", "both selections", "plain directory", "missing config", "symlink vault", "symlink config", "symlink namespace", "missing acknowledgement", "wrong digest", "provider substitution", "mode substitution", "evidence substitution", "vault substitution", "state inside vault"} {
		t.Run(name, func(t *testing.T) {
			vault := obsidianFixture(t)
			request := BindingSetupRequestFixture(t)
			request.Directory, request.ObsidianVault = "", vault
			plan, err := PrepareLocalMarkdownBindingSetup(request)
			if err != nil {
				t.Fatal(err)
			}
			store := BindingSetupStoreFixture(t)
			approve := plan.Digest
			prepareAgain := false
			switch name {
			case "no selection":
				request.ObsidianVault, prepareAgain = "", true
			case "both selections":
				request.Directory, prepareAgain = t.TempDir(), true
			case "plain directory":
				request.ObsidianVault, prepareAgain = t.TempDir(), true
			case "missing config", "symlink config":
				held := filepath.Join(vault, "held-config")
				if err := os.Rename(filepath.Join(vault, ".obsidian"), held); err != nil {
					t.Fatal(err)
				}
				if name == "symlink config" {
					if err := os.Symlink(held, filepath.Join(vault, ".obsidian")); err != nil {
						t.Fatal(err)
					}
				}
			case "symlink vault":
				alias := filepath.Join(t.TempDir(), "vault-alias")
				if err := os.Symlink(vault, alias); err != nil {
					t.Fatal(err)
				}
				request.ObsidianVault, prepareAgain = alias, true
			case "symlink namespace":
				if err := os.Symlink(t.TempDir(), filepath.Join(vault, ObsidianManagedFolder)); err != nil {
					t.Fatal(err)
				}
			case "missing acknowledgement":
				request.Acknowledged = false
				plan, err = PrepareLocalMarkdownBindingSetup(request)
				if err != nil || plan.Allowed {
					t.Fatal("missing acknowledgement was not a blocked review", err)
				}
				approve = plan.Digest
			case "wrong digest":
				approve = "sha256:" + string(bytes.Repeat([]byte{'0'}, 64))
			case "provider substitution":
				plan.Binding.Connection.Provider = LocalMarkdownProvider
			case "mode substitution":
				plan.FileMode = "directory"
			case "evidence substitution":
				plan.CapabilityEvidence = LocalMarkdownEvidenceRevision
			case "vault substitution":
				plan.Request.ObsidianVault = obsidianFixture(t)
			case "state inside vault":
				store = NewOperationsStore(filepath.Join(vault, ".obsidian", "operations.json"), store.clock)
			}
			before := savedCommentTree615(t, vault)
			if prepareAgain {
				if _, err := PrepareLocalMarkdownBindingSetup(request); err == nil {
					t.Fatal("unsupported explicit vault selection passed preview")
				}
			} else if _, err := ApplyLocalMarkdownBindingSetup(store, plan, approve); err == nil {
				t.Fatal("changed or unsupported vault evidence passed setup apply")
			}
			if _, err := os.Stat(store.Path()); !os.IsNotExist(err) {
				t.Fatal("refused setup created state", err)
			}
			savedCommentAssertTree615(t, vault, before)
		})
	}
}

func TestConfiguredObsidianSavedDeliveryRechecksScopeBeforeEnqueue(t *testing.T) {
	vault, store, _, _, binding, request := durableVaultSetupFixture(t)
	reopened := NewOperationsStore(store.Path(), store.clock)
	plan, err := InspectSavedLocalMarkdownCommentDelivery(reopened, request)
	if err != nil || plan.Inspection.Preview.Connection.Provider != ObsidianVaultFilesProvider {
		t.Fatal("saved vault preview lost its provider", err)
	}
	config, held := filepath.Join(vault, ".obsidian"), filepath.Join(vault, "config-held")
	if err := os.Rename(config, held); err != nil {
		t.Fatal(err)
	}
	bytesBefore := BindingSetupReadStoreBytes(t, store)
	filesBefore := savedCommentTree615(t, vault)
	if _, err := InspectSavedLocalMarkdownCommentDelivery(reopened, request); err == nil {
		t.Fatal("saved preview accepted missing vault evidence")
	}
	if _, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), reopened, plan, plan.Digest); err == nil {
		t.Fatal("saved delivery accepted missing vault evidence")
	}
	if !bytes.Equal(bytesBefore, BindingSetupReadStoreBytes(t, store)) {
		t.Fatal("missing-vault refusal queued content or changed saved configuration")
	}
	savedCommentAssertTree615(t, vault, filesBefore)
	if err := os.Rename(held, config); err != nil {
		t.Fatal(err)
	}
	result, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), reopened, plan, plan.Digest)
	if err != nil || result.State != DeliveryDone || !result.Created {
		t.Fatal("restored exact scope did not deliver the reviewed snapshot", err)
	}
	files, err := filepath.Glob(filepath.Join(binding.RemoteContainer, "comments", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatal("expected one stable managed Comment", err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	metadata, body, managed, err := parseLocalMarkdown(raw)
	if err != nil || !managed || body != request.Source.Body || metadata.SourceID != request.Source.ID || metadata.Provider != ObsidianVaultFilesProvider || !reflect.DeepEqual(metadata.Attachments, request.Source.Attachments) {
		t.Fatal("vault delivery lost portable body or stable metadata", err)
	}
	if err := os.Rename(config, held); err != nil {
		t.Fatal(err)
	}
	// A confirmed replay returns retained history; it does not authorize a new
	// mutation and must not reopen an unavailable vault.
	filesBefore = savedCommentTree615(t, vault)
	bytesBefore = BindingSetupReadStoreBytes(t, store)
	replay, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), reopened, plan, plan.Digest)
	if err != nil || replay.Created || replay.OperationID != result.OperationID || !bytes.Equal(bytesBefore, BindingSetupReadStoreBytes(t, store)) {
		t.Fatal("completed replay reopened or rewrote the vault", err)
	}
	savedCommentAssertTree615(t, vault, filesBefore)
}

func TestConfiguredObsidianSavedRetryPreservesOperationAcrossMissingVault(t *testing.T) {
	vault, store, clock, _, binding, request := durableVaultSetupFixture(t)
	plan, err := InspectSavedLocalMarkdownCommentDelivery(store, request)
	if err != nil {
		t.Fatal(err)
	}
	op := queueSavedCommentDelivery615(t, store, plan)
	adapter, err := NewConfiguredMarkdownAdapter(binding)
	if err != nil {
		t.Fatal(err)
	}
	offline := &savedCommentDeliveryAdapter615{delegate: adapter, failOnce: true}
	if _, found, err := store.RunCapabilityPush(context.Background(), CollaborationCapability, op.ID, offline, RetryPolicy{}); err == nil || !found || len(offline.requests) != 1 {
		t.Fatal("offline control did not receive and retain the exact operation", err)
	}
	clock.Advance(time.Second)
	reopened := NewOperationsStore(store.Path(), clock)
	retry, err := PrepareDeliveryRetry(reopened, retryRequest(op.ID))
	if err != nil {
		t.Fatal(err)
	}
	config, held := filepath.Join(vault, ".obsidian"), filepath.Join(vault, "config-held")
	if err := os.Rename(config, held); err != nil {
		t.Fatal(err)
	}
	before := BindingSetupReadStoreBytes(t, store)
	filesBefore := savedCommentTree615(t, vault)
	if _, err := ApplyDeliveryRetry(context.Background(), reopened, retry, retry.Digest); err == nil {
		t.Fatal("saved retry discarded the explicit vault precondition")
	}
	if !bytes.Equal(before, BindingSetupReadStoreBytes(t, store)) {
		t.Fatal("refused retry changed attempts, lease or payload")
	}
	savedCommentAssertTree615(t, vault, filesBefore)
	if err := os.Rename(held, config); err != nil {
		t.Fatal(err)
	}
	result, err := ApplyDeliveryRetry(context.Background(), reopened, retry, retry.Digest)
	if err != nil || result.Delivery.OperationID != op.ID || result.Delivery.State != DeliveryDone {
		t.Fatal("restored saved vault retry failed", err)
	}
	state := savedCommentDeliveryState615(t, store)
	delivered := savedCommentDeliveryOperation615(t, state, op.ID)
	if delivered.IdempotencyKey != op.IdempotencyKey || delivered.Attempts != 2 || len(state.CapabilityOutbox) != 1 || len(state.CapabilityReceipts) != 1 || !savedCommentDeliveryJSONEqual615(t, delivered.Payload, op.Payload) {
		t.Fatal("vault recovery replaced or duplicated durable delivery evidence")
	}
}
