package collabsync

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
)

// These controls use the same runtime suite and the actual catalog capability
// descriptors. The fake is network-free; the reference performs real file
// pushes. The suite's hostile pull observations remain synthetic in both.
func TestReferenceSeamCatalogAdaptersPassSameConformance(t *testing.T) {
	for _, provider := range []string{LocalMarkdownProvider, "adversarial_fake"} {
		t.Run(provider, func(t *testing.T) {
			fixture := localMarkdownConformanceFixture(t)
			if provider == "adversarial_fake" {
				fixture.Name = "collaboration-catalog-adversarial-fake"
				fixture.Capabilities = AdversarialFakeCapabilities()
				fixture.Binding.Connection.Provider = fixture.Capabilities.Provider
				fixture.Binding.Mapping.Version = fixture.Capabilities.EvidenceRevision
				for kind, mapping := range fixture.Binding.Mapping.Kinds {
					mapping.RemoteKind = fixture.Capabilities.Resources[kind].RemoteKinds[0]
					fixture.Binding.Mapping.Kinds[kind] = mapping
				}
				fixture.Adapter = NewAdversarialFakeAdapter(fixture.Capabilities)
			}
			report := RunConformance(context.Background(), fixture)
			assertReferenceSeamHealthyReport(t, report)
			if report.Provider != provider {
				t.Fatalf("report provider=%q, want catalog provider %q", report.Provider, provider)
			}
		})
	}
}

func assertReferenceSeamHealthyReport(t *testing.T, report ConformanceReport) {
	t.Helper()
	required := []string{
		"capability_discovery_matches_behavioral_fixture",
		"cross_profile_credentials_write_nothing",
		"durable_binding_preserves_account_and_profile",
		"private_resource_auth_matches_capability",
		"reviewed_push_records_exact_content_free_receipt",
		"duplicate_delivery_reuses_operation_without_provider_replay",
		"accepted_write_crash_replay_is_exactly_once_logical_mutation",
		"throttled_partial_outage_retries_only_failed_operation",
		"outbound_deletion_retains_acknowledged_tombstone",
		"pagination_duplicate_replay_and_conflict_are_cursor_atomic",
		"hostile_payload_and_cross_account_provenance_write_nothing",
		"comment_apply_replay_preserves_exact_provenance_identity",
		"concurrent_note_edits_create_durable_non_lww_conflict",
	}
	if !report.Passed() || len(report.Checks) != len(required) {
		t.Fatalf("healthy reference seam report=%+v", report)
	}
	for _, name := range required {
		if !conformancePassed(report, name) {
			t.Fatalf("healthy report missing passing check %q: %+v", name, report.Checks)
		}
	}
	if len(report.Open) != 1 || report.Open[0].Name != "live_provider_round_trip" || report.Open[0].Reason == "" {
		t.Fatalf("uncertified live boundary lost: %+v", report.Open)
	}
}

func TestReferenceSeamExactReplayCountsDurableLedger(t *testing.T) {
	fixture := localMarkdownConformanceFixture(t)
	driver := fixture.Adapter.(*LocalMarkdownConformanceDriver)
	if err := fixture.Store.SaveBinding(fixture.Binding, fixture.Credential, fixture.Capabilities.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	source, err := fixture.Comment.Source()
	if err != nil {
		t.Fatal(err)
	}
	queued, _, err := enqueueConformanceSource(fixture.Store, source, fixture.Binding.ID, fixture.Capabilities, OperationCreate,
		conformancePrivacyInput(source.Visibility, conformancePrivateCapability(fixture.Capabilities, source.Kind)))
	if err != nil {
		t.Fatal(err)
	}
	state, _, err := fixture.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	operation := conformanceOperationFor(state, queued.ID)
	binding, found := capabilityBinding(state, CollaborationCapability, fixture.Binding.ID)
	if operation == nil || !found {
		t.Fatal("reviewed runtime envelope was not persisted")
	}
	request := CapabilityPushRequest{Binding: binding, Payload: operation.Payload, PreviewDigest: operation.PreviewDigest,
		ReviewDigest: operation.ReviewDigest, IdempotencyKey: operation.IdempotencyKey}
	first, err := driver.PushCapability(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := driver.PushCapability(context.Background(), request)
	if err != nil || first != second {
		t.Fatalf("exact replay changed provider result: first=%+v second=%+v err=%v", first, second, err)
	}
	index, err := loadLocalMarkdownIndex(filepath.Join(driver.adapter.Root(), localMarkdownIndexName))
	if err != nil {
		t.Fatal(err)
	}
	if driver.PushCount() != 2 || driver.PushMutationCount() != 1 || len(index.Pushes) != 1 {
		t.Fatalf("replay observation: requests=%d logical ledger mutations=%d ledger records=%d", driver.PushCount(), driver.PushMutationCount(), len(index.Pushes))
	}
	if index.Pushes[request.IdempotencyKey].Result != first {
		t.Fatal("the counted durable ledger record does not carry the accepted provider identity")
	}
}

type referenceSeamKeyRewrite struct {
	*LocalMarkdownAdapter
	requests []referenceSeamKeyObservation
}

type referenceSeamKeyObservation struct {
	sourceID string
	outerKey string
	innerKey string
}

// This control keeps reviewed bytes, discovery and provider results intact.
// Only the key delivered to the real adapter changes. The former driver
// inferred mutations from outerKey and consequently could not see the extra
// durable accepted push after a crash. Ledger observation must convict it.
func (a *referenceSeamKeyRewrite) PushCapability(ctx context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	var preview Preview
	if err := json.Unmarshal(request.Payload, &preview); err != nil {
		return CapabilityPushResult{}, err
	}
	observation := referenceSeamKeyObservation{sourceID: preview.SourceID, outerKey: request.IdempotencyKey}
	request.IdempotencyKey = fmt.Sprintf("%s-inner-%d", request.IdempotencyKey, len(a.requests)+1)
	observation.innerKey = request.IdempotencyKey
	a.requests = append(a.requests, observation)
	return a.LocalMarkdownAdapter.PushCapability(ctx, request)
}

func TestReferenceSeamConformanceDetectsInnerReplayKeyRewrite(t *testing.T) {
	fixture := localMarkdownConformanceFixture(t)
	driver := fixture.Adapter.(*LocalMarkdownConformanceDriver)
	fault := &referenceSeamKeyRewrite{LocalMarkdownAdapter: driver.adapter}
	driver.pushDelegate = fault
	report := RunConformance(context.Background(), fixture)
	const crashCheck = "accepted_write_crash_replay_is_exactly_once_logical_mutation"
	if report.Passed() || len(report.Checks) != 13 {
		t.Fatalf("key-rewriting control did not produce the complete failing report: %+v", report)
	}
	for _, check := range report.Checks {
		if check.Passed != (check.Name != crashCheck) {
			t.Fatalf("key rewrite must fail only %q, observed %+v", crashCheck, check)
		}
	}
	crashID := fixture.Comment.Comment.ID + "-crash-replay"
	var crashRequests []referenceSeamKeyObservation
	for _, request := range fault.requests {
		if request.sourceID == crashID {
			crashRequests = append(crashRequests, request)
		}
	}
	if len(crashRequests) != 2 || crashRequests[0].outerKey != crashRequests[1].outerKey || crashRequests[0].innerKey == crashRequests[1].innerKey {
		t.Fatal("the crash-replay fault was not delivered twice to the real adapter with one outer key and two inner keys")
	}
	index, err := loadLocalMarkdownIndex(filepath.Join(driver.adapter.Root(), localMarkdownIndexName))
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range crashRequests {
		if _, exists := index.Pushes[request.innerKey]; !exists {
			t.Fatal("rewritten crash-replay key was not durably accepted by the real adapter")
		}
	}
	if len(index.Pushes) != 5 || driver.PushMutationCount() != len(index.Pushes) || driver.PushCount() != 5 {
		t.Fatalf("negative control observation: requests=%d logical ledger mutations=%d durable records=%d", driver.PushCount(), driver.PushMutationCount(), len(index.Pushes))
	}
	t.Logf("key-rewrite treatment observed: %d crash requests, %d durable ledger records; only %s failed", len(crashRequests), len(index.Pushes), crashCheck)
}

// Pull from the real artifacts produced by the same reusable suite using a
// restarted file adapter and a fresh shared inbox. No QueuePull page supplies
// these observations; the suite's synthetic hostile-page coverage stays
// separate. Typed import then consumes the exact durable source.
func TestReferenceSeamRealFilePullImportsAndReplaysThroughAuthority(t *testing.T) {
	fixture := localMarkdownConformanceFixture(t)
	assertReferenceSeamHealthyReport(t, RunConformance(context.Background(), fixture))
	adapter, err := NewLocalMarkdownAdapter(fixture.Binding.RemoteContainer)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store := NewOperationsStore(filepath.Join(dir, "pull-operations.json"), fixture.Clock)
	native := NewNativeStore(filepath.Join(dir, "pull-native.json"))
	if err := store.SaveBinding(fixture.Binding, fixture.Credential, fixture.Capabilities.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	var events []InboxEvent
	for page := 0; page < 5; page++ {
		added, err := store.RunCollaborationPullPage(context.Background(), fixture.Binding.ID, 1, adapter)
		if err != nil {
			t.Fatal(err)
		}
		if len(added) == 0 {
			break
		}
		if len(added) != 1 {
			t.Fatalf("real file pull ignored its one-event page bound: %d", len(added))
		}
		events = append(events, added...)
	}
	if len(events) != 4 {
		t.Fatalf("real file pull observed %d suite artifacts, want 4", len(events))
	}
	expectedIDs := map[string]bool{
		fixture.Comment.Comment.ID: false, fixture.Comment.Comment.ID + "-crash-replay": false,
		fixture.Comment.Comment.ID + "-retry": false, fixture.Comment.Comment.ID + "-deleted": false,
	}
	var imported InboxEvent
	var deleted Source
	for _, event := range events {
		source := event.Change.Source
		if seen, exists := expectedIDs[source.ID]; !exists || seen {
			t.Fatalf("real file pull produced an unexpected or duplicate source identity %q", source.ID)
		}
		expectedIDs[source.ID] = true
		if source.Provenance != (Provenance{Origin: OriginProvider, Provider: fixture.Binding.Connection.Provider,
			Account: fixture.Binding.Connection.Account, RemoteID: event.Change.RemoteID}) {
			t.Fatal("real file pull lost exact provider/account/remote provenance")
		}
		if source.ID == fixture.Comment.Comment.ID {
			imported = event
		}
		if source.ID == fixture.Comment.Comment.ID+"-deleted" {
			deleted = source
			if !source.Tombstone || source.Body != "" {
				t.Fatal("the actual deleted suite artifact was not imported as a content-free tombstone")
			}
		}
	}
	if imported.ID == "" || imported.Change.Source.Body != fixture.Comment.Comment.Body || imported.Change.Source.Visibility != VisibilityPrivate || imported.Change.Source.Target != fixture.Comment.Thread.Target {
		t.Fatal("the real private artifact lost its reviewed body, audience or target")
	}
	thread := *fixture.Comment.Thread
	comment := *fixture.Comment.Comment
	thread.Visibility = imported.Change.Source.Visibility
	comment.Revision, comment.Provenance = imported.Change.Source.Revision, imported.Change.Source.Provenance
	change := CanonicalChange{Thread: &thread, Comment: &comment}
	engine := NewAuthorityEngine(native, store)
	first, err := engine.ApplyInbound(imported.ID, change)
	if err != nil || !first.Applied || first.Merged == nil {
		t.Fatalf("typed real-artifact import=%+v err=%v", first, err)
	}
	// Reconstruct both stores as after process restart before replaying apply.
	engine = NewAuthorityEngine(NewNativeStore(native.Path()), NewOperationsStore(store.Path(), fixture.Clock))
	second, err := engine.ApplyInbound(imported.ID, change)
	if err != nil || !second.Applied || second.Merged == nil || *first.Merged != *second.Merged {
		t.Fatalf("typed real-artifact replay=%+v err=%v", second, err)
	}
	replay, err := engine.Operations.RunCollaborationPullPage(context.Background(), fixture.Binding.ID, 1, adapter)
	if err != nil || len(replay) != 0 {
		t.Fatalf("real file cursor replay added events=%d err=%v", len(replay), err)
	}
	nativeState, _, err := engine.Native.Load()
	if err != nil || len(nativeState.Comments) != 1 || len(nativeState.Threads) != 1 {
		t.Fatalf("typed import duplicated native identities: comments=%d threads=%d err=%v", len(nativeState.Comments), len(nativeState.Threads), err)
	}
	actual, err := SourceFromComment(nativeState.Threads[0], nativeState.Comments[0])
	if err != nil || !reflect.DeepEqual(actual, imported.Change.Source) {
		t.Fatalf("native source differs from real durable inbox source: err=%v", err)
	}
	state, _, err := engine.Operations.Load()
	if err != nil || len(state.Merges) != 1 || len(state.CapabilityInbox) != 4 || !conformanceObservedTombstone(state, deleted) {
		t.Fatalf("typed import/replay durable evidence: merges=%d inbox=%d tombstones=%d err=%v", len(state.Merges), len(state.CapabilityInbox), len(state.CapabilityTombstones), err)
	}
}
