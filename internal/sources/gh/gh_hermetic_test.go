package gh

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
)

// This file hardens internal/sources/gh's coverage with fully hermetic
// tests: a fake `gh` script is placed ahead of the real one on PATH (the
// same pattern internal/claudebin and internal/redteam already use), and
// every state-bearing test isolates COMMANDEM_HOME to a fresh temp dir so
// it never touches the real on-disk gh_cache.json. No test here ever
// reaches the network or a real `gh`/GitHub call.

// newFakeGH writes an executable shell script named "gh" into a fresh temp
// dir and returns that dir (to prepend onto PATH). The script branches on
// $1 (the gh subcommand: "api" or "pr") and, for "pr", on the basename of
// its current directory (set via cmd.Dir in the real code) -- basename
// rather than a full-path match, because t.TempDir() can return a path
// through a symlink (e.g. macOS's /var -> /private/var) that a spawned
// shell's own $PWD resolves differently than the Go-side string.
func newFakeGH(t *testing.T, script string) string {
	t.Helper()
	bin := t.TempDir()
	path := filepath.Join(bin, "gh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// setPATH replaces PATH with exactly the given dirs, so no ambient/real
// `gh` on the test machine's PATH can ever leak into a hermetic test.
func setPATH(t *testing.T, dirs ...string) {
	t.Helper()
	t.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator)))
}

// isolateSupportDir points support.Dir() (and therefore cachePath()) at a
// fresh, empty temp dir for the duration of the test, so cache reads/writes
// never touch the real user's commandem support directory.
func isolateSupportDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("COMMANDEM_HOME", dir)
	t.Setenv("POLARIS_HOME", "")
	return dir
}

// mkdir creates and returns a named subdirectory of parent (cmd.Dir must
// exist on disk for exec to chdir into it).
func mkdir(t *testing.T, parent, name string) string {
	t.Helper()
	d := filepath.Join(parent, name)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

const fakeGHScript = `case "$1" in
  api)
    echo "octocat"
    ;;
  pr)
    case "${PWD##*/}" in
      alpha)
        echo '[{"number":1,"title":"t1","author":{"login":"octocat"},"reviewRequests":[{"login":"reviewer"}]},{"number":2,"title":"t2","author":{"login":"someone"},"reviewRequests":[{"login":"octocat"}]}]'
        ;;
      beta)
        echo '[]'
        ;;
      gamma)
        exit 1
        ;;
      *)
        exit 1
        ;;
    esac
    ;;
  *)
    exit 1
    ;;
esac
`

// --- inspect ---

func TestInspectParsesPRList(t *testing.T) {
	parent := t.TempDir()
	alpha := mkdir(t, parent, "alpha")
	setPATH(t, newFakeGH(t, fakeGHScript))

	gs, ok := inspect(context.Background(), alpha, "octocat")
	if !ok {
		t.Fatal("inspect() ok = false, want true")
	}
	if gs.OpenPRs != 2 {
		t.Errorf("OpenPRs = %d, want 2", gs.OpenPRs)
	}
	if gs.MyOpenPRs != 1 {
		t.Errorf("MyOpenPRs = %d, want 1 (pr#1 authored by octocat)", gs.MyOpenPRs)
	}
	if gs.AwaitingMyReview != 1 {
		t.Errorf("AwaitingMyReview = %d, want 1 (pr#2 requests octocat)", gs.AwaitingMyReview)
	}
	if gs.FetchedAt.IsZero() || time.Since(gs.FetchedAt) > time.Minute {
		t.Errorf("FetchedAt = %v, want a recent timestamp", gs.FetchedAt)
	}
}

func TestInspectEmptyMeSkipsTallies(t *testing.T) {
	parent := t.TempDir()
	alpha := mkdir(t, parent, "alpha")
	setPATH(t, newFakeGH(t, fakeGHScript))

	// me="" must never match an author/reviewer login, even though the
	// guard `if me != ""` is the only thing preventing a false match
	// against a PR whose author/reviewer login happens to be empty.
	gs, ok := inspect(context.Background(), alpha, "")
	if !ok {
		t.Fatal("inspect() ok = false, want true")
	}
	if gs.OpenPRs != 2 {
		t.Errorf("OpenPRs = %d, want 2 (count is independent of me)", gs.OpenPRs)
	}
	if gs.MyOpenPRs != 0 || gs.AwaitingMyReview != 0 {
		t.Errorf("with me=\"\", MyOpenPRs=%d AwaitingMyReview=%d, want 0/0", gs.MyOpenPRs, gs.AwaitingMyReview)
	}
}

func TestInspectEmptyPRList(t *testing.T) {
	parent := t.TempDir()
	beta := mkdir(t, parent, "beta")
	setPATH(t, newFakeGH(t, fakeGHScript))

	gs, ok := inspect(context.Background(), beta, "octocat")
	if !ok {
		t.Fatal("inspect() ok = false, want true for a zero-PR repo")
	}
	if gs.OpenPRs != 0 || gs.MyOpenPRs != 0 || gs.AwaitingMyReview != 0 {
		t.Errorf("gs = %+v, want all-zero", gs)
	}
}

func TestInspectCommandError(t *testing.T) {
	parent := t.TempDir()
	gamma := mkdir(t, parent, "gamma")
	setPATH(t, newFakeGH(t, fakeGHScript))

	gs, ok := inspect(context.Background(), gamma, "octocat")
	if ok {
		t.Fatal("inspect() ok = true, want false when gh exits non-zero")
	}
	if gs != (project.GHStatus{}) {
		t.Errorf("gs = %+v, want zero value on error", gs)
	}
}

func TestInspectNonRepoDirNeverFails(t *testing.T) {
	parent := t.TempDir()
	setPATH(t, newFakeGH(t, fakeGHScript))

	// A directory that was never created: cmd.Dir chdir fails before the
	// fake gh script even runs, exercising a distinct error path from a
	// script that itself exits non-zero.
	missing := filepath.Join(parent, "does-not-exist")
	gs, ok := inspect(context.Background(), missing, "octocat")
	if ok {
		t.Fatal("inspect() ok = true for a nonexistent dir, want false")
	}
	if gs != (project.GHStatus{}) {
		t.Errorf("gs = %+v, want zero value", gs)
	}
}

func TestInspectMalformedJSON(t *testing.T) {
	parent := t.TempDir()
	dir := mkdir(t, parent, "delta")
	setPATH(t, newFakeGH(t, `case "$1" in
  pr) echo 'not valid json' ;;
  *) exit 1 ;;
esac
`))

	gs, ok := inspect(context.Background(), dir, "octocat")
	if ok {
		t.Fatal("inspect() ok = true for malformed JSON, want false")
	}
	if gs != (project.GHStatus{}) {
		t.Errorf("gs = %+v, want zero value", gs)
	}
}

// --- CurrentUser ---

func TestCurrentUserParsesLogin(t *testing.T) {
	setPATH(t, newFakeGH(t, "printf '  octocat  \\n'\n"))
	if got := CurrentUser(context.Background()); got != "octocat" {
		t.Errorf("CurrentUser() = %q, want %q (trimmed)", got, "octocat")
	}
}

func TestCurrentUserErrorReturnsEmpty(t *testing.T) {
	setPATH(t, newFakeGH(t, "exit 1\n"))
	if got := CurrentUser(context.Background()); got != "" {
		t.Errorf("CurrentUser() = %q, want \"\" on gh error", got)
	}
}

func TestCurrentUserEmptyOutput(t *testing.T) {
	setPATH(t, newFakeGH(t, "printf '   \\n'\n"))
	if got := CurrentUser(context.Background()); got != "" {
		t.Errorf("CurrentUser() = %q, want \"\" for blank output", got)
	}
}

// --- Fetch ---

func TestFetchParsesMultipleDirsAndWritesCache(t *testing.T) {
	isolateSupportDir(t)
	parent := t.TempDir()
	alpha := mkdir(t, parent, "alpha")
	beta := mkdir(t, parent, "beta")
	gamma := mkdir(t, parent, "gamma")
	missing := filepath.Join(parent, "does-not-exist")
	setPATH(t, newFakeGH(t, fakeGHScript))

	dirs := []string{alpha, beta, gamma, missing}
	results := Fetch(context.Background(), dirs, "octocat")

	if len(results) != 2 {
		t.Fatalf("len(results) = %d, want 2 (alpha+beta only); got %+v", len(results), results)
	}
	if gs, ok := results[alpha]; !ok || gs.OpenPRs != 2 || gs.MyOpenPRs != 1 || gs.AwaitingMyReview != 1 {
		t.Errorf("results[alpha] = %+v, ok=%v, want OpenPRs=2 MyOpenPRs=1 AwaitingMyReview=1", gs, ok)
	}
	if gs, ok := results[beta]; !ok || gs.OpenPRs != 0 {
		t.Errorf("results[beta] = %+v, ok=%v, want zero-PR present entry", gs, ok)
	}
	if _, ok := results[gamma]; ok {
		t.Error("results[gamma] present, want absent (gh exited non-zero)")
	}
	if _, ok := results[missing]; ok {
		t.Error("results[missing] present, want absent (not a repo dir)")
	}

	// The cache written by Fetch must record every REQUESTED dir as
	// covered (gamma/missing legitimately absent from Results, but still
	// "covered" -- the whole reason CoveredDirs is tracked separately).
	c, ok := readCache()
	if !ok {
		t.Fatal("readCache() ok = false after Fetch wrote a cache")
	}
	if c.CurrentUser != "octocat" {
		t.Errorf("cache CurrentUser = %q, want %q", c.CurrentUser, "octocat")
	}
	covered := map[string]bool{}
	for _, d := range c.CoveredDirs {
		covered[d] = true
	}
	for _, d := range dirs {
		if !covered[d] {
			t.Errorf("cache CoveredDirs missing %q", d)
		}
	}
	if len(c.Results) != 2 {
		t.Errorf("cache Results len = %d, want 2", len(c.Results))
	}
}

func TestFetchServesFromCacheWithoutShellingOut(t *testing.T) {
	isolateSupportDir(t)
	parent := t.TempDir()
	alpha := mkdir(t, parent, "alpha")
	beta := mkdir(t, parent, "beta")
	setPATH(t, newFakeGH(t, fakeGHScript))

	dirs := []string{alpha, beta}
	first := Fetch(context.Background(), dirs, "octocat")

	// Yank gh off PATH entirely. If the second Fetch call still returns
	// the identical result set, it proved the cache-hit branch served it
	// without spawning a process at all.
	setPATH(t, t.TempDir())
	second := Fetch(context.Background(), dirs, "octocat")

	b1, _ := json.Marshal(first)
	b2, _ := json.Marshal(second)
	if string(b1) != string(b2) {
		t.Errorf("cached Fetch result differs from the original:\n first=%s\nsecond=%s", b1, b2)
	}
}

func TestFetchRefusesCacheOnUserMismatch(t *testing.T) {
	isolateSupportDir(t)
	parent := t.TempDir()
	alpha := mkdir(t, parent, "alpha")
	setPATH(t, newFakeGH(t, fakeGHScript))

	dirs := []string{alpha}
	Fetch(context.Background(), dirs, "octocat")

	// A different user must never be served the first user's cached
	// PR/review tallies, so this call must shell back out -- prove it by
	// pulling gh off PATH and observing an EMPTY result (inspect fails
	// with no gh available) rather than the stale cached entry.
	setPATH(t, t.TempDir())
	results := Fetch(context.Background(), dirs, "someone-else")
	if len(results) != 0 {
		t.Errorf("results = %+v, want empty (cache must not serve a different user)", results)
	}
}

func TestFetchHonorsNoCacheEnv(t *testing.T) {
	isolateSupportDir(t)
	t.Setenv("COMMANDEM_GH_NO_CACHE", "1")
	parent := t.TempDir()
	alpha := mkdir(t, parent, "alpha")
	setPATH(t, newFakeGH(t, fakeGHScript))

	Fetch(context.Background(), []string{alpha}, "octocat")
	if _, ok := readCache(); ok {
		t.Error("readCache() ok = true, want false: COMMANDEM_GH_NO_CACHE=1 must suppress writing")
	}
}

// --- Snapshot ---

func TestSnapshotServesFreshCacheWithNoGHOnPath(t *testing.T) {
	isolateSupportDir(t)
	parent := t.TempDir()
	alpha := mkdir(t, parent, "alpha")

	writeCache(ghCache{
		FetchedAt:   time.Now(),
		CurrentUser: "octocat",
		CoveredDirs: []string{alpha},
		Results:     map[string]project.GHStatus{alpha: {OpenPRs: 3}},
	})

	// No gh anywhere on PATH: if Snapshot still returns the cached
	// value, the cache-hit branch never reached exec.LookPath.
	setPATH(t, t.TempDir())
	got := Snapshot(context.Background(), []string{alpha})
	if gs, ok := got[alpha]; !ok || gs.OpenPRs != 3 {
		t.Errorf("Snapshot() = %+v, want the pre-seeded cache entry", got)
	}
}

func TestSnapshotNoGHReturnsEmpty(t *testing.T) {
	isolateSupportDir(t)
	parent := t.TempDir()
	alpha := mkdir(t, parent, "alpha")
	setPATH(t, t.TempDir()) // empty dir: gh is simply not found

	got := Snapshot(context.Background(), []string{alpha})
	if len(got) != 0 {
		t.Errorf("Snapshot() = %+v, want empty map when gh is absent", got)
	}
}

func TestSnapshotUnauthenticatedReturnsEmpty(t *testing.T) {
	isolateSupportDir(t)
	parent := t.TempDir()
	alpha := mkdir(t, parent, "alpha")
	setPATH(t, newFakeGH(t, "exit 1\n")) // gh present, but every call (incl. `api user`) fails

	got := Snapshot(context.Background(), []string{alpha})
	if len(got) != 0 {
		t.Errorf("Snapshot() = %+v, want empty map when CurrentUser fails", got)
	}
}

func TestSnapshotFetchesWhenAuthenticated(t *testing.T) {
	isolateSupportDir(t)
	parent := t.TempDir()
	alpha := mkdir(t, parent, "alpha")
	setPATH(t, newFakeGH(t, fakeGHScript))

	got := Snapshot(context.Background(), []string{alpha})
	if gs, ok := got[alpha]; !ok || gs.OpenPRs != 2 {
		t.Errorf("Snapshot() = %+v, want alpha's 2-PR result", got)
	}
}

// --- cache helpers, exercised directly ---

func TestReadCacheMissingFile(t *testing.T) {
	isolateSupportDir(t)
	if _, ok := readCache(); ok {
		t.Error("readCache() ok = true for a missing file, want false")
	}
}

func TestReadCacheCorruptJSON(t *testing.T) {
	isolateSupportDir(t)
	if err := os.WriteFile(cachePath(), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := readCache(); ok {
		t.Error("readCache() ok = true for corrupt JSON, want false")
	}
}

func TestReadCacheDisabledEnv(t *testing.T) {
	isolateSupportDir(t)
	c := ghCache{FetchedAt: time.Now(), CurrentUser: "octocat", CoveredDirs: []string{"/a"}}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GH_NO_CACHE", "1")
	if _, ok := readCache(); ok {
		t.Error("readCache() ok = true with COMMANDEM_GH_NO_CACHE=1, want false")
	}
}

func TestWriteCacheRoundTrip(t *testing.T) {
	isolateSupportDir(t)
	want := ghCache{
		FetchedAt:   time.Now().Truncate(time.Second),
		CurrentUser: "octocat",
		CoveredDirs: []string{"/a", "/b"},
		Results:     map[string]project.GHStatus{"/a": {OpenPRs: 2, MyOpenPRs: 1}},
	}
	writeCache(want)

	got, ok := readCache()
	if !ok {
		t.Fatal("readCache() ok = false after writeCache")
	}
	if !got.FetchedAt.Equal(want.FetchedAt) || got.CurrentUser != want.CurrentUser {
		t.Errorf("got = %+v, want %+v", got, want)
	}
	if len(got.CoveredDirs) != len(want.CoveredDirs) {
		t.Errorf("CoveredDirs = %v, want %v", got.CoveredDirs, want.CoveredDirs)
	}
	if gs := got.Results["/a"]; gs.OpenPRs != 2 || gs.MyOpenPRs != 1 {
		t.Errorf("Results[/a] = %+v, want OpenPRs=2 MyOpenPRs=1", gs)
	}
}

func TestWriteCacheDisabledEnvWritesNothing(t *testing.T) {
	isolateSupportDir(t)
	t.Setenv("COMMANDEM_GH_NO_CACHE", "1")
	writeCache(ghCache{FetchedAt: time.Now(), CurrentUser: "octocat"})
	if _, err := os.Stat(cachePath()); err == nil {
		t.Error("cache file exists despite COMMANDEM_GH_NO_CACHE=1")
	}
}

func TestWriteCacheNoSupportDirIsNoop(t *testing.T) {
	// No override and no $HOME: support.Dir() resolves to "", and
	// writeCache must degrade silently rather than panic on an empty path.
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("HOME", "")
	writeCache(ghCache{FetchedAt: time.Now(), CurrentUser: "octocat"})
	// Nothing to assert beyond "did not panic"; cachePath() is "" in this
	// state so there is no file to check.
}

func TestCachePathUnderSupportDir(t *testing.T) {
	dir := isolateSupportDir(t)
	want := filepath.Join(dir, "gh_cache.json")
	if got := cachePath(); got != want {
		t.Errorf("cachePath() = %q, want %q", got, want)
	}
}
