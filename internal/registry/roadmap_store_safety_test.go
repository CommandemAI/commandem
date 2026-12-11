package registry_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

// Repros from the adversarial review of the roadmap store (Mission
// m-a402af0f). Each test names the finding it convicts.

const safetyMarker = "schema = 1\nlayout = \"split-v1\"\n"

// safetyRepo builds a project folder with one in-tree Mission, a private
// support directory and no store configured.
func safetyRepo(t *testing.T, parent, name string) string {
	t.Helper()
	t.Setenv("COMMANDEM_ROADMAP_STORE", "")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(t.TempDir(), "support"))
	root := filepath.Join(parent, name)
	writeFixture(t, filepath.Join(root, "commandem.toml"), "manifest_schema = 2\nname = \""+name+"\"\n")
	writeFixture(t, filepath.Join(root, ".commandem", "roadmap", "roadmap.toml"), safetyMarker)
	writeFixture(t, filepath.Join(root, ".commandem", "roadmap", "missions", "m-00000001.toml"), storeMission)
	return root
}

func TestMigrateTakesTheLockBeforeReadingTheSource(t *testing.T) {
	root := safetyRepo(t, t.TempDir(), "proj")
	store := t.TempDir()
	unlock, err := registry.LockRoadmap(root)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var merr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, merr = registry.MigrateRoadmapStore(root, store, true, false)
	}()
	time.Sleep(400 * time.Millisecond) // migrate is now waiting on the lock
	late := filepath.Join(root, ".commandem", "roadmap", "missions", "m-00000001.toml")
	if err := os.WriteFile(late, []byte(storeMission+"note = \"late edit\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	unlock()
	wg.Wait()
	if merr != nil {
		t.Fatalf("migrate: %v", merr)
	}
	got, _ := os.ReadFile(filepath.Join(store, "proj", "roadmap", "missions", "m-00000001.toml"))
	if !strings.Contains(string(got), "late edit") {
		t.Fatalf("a write made while migrate waited for the lock was lost:\n%s", got)
	}
}

func TestMigrateRefusesNonEmptyDestinationWithoutMarker(t *testing.T) {
	root := safetyRepo(t, t.TempDir(), "proj")
	store := t.TempDir()
	sdir := filepath.Join(store, "proj", "roadmap")
	writeFixture(t, filepath.Join(sdir, "missions", "m-deadbeef.toml"), storeMission)
	_, err := registry.MigrateRoadmapStore(root, store, true, false)
	if err == nil {
		t.Fatal("migrate into a non-empty unmarked destination succeeded")
	}
	if _, serr := os.Stat(filepath.Join(sdir, "roadmap.toml")); serr == nil {
		t.Fatal("the marker was written although the destination was refused: a failed migration is live")
	}
	if !strings.Contains(err.Error(), "m-deadbeef.toml") {
		t.Fatalf("refusal does not list the leftovers: %v", err)
	}
}

func TestMigrateRemoveRefusesFilesItNeverVerified(t *testing.T) {
	root := safetyRepo(t, t.TempDir(), "proj")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	note := filepath.Join(root, ".commandem", "roadmap", ".notes")
	writeFixture(t, note, "owner notes")
	_, err := registry.MigrateRoadmapStore(root, store, true, true)
	if err == nil || !strings.Contains(err.Error(), ".notes") {
		t.Fatalf("want a refusal naming .notes, got %v", err)
	}
	if _, serr := os.Stat(note); serr != nil {
		t.Fatal("an unverified file was deleted")
	}
	if _, serr := os.Stat(filepath.Join(root, ".commandem", "roadmap", "missions", "m-00000001.toml")); serr != nil {
		t.Fatal("the in-tree Mission was removed although the removal was refused")
	}
}

func TestMigrateRemoveNeedsTheResolversStore(t *testing.T) {
	root := safetyRepo(t, t.TempDir(), "proj")
	store := t.TempDir()
	// No store configured: the copy is not what the resolver would read.
	if _, err := registry.MigrateRoadmapStore(root, store, true, true); err == nil {
		t.Fatal("--remove-in-tree succeeded although the destination is not the configured store")
	}
	if _, serr := os.Stat(filepath.Join(root, ".commandem", "roadmap", "roadmap.toml")); serr != nil {
		t.Fatal("in-tree roadmap removed with no live store behind it")
	}
	// Configured: the copy is live, then the in-tree files go.
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	res, err := registry.MigrateRoadmapStore(root, store, true, true)
	if err != nil || !res.Removed {
		t.Fatalf("remove with the store configured: %+v %v", res, err)
	}
	if _, serr := os.Stat(filepath.Join(root, ".commandem", "roadmap")); serr == nil {
		t.Fatal("in-tree roadmap directory still present after a verified removal")
	}
	if got := registry.RoadmapStoreDir(root); !strings.HasPrefix(got, store) {
		t.Fatalf("store not live after migrate: %s", got)
	}
}

func TestMigrateStoreBehindASymlinkIntoTheProjectIsRefused(t *testing.T) {
	root := safetyRepo(t, t.TempDir(), "proj")
	if err := os.MkdirAll(filepath.Join(root, "inside"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "linkstore")
	if err := os.Symlink(filepath.Join(root, "inside"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.MigrateRoadmapStore(root, link, true, false); err == nil {
		t.Fatal("a store reached through a symlink into the project was accepted")
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e.com", "-c", "user.name=t"}, args...)...)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestAutoCommitRequiresTheStoreToBeItsOwnRepo(t *testing.T) {
	root := safetyRepo(t, t.TempDir(), "proj")
	outer := t.TempDir()
	gitIn(t, outer, "init", "-q")
	writeFixture(t, filepath.Join(outer, "README"), "x")
	gitIn(t, outer, "add", "-A")
	gitIn(t, outer, "commit", "-q", "-m", "init")
	store := filepath.Join(outer, "notes", "store")
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	if _, err := registry.MigrateRoadmapStore(root, store, true, false); err != nil {
		t.Fatal(err)
	}
	before := gitIn(t, outer, "rev-list", "--count", "HEAD")
	ok, err := registry.AutoCommitRoadmapStore(root, "update roadmap", []string{"m-00000001"})
	if ok || err == nil {
		t.Fatalf("auto-commit ran inside an unrelated enclosing repo: ok=%v err=%v", ok, err)
	}
	if after := gitIn(t, outer, "rev-list", "--count", "HEAD"); after != before {
		t.Fatalf("a commit landed in the enclosing repo (%s -> %s)", before, after)
	}
}

func TestConfiguredStoreThatDisappearedRefusesWrites(t *testing.T) {
	root := safetyRepo(t, t.TempDir(), "proj")
	store := filepath.Join(t.TempDir(), "store")
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	if _, err := registry.MigrateRoadmapStore(root, store, true, false); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(store, store+".gone"); err != nil {
		t.Fatal(err)
	}
	unlock, err := registry.LockRoadmap(root)
	if err == nil {
		unlock()
		t.Fatal("a write was allowed against the stale in-tree copy of a migrated project")
	}
	if !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("refusal does not say why: %v", err)
	}
}

func TestStoreEnvIsIgnoredInsideAgentRunsAndPlugins(t *testing.T) {
	for _, v := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(t.TempDir(), "support"))
			t.Setenv("COMMANDEM_ROADMAP_STORE", t.TempDir())
			t.Setenv(v, "1")
			if got := registry.RoadmapStoreRoot(); got != "" {
				t.Fatalf("%s=1 still honored the store env: %q", v, got)
			}
		})
	}
}

func TestStoreOfAnotherProjectWithTheSameFolderNameIsNotOurs(t *testing.T) {
	a := safetyRepo(t, t.TempDir(), "proj")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	if _, err := registry.MigrateRoadmapStore(a, store, true, false); err != nil {
		t.Fatal(err)
	}
	if !registry.RoadmapStoreActive(a) {
		t.Fatal("the migrated project does not resolve to its own store")
	}
	b := safetyRepo(t, t.TempDir(), "proj")
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	if registry.RoadmapStoreActive(b) {
		t.Fatal("an unrelated repo with the same folder name resolved to another project's store")
	}
	if registry.MissionIDExists(b, "m-00000009") {
		t.Fatal("phantom mission")
	}
}

func TestLockRefusedInsideStoreCommitHook(t *testing.T) {
	root := safetyRepo(t, t.TempDir(), "proj")
	t.Setenv("COMMANDEM_ROADMAP_STORE_COMMITTING", "1")
	unlock, err := registry.LockRoadmap(root)
	if err == nil {
		unlock()
		t.Fatal("a roadmap write was allowed from inside the store's commit")
	}
}
