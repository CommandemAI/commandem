package collabsync

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestGitAdapterPullDeliversAnEditAfterTheInitialCreate(t *testing.T) {
	adapter, source, _ := shippingGitSeed(t)
	binding := shippingGitBinding(adapter)
	first, err := adapter.PullCapability(context.Background(), CapabilityPullRequest{Binding: binding, Limit: 10})
	if err != nil || len(first.Events) != 1 {
		t.Fatalf("first pull=%+v err=%v", first, err)
	}
	source.Body = "edited after the initial sync"
	source.Revision = "comment-edit"
	if _, err := adapter.PushCapability(context.Background(), shippingReviewedGitRequest(t, adapter, source, OperationEdit)); err != nil {
		t.Fatal(err)
	}
	second, err := adapter.PullCapability(context.Background(), CapabilityPullRequest{Binding: binding, Limit: 10, Cursor: first.NextCursor})
	if err != nil || len(second.Events) != 1 {
		t.Fatalf("second pull=%+v err=%v", second, err)
	}
	var change RemoteChange
	if err := json.Unmarshal(second.Events[0].Payload, &change); err != nil || change.Source.Body != source.Body {
		t.Fatal("edit body was not delivered")
	}
}

func TestGitAdapterFirstPushDiscardsAnOrphanedCrashedAttempt(t *testing.T) {
	clone := gitAdapterConformanceRepo(t)
	adapter, err := NewGitAdapter(clone, "collab", "notes")
	if err != nil {
		t.Fatal(err)
	}
	git, release, err := adapter.ensureOwnedWorkspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	namespaceDir := adapter.namespacePath()
	if err := os.MkdirAll(namespaceDir, 0o700); err != nil {
		release()
		t.Fatal(err)
	}
	bogusIndex := []byte(`{"schema_version":1,"sequence":99,"entries":{"bogus":{"remote_id":"bogus","binding_id":"orphan-binding","sequence":99}},"pushes":{}}` + "\n")
	if err := os.WriteFile(filepath.Join(namespaceDir, gitSyncIndexName), bogusIndex, 0o600); err != nil {
		release()
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(namespaceDir, "stray-crashed-artifact.md"), []byte("never reviewed"), 0o600); err != nil {
		release()
		t.Fatal(err)
	}
	for _, args := range [][]string{{"checkout", "-B", "collab"}, {"add", "-A"}, {"commit", "--quiet", "-m", "orphaned pre-crash commit"}} {
		if _, err := git.run(context.Background(), gitSyncCommandTimeout, args...); err != nil {
			release()
			t.Fatal(err)
		}
	}
	release()
	if _, err := adapter.PushCapability(context.Background(), shippingReviewedGitRequest(t, adapter, testCommentSource(), OperationCreate)); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(namespaceDir, gitSyncIndexName))
	if err != nil {
		t.Fatal(err)
	}
	var index gitSyncIndex
	if json.Unmarshal(raw, &index) != nil || index.Sequence != 1 {
		t.Fatalf("orphan sequence retained: %s", raw)
	}
	if _, exists := index.Entries["bogus"]; exists {
		t.Fatal("orphan entry retained")
	}
	if _, err := os.Stat(filepath.Join(namespaceDir, "stray-crashed-artifact.md")); !os.IsNotExist(err) {
		t.Fatal("orphan file retained")
	}
}
