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

	"github.com/CommandemAI/commandem/internal/agents"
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
	// weekNoBackgroundEnv is the explicit opt-out (the e2e harness sets it).
	weekNoBackgroundEnv = "COMMANDEM_NO_WEEK_BG"

	weekPRCurrent    = "current"
	weekPRStale      = "stale"
	weekPRNotChecked = "not_checked"
	weekPRNewerCache = "newer_cache"

	// weekPRProblemAfter consecutive failures make a project a "problem": it
	// no longer makes the whole list stale and is asked on a backoff.
	weekPRProblemAfter = 2
)

var (
	// weekPRFreshTTL is how old the OLDEST healthy project entry may be before
	// the whole list is called stale.
	weekPRFreshTTL = 15 * time.Minute
	// weekPRRetryAfter keeps a failing gh from being re-asked on every open,
	// counted from when a refresh STARTS.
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

// weekPRFailure counts consecutive failed lookups for one project.
type weekPRFailure struct {
	Count       int       `json:"count"`
	LastAttempt time.Time `json:"last_attempt"`
}

type weekPRCache struct {
	SchemaVersion int                      `json:"schema_version"`
	Projects      map[string]weekPRProject `json:"projects"`
	Failing       map[string]weekPRFailure `json:"failing,omitempty"`
	LastAttempt   time.Time                `json:"last_attempt,omitempty"`
	LastNote      string                   `json:"last_note,omitempty"`
}

// weekPRStatus is the additive `pr_reviews` field: how current the PR part of
// needs_you is. State "current" means nothing to say about the count; anything
// else means it may be missing PRs, and Note says why in plain words. Problem
// projects (repeated failures) are listed once and do not make it stale.
type weekPRStatus struct {
	State          string   `json:"state"` // current | stale | not_checked | newer_cache
	AgeSeconds     int64    `json:"age_seconds,omitempty"`
	CheckedProject int      `json:"checked_projects"`
	Missing        int      `json:"missing_projects,omitempty"`
	Failed         []string `json:"failed_projects,omitempty"`  // failed once: retried, makes the list stale
	Problem        []string `json:"problem_projects,omitempty"` // failing repeatedly: backed off, noted, not stale
	Refresh        string   `json:"refresh,omitempty"`          // why no background refresh: unattended | stopped | disabled | newer_cache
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
func weekPRProjects() ([]registry.ProjectConfig, error) {
	configs, invalid, err := registry.LoadFromCollect(registry.Dir())
	if err != nil {
		return nil, err
	}
	if len(invalid) > 0 {
		return nil, fmt.Errorf("project registry is incomplete (%d invalid registration(s)); run commandem doctor", len(invalid))
	}
	configs, _ = roadmap.SelectProjects(configs, roadmap.Options{})
	out := configs[:0:0]
	for _, c := range configs {
		if isGitRepo(c.WorkingDir) {
			out = append(out, c)
		}
	}
	return out, nil
}

// weekRefreshBlocked says why a background refresh must not start, "" if none:
// an unattended agent run or plugin must not leave a network-calling process
// behind, a `commandem kill` sentinel stops new work, and the opt-out is explicit.
func weekRefreshBlocked() string {
	switch {
	case os.Getenv(weekNoBackgroundEnv) == "1":
		return "disabled"
	case os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1":
		return "unattended"
	case agents.StopRequested():
		return "stopped"
	}
	return ""
}

var weekRefreshBlockedWords = map[string]string{
	"disabled":       "background refresh disabled",
	"unattended":     "unattended run or plugin",
	"stopped":        "stop requested",
	"newer_cache":    "cache written by a newer commandem",
	"registry_error": "project registry unavailable",
}

// prAgeWords is humanAge's own wording: "just now" or "3h ago".
func prAgeWords(t, now time.Time) string {
	if age := humanAge(t.UTC().Format(time.RFC3339), now); age != "" {
		return age
	}
	return "just now"
}

// prBackoff is how long a failing project is left alone: 5 min doubling per
// consecutive failure, capped at 6 h.
func prBackoff(count int) time.Duration {
	d := 5 * time.Minute
	for i := 0; i < count && d < 6*time.Hour; i++ {
		d *= 2
	}
	if d > 6*time.Hour {
		d = 6 * time.Hour
	}
	return d
}

// readWeekPRs returns the cached PR items and how current they are. It never
// touches the network.
func readWeekPRs(now time.Time) ([]inboxItem, weekPRStatus) {
	cache, readOnly := loadWeekPRCache()
	expected, registryErr := weekPRProjects()
	if registryErr != nil {
		// The current scope is unknown. Keep the last successfully selected
		// project set rather than claiming no projects/no reviews.
		var names []string
		for name := range cache.Projects {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			expected = append(expected, registry.ProjectConfig{Name: name})
		}
	}
	var items []inboxItem
	status := weekPRStatus{State: weekPRCurrent}
	var oldest time.Time
	var parts []string
	for _, p := range expected {
		entry, have := cache.Projects[p.Name]
		have = have && !entry.FetchedAt.IsZero()
		fail := cache.Failing[p.Name]
		problem := fail.Count >= weekPRProblemAfter
		if have {
			for _, it := range entry.Items {
				if !it.Created.IsZero() {
					it.Age = humanAge(it.Created.UTC().Format(time.RFC3339), now)
				}
				items = append(items, it)
			}
		}
		switch {
		case problem:
			status.Problem = append(status.Problem, p.Name)
		case fail.Count > 0:
			status.Failed = append(status.Failed, p.Name)
			if have {
				status.CheckedProject++
			}
		case !have:
			status.Missing++
		default:
			status.CheckedProject++
			if oldest.IsZero() || entry.FetchedAt.Before(oldest) {
				oldest = entry.FetchedAt
			}
		}
	}
	sort.Strings(status.Failed)
	sort.Strings(status.Problem)
	switch {
	case len(expected) == 0:
		status.Note = "No projects to check for PR reviews"
	case status.CheckedProject == 0 && len(status.Problem) < len(expected) && !readOnly:
		status.State = weekPRNotChecked
		parts = append(parts, "PR reviews not checked yet")
	default:
		if !oldest.IsZero() {
			status.AgeSeconds = int64(now.Sub(oldest).Seconds())
			if now.Sub(oldest) > weekPRFreshTTL {
				status.State = weekPRStale
				parts = append(parts, "PR reviews as of "+prAgeWords(oldest, now))
			}
		}
		if status.Missing > 0 {
			status.State = weekPRStale
			parts = append(parts, fmt.Sprintf("%d project(s) not checked yet", status.Missing))
		}
		if len(status.Failed) > 0 {
			status.State = weekPRStale
			parts = append(parts, "last refresh failed for "+strings.Join(status.Failed, ", "))
		}
		if status.State == weekPRCurrent && !oldest.IsZero() {
			parts = append(parts, "PR reviews checked "+prAgeWords(oldest, now))
		}
	}
	if len(status.Problem) > 0 {
		parts = append(parts, "PR lookup keeps failing for "+strings.Join(status.Problem, ", ")+" (using their last good data)")
	}
	if cache.LastNote != "" {
		parts = append(parts, cache.LastNote)
	}
	if registryErr != nil {
		status.State = weekPRStale
		status.Refresh = "registry_error"
		status.Note = ""
		parts = append(parts, "PR project registry unavailable; using last good cached reviews: "+registryErr.Error())
	}
	if readOnly {
		status.State = weekPRNewerCache
		status.Refresh = "newer_cache"
	} else if blocked := weekRefreshBlocked(); blocked != "" && status.Refresh == "" {
		status.Refresh = blocked
	}
	if status.Refresh != "" {
		parts = append(parts, "not refreshing ("+weekRefreshBlockedWords[status.Refresh]+")")
	}
	if status.Note == "" {
		status.Note = strings.Join(parts, "; ")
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

func weekRefreshLock() (*os.File, bool) {
	f, err := os.OpenFile(support.Path("week_pr_refresh.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false
	}
	if ok, err := filelock.TryLock(f); err != nil || !ok {
		f.Close()
		return nil, false
	}
	return f, true
}

// refreshWeekPRs takes the singleflight lock and refreshes the PR cache.
// Returns false without doing anything when another refresh holds the lock.
func refreshWeekPRs(ctx context.Context, now time.Time) bool {
	lock, ok := weekRefreshLock()
	if !ok {
		return false
	}
	defer lock.Close()
	defer filelock.Unlock(lock)
	refreshWeekPRsLocked(ctx, now)
	return true
}

// refreshWeekPRsLocked (lock held by the caller) asks gh for every PR-capable
// project, oldest entry first, skipping projects in failure backoff, and merges
// the answers into the cache. A failed or cut-off project keeps its last-good
// entry; a failure is counted per project; projects no longer registered are
// pruned.
func refreshWeekPRsLocked(ctx context.Context, now time.Time) {
	cache, readOnly := loadWeekPRCache()
	if cache.Failing == nil {
		cache.Failing = map[string]weekPRFailure{}
	}
	all, registryErr := weekPRProjects()
	if registryErr != nil {
		return
	}
	registered := map[string]bool{}
	for _, p := range all {
		registered[p.Name] = true
	}
	for name := range cache.Projects {
		if !registered[name] {
			delete(cache.Projects, name)
		}
	}
	for name := range cache.Failing {
		if !registered[name] {
			delete(cache.Failing, name)
		}
	}
	var projects []registry.ProjectConfig
	for _, p := range orderPRProjects(all, cache) {
		if f := cache.Failing[p.Name]; f.Count >= weekPRProblemAfter && now.Sub(f.LastAttempt) < prBackoff(f.Count) {
			continue // backed off: asked again once its backoff has passed
		}
		projects = append(projects, p)
	}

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

	canceled := 0
	for _, a := range answers {
		switch a.state {
		case prFetchOK:
			cache.Projects[a.name] = weekPRProject{FetchedAt: now, Items: append([]inboxItem{}, reviewInboxItems(a.prs)...)}
			delete(cache.Failing, a.name)
		case prFetchNotGitHub:
			cache.Projects[a.name] = weekPRProject{FetchedAt: now, NoGitHub: true, Items: []inboxItem{}}
			delete(cache.Failing, a.name)
		case prFetchFailed:
			f := cache.Failing[a.name]
			cache.Failing[a.name] = weekPRFailure{Count: f.Count + 1, LastAttempt: now}
		case prFetchCanceled:
			canceled++
		}
	}
	cache.SchemaVersion = weekPRSchema
	cache.LastAttempt = now
	cache.LastNote = ""
	if canceled > 0 {
		cache.LastNote = fmt.Sprintf("%d project(s) not asked before the refresh deadline", canceled)
	}
	if !readOnly {
		if b, err := json.Marshal(cache); err == nil {
			_ = store.WriteAtomic(weekPRCachePath(), b, 0o600)
		}
	}
}

// runWeekBackgroundRefresh is the detached child's whole job, all under the one
// singleflight lock and one deadline: refresh the PR cache when it is wanted,
// and warm the 7-day token estimate Week only reads when that is stale. It
// prints nothing.
func runWeekBackgroundRefresh() int {
	if weekRefreshBlocked() != "" {
		return 0
	}
	if _, ro := loadWeekPRCache(); ro {
		return 0
	}
	if dir := support.Dir(); dir != "" {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return 0 // the support dir is gone (e.g. a test home was cleaned up): do not recreate it
		}
	}
	lock, ok := weekRefreshLock()
	if !ok {
		return 0 // another refresh is already running
	}
	defer lock.Close()
	defer filelock.Unlock(lock)
	ctx, cancel := context.WithTimeout(context.Background(), weekPRRefreshBudget)
	defer cancel()
	now := time.Now()
	if _, status := readWeekPRs(now); status.State != weekPRCurrent || len(status.Problem) > 0 {
		refreshWeekPRsLocked(ctx, now)
	}
	if _, _, unavailable := fleetTokenEstimateMode(now, true); unavailable != "" && ctx.Err() == nil {
		// tokens.Build takes no context; bound it by abandoning it at the
		// deadline (the process exits right after).
		done := make(chan struct{})
		go func() { fleetTokenEstimateMode(now, false); close(done) }()
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
	return 0
}

// markWeekRefreshStarted stamps the moment a refresh is spawned, so the retry
// throttle counts from the START and not from when the child finishes.
func markWeekRefreshStarted(now time.Time) {
	_ = store.WriteAtomic(support.Path("week_pr_refresh.started"), []byte(now.UTC().Format(time.RFC3339Nano)), 0o600)
}

func weekRefreshStartedAt() time.Time {
	b, err := os.ReadFile(support.Path("week_pr_refresh.started"))
	if err != nil {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(b)))
	return t
}

// weekRefreshWanted says whether to start a background refresh now: something
// to refresh (the PR list is not current, or the token estimate cache is
// missing or old), nothing blocking it, none started in the last retry window,
// and none holding the lock.
func weekRefreshWanted(status weekPRStatus, now time.Time) bool {
	if status.Refresh != "" || weekRefreshBlocked() != "" {
		return false
	}
	prNeeded := status.State != weekPRCurrent
	_, _, tokenStale := fleetTokenEstimateMode(now, true)
	if !prNeeded && tokenStale == "" {
		return false
	}
	if started := weekRefreshStartedAt(); !started.IsZero() && now.Sub(started) < weekPRRetryAfter {
		return false
	}
	cache, _ := loadWeekPRCache()
	if !cache.LastAttempt.IsZero() && now.Sub(cache.LastAttempt) < weekPRRetryAfter {
		return false
	}
	if lock, ok := weekRefreshLock(); ok { // free: nothing is running
		lock.Close()
		return true
	}
	return false
}
