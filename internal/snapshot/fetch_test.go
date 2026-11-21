package snapshot

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/vulnscan"
)

// minimalPATH points PATH at real /usr/bin:/bin only (pgrep lives there) so
// vscode's fail-closed probe still runs, while deliberately excluding
// /opt/homebrew/bin -- the only place `gh` and `git` live on this machine --
// so ghIsOnPath() is false and no real network call can happen.
const minimalPATH = "/usr/bin:/bin"

// writeFakeBin drops an executable shell script named `name` into a fresh
// temp dir and returns that dir, for prepending onto PATH so a source
// package's exec.LookPath/exec.Command finds our fake instead of a real
// network-calling binary.
func writeFakeBin(t *testing.T, name, script string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
	return dir
}

// --- ghIsOnPath ---

func TestGhIsOnPathFalseWhenAbsent(t *testing.T) {
	t.Setenv("PATH", minimalPATH)
	if ghIsOnPath() {
		t.Error("ghIsOnPath() = true with gh excluded from PATH")
	}
}

func TestGhIsOnPathTrueWhenPresent(t *testing.T) {
	bin := writeFakeBin(t, "gh", "exit 0")
	t.Setenv("PATH", bin+":"+minimalPATH)
	if !ghIsOnPath() {
		t.Error("ghIsOnPath() = false with a fake gh on PATH")
	}
}

// --- fanoutTimeout ---

func TestFanoutTimeoutDefault(t *testing.T) {
	t.Setenv("COMMANDEM_SNAPSHOT_TIMEOUT", "")
	if got := fanoutTimeout(); got != defaultFanoutTimeout {
		t.Errorf("fanoutTimeout() = %v, want default %v", got, defaultFanoutTimeout)
	}
}

func TestFanoutTimeoutFromEnv(t *testing.T) {
	t.Setenv("COMMANDEM_SNAPSHOT_TIMEOUT", "5s")
	if got := fanoutTimeout(); got != 5*time.Second {
		t.Errorf("fanoutTimeout() = %v, want 5s", got)
	}
}

func TestFanoutTimeoutInvalidFallsBackToDefault(t *testing.T) {
	t.Setenv("COMMANDEM_SNAPSHOT_TIMEOUT", "not-a-duration")
	if got := fanoutTimeout(); got != defaultFanoutTimeout {
		t.Errorf("fanoutTimeout() = %v, want default on unparseable value", got)
	}
}

func TestFanoutTimeoutNonPositiveFallsBackToDefault(t *testing.T) {
	for _, v := range []string{"0s", "-5s"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv("COMMANDEM_SNAPSHOT_TIMEOUT", v)
			if got := fanoutTimeout(); got != defaultFanoutTimeout {
				t.Errorf("fanoutTimeout() = %v, want default for %q", got, v)
			}
		})
	}
}

func TestFetchFreshRegistryAvailability(t *testing.T) {
	for _, tc := range []struct {
		name      string
		setup     func(*testing.T, string)
		wantError string
	}{
		{name: "missing registry"},
		{name: "empty registry", setup: func(t *testing.T, dir string) {
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "unreadable registry", setup: func(t *testing.T, dir string) {
			if err := os.WriteFile(dir, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, wantError: "read registry dir"},
		{name: "invalid registrations", setup: func(t *testing.T, dir string) {
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "broken.toml"), []byte("[broken"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, wantError: "broken.toml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
			t.Setenv("PATH", minimalPATH)
			if tc.setup != nil {
				tc.setup(t, registry.Dir())
			}

			snap, err := FetchFresh(context.Background())
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("FetchFresh error = %v, want %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if snap.Projects == nil || len(snap.Projects) != 0 {
				t.Fatalf("expected an explicit empty project list, got %#v", snap.Projects)
			}
		})
	}
}

// --- FetchFresh: basic pipeline, every augmentation source degrades to
// empty data cleanly (none of git/gh/claude/vscode has anything to report),
// and the result still warms the cache. This is the "source-level error (or
// absence) must not take down the whole fetch" contract the nine cmd
// consumers rely on.

func registerProject(t *testing.T, name, workingDir string) {
	t.Helper()
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: workingDir}); err != nil {
		t.Fatalf("Register(%s): %v", name, err)
	}
}

func TestFetchFreshBasicPipelineDegradesCleanly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", minimalPATH) // no gh, no real git on PATH -- git source only
	// needs a filesystem stat, so this does not block the git source.

	registerProject(t, "API", filepath.Join(home, "api")) // not a git repo, not even created
	registerProject(t, "Web", filepath.Join(home, "web"))

	snap, err := FetchFresh(context.Background())
	if err != nil {
		t.Fatalf("FetchFresh: %v", err)
	}
	if len(snap.Projects) != 2 {
		t.Fatalf("Projects = %d, want 2", len(snap.Projects))
	}
	if snap.Offline {
		t.Error("Offline should be false when gh is simply absent (not installed != offline)")
	}
	for _, p := range snap.Projects {
		if p.Git != nil || p.GH != nil || p.Claude != nil || p.VSCodeOpen {
			t.Errorf("project %s should have degraded to no source data, got Git=%v GH=%v Claude=%v VSCodeOpen=%v",
				p.Name, p.Git, p.GH, p.Claude, p.VSCodeOpen)
		}
	}

	// The fresh fetch must have warmed the snapshot cache for subsequent
	// cache-first callers.
	cached := cache.Read(5 * time.Second)
	if cached == nil || len(cached.Projects) != 2 {
		t.Fatalf("FetchFresh did not warm the cache: %+v", cached)
	}
}

// --- FetchFresh: cache bypass ---
//
// FetchFresh must ignore whatever is already cached (even a fresh,
// within-TTL entry) and report the REAL registry's current state, then
// overwrite the cache with that fresh result -- the "Fetch is cache-first,
// FetchFresh never is" contract the `stream` loop depends on.

func TestFetchFreshBypassesExistingCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", minimalPATH)

	// A fresh, perfectly valid cache entry for a project that no longer
	// matches the registry.
	if err := cache.Write(&cache.Entry{
		Projects: []project.Project{{Name: "ghost", WorkingDir: "/ghost"}},
	}); err != nil {
		t.Fatalf("seed cache.Write: %v", err)
	}

	registerProject(t, "RealProject", filepath.Join(home, "real"))

	snap, err := FetchFresh(context.Background())
	if err != nil {
		t.Fatalf("FetchFresh: %v", err)
	}
	if len(snap.Projects) != 1 || snap.Projects[0].Name != "RealProject" {
		t.Fatalf("FetchFresh served the stale cache instead of the registry: %+v", snap.Projects)
	}

	// The cache must now reflect the fresh fetch, so a subsequent
	// cache-first Fetch() picks up "RealProject", not "ghost".
	again, err := Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(again.Projects) != 1 || again.Projects[0].Name != "RealProject" {
		t.Fatalf("Fetch after FetchFresh served stale data: %+v", again.Projects)
	}
}

// --- Fetch: cache miss / invalidation fall through to FetchFresh ---

func TestFetchFallsThroughToFetchFreshWhenCacheAbsent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", minimalPATH)
	// No cache.Write call at all -- cache.Read must miss on a missing file.

	registerProject(t, "FreshOnly", filepath.Join(home, "fresh-only"))

	snap, err := Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(snap.Projects) != 1 || snap.Projects[0].Name != "FreshOnly" {
		t.Fatalf("Fetch with no cache file should fall through to FetchFresh, got %+v", snap.Projects)
	}
}

func TestFetchFallsThroughToFetchFreshWhenCacheExpired(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", minimalPATH)

	// Write a cache entry directly (bypassing cache.Write's auto-stamping)
	// with a Timestamp well past Fetch's 5s TTL, holding data that must
	// NOT be served.
	stale := cache.Entry{
		Projects:  []project.Project{{Name: "expired", WorkingDir: "/expired"}},
		Timestamp: time.Now().Add(-1 * time.Minute),
	}
	raw, err := json.Marshal(stale)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WriteAtomic(cache.Path(), raw, 0o644); err != nil {
		t.Fatalf("seed expired cache: %v", err)
	}

	registerProject(t, "Current", filepath.Join(home, "current"))

	snap, err := Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(snap.Projects) != 1 || snap.Projects[0].Name != "Current" {
		t.Fatalf("Fetch should have invalidated the expired cache and fetched fresh, got %+v", snap.Projects)
	}
}

// --- FetchFresh: offline detection ---
//
// "gh not installed" and "gh installed but failing" must be distinguishable:
// only the latter is Offline.

func TestFetchFreshNotOfflineWhenGHAbsent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", minimalPATH) // no gh at all

	registerProject(t, "Solo", filepath.Join(home, "solo"))

	snap, err := FetchFresh(context.Background())
	if err != nil {
		t.Fatalf("FetchFresh: %v", err)
	}
	if snap.Offline {
		t.Error("Offline should stay false when gh is simply not installed")
	}
}

func TestFetchFreshOfflineWhenGHFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_GH_NO_CACHE", "1")
	failingGH := writeFakeBin(t, "gh", "exit 1") // installed, but every call fails (unauthed/offline)
	t.Setenv("PATH", failingGH+":"+minimalPATH)

	registerProject(t, "Solo", filepath.Join(home, "solo"))

	snap, err := FetchFresh(context.Background())
	if err != nil {
		t.Fatalf("FetchFresh: %v", err)
	}
	if !snap.Offline {
		t.Error("Offline should be true when gh is on PATH but every call fails")
	}
	if len(snap.GHData) != 0 {
		t.Errorf("GHData = %+v, want empty (no stale cache to fall back to)", snap.GHData)
	}
}

// TestFetchFreshOfflineServesStaleGHCache exercises the full online -> offline
// transition: a first fetch with a working `gh` populates real GH data and
// warms the snapshot cache; a second fetch with `gh` now failing everywhere
// must flag Offline AND fall back to serving the still-recent (within 24h)
// cached GH data rather than blanking it.
func TestFetchFreshOfflineServesStaleGHCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_GH_NO_CACHE", "1") // force every call through the real exec, not gh's own cache

	// gh needs a real directory to run `gh pr list` in (cmd.Dir).
	repoDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	registerProject(t, "Repo", repoDir)

	workingGH := writeFakeBin(t, "gh", `case "$*" in
  *"api user"*) echo "faker" ;;
  *"pr list"*) echo '[{"number":1,"title":"t","author":{"login":"other"},"reviewRequests":[{"login":"faker"}]}]' ;;
esac`)
	t.Setenv("PATH", workingGH+":"+minimalPATH)

	online, err := FetchFresh(context.Background())
	if err != nil {
		t.Fatalf("FetchFresh (online): %v", err)
	}
	if online.Offline {
		t.Fatal("first fetch (working gh) should not be flagged offline")
	}
	if got := online.GHData[repoDir]; got.OpenPRs != 1 || got.AwaitingMyReview != 1 {
		t.Fatalf("online GHData[%s] = %+v, want OpenPRs=1 AwaitingMyReview=1", repoDir, got)
	}

	failingGH := writeFakeBin(t, "gh", "exit 1")
	t.Setenv("PATH", failingGH+":"+minimalPATH)

	offline, err := FetchFresh(context.Background())
	if err != nil {
		t.Fatalf("FetchFresh (offline): %v", err)
	}
	if !offline.Offline {
		t.Fatal("second fetch (failing gh) should be flagged offline")
	}
	got := offline.GHData[repoDir]
	if got.OpenPRs != 1 || got.AwaitingMyReview != 1 {
		t.Fatalf("offline GHData[%s] = %+v, want the stale cached OpenPRs=1 AwaitingMyReview=1", repoDir, got)
	}
}

// --- mergeVulnState ---

func TestMergeVulnState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := vulnscan.SaveState(vulnscan.VulnState{
		SchemaVersion: 1,
		Projects: map[string]vulnscan.ProjectVulns{
			"Vulnerable": {
				Counts:  vulnscan.Counts{Critical: 1, High: 2, Total: 3},
				Skipped: false,
			},
			"Clean": {Counts: vulnscan.Counts{}},
		},
	}); err != nil {
		t.Fatalf("SaveState: %v", err)
	}

	projects := []project.Project{{Name: "Vulnerable"}, {Name: "Clean"}, {Name: "NeverScanned"}}
	mergeVulnState(projects)

	v := projects[0].Vuln
	if v == nil || v.Critical != 1 || v.High != 2 || v.Total != 3 {
		t.Errorf("Vulnerable.Vuln = %+v, want Critical=1 High=2 Total=3", v)
	}
	if c := projects[1].Vuln; c == nil || c.Total != 0 {
		t.Errorf("Clean.Vuln = %+v, want a zero-count (but present) record", c)
	}
	if projects[2].Vuln != nil {
		t.Errorf("NeverScanned.Vuln = %+v, want nil (never scanned)", projects[2].Vuln)
	}
}

func TestMergeVulnStateNoScansIsNoOp(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no vulnscan.json at all
	projects := []project.Project{{Name: "A"}}
	mergeVulnState(projects)
	if projects[0].Vuln != nil {
		t.Errorf("Vuln = %+v, want nil with no recorded scans", projects[0].Vuln)
	}
}

// --- mergeBoardCounts ---

func TestMergeBoardCounts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s, err := board.Open()
	if err != nil {
		t.Fatalf("board.Open: %v", err)
	}
	if _, err := s.Post(board.Message{From: "Web", To: "API", Body: "ping", Kind: board.KindNote}); err != nil {
		t.Fatalf("Post direct: %v", err)
	}
	if _, err := s.Post(board.Message{From: "API", To: board.ToAll, Body: "heads up", Kind: board.KindStatus}); err != nil {
		t.Fatalf("Post broadcast: %v", err)
	}

	projects := []project.Project{{Name: "API"}, {Name: "Web"}, {Name: "Idle"}}
	mergeBoardCounts(projects)

	// API: the direct note from Web (1) + does NOT count its own broadcast.
	if projects[0].BoardUnread != 1 {
		t.Errorf("API.BoardUnread = %d, want 1 (the direct note; not its own broadcast)", projects[0].BoardUnread)
	}
	// Web: the broadcast from API counts as inbound (1); the direct note it
	// sent itself does not.
	if projects[1].BoardUnread != 1 {
		t.Errorf("Web.BoardUnread = %d, want 1 (API's broadcast)", projects[1].BoardUnread)
	}
	// Idle: only the broadcast reaches it.
	if projects[2].BoardUnread != 1 {
		t.Errorf("Idle.BoardUnread = %d, want 1 (the broadcast)", projects[2].BoardUnread)
	}
}

func TestMergeBoardCountsNoBoardIsNoOp(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no board/ dir created at all
	projects := []project.Project{{Name: "A"}}
	mergeBoardCounts(projects)
	if projects[0].BoardUnread != 0 {
		t.Errorf("BoardUnread = %d, want 0 with no board posts", projects[0].BoardUnread)
	}
}

func TestMergeBoardCountsEmptyProjectsIsNoOp(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mergeBoardCounts(nil) // must not panic on an empty project list
}

// --- stallParseFloorDur ---

func TestStallParseFloorDurDefaultUsesCap(t *testing.T) {
	t.Setenv("COMMANDEM_STALL_WINDOW", "") // default 30m stall window -> MinStallWindow 15m > the 2m cap
	if got := stallParseFloorDur(); got != stallParseFloorCap {
		t.Errorf("stallParseFloorDur() = %v, want the %v cap", got, stallParseFloorCap)
	}
}

func TestStallParseFloorDurFollowsSmallStallWindow(t *testing.T) {
	t.Setenv("COMMANDEM_STALL_WINDOW", "1m") // MinStallWindow = 30s, below the 2m cap
	want := 30 * time.Second
	if got := stallParseFloorDur(); got != want {
		t.Errorf("stallParseFloorDur() = %v, want %v (below the cap)", got, want)
	}
}

// --- measureTokenBudgets ---

func TestMeasureTokenBudgetsWritesCache(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 9, 26, 12, 0, 0, 0, time.UTC)
	configs := []registry.ProjectConfig{{Name: "alpha", WorkingDir: "/does/not/exist", BudgetTokensWeek: 1000}}
	fp := tokenBudgetFingerprint(configs)

	got := measureTokenBudgets(configs, fp, now)
	if got.Fingerprint != fp {
		t.Errorf("Fingerprint = %q, want %q", got.Fingerprint, fp)
	}
	if !got.MeasuredAt.Equal(now.UTC()) {
		t.Errorf("MeasuredAt = %v, want %v", got.MeasuredAt, now.UTC())
	}

	// A subsequent read of the cache file it wrote must round-trip the
	// same fingerprint and be servable by readTokenBudgetCache.
	cached, ok := readTokenBudgetCache(fp, now)
	if !ok {
		t.Fatal("readTokenBudgetCache miss right after measureTokenBudgets wrote it")
	}
	if cached.Fingerprint != fp {
		t.Errorf("cached.Fingerprint = %q, want %q", cached.Fingerprint, fp)
	}
}

// --- scopeToWorkspace ---

func TestScopeToWorkspacePassThroughWhenNoneActive(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_WORKSPACE", "")
	projects := []project.Project{{Name: "A"}, {Name: "B"}}
	got := scopeToWorkspace(projects)
	if len(got) != 2 {
		t.Errorf("scopeToWorkspace with no active workspace = %+v, want both projects unchanged", got)
	}
}

func TestScopeToWorkspaceFiltersToActiveMembers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	raw, err := json.Marshal(map[string]any{
		"schema_version": 1,
		"active":         "solo",
		"workspaces":     []map[string]any{{"name": "solo", "projects": []string{"A"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WriteAtomic(support.Path("workspaces.json"), raw, 0o644); err != nil {
		t.Fatalf("seed workspaces.json: %v", err)
	}
	t.Setenv("COMMANDEM_WORKSPACE", "solo")

	got := scopeToWorkspace([]project.Project{{Name: "A"}, {Name: "B"}})
	if len(got) != 1 || got[0].Name != "A" {
		t.Errorf("scopeToWorkspace with active workspace 'solo' (members=[A]) = %+v, want only A", got)
	}
}
