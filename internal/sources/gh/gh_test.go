package gh

import (
	"context"
	"testing"
)

// TestFetchAgainstPolarisRepo verifies the gh source against the
// polaris repo itself. Skips if gh isn't authenticated.
func TestFetchAgainstPolarisRepo(t *testing.T) {
	if !Available() {
		t.Skip("gh not available / not authenticated")
	}
	me := CurrentUser(context.Background())
	if me == "" {
		t.Skip("gh CurrentUser returned empty")
	}
	t.Logf("authenticated as %s", me)
	dir := "/Users/scarcrux/Documents/Shared/polaris"
	results := Fetch(context.Background(), []string{dir, "/tmp/definitely-not-a-repo"}, me)

	// Deterministic invariant: a non-repo path is never in results,
	// regardless of network/gh state. This is the assertion that
	// belongs in a pre-commit-gated, possibly-offline suite.
	if _, present := results["/tmp/definitely-not-a-repo"]; present {
		t.Error("non-repo path must not appear in gh results")
	}

	// Whether the polaris repo itself appears depends on live `gh pr
	// list` succeeding (network, rate limits, zero-PR edge cases) —
	// that's not a deterministic property, so it's informational, not
	// a hard failure. Hard-asserting it made this test flaky and
	// violated the local-only-tests principle.
	if gs, ok := results[dir]; ok {
		t.Logf("polaris repo: %d open, %d mine, %d awaiting review",
			gs.OpenPRs, gs.MyOpenPRs, gs.AwaitingMyReview)
	} else {
		t.Logf("polaris repo not in results (gh pr list did not succeed " +
			"for it this run — acceptable, source degrades gracefully)")
	}
}
