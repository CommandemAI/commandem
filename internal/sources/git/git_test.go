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
	const dir = "/Users/scarcrux/Documents/Shared/polaris"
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
}
