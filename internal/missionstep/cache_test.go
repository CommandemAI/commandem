package missionstep

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLandCacheHitsSkipGitLogOnUnchangedHead(t *testing.T) {
	dir := newLandRepo(t)
	landCommit(t, dir, "a.txt", "1", "feat: x\n\nMission: m-30000001")

	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	before := landEvidenceSetCalls.Load()

	c := LoadLandCache()
	land1, branch1 := c.Resolve("proj", dir)
	if _, ok := land1["m-30000001"]; !ok {
		t.Fatalf("first Resolve should find the trailer via a real git log: %+v", land1)
	}
	if branch1 != "main" {
		t.Fatalf("branch1 = %q, want main", branch1)
	}
	if got := landEvidenceSetCalls.Load() - before; got != 1 {
		t.Fatalf("expected exactly 1 LandEvidenceSet call for a cold cache, got %d", got)
	}

	// Same repo, HEAD unchanged: the cache must answer from memory without
	// a second git log -- proven by the spy counter, not by inference from
	// an identical-looking answer (which a bug could also produce).
	land2, branch2 := c.Resolve("proj", dir)
	if branch2 != branch1 {
		t.Fatalf("branch2 = %q, want %q (cached)", branch2, branch1)
	}
	if sha, ok := land2["m-30000001"]; !ok || sha != land1["m-30000001"] {
		t.Fatalf("second Resolve (same HEAD) = %+v, want the SAME cached result %+v", land2, land1)
	}
	if got := landEvidenceSetCalls.Load() - before; got != 1 {
		t.Fatalf("expected the SECOND Resolve to add zero LandEvidenceSet calls (cache hit), total is now %d (started at 0)", got)
	}
}

func TestLandCacheInvalidatesOnHeadChange(t *testing.T) {
	dir := newLandRepo(t)
	landCommit(t, dir, "a.txt", "1", "feat: x\n\nMission: m-30000002")

	c := &LandCache{data: landCacheFile{Projects: map[string]LandCacheEntry{}}}
	land1, _ := c.Resolve("proj", dir)
	if _, ok := land1["m-30000002"]; !ok {
		t.Fatalf("expected m-30000002 landed after the first commit: %+v", land1)
	}

	wantSHA2 := landCommit(t, dir, "b.txt", "2", "feat: y\n\nMission: m-30000003")
	land2, _ := c.Resolve("proj", dir)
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
	land, _ := c2.Resolve("proj", dir)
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

func TestLandCacheResolveMissingRepoDegradesToEmpty(t *testing.T) {
	c := &LandCache{data: landCacheFile{Projects: map[string]LandCacheEntry{}}}
	land, branch := c.Resolve("proj", t.TempDir()) // empty dir, not a git repo
	if land != nil {
		t.Fatalf("expected a nil Land set for a non-repo dir, got %+v", land)
	}
	if branch != "" {
		t.Fatalf("expected an empty branch for a non-repo dir, got %q", branch)
	}
}
