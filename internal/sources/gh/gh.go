// Package gh contributes per-project GitHub state (open PRs, MyOpenPRs,
// AwaitingMyReview) to polaris's project view. It augments the registry
// working_dir list; each directory is inspected in its own goroutine,
// and non-github repos or auth failures are silently skipped so one
// bad repo doesn't kill the fan-out.
//
// Short-TTL disk cache (phase 7, justified by measurement, not
// premature): empirically `gh` is ~85% of `polaris status` latency
// (~1.0s with gh vs ~0.15s without, 10 repos) because each repo spawns
// `gh` + a network GitHub API call. PR/review state does not change
// second-to-second, so Fetch serves a cached result while it is
// younger than the TTL (default 90s; `POLARIS_GH_CACHE_TTL` Go
// duration overrides, `POLARIS_GH_NO_CACHE=1` disables). Honest
// trade-off: PR/review changes surface up to one TTL late; in return
// warm status (and every menubar `stream` tick) drops back under the
// sub-second target and stops hammering the GitHub API.
package gh

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/example-org/private-repo/internal/log"
	"github.com/example-org/private-repo/internal/project"
	"github.com/example-org/private-repo/internal/sources"
	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

const defaultCacheTTL = 90 * time.Second

// ghCache is the on-disk short-TTL snapshot. CoveredDirs is stored
// separately from Results because a dir legitimately absent from
// Results (not a github repo) must be distinguishable from a dir the
// cache simply didn't cover - only a superset+fresh+same-user cache
// may be served.
type ghCache struct {
	FetchedAt   time.Time                   `json:"fetched_at"`
	CurrentUser string                      `json:"current_user"`
	CoveredDirs []string                    `json:"covered_dirs"`
	Results     map[string]project.GHStatus `json:"results"`
}

func cacheDisabled() bool { return os.Getenv("POLARIS_GH_NO_CACHE") == "1" }

func cacheTTL() time.Duration {
	if v := os.Getenv("POLARIS_GH_CACHE_TTL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return defaultCacheTTL
}

func cachePath() string { return support.Path("gh_cache.json") }

func readCache() (*ghCache, bool) {
	if cacheDisabled() {
		return nil, false
	}
	b, err := os.ReadFile(cachePath())
	if err != nil {
		return nil, false
	}
	var c ghCache
	if json.Unmarshal(b, &c) != nil {
		return nil, false
	}
	return &c, true
}

// freshCovers reports whether the cache is within TTL and covers
// every requested dir. No user check - the read fast path (Snapshot)
// must not need a network user lookup just to validate the cache; on
// a single-user machine the cached user is stable, and the user-match
// guard only matters at write time (serveable).
func (c *ghCache) freshCovers(dirs []string, now time.Time) bool {
	ttl := cacheTTL()
	if ttl == 0 || now.Sub(c.FetchedAt) >= ttl {
		return false
	}
	set := make(map[string]struct{}, len(c.CoveredDirs))
	for _, d := range c.CoveredDirs {
		set[d] = struct{}{}
	}
	for _, d := range dirs {
		if _, ok := set[d]; !ok {
			return false
		}
	}
	return true
}

// serveable is freshCovers plus a same-user guard, used when the
// caller already knows the user (Fetch's own cache check) so a cache
// written for a different gh account is never served.
func (c *ghCache) serveable(dirs []string, user string, now time.Time) bool {
	return c.CurrentUser == user && c.freshCovers(dirs, now)
}

func writeCache(c ghCache) {
	if cacheDisabled() || support.Dir() == "" {
		return
	}
	b, err := json.Marshal(c)
	if err != nil {
		return
	}
	_ = store.WriteAtomic(cachePath(), b, 0o644) // best-effort cache; stale data just means a slower next fetch
}

// Fetch inspects each working_dir; for those that are GitHub-hosted
// git repos, runs `gh pr list --state=open --json ...` and returns the
// parsed state keyed by working_dir. Pass the current gh user (from
// CurrentUser) so per-PR author + reviewer counts can be tallied.
//
// Per-repo errors are logged to stderr and skipped, not returned, so
// a single broken repo doesn't kill the whole fan-out.
func Fetch(ctx context.Context, workingDirs []string, currentUser string) map[string]project.GHStatus {
	now := time.Now()
	if c, ok := readCache(); ok && c.serveable(workingDirs, currentUser, now) {
		out := make(map[string]project.GHStatus, len(workingDirs))
		for _, d := range workingDirs {
			if gs, ok := c.Results[d]; ok {
				out[d] = gs
			}
		}
		return out
	}

	results := make(map[string]project.GHStatus, len(workingDirs))
	var mu sync.Mutex
	// Bounded fan-out: one `gh` network call per repo, capped so a large
	// registry doesn't fire 50+ GitHub API calls at once on the hot path.
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)
	for _, dir := range workingDirs {
		dir := dir
		g.Go(func() error {
			gs, ok := inspect(gctx, dir, currentUser)
			if !ok {
				return nil
			}
			mu.Lock()
			results[dir] = gs
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()

	writeCache(ghCache{
		FetchedAt:   now,
		CurrentUser: currentUser,
		CoveredDirs: append([]string{}, workingDirs...),
		Results:     results,
	})
	return results
}

// Snapshot is the single cached entry point for the gh contribution
// (status + matchProject use only this). Fast path: a fresh cache
// covering these dirs is served with ZERO `gh` spawns and ZERO
// network - the whole point, since gh is otherwise ~85% of status
// latency. Slow path: one `gh api user` resolves the user AND doubles
// as the auth check (so the old separate `gh auth status` network
// call is gone), then the normal fan-out refreshes the cache. An
// empty map (gh absent / unauthed) is returned, which callers already
// treat as "no gh data".
func Snapshot(ctx context.Context, workingDirs []string) map[string]project.GHStatus {
	now := time.Now()
	if c, ok := readCache(); ok && c.freshCovers(workingDirs, now) {
		out := make(map[string]project.GHStatus, len(workingDirs))
		for _, d := range workingDirs {
			if gs, ok := c.Results[d]; ok {
				out[d] = gs
			}
		}
		return out
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return map[string]project.GHStatus{}
	}
	me := CurrentUser(ctx)
	if me == "" { // not authenticated (or the call failed) - skip gh
		return map[string]project.GHStatus{}
	}
	return Fetch(ctx, workingDirs, me)
}

// CurrentUser returns the gh-authenticated user login (e.g., "Scarcrux"),
// or "" if gh isn't authed or the call fails. Cheaper than a full
// `gh auth status` parse: one API call returning a single field.
// ghExecTimeout caps any single gh invocation. The parent ctx in a
// stream/daemon context never expires, so without this a hung gh (network
// stall, an auth prompt) blocks the tick's fan-out indefinitely. Mirrors
// git.go's gitStatusTimeout.
const ghExecTimeout = 10 * time.Second

func CurrentUser(ctx context.Context) string {
	cctx, cancel := context.WithTimeout(ctx, ghExecTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "gh", "api", "user", "--jq", ".login")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

type prRow struct {
	Number         int            `json:"number"`
	Title          string         `json:"title"`
	Author         ghUserOrTeam   `json:"author"`
	ReviewRequests []ghUserOrTeam `json:"reviewRequests"`
}

type ghUserOrTeam struct {
	Login string `json:"login"`
}

func inspect(ctx context.Context, dir, me string) (project.GHStatus, bool) {
	cctx, cancel := context.WithTimeout(ctx, ghExecTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "gh", "pr", "list",
		"--state=open",
		"--json", "number,title,author,reviewRequests",
		"--limit", "50")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		// Most common reasons: not a github repo, no remote, auth scope
		// missing. Silently skip — polaris doesn't want to spam stderr
		// for every non-github project in the working set.
		return project.GHStatus{}, false
	}
	var rows []prRow
	if err := json.Unmarshal(out, &rows); err != nil {
		log.Warnf("gh source: %s: parse error: %v", dir, err)
		return project.GHStatus{}, false
	}
	gs := project.GHStatus{FetchedAt: time.Now()}
	for _, pr := range rows {
		gs.OpenPRs++
		if me != "" && pr.Author.Login == me {
			gs.MyOpenPRs++
		}
		if me != "" {
			for _, rr := range pr.ReviewRequests {
				if rr.Login == me {
					gs.AwaitingMyReview++
					break
				}
			}
		}
	}
	return gs, true
}
