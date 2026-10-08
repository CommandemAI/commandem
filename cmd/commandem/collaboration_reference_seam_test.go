package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

// A populated contract must expose the same durable identities as delivery,
// while withholding content and leaving the stores and Markdown untouched.
func TestCollaborationReferenceDeliveryFeedsReadOnlyJSONContract(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	const canary = "reference-seam-private-body-canary"
	request := collabsync.LocalMarkdownWriteRequest{
		SchemaVersion: 1, BindingID: "reference-seam", Account: "local", Profile: "default",
		Directory: filepath.Join(home, "markdown"), Operation: collabsync.OperationCreate, Acknowledged: true,
		Source: collabsync.Source{
			Kind: collabsync.ArtifactComment, ID: "reference-comment", Revision: "reference-r1",
			Target: collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "reference-project", ObjectID: "reference-project"},
			Body:   canary, Visibility: collabsync.VisibilityProject,
			Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal},
		},
	}
	writeJSON := func(name string, value any) string {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(home, name)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	code, out := execVerb(t, "sync", "collaboration", "--preview-local-markdown", writeJSON("request.json", request), "--json")
	var preview collaborationSyncResponse
	if code != 0 || json.Unmarshal([]byte(out), &preview) != nil || preview.LocalMarkdownPlan == nil {
		t.Fatalf("preview exit=%d output=%s", code, out)
	}
	code, out = execVerb(t, "sync", "collaboration", "--apply-local-markdown", writeJSON("plan.json", preview.LocalMarkdownPlan), "--approve-digest", preview.LocalMarkdownPlan.Review.Digest, "--json")
	var applied collaborationSyncResponse
	if code != 0 || json.Unmarshal([]byte(out), &applied) != nil || applied.LocalMarkdownWrite == nil || applied.LocalMarkdownWrite.State != collabsync.DeliveryDone {
		t.Fatalf("apply exit=%d output=%s", code, out)
	}
	result := applied.LocalMarkdownWrite
	before := collaborationBindingSetupTree(t, home)
	code, out = execVerb(t, "sync", "collaboration", "--json")
	var response collaborationSyncResponse
	if code != 0 || json.Unmarshal([]byte(out), &response) != nil || response.SchemaVersion != 1 || response.Action != collabsync.SurfaceContract || response.CollaborationSync == nil {
		t.Fatalf("contract exit=%d output=%s", code, out)
	}
	contract := response.CollaborationSync
	if err := collabsync.ValidateCollaborationSurface(*contract); err != nil {
		t.Fatal(err)
	}
	if len(contract.Bindings) != 1 || contract.Bindings[0].Binding.ID != result.BindingID || len(contract.Operations) != 1 || contract.Operations[0].ID != result.OperationID || contract.Operations[0].RemoteID != result.RemoteID || contract.Operations[0].State != collabsync.DeliveryDone {
		t.Fatalf("delivery identities drifted: %+v", contract)
	}
	if len(contract.Receipts) != 1 || contract.Receipts[0].OperationID != result.OperationID || contract.Receipts[0].ReviewDigest != result.ReviewDigest || contract.Receipts[0].RemoteRevision != result.RemoteRevision {
		t.Fatalf("receipt evidence drifted: %+v", contract.Receipts)
	}
	if strings.Contains(out, canary) || strings.Contains(out, `"idempotency_key":`) || strings.Contains(out, `"payload":`) {
		t.Fatalf("read contract exposed outbound content: %s", out)
	}
	assertCollaborationBindingSetupTree(t, home, before)
}
