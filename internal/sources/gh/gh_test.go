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
	gs, ok := results[dir]
	if !ok {
		t.Fatal("polaris repo not in results — expected gh to detect github remote")
	}
	t.Logf("polaris repo: %d open, %d mine, %d awaiting review",
		gs.OpenPRs, gs.MyOpenPRs, gs.AwaitingMyReview)
}
