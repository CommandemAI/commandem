package registry_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const storeMission = "schema = 1\norder = 1024\nid = \"m-00000001\"\ntitle = \"In the store\"\nstatus = \"now\"\n"

func TestConfiguredStoreIsReadAndWritten(t *testing.T) {
	root := filepath.Join(t.TempDir(), "proj")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	writeFixture(t, filepath.Join(root, "commandem.toml"), "manifest_schema = 2\nname = \"proj\"\n")
	sdir := filepath.Join(store, "proj", "roadmap")
	writeFixture(t, filepath.Join(sdir, "roadmap.toml"), "schema = 1\nlayout = \"split-v1\"\n")
	writeFixture(t, filepath.Join(sdir, "missions", "m-00000001.toml"), storeMission)
	if err := registry.WriteStoreStamp(sdir, root); err != nil {
		t.Fatal(err)
	}

	cfg, err := registry.LoadManifest(root)
	if err != nil || cfg.RoadmapErr != nil || len(cfg.Missions) != 1 || cfg.Missions[0].Title != "In the store" {
		t.Fatalf("store not read: err=%v roadmapErr=%v missions=%+v", err, cfg.RoadmapErr, cfg.Missions)
	}
	road := cfg.RoadmapValue()
	road.Missions[0].Status = "done"
	if err := registry.WriteRoadmap(root, road); err != nil {
		t.Fatalf("write: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(sdir, "missions", "m-00000001.toml"))
	if !strings.Contains(string(raw), "done") {
		t.Fatalf("store file not updated:\n%s", raw)
	}
	if _, err := os.Stat(filepath.Join(root, ".commandem")); err == nil {
		t.Fatal("write created the in-tree roadmap despite a configured store")
	}
}

func TestStoreWithoutMarkerFallsBackToInTree(t *testing.T) {
	root := filepath.Join(t.TempDir(), "proj")
	t.Setenv("COMMANDEM_ROADMAP_STORE", t.TempDir())
	writeFixture(t, filepath.Join(root, "commandem.toml"), "manifest_schema = 2\nname = \"proj\"\n")
	writeFixture(t, filepath.Join(root, ".commandem", "roadmap", "roadmap.toml"), "schema = 1\nlayout = \"split-v1\"\n")
	writeFixture(t, filepath.Join(root, ".commandem", "roadmap", "missions", "m-00000001.toml"), storeMission)
	cfg, err := registry.LoadManifest(root)
	if err != nil || len(cfg.Missions) != 1 {
		t.Fatalf("in-tree fallback failed: %v %+v", err, cfg.Missions)
	}
	if got := registry.RoadmapStoreDir(root); got != filepath.Join(root, ".commandem", "roadmap") {
		t.Fatalf("fallback dir = %q", got)
	}
}

func TestUnsetStoreIsTheInTreeDefault(t *testing.T) {
	t.Setenv("COMMANDEM_ROADMAP_STORE", "")
	root := filepath.Join(t.TempDir(), "proj")
	if got := registry.RoadmapStoreDir(root); got != filepath.Join(root, ".commandem", "roadmap") {
		t.Fatalf("default dir = %q", got)
	}
}

func TestRoadmapStoreDirResolvesConfiguredStore(t *testing.T) {
	root := filepath.Join(t.TempDir(), "proj")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	sdir := filepath.Join(store, "proj", "roadmap")
	writeFixture(t, filepath.Join(sdir, "roadmap.toml"), "schema = 1\nlayout = \"split-v1\"\n")
	if err := registry.WriteStoreStamp(sdir, root); err != nil {
		t.Fatal(err)
	}
	if got := registry.RoadmapStoreDir(root); got != sdir {
		t.Fatalf("RoadmapStoreDir = %q, want %q", got, sdir)
	}
}

func TestMissionIDExistsChecksStoreAndInTree(t *testing.T) {
	root := filepath.Join(t.TempDir(), "proj")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", store)
	sdir := filepath.Join(store, "proj", "roadmap")
	writeFixture(t, filepath.Join(sdir, "roadmap.toml"), "schema = 1\nlayout = \"split-v1\"\n")
	writeFixture(t, filepath.Join(sdir, "missions", "m-00000001.toml"), storeMission)
	writeFixture(t, filepath.Join(root, ".commandem", "roadmap", "missions", "m-00000002.toml"), storeMission)
	if err := registry.WriteStoreStamp(sdir, root); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{
		"m-00000001": true,  // store only
		"m-00000002": true,  // in-tree only
		"m-00000003": false, // neither: fail closed
		"../x":       false, // not an id at all
	} {
		if got := registry.MissionIDExists(root, id); got != want {
			t.Errorf("MissionIDExists(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestMigrateStoreRefusesDifferentExistingEntry(t *testing.T) {
	root := filepath.Join(t.TempDir(), "proj")
	store := t.TempDir()
	t.Setenv("COMMANDEM_ROADMAP_STORE", "")
	writeFixture(t, filepath.Join(root, "commandem.toml"), "manifest_schema = 2\nname = \"proj\"\n")
	writeFixture(t, filepath.Join(root, ".commandem", "roadmap", "roadmap.toml"), "schema = 1\nlayout = \"split-v1\"\n")
	writeFixture(t, filepath.Join(root, ".commandem", "roadmap", "missions", "m-00000001.toml"), storeMission)
	sdir := filepath.Join(store, "proj", "roadmap")
	writeFixture(t, filepath.Join(sdir, "roadmap.toml"), "schema = 1\nlayout = \"split-v1\"\n")
	writeFixture(t, filepath.Join(sdir, "missions", "m-00000001.toml"), storeMission+"note = \"diverged\"\n")
	if _, err := registry.MigrateRoadmapStore(root, store, true, false); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("want refusal on a diverged store entry, got %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(sdir, "missions", "m-00000001.toml"))
	if !strings.Contains(string(got), "diverged") {
		t.Fatal("diverged store file was overwritten")
	}
}
