package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestDeliveryRetryCLIReopensOriginalOutboxAndRequiresExactReview(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := filepath.Join(c.home, "Library", "Application Support", "commandem")
	if runtime.GOOS != "darwin" {
		dir = filepath.Join(c.home, ".local", "share", "commandem")
	}
	store := collabsync.NewOperationsStore(filepath.Join(dir, "collaboration-operations.json"), nil)
	request := collabsync.LocalMarkdownWriteRequest{SchemaVersion: 1, BindingID: "demo-folder", Account: "local-folder", Profile: "Release", Directory: filepath.Join(c.home, "markdown"), Acknowledged: true, Operation: collabsync.OperationCreate,
		Source: collabsync.Source{Kind: collabsync.ArtifactComment, ID: "demo-comment", Revision: "revision-1", Target: collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "demo", ObjectID: "demo"}, Body: "Original approved comment", Visibility: collabsync.VisibilityProject, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}}}
	plan, err := collabsync.PrepareLocalMarkdownWrite(request)
	if err != nil {
		t.Fatal(err)
	}
	binding := collabsync.Binding{ID: request.BindingID, Connection: plan.Preview.Connection, LocalProjectID: "demo", RemoteContainer: plan.Request.Directory, Direction: collabsync.DirectionBoth, Authority: collabsync.AuthorityLocalPrimary, Mapping: collabsync.LocalMarkdownMapping()}
	if err := store.SaveBinding(binding, collabsync.CredentialReference{Profile: request.Profile}, collabsync.LocalMarkdownEvidenceRevision); err != nil {
		t.Fatal(err)
	}
	op, _, err := store.EnqueueReviewed(plan.Preview, collabsync.LocalMarkdownEvidenceRevision, plan.Review, plan.Review.Digest)
	if err != nil {
		t.Fatal(err)
	}
	// Create a real transient failure through the shared lease/runtime, not by
	// rewriting JSON. The next CLI reconstructs the review without the sheet.
	claimed, found, err := store.ClaimCapabilityOperation(collabsync.CollaborationCapability, op.ID, collabsync.RetryPolicy{})
	if err != nil || !found {
		t.Fatal("lease", err)
	}
	if err := store.FailCapabilityPush(op.ID, claimed.LeaseID, &collabsync.DeliveryError{Kind: collabsync.FailureTransient, Code: "offline"}, collabsync.RetryPolicy{BaseDelay: time.Nanosecond}); err != nil {
		t.Fatal(err)
	}
	retryRequest, _ := json.Marshal(collabsync.DeliveryRetryRequest{SchemaVersion: 1, OperationID: op.ID})
	before, _ := os.ReadFile(store.Path())
	out, stderr, code := c.runStdin(string(retryRequest), "sync", "collaboration", "--preview-delivery-retry", "-", "--json")
	var preview struct {
		Plan collabsync.DeliveryRetryPlan `json:"delivery_retry_plan"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &preview) != nil || preview.Plan.Digest == "" || preview.Plan.Attempts != 1 || preview.Plan.ReviewDigest != plan.Review.Digest {
		t.Fatalf("preview code=%d err=%s", code, stderr)
	}
	if after, _ := os.ReadFile(store.Path()); string(before) != string(after) {
		t.Fatal("preview changed durable bytes")
	}
	raw, _ := json.Marshal(preview.Plan)
	for _, flags := range [][]string{
		{"sync", "collaboration", "--apply-delivery-retry", "-", "--json"},
		{"sync", "collaboration", "--apply-delivery-retry", "-", "--approve-digest", "wrong", "--json"},
		{"sync", "collaboration", "--apply-delivery-retry", "-", "--approve-digest", preview.Plan.Digest, "--dry-run", "--json"},
	} {
		out, _, code := c.runStdin(string(raw), flags...)
		if code == 0 || out != "" {
			t.Fatal("invalid apply accepted or polluted stdout")
		}
		if after, _ := os.ReadFile(store.Path()); string(before) != string(after) {
			t.Fatal("invalid apply changed outbox")
		}
	}
	out, stderr, code = c.runStdin(string(raw), "sync", "collaboration", "--apply-delivery-retry", "-", "--approve-digest", preview.Plan.Digest, "--json")
	var applied struct {
		Result collabsync.DeliveryRetryResult `json:"delivery_retry"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &applied) != nil || applied.Result.RetryDigest != preview.Plan.Digest || applied.Result.Delivery.OperationID != op.ID || applied.Result.Delivery.Created || applied.Result.Delivery.State != collabsync.DeliveryDone {
		t.Fatalf("apply code=%d err=%s result=%+v", code, stderr, applied)
	}
	state, _, err := collabsync.InspectOperationsState(store)
	if err != nil || len(state.CapabilityOutbox) != 1 || len(state.CapabilityReviews) != 1 || len(state.CapabilityReceipts) != 1 || state.CapabilityOutbox[0].IdempotencyKey != op.IdempotencyKey || state.CapabilityOutbox[0].Attempts != 2 {
		t.Fatal("retry changed identity or duplicated state", err)
	}
	files, _ := filepath.Glob(filepath.Join(request.Directory, "comments", "*.md"))
	if len(files) != 1 {
		t.Fatal("delivery artifact missing or duplicated")
	}
	for _, target := range []string{"planning", "notion", "linear"} {
		if _, _, code := c.run("sync", target, "--preview-delivery-retry", "-", "--json"); code != 2 {
			t.Fatal("retry flag leaked to", target)
		}
	}
}
