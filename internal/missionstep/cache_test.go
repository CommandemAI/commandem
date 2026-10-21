package missionstep

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLandCacheHitsSkipGitLogOnUnchangedHead(t *testing.T) {
	dir := newLandRepo(t)
	landCommit(t, dir, "a.txt", "1", "feat: x\n\nMission: m-30000001")

	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	before := landScanCalls.Load()

	c := LoadLandCache()
	land1, branch1, _ := c.Resolve("proj", dir)
	if _, ok := land1["m-30000001"]; !ok {
		t.Fatalf("first Resolve should find the trailer via a real git log: %+v", land1)
	}
	if branch1 != "main" {
		t.Fatalf("branch1 = %q, want main", branch1)
	}
	if got := landScanCalls.Load() - before; got != 1 {
		t.Fatalf("expected exactly 1 LandEvidenceSet call for a cold cache, got %d", got)
	}

	// Same repo, HEAD unchanged: the cache must answer from memory without
	// a second git log -- proven by the spy counter, not by inference from
	// an identical-looking answer (which a bug could also produce).
	land2, branch2, _ := c.Resolve("proj", dir)
	if branch2 != branch1 {
		t.Fatalf("branch2 = %q, want %q (cached)", branch2, branch1)
	}
	if sha, ok := land2["m-30000001"]; !ok || sha != land1["m-30000001"] {
		t.Fatalf("second Resolve (same HEAD) = %+v, want the SAME cached result %+v", land2, land1)
	}
	if got := landScanCalls.Load() - before; got != 1 {
		t.Fatalf("expected the SECOND Resolve to add zero LandEvidenceSet calls (cache hit), total is now %d (started at 0)", got)
	}
}

func TestLandCacheInvalidatesOnHeadChange(t *testing.T) {
	dir := newLandRepo(t)
	landCommit(t, dir, "a.txt", "1", "feat: x\n\nMission: m-30000002")

	c := &LandCache{data: landCacheFile{Projects: map[string]LandCacheEntry{}}}
	land1, _, _ := c.Resolve("proj", dir)
	if _, ok := land1["m-30000002"]; !ok {
		t.Fatalf("expected m-30000002 landed after the first commit: %+v", land1)
	}

	wantSHA2 := landCommit(t, dir, "b.txt", "2", "feat: y\n\nMission: m-30000003")
	land2, _, _ := c.Resolve("proj", dir)
	if _, ok := land2["m-30000002"]; !ok {
		t.Fatalf("m-30000002 should still be landed after a new commit: %+v", land2)
	}
	if got := land2["m-30000003"]; got != wantSHA2 {
		t.Fatalf("m-30000003 sha = %q, want %q -- HEAD moved, so the cache must have re-scanned", got, wantSHA2)
	}
}

func TestLandCacheSaveAndReloadRoundTrips(t *testing.T) {
	dir := newLandRepo(t)
	landCommit(t, dir, "a.txt", "1", "feat: x\n\nMission: m-30000004")

	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	c1 := LoadLandCache()
	c1.Resolve("proj", dir)
	if err := c1.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	path := landCachePath()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read persisted cache at %s: %v", path, err)
	}
	var parsed landCacheFile
	if err := json.Unmarshal(b, &parsed); err != nil {
		t.Fatalf("decode persisted cache: %v", err)
	}
	if _, ok := parsed.Projects["proj"]; !ok {
		t.Fatalf("persisted cache has no entry for \"proj\": %+v", parsed)
	}

	c2 := LoadLandCache()
	land, _, _ := c2.Resolve("proj", dir)
	if _, ok := land["m-30000004"]; !ok {
		t.Fatalf("reloaded cache should still resolve the known Mission: %+v", land)
	}
}

func TestLandCacheSaveIsNoOpWithoutChanges(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	c := LoadLandCache()
	if err := c.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := os.Stat(landCachePath()); err == nil {
		t.Fatalf("Save with no dirty entries must not write a file")
	}
}

func TestLoadLandCacheQuarantinesCorruptFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	path := landCachePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not valid json"), 0o644); err != nil {
		t.Fatal(err)
	}

	c := LoadLandCache()
	if len(c.data.Projects) != 0 {
		t.Fatalf("expected an empty cache after a corrupt read, got %+v", c.data.Projects)
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatalf("expected the corrupt file to be quarantined to %s.corrupt: %v", path, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the original corrupt path should no longer exist after quarantine")
	}
}

func TestLandCacheResolveReportsEarliestTrailerAt(t *testing.T) {
	dir := newLandRepo(t)
	landCommit(t, dir, "a.txt", "1", "chore: before the convention")
	landCommit(t, dir, "b.txt", "2", "feat: first trailer\n\nMission: m-30000005")
	wantTime := strings.TrimSpace(landRunGit(t, dir, "log", "-1", "--format=%cI"))
	landCommit(t, dir, "c.txt", "3", "feat: second trailer\n\nMission: m-30000006")

	c := &LandCache{data: landCacheFile{Projects: map[string]LandCacheEntry{}}}
	_, _, earliest := c.Resolve("proj", dir)
	if earliest.IsZero() {
		t.Fatalf("expected a non-zero EarliestTrailerAt")
	}
	want, err := time.Parse(time.RFC3339, wantTime)
	if err != nil {
		t.Fatalf("parse wantTime: %v", err)
	}
	if !earliest.Equal(want) {
		t.Fatalf("EarliestTrailerAt = %v, want %v (the FIRST trailer commit, not the second)", earliest, want)
	}

	// Persisted + reloaded cache must preserve EarliestTrailerAt too.
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	c2 := LoadLandCache()
	c2.Resolve("proj2", dir)
	if err := c2.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	c3 := LoadLandCache()
	_, _, earliest3 := c3.Resolve("proj2", dir)
	if !earliest3.Equal(want) {
		t.Fatalf("reloaded EarliestTrailerAt = %v, want %v", earliest3, want)
	}
}

func TestLandCacheResolveMissingRepoDegradesToEmpty(t *testing.T) {
	c := &LandCache{data: landCacheFile{Projects: map[string]LandCacheEntry{}}}
	land, branch, _ := c.Resolve("proj", t.TempDir()) // empty dir, not a git repo
	if land != nil {
		t.Fatalf("expected a nil Land set for a non-repo dir, got %+v", land)
	}
	if branch != "" {
		t.Fatalf("expected an empty branch for a non-repo dir, got %q", branch)
	}
}
