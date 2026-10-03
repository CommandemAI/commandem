package collabsync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForgeCommentPublicApplyVerifiesAccountPreservesQueueAndReplaysWithoutAuth(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "gh-calls")
	// A hermetic executable exercises ExecGHRunner and the public production
	// path without consulting real accounts, credentials, or GitHub services.
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$FIXTURE_GH_CALLS"
case "$*" in
  'auth token --hostname github.com --user octo')
    test -z "$GH_TOKEN" && test -z "$GITHUB_TOKEN" || exit 11
    printf 'fixture-credential\n' ;;
  'api --hostname github.com --method GET user --jq .login')
    test "$GH_TOKEN" = fixture-credential || exit 12
    printf '%s\n' "$FIXTURE_GH_IDENTITY" ;;
  'api --hostname github.com --method POST repos/octo/commandem/issues/42/comments --input -')
    test "$GH_TOKEN" = fixture-credential || exit 13
    test "$GH_HOST" = github.com && test -z "$GH_DEBUG" || exit 14
    printf '{"id":17,"updated_at":"2026-10-02T00:00:00Z"}\n' ;;
  *) exit 15 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FIXTURE_GH_CALLS", logPath)
	t.Setenv("FIXTURE_GH_IDENTITY", "other-login")
	t.Setenv("GH_TOKEN", "ambient-fixture")
	t.Setenv("GITHUB_TOKEN", "ambient-fixture")
	t.Setenv("GH_DEBUG", "api")
	plan, err := PrepareForgeCommentWrite(forgeCommentWriteRequest("github", VisibilityShared, filepath.Join(dir, "forge")))
	if err != nil {
		t.Fatal(err)
	}
	store := NewOperationsStore(filepath.Join(dir, "operations.json"), nil)
	if _, err := ApplyForgeCommentWrite(context.Background(), store, plan, "wrong-approval"); err == nil {
		t.Fatal("unreviewed apply passed")
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatal("unreviewed apply invoked gh")
	}
	if _, err := ApplyForgeCommentWrite(context.Background(), store, plan, plan.Review.Digest); err == nil || !strings.Contains(err.Error(), "reviewed account") {
		t.Fatalf("mismatched credential error = %v", err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.CapabilityOutbox) != 1 || state.CapabilityOutbox[0].State != DeliveryQueued || state.CapabilityOutbox[0].Attempts != 0 {
		t.Fatal("auth failure consumed the queued source or counted a provider attempt")
	}
	before, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(before), "POST") {
		t.Fatal("identity mismatch performed a provider mutation")
	}
	t.Setenv("FIXTURE_GH_IDENTITY", "octo")
	result, err := ApplyForgeCommentWrite(context.Background(), store, plan, plan.Review.Digest)
	if err != nil || result.State != DeliveryDone || result.RemoteID != "17" {
		t.Fatalf("verified delivery: result=%+v err=%v", result, err)
	}
	after, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(after), "--method POST") != 1 {
		t.Fatal("verified delivery did not create exactly one comment")
	}
	// A completed replay does not require working credentials or invoke gh.
	t.Setenv("FIXTURE_GH_IDENTITY", "other-login")
	replay, err := ApplyForgeCommentWrite(context.Background(), store, plan, plan.Review.Digest)
	if err != nil || replay.State != DeliveryDone || replay.OperationID != result.OperationID || replay.Created {
		t.Fatalf("completed replay: result=%+v err=%v", replay, err)
	}
	replayed, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(replayed) {
		t.Fatal("completed replay invoked authentication or provider mutation")
	}
}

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
