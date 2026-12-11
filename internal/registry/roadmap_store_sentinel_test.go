package registry_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// Fable recheck of 7db2d0e3f (Mission m-a402af0f): the migration record is
// authoritative. Each test names the finding it convicts.

func mustRefuseWrite(t *testing.T, root, why string) {
	t.Helper()
	unlock, err := registry.LockRoadmap(root)
	if err == nil {
		unlock()
		t.Fatalf("write allowed: %s", why)
	}
}

func TestSentinelLateActivationRefusesDivergedInTree(t *testing.T) { // finding 2
	root := safetyRepo(t, t.TempDir(), "proj")
	store := t.TempDir()
	if _, err := registry.MigrateRoadmapStore(root, store, true, false); err != nil {
		t.Fatal(err)
	}
	m2 := strings.ReplaceAll(storeMission, "m-00000001", "m-00000002")
	writeFixture(t, filepath.Join(root, ".commandem", "roadmap", "missions", "m-00000002.toml"), m2)
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	mustRefuseWrite(t, root, "in-tree changed after migration, store activated late")
}

func TestSentinelStaleInTreeCopyAfterStoreWritesIsFine(t *testing.T) {
	root := safetyRepo(t, t.TempDir(), "proj")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	if _, err := registry.MigrateRoadmapStore(root, store, true, false); err != nil {
		t.Fatal(err)
	}
	// A store write makes the (unremoved) in-tree copy stale, not diverged.
	writeFixture(t, filepath.Join(store, "proj", "roadmap", "missions", "m-00000001.toml"), storeMission+"note = \"x\"\n")
	unlock, err := registry.LockRoadmap(root)
	if err != nil {
		t.Fatalf("a stale but unchanged in-tree copy blocked a store write: %v", err)
	}
	unlock()
}

func TestSentinelEnvOnlyStoreThenAgentRunRefuses(t *testing.T) { // finding 3
	root := safetyRepo(t, t.TempDir(), "proj")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	if _, err := registry.MigrateRoadmapStore(root, store, true, false); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	mustRefuseWrite(t, root, "agent run ignores the env store of a migrated project")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_ROADMAP_STORE", "")
	mustRefuseWrite(t, root, "a process without the env (the app) writes in-tree")
}

func TestSentinelRenamedFolderRefusesThenRestampRecovers(t *testing.T) { // finding 4
	parent := t.TempDir()
	root := safetyRepo(t, parent, "proj")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	if _, err := registry.MigrateRoadmapStore(root, store, true, true); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(parent, "proj2")
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	if registry.RoadmapStoreActive(moved) {
		t.Fatal("a renamed folder resolved to the old store entry")
	}
	// A rename is NOT detected automatically (the record is keyed by the old
	// path): the write is allowed against an empty in-tree roadmap. Recovery
	// is the restamp verb, which the docs name.
	unlockMoved, werr := registry.LockRoadmap(moved)
	if werr != nil {
		t.Fatalf("documented behavior changed: a renamed folder write is now refused: %v", werr)
	}
	unlockMoved()
	// A dry run changes nothing; a wrong --from-key is refused.
	if err := registry.RestampRoadmapStore(moved, store, "proj", false); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if registry.RoadmapStoreActive(moved) {
		t.Fatal("restamp dry run changed the store")
	}
	if err := registry.RestampRoadmapStore(moved, store, "proj", true); err != nil {
		t.Fatalf("restamp: %v", err)
	}
	if !registry.RoadmapStoreActive(moved) {
		t.Fatal("restamp did not make the store live for the renamed folder")
	}
	cfg, err := registry.LoadManifest(moved)
	if err != nil || len(cfg.Missions) != 1 {
		t.Fatalf("roadmap not readable after restamp: %v %d", err, len(cfg.Missions))
	}
	unlock, err := registry.LockRoadmap(moved)
	if err != nil {
		t.Fatalf("write refused after restamp: %v", err)
	}
	unlock()
}

func TestSentinelLockTargetStableAcrossActivation(t *testing.T) { // finding 6
	root := safetyRepo(t, t.TempDir(), "proj")
	store := t.TempDir()
	if _, err := registry.MigrateRoadmapStore(root, store, true, false); err != nil {
		t.Fatal(err)
	}
	before, _ := registry.RoadmapLockTarget(root)
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	after, _ := registry.RoadmapLockTarget(root)
	if before != after {
		t.Fatalf("lock identity changed on activation: %s -> %s", before, after)
	}
}

func TestMigrateRefusesFromALinkedWorktree(t *testing.T) { // finding 1
	parent := t.TempDir()
	root := fableGitRepoForSentinel(t, parent, "proj")
	wt := filepath.Join(parent, "proj-wt")
	gitIn(t, root, "worktree", "add", "-q", "-b", "lane", wt)
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	if _, err := registry.MigrateRoadmapStore(wt, store, true, false); err == nil {
		t.Fatal("migrate from a linked worktree was accepted")
	}
	if registry.RoadmapStoreActive(root) {
		t.Fatal("the primary now resolves a store built from a branch's roadmap")
	}
}

func fableGitRepoForSentinel(t *testing.T, parent, name string) string {
	root := safetyRepo(t, parent, name)
	gitIn(t, root, "init", "-q")
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-q", "-m", "init")
	return root
}

func TestMissionIDExistsInTreeIsExistenceOnly(t *testing.T) { // finding 8: assert, never skip
	root := filepath.Join(t.TempDir(), "proj")
	t.Setenv("COMMANDEM_ROADMAP_STORE", "")
	writeFixture(t, filepath.Join(root, ".commandem", "roadmap", "missions", "m-00000001.toml"), "")
	if !registry.MissionIDExists(root, "m-00000001") {
		t.Fatal("an in-tree Mission file must count by existence, as before")
	}
	if registry.MissionIDExists(root, "m-00000002") {
		t.Fatal("phantom in-tree Mission")
	}
}

func TestWriteTransactionKeepsTheDirItResolvedAtLockTime(t *testing.T) { // low 6
	root := safetyRepo(t, t.TempDir(), "proj")
	inTree := filepath.Join(root, ".commandem", "roadmap")
	unlock, err := registry.LockRoadmap(root)
	if err != nil {
		t.Fatal(err)
	}
	// The configuration changes mid-transaction: a store entry appears.
	store := t.TempDir()
	sdir := filepath.Join(store, "proj", "roadmap")
	writeFixture(t, filepath.Join(sdir, "roadmap.toml"), safetyMarker)
	if err := registry.WriteStoreStamp(sdir, root); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	if got := registry.RoadmapStoreDir(root); got != inTree {
		t.Fatalf("directory moved inside a write transaction: %s", got)
	}
	unlock()
	if got := registry.RoadmapStoreDir(root); got != sdir {
		t.Fatalf("pin outlived the lock: %s", got)
	}
}

func TestRemovedInTreeRoadmapReappearingIsRefused(t *testing.T) { // recheck 1
	root := safetyRepo(t, t.TempDir(), "proj")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	if _, err := registry.MigrateRoadmapStore(root, store, true, true); err != nil {
		t.Fatal(err)
	}
	unlock, err := registry.LockRoadmap(root)
	if err != nil {
		t.Fatalf("write after a clean migration refused: %v", err)
	}
	unlock()
	writeFixture(t, filepath.Join(root, ".commandem", "roadmap", "roadmap.toml"), safetyMarker)
	writeFixture(t, filepath.Join(root, ".commandem", "roadmap", "missions", "m-00000009.toml"), storeMission)
	mustRefuseWrite(t, root, "an in-tree roadmap re-appeared after --remove-in-tree")
}

func TestDivergedWorkbenchCopyDoesNotLockOutWrites(t *testing.T) { // recheck 4
	parent := t.TempDir()
	root := fableGitRepoForSentinel(t, parent, "proj")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	if _, err := registry.MigrateRoadmapStore(root, store, true, false); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(parent, "proj-wt")
	gitIn(t, root, "worktree", "add", "-q", "-b", "lane", wt)
	writeFixture(t, filepath.Join(wt, ".commandem", "roadmap", "missions", "m-00000001.toml"), storeMission+"note = \"branch edit\"\n")
	unlock, err := registry.LockRoadmap(wt)
	if err != nil {
		t.Fatalf("a workbench's own in-tree copy locked out a store write: %v", err)
	}
	unlock()
}

func TestRestampRefusesAnotherProjectsEntry(t *testing.T) { // recheck 3
	parent := t.TempDir()
	a := safetyRepo(t, parent, "alpha")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	if _, err := registry.MigrateRoadmapStore(a, store, true, false); err != nil {
		t.Fatal(err)
	}
	b := safetyRepo(t, parent, "beta")
	if err := registry.RestampRoadmapStore(b, store, "alpha", true); err == nil {
		t.Fatal("beta took over alpha's store entry")
	}
	if _, serr := os.Stat(filepath.Join(store, "alpha", "roadmap", "roadmap.toml")); serr != nil {
		t.Fatal("alpha's entry was moved")
	}
}

func TestSameNameMovedFolderReportsStampMismatch(t *testing.T) { // recheck 5
	parent := t.TempDir()
	root := safetyRepo(t, parent, "proj")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	if _, err := registry.MigrateRoadmapStore(root, store, true, true); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "proj")
	if err := os.Rename(root, other); err != nil {
		t.Fatal(err)
	}
	if !registry.RoadmapStoreStampMismatch(other) {
		t.Fatal("a moved same-name folder was not reported as a stamp mismatch")
	}
}

// The stamp-names-from-key check on its own: the recorded folder is gone (so
// the "still exists" check passes) but the entry is stamped for a different
// project than --from-key says.
func TestRestampRefusesAnEntryStampedForADifferentProject(t *testing.T) {
	b := safetyRepo(t, t.TempDir(), "beta")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	dir := filepath.Join(store, "alpha", "roadmap")
	writeFixture(t, filepath.Join(dir, "roadmap.toml"), safetyMarker)
	writeFixture(t, filepath.Join(dir, ".store-id"), "project=gamma\nroot=/nonexistent/gamma-moved-away\n")
	if err := registry.RestampRoadmapStore(b, store, "alpha", true); err == nil {
		t.Fatal("restamp took an entry stamped for another project")
	}
	if _, err := os.Stat(filepath.Join(dir, "roadmap.toml")); err != nil {
		t.Fatal("the entry was moved")
	}
}
