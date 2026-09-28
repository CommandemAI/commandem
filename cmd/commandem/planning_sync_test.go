package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
)

func TestPlanningSyncContractJSONIsTruthfulAndArrayStable(t *testing.T) {
	code, out := execVerb(t, "sync", "planning", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, output = %s", code, out)
	}
	var response planningSyncResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatalf("decode response: %v\n%s", err, out)
	}
	if response.PlanningSync == nil {
		t.Fatal("missing planning_sync object")
	}
	if response.PlanningSync.Bindings == nil || response.PlanningSync.Previews == nil || response.PlanningSync.Operations == nil || response.PlanningSync.Health == nil || response.PlanningSync.Conflicts == nil || response.PlanningSync.Receipts == nil {
		t.Fatalf("empty collections must encode as arrays: %#v", response.PlanningSync)
	}
	available := map[planningsync.SurfaceAction]bool{}
	for _, item := range response.PlanningSync.Availability {
		available[item.Action] = item.Available
	}
	if !available[planningsync.SurfacePreview] || available[planningsync.SurfaceApply] || available[planningsync.SurfacePull] {
		t.Fatalf("runtime availability overstated: %#v", available)
	}
}

func TestPlanningSyncPreviewAndApplyPreflightRoundTrip(t *testing.T) {
	source, binding, capabilities := planningSyncFixture()
	previewRequest := planningsync.PreviewRequest{
		SchemaVersion: planningsync.SurfaceSchemaVersion,
		Source:        source,
		Binding:       binding,
		Capabilities:  capabilities,
		Operation:     planningsync.OperationUpdate,
	}
	previewPath := writePlanningSyncFixture(t, "preview.json", previewRequest)
	code, out := execVerb(t, "sync", "planning", "--preview", previewPath, "--json")
	if code != 0 {
		t.Fatalf("preview exit = %d, output = %s", code, out)
	}
	var previewResponse planningSyncResponse
	if err := json.Unmarshal([]byte(out), &previewResponse); err != nil {
		t.Fatal(err)
	}
	if previewResponse.Preview == nil || !strings.HasPrefix(previewResponse.Preview.Digest, "sha256:") {
		t.Fatalf("missing deterministic preview: %s", out)
	}

	applyRequest := planningsync.ApplyRequest{
		SchemaVersion:  planningsync.SurfaceSchemaVersion,
		Preview:        *previewResponse.Preview,
		ApprovedDigest: previewResponse.Preview.Digest,
	}
	applyPath := writePlanningSyncFixture(t, "apply.json", applyRequest)
	code, out = execVerb(t, "sync", "planning", "--prepare-apply", applyPath, "--json")
	if code != 0 {
		t.Fatalf("apply preflight exit = %d, output = %s", code, out)
	}
	var applyResponse planningSyncResponse
	if err := json.Unmarshal([]byte(out), &applyResponse); err != nil {
		t.Fatal(err)
	}
	if applyResponse.Operation == nil || applyResponse.Operation.Status != planningsync.OperationPrepared || applyResponse.Operation.PreviewDigest != previewResponse.Preview.Digest {
		t.Fatalf("unexpected apply preflight: %s", out)
	}
}

func TestPlanningSyncPreflightRefusesFutureSchemaAndConflictingModes(t *testing.T) {
	request := planningsync.PullRequest{SchemaVersion: planningsync.SurfaceSchemaVersion + 1}
	path := writePlanningSyncFixture(t, "pull.json", request)
	code, out := execVerb(t, "sync", "planning", "--prepare-pull", path, "--json")
	if code == 0 || !strings.Contains(out, "unsupported planning sync schema") {
		t.Fatalf("future schema accepted: code=%d output=%s", code, out)
	}

	code, out = execVerb(t, "sync", "planning", "--preview", path, "--prepare-pull", path)
	if code != 2 || !strings.Contains(out, "choose only one") {
		t.Fatalf("conflicting modes accepted: code=%d output=%s", code, out)
	}
}

func planningSyncFixture() (planningsync.PlanningObject, planningsync.Binding, planningsync.Capabilities) {
	parent := planningsync.ObjectRef{Project: "project-1", Kind: planningsync.KindCampaign, ID: "campaign-1"}
	source := planningsync.PlanningObject{
		Ref:      planningsync.ObjectRef{Project: "project-1", Kind: planningsync.KindMission, ID: "mission-1"},
		Parent:   &parent,
		Revision: "rev-1",
		Fields: map[planningsync.Field]string{
			planningsync.FieldTitle:  "Ship the contract",
			planningsync.FieldStatus: "now",
		},
	}
	binding := planningsync.Binding{
		ID:              "binding-1",
		Connection:      planningsync.ConnectionRef{Provider: "provider-a", Account: "account-1", Profile: "profile-1"},
		LocalProject:    "project-1",
		RemoteContainer: "container-1",
		Direction:       planningsync.DirectionBidirectional,
		Authority:       planningsync.AuthorityLocalPrimary,
		Mapping: planningsync.MappingProfile{
			Version: "mapping-1",
			Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
				planningsync.KindMission: {
					RemoteKind:     "work_item",
					ProjectionMode: planningsync.ProjectionObject,
					Fields: map[planningsync.Field]string{
						planningsync.FieldTitle:  "title",
						planningsync.FieldStatus: "state",
						planningsync.FieldParent: "parent",
					},
				},
			},
		},
	}
	capabilities := planningsync.Capabilities{
		Provider: "provider-a", EvidenceRevision: "fixture-1",
		Kinds: map[planningsync.ObjectKind]planningsync.KindCapability{
			planningsync.KindMission: {
				RemoteKinds:      []string{"work_item"},
				ProjectionModes:  []planningsync.ProjectionMode{planningsync.ProjectionObject},
				Operations:       []planningsync.Operation{planningsync.OperationUpdate},
				WritableFields:   []string{"title", "state", "parent"},
				SupportsParent:   true,
				PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported},
			},
		},
	}
	return source, binding, capabilities
}

func writePlanningSyncFixture(t *testing.T, name string, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
