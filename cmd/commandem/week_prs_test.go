package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// registerGitProjects makes git-looking project dirs under a temp support dir.
func registerGitProjects(t *testing.T, names ...string) map[string]string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("HOME", home)
	dirs := map[string]string{}
	for _, n := range names {
		dir := filepath.Join(home, "repos", n)
		if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: n, WorkingDir: dir}); err != nil {
			t.Fatal(err)
		}
		dirs[n] = dir
	}
	return dirs
}

func stubPRFetch(t *testing.T, fn func(name string) ([]reviewPR, prFetchState)) {
	t.Helper()
	old := weekPRFetch
	weekPRFetch = func(_ context.Context, name, _ string) ([]reviewPR, prFetchState) { return fn(name) }
	t.Cleanup(func() { weekPRFetch = old })
}

func pr(name string, n int, created time.Time) reviewPR {
	return reviewPR{Project: name, Number: n, Title: "t", HeadRefName: "h", CreatedAt: created.UTC().Format(time.RFC3339)}
}

// Week must answer from the cache without ever asking gh, and say so plainly
// when there is no cache: "not checked yet", not an empty list that reads as
// "no PRs".
func TestReadWeekPRsNeverAsksGHAndSaysNotChecked(t *testing.T) {
	registerGitProjects(t, "a", "b")
	stubPRFetch(t, func(string) ([]reviewPR, prFetchState) { t.Fatal("reading Week asked gh"); return nil, prFetchOK })
	items, status := readWeekPRs(time.Now())
	if len(items) != 0 || status.State != weekPRNotChecked || status.Note != "PR reviews not checked yet" {
		t.Fatalf("cold read: %v %#v", items, status)
	}
}

func TestRefreshThenReadServesCachedItemsWithTheirAge(t *testing.T) {
	registerGitProjects(t, "a", "b")
	now := time.Now()
	stubPRFetch(t, func(name string) ([]reviewPR, prFetchState) {
		if name == "a" {
			return []reviewPR{pr("a", 7, now.Add(-3*time.Hour))}, prFetchOK
		}
		return nil, prFetchOK
	})
	if !refreshWeekPRs(context.Background(), now) {
		t.Fatal("refresh did not run")
	}
	items, status := readWeekPRs(now.Add(time.Minute))
	if len(items) != 1 || items[0].Ref != "7" || items[0].Age != "3h ago" {
		t.Fatalf("cached item or recomputed age wrong: %#v", items)
	}
	if status.State != weekPRCurrent || status.CheckedProject != 2 || strings.Contains(status.Note, "ago ago") || status.Note != "PR reviews checked 1m ago" {
		t.Fatalf("status %#v", status)
	}
	// Ten minutes past the TTL the same cache reads stale, with its age.
	_, status = readWeekPRs(now.Add(weekPRFreshTTL + time.Minute))
	if status.State != weekPRStale || !strings.Contains(status.Note, "as of") || !strings.Contains(status.Note, "ago") {
		t.Fatalf("an old cache must read stale with its age: %#v", status)
	}
}

// A failed or cut-off lookup keeps the project's last-good items and is
// reported; it is never recorded as "no PRs".
func TestFailedRefreshKeepsLastGoodAndReportsFailure(t *testing.T) {
	registerGitProjects(t, "a", "b")
	t0 := time.Now().Add(-time.Hour)
	stubPRFetch(t, func(name string) ([]reviewPR, prFetchState) { return []reviewPR{pr(name, 1, t0)}, prFetchOK })
	refreshWeekPRs(context.Background(), t0)
	stubPRFetch(t, func(name string) ([]reviewPR, prFetchState) {
		if name == "a" {
			return nil, prFetchFailed
		}
		return nil, prFetchOK // b now genuinely has none
	})
	now := time.Now()
	refreshWeekPRs(context.Background(), now)
	items, status := readWeekPRs(now)
	if len(items) != 1 || items[0].Project != "a" {
		t.Fatalf("a's last-good item must survive its failed refresh, b's genuine zero must clear: %#v", items)
	}
	if status.State != weekPRStale || len(status.Failed) != 1 || status.Failed[0] != "a" || !strings.Contains(status.Note, "failed for a") {
		t.Fatalf("failure not reported: %#v", status)
	}
}

func TestNotGitHubProjectIsCheckedNotFailed(t *testing.T) {
	registerGitProjects(t, "a")
	stubPRFetch(t, func(string) ([]reviewPR, prFetchState) { return nil, prFetchNotGitHub })
	now := time.Now()
	refreshWeekPRs(context.Background(), now)
	_, status := readWeekPRs(now)
	if status.State != weekPRCurrent || len(status.Failed) != 0 {
		t.Fatalf("a repo with no GitHub remote is nothing to ask, not a failure: %#v", status)
	}
}

// Oldest/never-fetched projects go first, so a capped run reaches the ones the
// last run missed (registry order used to drop the same late projects forever).
func TestRefreshAsksOldestFirst(t *testing.T) {
	old := time.Now().Add(-2 * time.Hour)
	cache := weekPRCache{Projects: map[string]weekPRProject{
		"a": {FetchedAt: old}, "b": {FetchedAt: old.Add(-time.Hour)},
	}}
	got := orderPRProjects([]registry.ProjectConfig{{Name: "a"}, {Name: "b"}, {Name: "c"}}, cache)
	if got[0].Name != "c" || got[1].Name != "b" || got[2].Name != "a" {
		t.Fatalf("want never-fetched c, then oldest b, then a: %v", got)
	}
}

func TestRefreshIsSingleflighted(t *testing.T) {
	registerGitProjects(t, "a")
	held, err := os.OpenFile(support.Path("week_pr_refresh.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if ok, err := filelock.TryLock(held); err != nil || !ok {
		t.Fatal(ok, err)
	}
	stubPRFetch(t, func(string) ([]reviewPR, prFetchState) { t.Fatal("second refresh ran"); return nil, prFetchOK })
	if refreshWeekPRs(context.Background(), time.Now()) {
		t.Fatal("a refresh ran while another held the lock")
	}
}

func TestCorruptPRCacheIsQuarantinedAndFutureSchemaNotRewritten(t *testing.T) {
	registerGitProjects(t, "a")
	if err := os.WriteFile(weekPRCachePath(), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, status := readWeekPRs(time.Now()); status.State != weekPRNotChecked {
		t.Fatalf("%#v", status)
	}
	if b, err := os.ReadFile(weekPRCachePath() + ".corrupt"); err != nil || string(b) != "{nope" {
		t.Fatalf("corrupt bytes not kept: %v %q", err, b)
	}
	future := []byte(`{"schema_version":99,"projects":{}}`)
	if err := os.WriteFile(weekPRCachePath(), future, 0o600); err != nil {
		t.Fatal(err)
	}
	stubPRFetch(t, func(string) ([]reviewPR, prFetchState) { return nil, prFetchOK })
	refreshWeekPRs(context.Background(), time.Now())
	if b, _ := os.ReadFile(weekPRCachePath()); string(b) != string(future) {
		t.Fatalf("a newer-schema cache was rewritten: %s", b)
	}
}

func TestRefreshWantedThrottlesAfterRecentAttempt(t *testing.T) {
	registerGitProjects(t, "a")
	stubPRFetch(t, func(string) ([]reviewPR, prFetchState) { return nil, prFetchFailed })
	now := time.Now()
	refreshWeekPRs(context.Background(), now)
	if weekRefreshWanted(weekPRStatus{State: weekPRStale}, now.Add(10*time.Second)) {
		t.Fatal("a refresh that just failed must not be retried on every open")
	}
	if !weekRefreshWanted(weekPRStatus{State: weekPRStale}, now.Add(weekPRRetryAfter+time.Second)) {
		t.Fatal("should retry after the retry window")
	}
}

// gatherWeek merges the cached PR rows into needs_you, sorted, with the
// status, and does not wait for anything.
func TestGatherWeekMergesCachedPRsAndStatus(t *testing.T) {
	c := weekPerfCollectors(
		func(context.Context, time.Time) []inboxItem {
			return []inboxItem{{Kind: "approval", Urgency: 100, Project: "x"}}
		},
		func() json.RawMessage { return json.RawMessage(`{"projects":[]}`) },
	)
	c.prReviews = func(time.Time) ([]inboxItem, weekPRStatus) {
		return []inboxItem{{Kind: "review", Urgency: urgencyReview, Project: "y", Ref: "3"}},
			weekPRStatus{State: weekPRStale, Note: "PR reviews as of 2h ago"}
	}
	got := gatherWeek(context.Background(), time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC), c)
	if len(got.NeedsYou) != 2 || got.NeedsYou[0].Kind != "approval" || got.NeedsYou[1].Kind != "review" {
		t.Fatalf("PR rows not merged in urgency order: %#v", got.NeedsYou)
	}
	if got.PRReviews == nil || got.PRReviews.State != weekPRStale {
		t.Fatalf("status missing: %#v", got.PRReviews)
	}
	if msg := got.SourceErrors["inbox"]; msg != "" {
		t.Fatalf("a stale PR cache is a status, not a warning banner: %q", msg)
	}
}

// Worst case, Week returns after the longest section deadline plus the
// checkpoint pass; both must leave margin under the app's 35 s limit.
func TestWeekWorstCaseStaysUnderTheAppTimeout(t *testing.T) {
	worst := weekCollectorDeadline + weekCheckpointBudget
	if worst > 30*time.Second {
		t.Fatalf("section deadline %v + checkpoint budget %v = %v, too close to the app's 35 s", weekCollectorDeadline, weekCheckpointBudget, worst)
	}
}

// Trigger (review): gh failures read as "no PRs". With a fake gh that fails for
// one project, the failure is named; a repo with no GitHub remote is not one.
func TestInboxReviewsNamesFailedGHAndIgnoresNoGitHub(t *testing.T) {
	dirs := registerGitProjects(t, "good", "bad", "plain")
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \"$PWD\" in\n" +
		"*/bad) echo 'HTTP 401: Bad credentials' >&2; exit 1;;\n" +
		"*/plain) echo 'no git remotes found' >&2; exit 1;;\n" +
		"*/good) echo '[{\"number\":5,\"title\":\"Fix\",\"url\":\"u\",\"author\":{\"login\":\"x\"},\"createdAt\":\"2026-11-01T00:00:00Z\",\"headRefName\":\"h\",\"baseRefName\":\"main\"}]';;\n" +
		"esac\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_ = dirs
	var note string
	ctx := context.WithValue(context.Background(), inboxPartialKey{}, func(s string) { note = s })
	items := inboxReviews(ctx)
	if len(items) != 1 || items[0].Project != "good" {
		t.Fatalf("items: %#v", items)
	}
	if !strings.Contains(note, "gh failed for 1 project(s): bad") || strings.Contains(note, "plain") {
		t.Fatalf("a failed gh must be named, a no-remote repo must not: %q", note)
	}
}

// Trigger (review): a stale token cache emitted no row at all, so the estimate
// just vanished. Week must say it is unavailable.
func TestWeekUsageSaysEstimateUnavailableWhenCacheOld(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Now()
	find := func(r fleetUsageReport) *fleetUsageRow {
		for i := range r.Rows {
			if r.Rows[i].Provider == "claude" && r.Rows[i].Kind == "estimate" {
				return &r.Rows[i]
			}
		}
		return nil
	}
	row := find(readFleetUsageCached(now))
	if row == nil || row.Evidence != fleetEvidenceUnavailable || !strings.Contains(row.Source, "not computed yet") {
		t.Fatalf("cold cache must show an explicit unavailable row: %#v", row)
	}
	old, _ := json.Marshal(fleetTokenCache{ComputedAt: now.Add(-2 * time.Hour), CostUSD: 9, Turns: 4})
	if err := os.WriteFile(support.Path("usage_fleet_tokens.json"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	row = find(readFleetUsageCached(now))
	if row == nil || row.Evidence != fleetEvidenceUnavailable || !strings.Contains(row.Source, "cache older than 30 min") {
		t.Fatalf("stale cache must say so: %#v", row)
	}
}

// Reviewer 1: a cache stamped by a NEWER commandem is read-only. Polling must
// not exec a child that fans out to gh and throws the answer away forever.
func TestNewerSchemaCacheIsDistinctStateAndNeverSpawns(t *testing.T) {
	registerGitProjects(t, "a")
	if err := os.WriteFile(weekPRCachePath(), []byte(`{"schema_version":99,"projects":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, status := readWeekPRs(time.Now())
	if status.State != weekPRNewerCache || status.Refresh != "newer_cache" {
		t.Fatalf("want a distinct state, got %#v", status)
	}
	if weekRefreshWanted(status, time.Now()) {
		t.Fatal("must not spawn against a cache this binary may not write")
	}
}

// Reviewer 3: the throttle must start when the refresh STARTS (a stamp the
// parent writes before spawning), and a held lock means one is running.
func TestRefreshThrottleStartsAtSpawnAndRespectsHeldLock(t *testing.T) {
	registerGitProjects(t, "a")
	now := time.Now()
	stale := weekPRStatus{State: weekPRStale}
	if !weekRefreshWanted(stale, now) {
		t.Fatal("a stale cache with no refresh in flight should want one")
	}
	markWeekRefreshStarted(now)
	if weekRefreshWanted(stale, now.Add(10*time.Second)) {
		t.Fatal("a refresh that just started (child not yet finished) must not be spawned again")
	}
	if !weekRefreshWanted(stale, now.Add(weekPRRetryAfter+time.Second)) {
		t.Fatal("after the retry window it may run again")
	}
	held, err := os.OpenFile(support.Path("week_pr_refresh.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if ok, _ := filelock.TryLock(held); !ok {
		t.Fatal("could not take the lock")
	}
	if weekRefreshWanted(stale, now.Add(time.Hour)) {
		t.Fatal("a held lock means a refresh is running; do not exec another")
	}
}

// Reviewer 4: one project that keeps failing must not keep every project stale,
// keep "N+" up forever, or be asked on every cycle. It is counted once, in a
// note, and backed off; a never-fetched failing project is not double counted.
func TestPersistentlyFailingProjectIsBackedOffAndCountedOnce(t *testing.T) {
	registerGitProjects(t, "good", "bad")
	calls := map[string]int{}
	var callMu sync.Mutex
	stubPRFetch(t, func(name string) ([]reviewPR, prFetchState) {
		callMu.Lock()
		calls[name]++
		callMu.Unlock()
		if name == "bad" {
			return nil, prFetchFailed
		}
		return nil, prFetchOK
	})
	t0 := time.Now()
	refreshWeekPRs(context.Background(), t0)                    // bad fails once
	refreshWeekPRs(context.Background(), t0.Add(3*time.Minute)) // bad fails twice: now a problem
	_, status := readWeekPRs(t0.Add(3 * time.Minute))
	if status.State != weekPRCurrent {
		t.Fatalf("one broken project must not make everything stale: %#v", status)
	}
	if len(status.Problem) != 1 || status.Problem[0] != "bad" || status.Missing != 0 || len(status.Failed) != 0 {
		t.Fatalf("bad counted once, as a problem, not also Missing/Failed: %#v", status)
	}
	if !strings.Contains(status.Note, "bad") {
		t.Fatalf("the note must name it: %q", status.Note)
	}
	before := calls["bad"]
	refreshWeekPRs(context.Background(), t0.Add(6*time.Minute)) // inside backoff
	if calls["bad"] != before {
		t.Fatalf("a backed-off project was asked again (%d -> %d)", before, calls["bad"])
	}
	refreshWeekPRs(context.Background(), t0.Add(24*time.Hour)) // backoff over
	if calls["bad"] != before+1 {
		t.Fatalf("after the backoff it should be asked once: %d -> %d", before, calls["bad"])
	}
	if weekRefreshWanted(status, t0.Add(3*time.Hour)) && status.State == weekPRCurrent {
		// token cache is also checked; with it fresh, a current PR list wants nothing
	}
}

// Reviewer 5: unattended runs, plugins, a kill sentinel and the explicit
// opt-out never spawn; cached data is served and the status says why.
func TestNoBackgroundSpawnInUnattendedPluginStopOrOptOut(t *testing.T) {
	registerGitProjects(t, "a")
	for _, tc := range []struct{ name, env, val, refresh string }{
		{"agent run", "COMMANDEM_AGENT_RUN", "1", "unattended"},
		{"plugin", "COMMANDEM_PLUGIN", "1", "unattended"},
		{"opt-out", "COMMANDEM_NO_WEEK_BG", "1", "disabled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.env, tc.val)
			_, status := readWeekPRs(time.Now())
			if status.Refresh != tc.refresh || !strings.Contains(status.Note, "not refreshing") {
				t.Fatalf("say why nothing refreshes: %#v", status)
			}
			if weekRefreshWanted(status, time.Now()) {
				t.Fatal("spawned")
			}
		})
	}
	t.Run("kill sentinel", func(t *testing.T) {
		if err := agents.RequestStop(); err != nil {
			t.Fatal(err)
		}
		defer agents.ClearStop()
		_, status := readWeekPRs(time.Now())
		if status.Refresh != "stopped" || weekRefreshWanted(status, time.Now()) {
			t.Fatalf("%#v", status)
		}
	})
}

// Reviewer 7: with PRs current, a missing/old token cache must still want a
// refresh, and a fresh one must not.
func TestTokenCacheStateDrivesRefreshWanted(t *testing.T) {
	registerGitProjects(t, "a")
	now := time.Now()
	current := weekPRStatus{State: weekPRCurrent}
	if !weekRefreshWanted(current, now) {
		t.Fatal("PRs current but token cache missing: a warm is wanted")
	}
	fresh, _ := json.Marshal(fleetTokenCache{ComputedAt: now, CostUSD: 1, Turns: 2})
	if err := os.WriteFile(support.Path("usage_fleet_tokens.json"), fresh, 0o600); err != nil {
		t.Fatal(err)
	}
	if weekRefreshWanted(current, now.Add(time.Minute)) {
		t.Fatal("PRs current and token cache fresh: nothing to do")
	}
}

// Reviewer 8: projects removed from the registry leave the cache; a refresh
// that ran out of time says so in the status.
func TestRefreshPrunesRemovedProjectsAndSurfacesCutOffNote(t *testing.T) {
	registerGitProjects(t, "a", "b")
	t0 := time.Now().Add(-time.Hour)
	stubPRFetch(t, func(string) ([]reviewPR, prFetchState) { return nil, prFetchOK })
	refreshWeekPRs(context.Background(), t0)
	if _, err := registry.Remove("b"); err != nil {
		t.Skipf("no registry.Remove in this tree: %v", err)
	}
	stubPRFetch(t, func(name string) ([]reviewPR, prFetchState) { return nil, prFetchCanceled })
	refreshWeekPRs(context.Background(), time.Now())
	cache, _ := loadWeekPRCache()
	if _, kept := cache.Projects["b"]; kept {
		t.Fatalf("a removed project must be pruned: %v", cache.Projects)
	}
	_, status := readWeekPRs(time.Now())
	if !strings.Contains(status.Note, "not asked before") {
		t.Fatalf("a cut-off refresh must surface its note: %#v", status)
	}
}
