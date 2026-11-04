package main

// Week never waits for GitHub. PR review items come from a durable, per-project
// last-good cache under the support dir (week_pr_reviews.json) that carries its
// own age, and Week reports how current that cache is as a plain status
// (`pr_reviews`), not as a warning. After Week has answered, cmdWeek starts ONE
// detached background refresh (singleflighted by a flock) that asks gh and
// merges what it learned into the cache: a project whose lookup failed or was
// cut off keeps its last-good items and its older age, and a failed lookup is
// recorded as failed, never as "no PRs". Everything written lives in the
// support dir.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	weekPRSchema = 1
	// weekBackgroundEnv marks the detached child: it refreshes the Week caches
	// and prints nothing.
	weekBackgroundEnv = "COMMANDEM_WEEK_BG_REFRESH"

	weekPRCurrent    = "current"
	weekPRStale      = "stale"
	weekPRNotChecked = "not_checked"
)

var (
	// weekPRFreshTTL is how old the OLDEST project entry may be before the
	// whole list is called stale.
	weekPRFreshTTL = 15 * time.Minute
	// weekPRRetryAfter keeps a failing gh from being re-asked on every open.
	weekPRRetryAfter = 2 * time.Minute
	// weekPRRefreshBudget bounds the detached refresh itself.
	weekPRRefreshBudget = 90 * time.Second
	// weekPRFetch is the per-project lookup (stubbed in tests).
	weekPRFetch = fetchReviewPRsChecked
)

type weekPRProject struct {
	FetchedAt time.Time   `json:"fetched_at"`
	NoGitHub  bool        `json:"no_github,omitempty"`
	Items     []inboxItem `json:"items"`
}

type weekPRCache struct {
	SchemaVersion int                      `json:"schema_version"`
	Projects      map[string]weekPRProject `json:"projects"`
	LastAttempt   time.Time                `json:"last_attempt,omitempty"`
	LastFailed    []string                 `json:"last_failed,omitempty"`
	LastNote      string                   `json:"last_note,omitempty"`
}

// weekPRStatus is the additive `pr_reviews` field: how current the PR part of
// needs_you is. State "current" means nothing to say; anything else means the
// count may be missing PRs, and Note says why in plain words.
type weekPRStatus struct {
	State          string   `json:"state"` // current | stale | not_checked
	AgeSeconds     int64    `json:"age_seconds,omitempty"`
	CheckedProject int      `json:"checked_projects"`
	Missing        int      `json:"missing_projects,omitempty"`
	Failed         []string `json:"failed_projects,omitempty"`
	Note           string   `json:"note"`
}

func weekPRCachePath() string { return support.Path("week_pr_reviews.json") }

// loadWeekPRCache reads the cache. A corrupt file is quarantined and treated as
// empty; a newer schema is read-only (readOnly) so an older binary never
// rewrites it.
func loadWeekPRCache() (c weekPRCache, readOnly bool) {
	c = weekPRCache{SchemaVersion: weekPRSchema, Projects: map[string]weekPRProject{}}
	b, err := os.ReadFile(weekPRCachePath())
	if err != nil {
		return c, false
	}
	var f weekPRCache
	if json.Unmarshal(b, &f) != nil || f.SchemaVersion == 0 {
		_, _ = store.QuarantineCorrupt(weekPRCachePath())
		return c, false
	}
	if f.SchemaVersion > weekPRSchema {
		return c, true
	}
	if f.Projects != nil {
		c = f
	}
	return c, false
}

// weekPRProjects are the projects whose PRs Week asks about: registered,
// non-lane, with a git working tree. Workbench lanes share their base repo's
// PRs and used to cost one gh call each.
func weekPRProjects() []registry.ProjectConfig {
	configs, err := registry.Load()
	if err != nil {
		return nil
	}
	configs, _ = roadmap.SelectProjects(configs, roadmap.Options{})
	out := configs[:0:0]
	for _, c := range configs {
		if isGitRepo(c.WorkingDir) {
			out = append(out, c)
		}
	}
	return out
}

// prAgeWords is humanAge's own wording: "just now" or "3h ago".
func prAgeWords(t, now time.Time) string {
	if age := humanAge(t.UTC().Format(time.RFC3339), now); age != "" {
		return age
	}
	return "just now"
}

// readWeekPRs returns the cached PR items and how current they are. It never
// touches the network.
func readWeekPRs(now time.Time) ([]inboxItem, weekPRStatus) {
	cache, _ := loadWeekPRCache()
	expected := weekPRProjects()
	var items []inboxItem
	status := weekPRStatus{State: weekPRCurrent}
	var oldest time.Time
	for _, p := range expected {
		entry, ok := cache.Projects[p.Name]
		if !ok || entry.FetchedAt.IsZero() {
			status.Missing++
			continue
		}
		status.CheckedProject++
		if oldest.IsZero() || entry.FetchedAt.Before(oldest) {
			oldest = entry.FetchedAt
		}
		for _, it := range entry.Items {
			if !it.Created.IsZero() {
				it.Age = humanAge(it.Created.UTC().Format(time.RFC3339), now)
			}
			items = append(items, it)
		}
	}
	names := map[string]bool{}
	for _, p := range expected {
		names[p.Name] = true
	}
	for _, f := range cache.LastFailed {
		if names[f] {
			status.Failed = append(status.Failed, f)
		}
	}
	sort.Strings(status.Failed)
	switch {
	case status.CheckedProject == 0:
		status.State = weekPRNotChecked
		status.Note = "PR reviews not checked yet"
	default:
		status.AgeSeconds = int64(now.Sub(oldest).Seconds())
		var parts []string
		if now.Sub(oldest) > weekPRFreshTTL {
			status.State = weekPRStale
			parts = append(parts, "PR reviews as of "+prAgeWords(oldest, now))
		}
		if status.Missing > 0 {
			status.State = weekPRStale
			parts = append(parts, fmt.Sprintf("%d project(s) not checked yet", status.Missing))
		}
		if len(status.Failed) > 0 {
			status.State = weekPRStale
			parts = append(parts, "last refresh failed for "+strings.Join(status.Failed, ", "))
		}
		if status.State == weekPRCurrent {
			status.Note = "PR reviews checked " + prAgeWords(oldest, now)
		} else {
			status.Note = strings.Join(parts, "; ")
		}
	}
	return items, status
}

// orderPRProjects puts never-fetched projects first, then the oldest entries,
// so a capped refresh reaches the projects the last run never did (registry
// order used to drop the same late projects every time).
func orderPRProjects(projects []registry.ProjectConfig, cache weekPRCache) []registry.ProjectConfig {
	out := append([]registry.ProjectConfig(nil), projects...)
	sort.SliceStable(out, func(i, j int) bool {
		return cache.Projects[out[i].Name].FetchedAt.Before(cache.Projects[out[j].Name].FetchedAt)
	})
	return out
}

// refreshWeekPRs asks gh for every PR-capable project, oldest entry first (so a
// capped run still makes progress on projects the last run never reached), and
// merges the answers into the cache. Failed or cut-off projects keep their old
// entry. Returns false without doing anything when another refresh holds the
// lock (singleflight).
func refreshWeekPRs(ctx context.Context, now time.Time) bool {
	lockFile, err := os.OpenFile(support.Path("week_pr_refresh.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false
	}
	defer lockFile.Close()
	if ok, err := filelock.TryLock(lockFile); err != nil || !ok {
		return false
	}
	defer filelock.Unlock(lockFile)

	cache, readOnly := loadWeekPRCache()
	projects := weekPRProjects()
	projects = orderPRProjects(projects, cache)

	type answer struct {
		name  string
		prs   []reviewPR
		state prFetchState
	}
	var mu sync.Mutex
	var answers []answer
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)
	for _, p := range projects {
		p := p
		g.Go(func() error {
			prs, state := weekPRFetch(gctx, p.Name, p.WorkingDir)
			mu.Lock()
			answers = append(answers, answer{p.Name, prs, state})
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()

	var failed []string
	canceled := 0
	for _, a := range answers {
		switch a.state {
		case prFetchOK:
			cache.Projects[a.name] = weekPRProject{FetchedAt: now, Items: append([]inboxItem{}, reviewInboxItems(a.prs)...)}
		case prFetchNotGitHub:
			cache.Projects[a.name] = weekPRProject{FetchedAt: now, NoGitHub: true}
		case prFetchFailed:
			failed = append(failed, a.name)
		case prFetchCanceled:
			canceled++
		}
	}
	sort.Strings(failed)
	cache.SchemaVersion = weekPRSchema
	cache.LastAttempt = now
	cache.LastFailed = failed
	cache.LastNote = ""
	if canceled > 0 {
		cache.LastNote = fmt.Sprintf("%d project(s) not asked before the refresh deadline", canceled)
	}
	if !readOnly {
		if b, err := json.Marshal(cache); err == nil {
			_ = store.WriteAtomic(weekPRCachePath(), b, 0o600)
		}
	}
	return true
}

// runWeekBackgroundRefresh is the detached child's whole job: refresh the PR
// cache, and warm the 7-day token estimate Week only reads. It prints nothing.
func runWeekBackgroundRefresh() int {
	ctx, cancel := context.WithTimeout(context.Background(), weekPRRefreshBudget)
	defer cancel()
	now := time.Now()
	if !refreshWeekPRs(ctx, now) {
		return 0 // another refresh is already running
	}
	if _, _, unavailable := fleetTokenEstimateMode(now, true); unavailable != "" {
		fleetTokenEstimateMode(now, false)
	}
	return 0
}

// weekRefreshWanted says whether a background refresh is worth starting: the
// PR list is not current and the last attempt was not just now.
func weekRefreshWanted(status weekPRStatus, now time.Time) bool {
	if status.State == weekPRCurrent {
		return false
	}
	cache, _ := loadWeekPRCache()
	return now.Sub(cache.LastAttempt) >= weekPRRetryAfter
}
