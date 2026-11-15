package gh

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
)

// TestFetchAgainstPolarisRepo verifies the gh source against the
// commandem repo itself. Requires explicit live opt-in and authentication.
func TestFetchAgainstPolarisRepo(t *testing.T) {
	if os.Getenv("COMMANDEM_LIVE_GITHUB") != "1" {
		t.Skip("set COMMANDEM_LIVE_GITHUB=1 to make a real authenticated GitHub call")
	}
	if _, err := exec.LookPath("gh"); err != nil {
		t.Skip("gh not available")
	}
	me := CurrentUser(context.Background())
	if me == "" {
		t.Skip("gh CurrentUser returned empty")
	}
	t.Logf("authenticated as %s", me)
	// Use the current working directory (the package dir, a real checkout
	// when tests run from a clone) rather than a hardcoded author path, so
	// `go test ./...` passes on any machine. The deterministic invariant
	// below (a non-repo path never appears) holds regardless of gh state.
	dir, _ := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	repoDir := strings.TrimSpace(string(dir))
	if repoDir == "" {
		repoDir = "." // degrade gracefully if not in a checkout
	}
	results := Fetch(context.Background(), []string{repoDir, "/tmp/definitely-not-a-repo"}, me)

	// Deterministic invariant: a non-repo path is never in results,
	// regardless of network/gh state. This is the assertion that
	// belongs in a pre-commit-gated, possibly-offline suite.
	if _, present := results["/tmp/definitely-not-a-repo"]; present {
		t.Error("non-repo path must not appear in gh results")
	}

	// Whether the commandem repo itself appears depends on live `gh pr
	// list` succeeding (network, rate limits, zero-PR edge cases) —
	// that's not a deterministic property, so it's informational, not
	// a hard failure. Hard-asserting it made this test flaky and
	// violated the local-only-tests principle.
	if gs, ok := results[repoDir]; ok {
		t.Logf("repo: %d open, %d mine, %d awaiting review",
			gs.OpenPRs, gs.MyOpenPRs, gs.AwaitingMyReview)
	} else {
		t.Logf("repo not in results (gh pr list did not succeed for it " +
			"this run — acceptable, source degrades gracefully)")
	}
}

func TestCacheServeable(t *testing.T) {
	now := time.Now()
	base := ghCache{
		FetchedAt:   now.Add(-30 * time.Second),
		CurrentUser: "me",
		CoveredDirs: []string{"/a", "/b", "/c"},
		Results:     map[string]project.GHStatus{"/a": {OpenPRs: 1}},
	}
	// Fresh, same user, requested ⊆ covered -> serve.
	if !base.serveable([]string{"/a", "/b"}, "me", now) {
		t.Error("fresh superset-cache should be serveable")
	}
	// A requested dir NOT covered -> refuse (absence is ambiguous).
	if base.serveable([]string{"/a", "/zzz"}, "me", now) {
		t.Error("must refuse when a requested dir is uncovered")
	}
	// Different user -> refuse (PR/review tallies are per-user).
	if base.serveable([]string{"/a"}, "someone-else", now) {
		t.Error("must refuse on user mismatch")
	}
	// Stale beyond TTL -> refuse.
	stale := base
	stale.FetchedAt = now.Add(-10 * time.Minute)
	if stale.serveable([]string{"/a"}, "me", now) {
		t.Error("must refuse when older than TTL")
	}
}

func TestCacheTTLEnv(t *testing.T) {
	t.Setenv("COMMANDEM_GH_CACHE_TTL", "5s")
	if got := cacheTTL(); got != 5*time.Second {
		t.Errorf("ttl = %v want 5s", got)
	}
	t.Setenv("COMMANDEM_GH_CACHE_TTL", "garbage")
	if got := cacheTTL(); got != defaultCacheTTL {
		t.Errorf("bad duration must fall back to default, got %v", got)
	}
	// TTL of 0 disables serving even on a brand-new cache.
	t.Setenv("COMMANDEM_GH_CACHE_TTL", "0s")
	c := ghCache{FetchedAt: time.Now(), CurrentUser: "me",
		CoveredDirs: []string{"/a"}}
	if c.serveable([]string{"/a"}, "me", time.Now()) {
		t.Error("ttl=0 must never serve from cache")
	}
}
