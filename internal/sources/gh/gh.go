// Package gh contributes per-project GitHub state (open PRs, MyOpenPRs,
// AwaitingMyReview) to commandem's project view. It augments the registry
// working_dir list; each directory is inspected in its own goroutine,
// and known non-GitHub repos are skipped. Checked entry points retain
// unavailable causes without aborting readable projects.
//
// Short-TTL disk cache (phase 7, justified by measurement, not
// premature): empirically `gh` is ~85% of `commandem status` latency
// (~1.0s with gh vs ~0.15s without, 10 repos) because each repo spawns
// `gh` + a network GitHub API call. PR/review state does not change
// second-to-second, so Fetch serves a cached result while it is
// younger than the TTL (default 90s; `COMMANDEM_GH_CACHE_TTL` Go
// duration overrides, `COMMANDEM_GH_NO_CACHE=1` disables). Honest
// trade-off: PR/review changes surface up to one TTL late; in return
// warm status (and every menubar `stream` tick) drops back under the
// sub-second target and stops hammering the GitHub API.
package gh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const defaultCacheTTL = 90 * time.Second

// ghCache is the on-disk short-TTL snapshot. CoveredDirs is stored
// separately from Results because a dir legitimately absent from
// Results (not a github repo) must be distinguishable from a dir the
// cache simply didn't cover - only a superset+fresh+same-user cache
// may be served.
type ghCache struct {
	OutcomeVersion int                         `json:"outcome_version,omitempty"`
	Errors         map[string]string           `json:"errors,omitempty"`
	FetchedAt      time.Time                   `json:"fetched_at"`
	CurrentUser    string                      `json:"current_user"`
	CoveredDirs    []string                    `json:"covered_dirs"`
	Results        map[string]project.GHStatus `json:"results"`
}

func cacheDisabled() bool { return os.Getenv("COMMANDEM_GH_NO_CACHE") == "1" }

func cacheTTL() time.Duration {
	if v := os.Getenv("COMMANDEM_GH_CACHE_TTL"); v != "" {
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
// This compatibility entry point returns successful data only. Readers
// that distinguish unavailable from empty use FetchChecked.
func Fetch(ctx context.Context, workingDirs []string, currentUser string) map[string]project.GHStatus {
	data, _ := FetchChecked(ctx, workingDirs, currentUser)
	return data
}

// FetchChecked retains unavailable outcomes separately from successful empty
// PR lists and known non-GitHub skips, including when serving the source cache.
func FetchChecked(ctx context.Context, workingDirs []string, currentUser string) (map[string]project.GHStatus, map[string]string) {
	now := time.Now()
	if c, ok := readCache(); ok && c.serveable(workingDirs, currentUser, now) && c.explicitOutcomes(workingDirs) {
		out := make(map[string]project.GHStatus, len(workingDirs))
		for _, d := range workingDirs {
			if gs, ok := c.Results[d]; ok {
				out[d] = gs
			}
		}
		return out, c.errorsFor(workingDirs)
	}

	results := make(map[string]project.GHStatus, len(workingDirs))
	failures := map[string]string{}
	var mu sync.Mutex
	// Bounded fan-out: one `gh` network call per repo, capped so a large
	// registry doesn't fire 50+ GitHub API calls at once on the hot path.
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)
	for _, dir := range workingDirs {
		dir := dir
		g.Go(func() error {
			gs, ok, err := inspectChecked(gctx, dir, currentUser)
			mu.Lock()
			if ok {
				results[dir] = gs
			}
			if err != nil {
				failures[dir] = err.Error()
			}
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()

	writeCache(ghCache{
		OutcomeVersion: 1, Errors: failures,
		FetchedAt:   now,
		CurrentUser: currentUser,
		CoveredDirs: append([]string{}, workingDirs...),
		Results:     results,
	})
	return results, failures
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
	data, _ := SnapshotChecked(ctx, workingDirs)
	return data
}

func SnapshotChecked(ctx context.Context, workingDirs []string) (map[string]project.GHStatus, map[string]string) {
	now := time.Now()
	if c, ok := readCache(); ok && c.freshCovers(workingDirs, now) && c.explicitOutcomes(workingDirs) {
		out := make(map[string]project.GHStatus, len(workingDirs))
		for _, d := range workingDirs {
			if gs, ok := c.Results[d]; ok {
				out[d] = gs
			}
		}
		return out, c.errorsFor(workingDirs)
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return map[string]project.GHStatus{}, nil
	}
	me := CurrentUser(ctx)
	if me == "" { // not authenticated (or the call failed) - skip gh
		return map[string]project.GHStatus{}, nil
	}
	return FetchChecked(ctx, workingDirs, me)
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
	status, ok, _ := inspectChecked(ctx, dir, me)
	return status, ok
}

func inspectChecked(ctx context.Context, dir, me string) (project.GHStatus, bool, error) {
	cctx, cancel := context.WithTimeout(ctx, ghExecTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "gh", "pr", "list",
		"--state=open",
		"--json", "number,title,author,reviewRequests",
		"--limit", "50")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		if cctx.Err() != nil {
			return project.GHStatus{}, false, fmt.Errorf("GitHub PR lookup interrupted: %w", cctx.Err())
		}
		if noGitHubRemote(err) {
			return project.GHStatus{}, false, nil
		}
		return project.GHStatus{}, false, fmt.Errorf("GitHub PR lookup failed: %w", err)
	}
	var rows []prRow
	if err := json.Unmarshal(out, &rows); err != nil {
		log.Warnf("gh source: %s: parse error: %v", dir, err)
		return project.GHStatus{}, false, fmt.Errorf("GitHub PR report invalid: %w", err)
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
	return gs, true, nil
}

func noGitHubRemote(err error) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	stderr := strings.ToLower(string(exit.Stderr))
	for _, marker := range []string{"no git remotes", "known github host", "not a git repository"} {
		if strings.Contains(stderr, marker) {
			return true
		}
	}
	return false
}

// Old caches recorded failed lookups as covered absence without a cause. Reuse
// only complete successes from that format; new outcomes explicitly separate
// failures from known non-GitHub skips.
func (c *ghCache) explicitOutcomes(dirs []string) bool {
	if c.OutcomeVersion == 1 {
		return true
	}
	for _, dir := range dirs {
		if _, ok := c.Results[dir]; !ok {
			return false
		}
	}
	return true
}

func (c *ghCache) errorsFor(dirs []string) map[string]string {
	out := map[string]string{}
	for _, dir := range dirs {
		if cause := c.Errors[dir]; cause != "" {
			out[dir] = cause
		}
	}
	return out
}
