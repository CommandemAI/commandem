package git

import (
	"context"
	"testing"
)

// TestFetchAgainstPolarisRepo smoke-tests against the polaris repo
// itself. Skips if the repo isn't at the expected path. Verifies that
// branch name is populated and parsing didn't panic; doesn't assert
// dirty/ahead/behind values because those vary with local state.
func TestFetchAgainstPolarisRepo(t *testing.T) {
	const dir = "/Users/scarcrux/Code/<old-repo-name>"
	results := Fetch(context.Background(), []string{dir, "/tmp/definitely-not-a-repo"})
	if len(results) != 1 {
		t.Fatalf("expected exactly 1 git repo detected, got %d", len(results))
	}
	gs, ok := results[dir]
	if !ok {
		t.Fatal("polaris repo not in results")
	}
	if gs.Branch == "" {
		t.Error("expected non-empty branch name")
	}
	t.Logf("polaris: branch=%s ahead=%d behind=%d dirty=%t",
		gs.Branch, gs.Ahead, gs.Behind, gs.Dirty)

	// LastCommitTime should be populated for a repo with commits.
	if gs.LastCommitTime.IsZero() {
		t.Error("expected non-zero LastCommitTime for polaris repo")
	}
	t.Logf("polaris: LastCommitTime=%s", gs.LastCommitTime.Format("2006-01-02T15:04:05-07:00"))

	// DirtyFileCount should be consistent with Dirty flag.
	if !gs.Dirty && gs.DirtyFileCount != 0 {
		t.Errorf("not dirty but DirtyFileCount=%d (expected 0)", gs.DirtyFileCount)
	}
	if gs.Dirty && gs.DirtyFileCount == 0 {
		t.Error("dirty but DirtyFileCount=0 (expected >0)")
	}
	t.Logf("polaris: DirtyFileCount=%d", gs.DirtyFileCount)
}
