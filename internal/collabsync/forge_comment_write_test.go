package collabsync

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func forgeCommentWriteRequest(forge string, visibility Visibility, stateDir string) ForgeCommentWriteRequest {
	source := testCommentSource()
	source.Visibility = visibility
	return ForgeCommentWriteRequest{
		SchemaVersion: ForgeCommentWriteSchemaVersion,
		BindingID:     "binding-forge-github",
		Forge:         forge,
		Account:       "octo",
		Profile:       "focused",
		Owner:         "octo",
		Repo:          "commandem",
		Issue:         42,
		StateDir:      stateDir,
		Source:        source,
		Operation:     OperationCreate,
		Acknowledged:  true,
	}
}

// --- Task 9: the CLI-facing prepare/apply pair the product surface was
// missing (the forge adapter existed but was wired into no product surface).

func TestForgeCommentWritePreviewDisclosesForgeNoneCleanlyWithoutTouchingState(t *testing.T) {
	dir := t.TempDir()
	_, err := PrepareForgeCommentWrite(forgeCommentWriteRequest("none", VisibilityShared, dir+"/forge-state"))
	var unavailable *ForgeUnavailableError
	if !errors.As(err, &unavailable) {
		t.Fatalf("forge=none prepare error = %v, want *ForgeUnavailableError", err)
	}
}

func TestForgeCommentWriteSharedVisibilityIsAllowedPrivateIsDenied(t *testing.T) {
	dir := t.TempDir()
	shared, err := PrepareForgeCommentWrite(forgeCommentWriteRequest("github", VisibilityShared, dir+"/forge-state"))
	if err != nil {
		t.Fatalf("shared prepare: %v", err)
	}
	if !shared.Review.Allowed {
		t.Fatalf("shared-visibility forge comment denied: %v", shared.Review.Denials)
	}
	if shared.Preview.RemoteContainer != "octo/commandem#42" {
		t.Fatalf("remote container = %q", shared.Preview.RemoteContainer)
	}

	private, err := PrepareForgeCommentWrite(forgeCommentWriteRequest("github", VisibilityPrivate, dir+"/forge-state"))
	if err != nil {
		t.Fatalf("private prepare: %v", err)
	}
	if private.Review.Allowed {
		t.Fatalf("private-visibility forge comment was allowed to mirror to GitHub")
	}
	joined := strings.Join(private.Review.Denials, "; ")
	if !strings.Contains(joined, "private-resource preservation") {
		t.Fatalf("private denial reasons = %q, want a private-resource-capability denial", joined)
	}
}

func TestForgeCommentWriteApplyDeliversThroughGHAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	gh := &stubGH{}

	request := forgeCommentWriteRequest("github", VisibilityShared, dir+"/forge-state")
	plan, err := PrepareForgeCommentWrite(request)
	if err != nil || !plan.Review.Allowed {
		t.Fatalf("prepare: plan=%+v err=%v", plan, err)
	}
	store := NewOperationsStore(dir+"/operations.json", nil)

	if _, err := applyForgeCommentWrite(context.Background(), store, plan, "sha256:wrong-digest", gh); err == nil || !strings.Contains(err.Error(), "approval") {
		t.Fatalf("wrong approval digest error = %v", err)
	}
	if gh.callCount() != 0 {
		t.Fatal("unapproved apply invoked gh")
	}
	result, err := applyForgeCommentWrite(context.Background(), store, plan, plan.Review.Digest, gh)
	if err != nil || result.State != DeliveryDone || result.RemoteID == "" || !result.Created || gh.callCount() != 1 {
		t.Fatalf("apply: result=%+v calls=%d err=%v", result, gh.callCount(), err)
	}
	replay, err := applyForgeCommentWrite(context.Background(), store, plan, plan.Review.Digest, gh)
	if err != nil || replay.State != DeliveryDone || replay.Created || replay.OperationID != result.OperationID || gh.callCount() != 1 {
		t.Fatalf("replay: result=%+v calls=%d err=%v", replay, gh.callCount(), err)
	}
}

func TestForgeCommentApplyLeavesQueuedMarkdownWriteUntouched(t *testing.T) {
	store, _, binding, caps := localMarkdownRuntimeFixture(t)
	preview := previewFixture(t, store, binding, caps, OperationCreate)
	first, _, err := enqueueApproved(t, store, preview, caps.EvidenceRevision)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PrepareForgeCommentWrite(forgeCommentWriteRequest("github", VisibilityShared, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	gh := &stubGH{}
	result, err := applyForgeCommentWrite(context.Background(), store, plan, plan.Review.Digest, gh)
	if err != nil || result.State != DeliveryDone || gh.callCount() != 1 {
		t.Fatalf("forge apply: result=%+v calls=%d err=%v", result, gh.callCount(), err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if op := operationByID(t, state, first.ID); op.State != DeliveryQueued || op.Attempts != 0 {
		t.Fatalf("forge apply consumed unrelated Markdown write: %+v", op)
	}
}
