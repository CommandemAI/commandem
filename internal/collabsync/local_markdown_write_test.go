package collabsync

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func localMarkdownWriteRequest(root string) LocalMarkdownWriteRequest {
	return LocalMarkdownWriteRequest{
		SchemaVersion: LocalMarkdownWriteSchemaVersion,
		BindingID:     "product-local-markdown",
		Account:       "folder-account",
		Profile:       "focused",
		Directory:     root,
		Source:        testCommentSource(),
		Operation:     OperationCreate,
		Acknowledged:  true,
	}
}

func TestLocalMarkdownProductWriteRequiresPreviewDigestAndUsesReviewedOutbox(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "markdown")
	storePath := filepath.Join(dir, "operations.json")
	store := NewOperationsStore(storePath, nil)
	plan, err := PrepareLocalMarkdownWrite(localMarkdownWriteRequest(root))
	if err != nil || !plan.Review.Allowed || plan.Review.Digest == "" {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
	if _, err := os.Stat(storePath); !os.IsNotExist(err) {
		t.Fatalf("preview wrote operations state: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("preview wrote destination: %v", err)
	}
	if _, err := ApplyLocalMarkdownWrite(context.Background(), store, plan, "sha256:wrong"); err == nil || !strings.Contains(err.Error(), "approval") {
		t.Fatalf("wrong approval digest error=%v", err)
	}
	if _, err := os.Stat(storePath); !os.IsNotExist(err) {
		t.Fatalf("rejected apply wrote operations state: %v", err)
	}

	result, err := ApplyLocalMarkdownWrite(context.Background(), store, plan, plan.Review.Digest)
	if err != nil || result.State != DeliveryDone || !result.Created || result.OperationID == "" || result.PreviewDigest != plan.Preview.Digest || result.ReviewDigest != plan.Review.Digest {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	files, err := filepath.Glob(filepath.Join(root, "comments", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files=%v err=%v", files, err)
	}
	snapshot, err := LoadCollaborationSurface(store, store.clock.Now())
	if err != nil || len(snapshot.Operations) != 1 || snapshot.Operations[0].State != DeliveryDone || len(snapshot.Receipts) != 1 {
		t.Fatalf("snapshot=%+v err=%v", snapshot, err)
	}

	replay, err := ApplyLocalMarkdownWrite(context.Background(), store, plan, plan.Review.Digest)
	if err != nil || replay.Created || replay.OperationID != result.OperationID || replay.State != DeliveryDone {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
}

func TestLocalMarkdownOldReplayDoesNotRetargetANewerBinding(t *testing.T) {
	dir := t.TempDir()
	store := NewOperationsStore(filepath.Join(dir, "operations.json"), nil)
	firstPlan, err := PrepareLocalMarkdownWrite(localMarkdownWriteRequest(filepath.Join(dir, "first")))
	if err != nil {
		t.Fatal(err)
	}
	first, err := ApplyLocalMarkdownWrite(context.Background(), store, firstPlan, firstPlan.Review.Digest)
	if err != nil || first.State != DeliveryDone {
		t.Fatalf("first write=%+v err=%v", first, err)
	}

	secondRequest := localMarkdownWriteRequest(filepath.Join(dir, "second"))
	secondRequest.Account, secondRequest.Profile = "second-account", "second-profile"
	secondRequest.Source.ID, secondRequest.Source.Revision, secondRequest.Source.Body = "second-comment", "second-revision", "second body"
	secondPlan, err := PrepareLocalMarkdownWrite(secondRequest)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ApplyLocalMarkdownWrite(context.Background(), store, secondPlan, secondPlan.Review.Digest)
	if err != nil || second.State != DeliveryDone {
		t.Fatalf("second write=%+v err=%v", second, err)
	}

	replayed, err := ApplyLocalMarkdownWrite(context.Background(), store, firstPlan, firstPlan.Review.Digest)
	if err != nil || replayed.Created || replayed.OperationID != first.OperationID {
		t.Fatalf("old replay=%+v err=%v", replayed, err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	binding, ok := capabilityBinding(state, CollaborationCapability, firstPlan.Preview.BindingID)
	if !ok || binding.RemoteContainer != secondPlan.Preview.RemoteContainer || binding.Account != secondRequest.Account || binding.Profile != secondRequest.Profile {
		t.Fatalf("old replay retargeted current binding: %+v", binding)
	}
}

func TestLocalMarkdownProductWriteRejectsTamperingBeforeMutation(t *testing.T) {
	dir := t.TempDir()
	store := NewOperationsStore(filepath.Join(dir, "operations.json"), nil)
	plan, err := PrepareLocalMarkdownWrite(localMarkdownWriteRequest(filepath.Join(dir, "markdown")))
	if err != nil {
		t.Fatal(err)
	}
	plan.Preview.Writes[0].Value = "changed after review"
	if _, err := ApplyLocalMarkdownWrite(context.Background(), store, plan, plan.Review.Digest); err == nil || !strings.Contains(err.Error(), "no longer matches") {
		t.Fatalf("tampered plan error=%v", err)
	}
	if _, err := os.Stat(store.Path()); !os.IsNotExist(err) {
		t.Fatalf("tampered plan wrote state: %v", err)
	}
}

func TestLocalMarkdownProductWritePersistsVisibleFailureState(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "markdown")
	store := NewOperationsStore(filepath.Join(dir, "operations.json"), nil)
	request := localMarkdownWriteRequest(root)
	plan, err := PrepareLocalMarkdownWrite(request)
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := NewLocalMarkdownAdapter(root)
	if err != nil || adapter.ensureRoot() != nil {
		t.Fatalf("adapter=%v err=%v", adapter, err)
	}
	remoteID := localMarkdownRemoteID(request.BindingID, request.Source.Kind, request.Source.ID)
	destination := filepath.Join(root, localMarkdownKindDir(request.Source.Kind), remoteID+".md")
	outside := filepath.Join(dir, "outside.md")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, destination); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyLocalMarkdownWrite(context.Background(), store, plan, plan.Review.Digest); err == nil || !strings.Contains(err.Error(), "durable failure state") {
		t.Fatalf("delivery error=%v", err)
	}
	snapshot, err := LoadCollaborationSurface(store, store.clock.Now())
	if err != nil || len(snapshot.Operations) != 1 || snapshot.Operations[0].State != DeliveryRetry || snapshot.Operations[0].FailureCode == "" || snapshot.Health[0].State != "degraded" {
		t.Fatalf("failure snapshot=%+v err=%v", snapshot, err)
	}
	raw, err := os.ReadFile(outside)
	if err != nil || string(raw) != "outside" {
		t.Fatalf("outside file changed=%q err=%v", raw, err)
	}
}
