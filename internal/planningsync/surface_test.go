package planningsync

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestContractSnapshotDisclosesPartialRuntimeAndUsesEmptyArrays(t *testing.T) {
	snapshot := ContractSnapshot()
	if snapshot.SchemaVersion != SurfaceSchemaVersion || snapshot.Capability != "planning_sync" {
		t.Fatalf("unexpected contract identity: %#v", snapshot)
	}
	available := map[SurfaceAction]bool{}
	for _, item := range snapshot.Availability {
		available[item.Action] = item.Available
		if !item.Available && strings.TrimSpace(item.Reason) == "" {
			t.Errorf("unavailable %s has no reason", item.Action)
		}
	}
	if !available[SurfacePreview] {
		t.Fatal("preview must be available")
	}
	for _, action := range []SurfaceAction{SurfaceBindings, SurfaceApply, SurfacePull, SurfaceHealth, SurfaceConflicts, SurfaceReceipts} {
		if available[action] {
			t.Errorf("%s must remain unavailable before the shared runtime is attached", action)
		}
	}

	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"bindings", "previews", "operations", "health", "conflicts", "receipts"} {
		if !strings.Contains(string(raw), `"`+field+`":[]`) {
			t.Errorf("%s must encode as []: %s", field, raw)
		}
	}
}

func TestPrepareApplyBindsReviewedPreviewWithoutDispatch(t *testing.T) {
	source := PlanningObject{
		Ref:      ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-12345678"},
		Revision: "local:1",
		Fields:   map[Field]string{FieldTitle: "Planning Sync"},
	}
	preview, err := PreviewProjection(source, testBinding(), testCapabilities(), OperationUpdate)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := PrepareApply(preview, preview.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Action != SurfaceApply || draft.Status != OperationPrepared {
		t.Fatalf("unexpected draft: %#v", draft)
	}
	if draft.BindingID != preview.BindingID || draft.PreviewDigest != preview.Digest || draft.Source == nil || *draft.Source != preview.Source {
		t.Fatalf("draft lost reviewed identity: %#v", draft)
	}

	tampered := preview
	tampered.RemoteContainer += "-other"
	if _, err := PrepareApply(tampered, preview.Digest); err == nil {
		t.Fatalf("tampered preview accepted: %v", err)
	}
}

func TestPreparePullRequiresInboundDirectionAndProfile(t *testing.T) {
	binding := testBinding()
	binding.Direction = DirectionBidirectional
	draft, err := PreparePull(binding)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Action != SurfacePull || draft.BindingID != binding.ID || draft.Connection != binding.Connection {
		t.Fatalf("unexpected pull draft: %#v", draft)
	}

	binding.Direction = DirectionExport
	if _, err := PreparePull(binding); err == nil || !strings.Contains(err.Error(), "export-only") {
		t.Fatalf("export-only pull accepted: %v", err)
	}

	binding.Direction = DirectionImport
	binding.Connection.Profile = ""
	if _, err := PreparePull(binding); err == nil || !strings.Contains(err.Error(), "requires a Profile") {
		t.Fatalf("profile-less pull accepted: %v", err)
	}
}
