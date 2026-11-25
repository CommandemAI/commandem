package registry_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestLoadSplitRoadmapIsolatesCorruptMission(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"commandem.toml":                               "name = \"Fixture\"\n[policy]\ndeny = [\"Bash(example:*)\"]\n",
		".commandem/roadmap/roadmap.toml":              "schema = 1\nlayout = \"split-v1\"\n",
		".commandem/roadmap/missions/m-00000002.toml":  "schema = 1\norder = 1024\nid = \"m-00000002\"\ntitle = \"Second\"\nstatus = \"next\"\n",
		".commandem/roadmap/missions/m-00000001.toml":  "schema = 1\norder = 1024\nid = \"m-00000001\"\ntitle = \"First\"\nstatus = \"now\"\n",
		".commandem/roadmap/missions/m-00000003.toml":  "<<<<<<< ours\n=======\n>>>>>>> theirs\n",
		".commandem/roadmap/campaigns/c-00000001.toml": "schema = 1\norder = 1024\nid = \"c-00000001\"\ntitle = \"Campaign\"\n",
	}
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := registry.LoadManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Missions) != 2 || cfg.Missions[0].Title != "First" || cfg.Missions[1].Title != "Second" ||
		len(cfg.Campaigns) != 1 || cfg.Campaigns[0].Title != "Campaign" {
		t.Fatalf("wrong readable roadmap: missions=%+v campaigns=%+v", cfg.Missions, cfg.Campaigns)
	}
	if cfg.RoadmapErr == nil || !strings.Contains(cfg.RoadmapErr.Error(), "m-00000003.toml") {
		t.Fatalf("missing source error for damaged Mission: %v", cfg.RoadmapErr)
	}
	if got, _ := policy.EffectiveMerge(policy.Policy{}, policy.LoadProject(root)).Test("example show"); got != "deny" {
		t.Fatalf("project policy = %q, want deny", got)
	}
}

func TestWriteSplitRoadmapKeepsUntouchedFilesAndUnknownFields(t *testing.T) {
	root := t.TempDir()
	missionPath := func(id string) string { return filepath.Join(root, ".commandem", "roadmap", "missions", id+".toml") }
	first := "schema = 1\norder = 1024\nid = \"m-00000001\"\ntitle = \"First\"\nstatus = \"now\"\nfuture_key = \"keep exact value\" # keep this too\n"
	second := "schema=1\norder=2048\nid=\"m-00000002\"\ntitle=\"Second\"\nstatus=\"next\"\n"
	files := map[string]string{
		filepath.Join(root, "commandem.toml"):                        "manifest_schema = 2\nname = \"Fixture\"\n",
		filepath.Join(root, ".commandem", "roadmap", "roadmap.toml"): "schema = 1\nlayout = \"split-v1\"\n",
		missionPath("m-00000001"):                                    first,
		missionPath("m-00000002"):                                    second,
	}
	for name, content := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := registry.LoadManifest(root)
	if err != nil || cfg.RoadmapErr != nil || len(cfg.Missions) != 2 {
		t.Fatalf("fixture load: %v %v", err, cfg.RoadmapErr)
	}
	rows := cfg.RoadmapValue()
	rows.Missions[0].Title = "Renamed"
	rows.Missions = append(rows.Missions[:1], registry.Mission{Title: "Inserted", Status: "next"}, rows.Missions[1])
	if err := registry.WriteRoadmap(root, rows); err != nil {
		t.Fatal(err)
	}
	reloaded, err := registry.LoadManifest(root)
	if err != nil || reloaded.RoadmapErr != nil || len(reloaded.Missions) != 3 ||
		reloaded.Missions[0].Title != "Renamed" || reloaded.Missions[1].Title != "Inserted" || reloaded.Missions[2].Title != "Second" {
		t.Fatalf("wrong written roadmap: %+v, %v, %v", reloaded.Missions, err, reloaded.RoadmapErr)
	}
	files[missionPath("m-00000001")] = ""
	for path, want := range files {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if want == "" {
			if !strings.Contains(string(got), "future_key = \"keep exact value\" # keep this too") {
				t.Fatalf("changed file lost its unknown field: %s", got)
			}
		} else if string(got) != want {
			t.Fatalf("unrelated file changed: %s", path)
		}
	}
}

func TestLoadManifestForFleetMatchesSerialSplitRead(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".commandem", "roadmap")
	missions := filepath.Join(dir, "missions")
	if err := os.MkdirAll(missions, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "commandem.toml"), "name='fixture'\n")
	write(filepath.Join(dir, "roadmap.toml"), "schema=1\nlayout='split-v1'\n")
	for i := range 45 {
		id := fmt.Sprintf("m-%08x", i+1)
		body := fmt.Sprintf("schema=1\norder=%d\nid=%q\ntitle=%q\nstatus='now'\n", (i%7)*1024, id, id)
		if i == 17 || i == 30 {
			body = "["
		}
		write(filepath.Join(missions, id+".toml"), body)
	}
	serial, err := registry.LoadManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	fleet, err := registry.LoadManifestForFleet(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(serial.Missions) != 43 || !reflect.DeepEqual(serial.Missions, fleet.Missions) {
		t.Fatal("parallel decode changed the retained rows or order")
	}
	if serial.RoadmapErr == nil || fleet.RoadmapErr == nil || serial.RoadmapErr.Error() != fleet.RoadmapErr.Error() {
		t.Fatalf("parallel decode changed error ordering: serial=%v fleet=%v", serial.RoadmapErr, fleet.RoadmapErr)
	}
}
