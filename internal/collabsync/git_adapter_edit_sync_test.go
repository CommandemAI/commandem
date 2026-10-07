package collabsync

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// gitAdapterRuntimeFixture mirrors localMarkdownRuntimeFixture (local_markdown_test.go)
// but drives the real (non-stub) GitAdapter against a throwaway bare "remote"
// repository, the same setup gitAdapterConformanceRepo uses.
func gitAdapterRuntimeFixture(t *testing.T) (*OperationsStore, *GitAdapter, Binding, Capabilities) {
	t.Helper()
	clone := gitAdapterConformanceRepo(t)
	adapter, err := NewGitAdapter(clone, "collab", "notes")
	if err != nil {
		t.Fatal(err)
	}
	binding := Binding{
		ID:             "git-edit-binding",
		Connection:     ConnectionRef{Provider: GenericGitProvider, Account: "origin", Profile: "default"},
		LocalProjectID: "project-commandem", RemoteContainer: adapter.Repository(),
		Direction: DirectionBoth, Authority: AuthorityLocalPrimary,
		Mapping: GitAdapterMapping(),
	}
	caps := GitAdapterCapabilities()
	clock := &fakeClock{now: time.Date(2026, 10, 7, 20, 0, 0, 0, time.UTC)}
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), clock)
	if err := store.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile}, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	return store, adapter, binding, caps
}

// TestGitAdapterPullDeliversAnEditAfterTheInitialCreate reproduces a real gap:
// PushCapability's sequence bump fires only on create or a tombstone-state
// transition (prior.Metadata.Tombstone != document.metadata.Tombstone), never
// on an ordinary content edit to an already-synced note. A client that already
// pulled past sequence 1 never sees a later edit, because Pull filters
// strictly on entry.Sequence > cursor and the edited entry keeps its original
// sequence. internal/collabsync/local_markdown.go does not have this gap: its
// equivalent bump condition also compares prior.Digest != document.remoteRevision.
func TestGitAdapterPullDeliversAnEditAfterTheInitialCreate(t *testing.T) {
	store, adapter, binding, caps := gitAdapterRuntimeFixture(t)
	ctx := context.Background()
	source := testCommentSource()

	preview, err := store.Preview(source, binding.ID, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	input := allowedPrivacyInput(source.Visibility)
	input.ProviderRetention = RetentionLocalFilesystem
	review, _ := ReviewOutbound(preview, caps.EvidenceRevision, input)
	if _, _, err := store.EnqueueReviewed(preview, caps.EvidenceRevision, review, review.Digest); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.RunNextCapabilityPush(ctx, CollaborationCapability, adapter, RetryPolicy{}); err != nil {
		t.Fatal(err)
	}
	first, err := store.RunCollaborationPullPage(ctx, binding.ID, 1, adapter)
	if err != nil || len(first) != 1 {
		t.Fatalf("first pull=%+v err=%v", first, err)
	}

	// Edit the SAME source (same SourceID), reviewed and pushed as an update,
	// not a create or delete -- the case the sequence bump misses.
	edited := source
	edited.Body = "edited after the initial sync"
	editPreview, err := store.Preview(edited, binding.ID, caps, OperationEdit)
	if err != nil {
		t.Fatal(err)
	}
	editInput := allowedPrivacyInput(edited.Visibility)
	editInput.ProviderRetention = RetentionLocalFilesystem
	editReview, _ := ReviewOutbound(editPreview, caps.EvidenceRevision, editInput)
	if _, _, err := store.EnqueueReviewed(editPreview, caps.EvidenceRevision, editReview, editReview.Digest); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.RunNextCapabilityPush(ctx, CollaborationCapability, adapter, RetryPolicy{}); err != nil {
		t.Fatal(err)
	}

	second, err := store.RunCollaborationPullPage(ctx, binding.ID, 1, adapter)
	if err != nil {
		t.Fatalf("second pull err=%v", err)
	}
	if len(second) != 1 {
		t.Fatalf("edit after an already-synced create was not delivered: second pull=%+v (bug: PushCapability's sequence bump only fires on create/tombstone-transition, never on an ordinary edit)", second)
	}
}

// TestGitAdapterFirstPushDiscardsAnOrphanedCrashedAttempt reproduces finding
// #2: alignToRemote only runs `git clean -fdx` when the remote branch
// already has a tip (remoteTip != ""), so a FIRST-EVER push that crashes
// after committing locally (but before this adapter's git-push step) leaves
// an orphaned local commit on the still-unborn branch. Because the local
// branch is never reset in this case (checkout -B with no target ref is a
// no-op when already on that branch), the NEXT push's loadIndex() reads that
// orphaned commit's sidecar index as if it were confirmed remote state.
func TestGitAdapterFirstPushDiscardsAnOrphanedCrashedAttempt(t *testing.T) {
	clone := gitAdapterConformanceRepo(t)
	adapter, err := NewGitAdapter(clone, "collab", "notes")
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a first push that committed locally and then crashed before
	// `pushWithConflictDetection` ran: write a bogus sidecar index + a bogus
	// artifact, commit directly (bypassing PushCapability), and never push.
	bogusIndex := []byte(`{"schema_version":1,"sequence":99,"entries":{"bogus":{"remote_id":"bogus","binding_id":"orphan-binding","sequence":99}},"pushes":{}}` + "\n")
	namespaceDir := filepath.Join(clone, "notes")
	if err := os.MkdirAll(namespaceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(namespaceDir, ".commandem-collaboration-index.json"), bogusIndex, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(namespaceDir, "stray-crashed-artifact.md"), []byte("never reviewed"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = clone
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("checkout", "-B", "collab")
	run("add", "-A")
	run("commit", "--quiet", "-m", "orphaned pre-crash commit, never pushed")

	// Now run a REAL, legitimate push through the normal path -- the retry
	// this adapter's own crash-safety doctrine says should discard the
	// orphaned attempt, the same as it already does when remoteTip != "".
	store, _, binding, caps := (func() (*OperationsStore, *GitAdapter, Binding, Capabilities) {
		binding := Binding{
			ID:             "git-crash-binding",
			Connection:     ConnectionRef{Provider: GenericGitProvider, Account: "origin", Profile: "default"},
			LocalProjectID: "project-commandem", RemoteContainer: adapter.Repository(),
			Direction: DirectionBoth, Authority: AuthorityLocalPrimary,
			Mapping: GitAdapterMapping(),
		}
		caps := GitAdapterCapabilities()
		clock := &fakeClock{now: time.Date(2026, 10, 7, 21, 0, 0, 0, time.UTC)}
		store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), clock)
		if err := store.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile}, caps.EvidenceRevision); err != nil {
			t.Fatal(err)
		}
		return store, adapter, binding, caps
	})()

	source := testCommentSource()
	preview, err := store.Preview(source, binding.ID, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	input := allowedPrivacyInput(source.Visibility)
	input.ProviderRetention = RetentionLocalFilesystem
	review, _ := ReviewOutbound(preview, caps.EvidenceRevision, input)
	if _, _, err := store.EnqueueReviewed(preview, caps.EvidenceRevision, review, review.Digest); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, RetryPolicy{}); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(namespaceDir, ".commandem-collaboration-index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index gitSyncIndex
	if err := json.Unmarshal(raw, &index); err != nil {
		t.Fatal(err)
	}
	if _, polluted := index.Entries["bogus"]; polluted {
		t.Fatalf("orphaned pre-crash entry survived into the confirmed index: %+v", index)
	}
	if index.Sequence >= 99 {
		t.Fatalf("sequence counter inherited the orphaned attempt's value: got %d, want a fresh count starting at 1", index.Sequence)
	}
	if _, err := os.Stat(filepath.Join(namespaceDir, "stray-crashed-artifact.md")); err == nil {
		t.Fatal("stray artifact from the orphaned crashed attempt was not cleaned")
	}
}
