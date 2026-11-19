package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/CommandemAI/commandem/internal/privacy"
)

// missionCommentCLIFixture builds a durable GitHub Planning binding already
// bound to a Mission's issue, plus a Notes & Comments request targeting that
// same Mission -- the real-world shape a caller hands --preview-mission-
// comment instead of re-deriving owner/repo/issue/account/Profile by hand.
func missionCommentCLIFixture(t *testing.T) (collabsync.CapabilityBinding, githubadapter.MissionCommentRequest) {
	t.Helper()
	binding := planningsync.Binding{
		ID: "planning-mission", LocalProject: "demo", RemoteContainer: "octo/repository",
		Connection:   planningsync.ConnectionRef{Provider: githubadapter.Provider, Account: "octo", Profile: "work"},
		RemoteObject: &planningsync.RemoteObjectRef{Source: planningsync.ObjectRef{Project: "demo", Kind: planningsync.KindMission, ID: "m-12345678"}, RemoteKind: "issue", RemoteID: "42"},
	}
	contract, err := json.Marshal(binding)
	if err != nil {
		t.Fatal(err)
	}
	planning := collabsync.CapabilityBinding{
		ID: binding.ID, Capability: planningsync.RuntimeCapability, Provider: githubadapter.Provider,
		Account: "octo", Profile: "work", LocalProject: "demo", RemoteContainer: binding.RemoteContainer, Contract: contract,
	}
	comment := githubadapter.MissionCommentRequest{
		Forge: "github", StateDir: t.TempDir(), Operation: collabsync.OperationCreate, PrivacyMode: privacy.ModeStandard, Acknowledged: true,
		Source: collabsync.Source{
			Kind: collabsync.ArtifactComment, ID: "comment-1", Revision: "rev-1", Body: "Comment content",
			Visibility: collabsync.VisibilityShared, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal},
			Target: collabsync.TargetRef{Kind: collabsync.TargetMission, ProjectID: "demo", ObjectID: "m-12345678"},
		},
	}
	return planning, comment
}

func writeMissionCommentRequest(t *testing.T, request missionCommentPreviewRequest) string {
	t.Helper()
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "mission-comment-request.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMissionCommentPreviewComposesForgeCommentPlan(t *testing.T) {
	planning, comment := missionCommentCLIFixture(t)
	path := writeMissionCommentRequest(t, missionCommentPreviewRequest{
		SchemaVersion: collabsync.ForgeCommentWriteSchemaVersion, Planning: planning, Comment: comment,
	})

	code, out := execVerb(t, "sync", "collaboration", "--preview-mission-comment", path, "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0: %s", code, out)
	}
	var response collaborationSyncResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatalf("decode response: %v (%s)", err, out)
	}
	if response.ForgeCommentPlan == nil {
		t.Fatalf("missing forge comment plan: %s", out)
	}
	plan := response.ForgeCommentPlan
	if plan.Request.Owner != "octo" || plan.Request.Repo != "repository" || plan.Request.Issue != 42 {
		t.Fatalf("plan did not derive owner/repo/issue from the Planning binding: %+v", plan.Request)
	}
	if plan.Request.Account != "octo" || plan.Request.Profile != "work" {
		t.Fatalf("plan did not reuse the Planning binding's account/Profile: %+v", plan.Request)
	}
	if !plan.Review.Allowed {
		t.Fatalf("review was not allowed: %+v", plan.Review)
	}
	if response.MissionCommentComposition == nil || len(response.MissionCommentComposition.Capabilities) != 3 {
		t.Fatalf("missing capability disclosure: %+v", response.MissionCommentComposition)
	}
}

func TestMissionCommentPreviewRefusesImportOnlyBinding(t *testing.T) {
	planning, comment := missionCommentCLIFixture(t)
	var binding planningsync.Binding
	if err := json.Unmarshal(planning.Contract, &binding); err != nil {
		t.Fatal(err)
	}
	binding.Direction = planningsync.DirectionImport
	contract, err := json.Marshal(binding)
	if err != nil {
		t.Fatal(err)
	}
	planning.Contract = contract
	path := writeMissionCommentRequest(t, missionCommentPreviewRequest{
		SchemaVersion: collabsync.ForgeCommentWriteSchemaVersion, Planning: planning, Comment: comment,
	})

	code, out := execVerb(t, "sync", "collaboration", "--preview-mission-comment", path, "--json")
	if code != 1 {
		t.Fatalf("exit = %d, want 1: %s", code, out)
	}
	if !strings.Contains(out, "import-only binding is refused") {
		t.Fatalf("missing import-only refusal: %s", out)
	}
}

func TestMissionCommentPreviewRejectsMixedFlags(t *testing.T) {
	planning, comment := missionCommentCLIFixture(t)
	path := writeMissionCommentRequest(t, missionCommentPreviewRequest{
		SchemaVersion: collabsync.ForgeCommentWriteSchemaVersion, Planning: planning, Comment: comment,
	})

	code, out := execVerb(t, "sync", "collaboration", "--preview-mission-comment", path, "--preview-forge-comment", path, "--json")
	if code != 2 {
		t.Fatalf("exit = %d, want 2: %s", code, out)
	}
	if !strings.HasPrefix(out, "commandem:") || !strings.Contains(out, "preview-forge-comment") {
		t.Fatalf("unexpected refusal: %s", out)
	}
}

func TestMissionCommentPreviewRequiresPath(t *testing.T) {
	code, out := execVerb(t, "sync", "collaboration", "--preview-mission-comment=", "--json")
	if code != 2 || !strings.Contains(out, "requires a request file") {
		t.Fatalf("exit=%d out=%s", code, out)
	}
}

func TestMissionCommentPreviewRejectsUnsupportedSchema(t *testing.T) {
	planning, comment := missionCommentCLIFixture(t)
	path := writeMissionCommentRequest(t, missionCommentPreviewRequest{
		SchemaVersion: collabsync.ForgeCommentWriteSchemaVersion + 1, Planning: planning, Comment: comment,
	})

	code, out := execVerb(t, "sync", "collaboration", "--preview-mission-comment", path, "--json")
	if code != 1 || !strings.Contains(out, "unsupported schema version") {
		t.Fatalf("exit=%d out=%s", code, out)
	}
}
