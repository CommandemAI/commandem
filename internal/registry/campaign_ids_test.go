package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCampaignIDAssignedOnceAndSurvivesRenameReorder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte("name='Demo'\nworking_dir='.'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	road := Roadmap{Campaigns: []Campaign{{Title: "First", Status: "now"}, {Title: "Second", Status: "next"}}}
	if err := WriteRoadmap(dir, road); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Campaigns) != 2 || !strings.HasPrefix(cfg.Campaigns[0].Id, "c-") || !strings.HasPrefix(cfg.Campaigns[1].Id, "c-") || cfg.Campaigns[0].Id == cfg.Campaigns[1].Id {
		t.Fatalf("ids = %+v", cfg.Campaigns)
	}
	firstID, secondID := cfg.Campaigns[0].Id, cfg.Campaigns[1].Id
	mutated := []Campaign{cfg.Campaigns[1], cfg.Campaigns[0]}
	mutated[1].Title = "Renamed"
	if err := WriteRoadmap(dir, Roadmap{Campaigns: mutated}); err != nil {
		t.Fatal(err)
	}
	again, err := LoadManifest(dir)
	if err != nil || len(again.Campaigns) != 2 || again.Campaigns[0].Id != secondID || again.Campaigns[1].Id != firstID || again.Campaigns[1].Title != "Renamed" {
		t.Fatalf("campaign identity changed: %+v, %v", again.Campaigns, err)
	}
	before, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if err := WriteRoadmap(dir, Roadmap{Campaigns: again.Campaigns}); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if string(before) != string(after) {
		t.Fatal("repeat write changed assigned campaign identities")
	}
}

func TestCampaignIDsRefuseDuplicateOrMalformedIdentity(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte("name='Demo'\nworking_dir='.'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, campaigns := range map[string][]Campaign{
		"duplicate": {{Id: "c-1234abcd", Title: "One"}, {Id: "c-1234abcd", Title: "Two"}},
		"malformed": {{Id: "Release", Title: "One"}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := WriteRoadmap(dir, Roadmap{Campaigns: campaigns}); err == nil {
				t.Fatalf("accepted %+v", campaigns)
			}
		})
	}
}
