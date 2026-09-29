package collabsync

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCollaborationContractSnapshotIsProviderNeutralAndArrayStable(t *testing.T) {
	snapshot := CollaborationContractSnapshot()
	if err := ValidateCollaborationSurface(snapshot); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"availability", "adapters", "bindings", "operations", "inbox", "health", "conflicts", "receipts", "tombstones", "open"} {
		value, ok := decoded[name].([]any)
		if !ok || value == nil {
			t.Fatalf("%s must be a JSON array: %s", name, raw)
		}
	}
	if !snapshot.Privacy.ContentFree || !snapshot.Privacy.LocalOnlyDefault || !snapshot.Privacy.IncognitoNoPersistNoSync || !snapshot.Privacy.OutboundReviewRequired {
		t.Fatalf("privacy posture must be explicit and fail closed: %+v", snapshot.Privacy)
	}
	adapters := map[string]AdapterRecord{}
	for _, adapter := range snapshot.Adapters {
		adapters[adapter.ID] = adapter
	}
	local := adapters[LocalMarkdownProvider]
	fake := adapters["adversarial_fake"]
	if local.Status != AdapterReference || local.Network || local.TestOnly || local.Credential != "none" || fake.Status != AdapterTestOnly || fake.Network || !fake.TestOnly {
		t.Fatalf("adapter inventory local=%+v fake=%+v", local, fake)
	}
	if len(snapshot.Open) != 2 || snapshot.Open[0].Name != "product_write_actions" || snapshot.Open[1].Name != "live_provider_round_trip" {
		t.Fatalf("open gaps must name the read-only product boundary and live-provider evidence: %+v", snapshot.Open)
	}
	for _, gap := range snapshot.Open {
		if gap.Name == "swift_contract" {
			t.Fatalf("the shipped Swift decoder/product consumer cannot remain an open gap: %+v", snapshot.Open)
		}
	}
}

func TestCollaborationSurfaceProjectsRuntimeWithoutContentCredentialsOrIdempotency(t *testing.T) {
	store, _, binding, caps := newOperationsFixture(t, DirectionBoth)
	source := testCommentSource()
	source.Body = "surface-content-canary"
	source.Target.DisplayPath = "private display path"
	source.Attachments = []AttachmentRef{{ID: "attachment", Name: "private-filename.txt", Digest: "sha256:file"}}
	preview, err := store.Preview(source, binding.ID, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	queued, _, err := enqueueApproved(t, store, preview, caps.EvidenceRevision)
	if err != nil {
		t.Fatal(err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := CollaborationSurfaceFromState(state, time.Date(2026, 9, 29, 8, 0, 0, 0, time.UTC))
	if err != nil || len(snapshot.Bindings) != 1 || len(snapshot.Operations) != 1 || snapshot.Operations[0].ID != queued.ID || !snapshot.Bindings[0].CredentialConfigured {
		t.Fatalf("snapshot=%+v err=%v", snapshot, err)
	}
	raw, _ := json.Marshal(snapshot)
	for _, forbidden := range []string{source.Body, "private-filename.txt", "private display path", "COLLAB_TEST_KEY", queued.IdempotencyKey} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("surface leaked %q: %s", forbidden, raw)
		}
	}
	if snapshot.Operations[0].Source.ID != source.ID || snapshot.Operations[0].PreviewDigest != preview.Digest || snapshot.Health[0].Queued != 1 {
		t.Fatalf("content-free causal identity missing: %+v health=%+v", snapshot.Operations[0], snapshot.Health)
	}
}

func TestCollaborationSurfaceValidationRejectsMissingActionAndDishonestAdapter(t *testing.T) {
	snapshot := CollaborationContractSnapshot()
	snapshot.Availability = snapshot.Availability[1:]
	if err := ValidateCollaborationSurface(snapshot); err == nil || !strings.Contains(err.Error(), "adapters") {
		t.Fatalf("missing availability error=%v", err)
	}
	snapshot = CollaborationContractSnapshot()
	snapshot.Adapters[0].Capabilities.Provider = "different"
	if err := ValidateCollaborationSurface(snapshot); err == nil || !strings.Contains(err.Error(), "adapter") {
		t.Fatalf("dishonest adapter error=%v", err)
	}
}
