package registry_test

import (
	"os"
	"path/filepath"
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
