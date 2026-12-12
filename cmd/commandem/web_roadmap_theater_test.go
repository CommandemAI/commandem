package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// TestWebRoadmapTheaterField proves the "theater" field the Plan board needs
// (owner decision 5, the operation runner design note (internal); shipped `op plan
// --theater`, commit 020821481) actually reaches GET /api/roadmap, the
// endpoint the mobile/web client reads. internal/contract's
// TestRoadmapTypesMirrorRoadmapPackage only proves the TYPES stay in
// structural sync; it says nothing about whether handleRoadmap actually
// COPIES the value through roadmapMissionToContract and the inline
// contract.RoadmapCampaign construction -- the two call sites this change
// touched in cmd/commandem/web.go.
func TestWebRoadmapTheaterField(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	wd := t.TempDir()
	if err := os.WriteFile(filepath.Join(wd, "commandem.toml"), []byte("name = \"ClientsCo\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "ClientsCo", WorkingDir: wd}); err != nil {
		t.Fatal(err)
	}
	if err := registry.WriteRoadmap(wd, registry.Roadmap{
		Campaigns: []registry.Campaign{{Title: "iOS App", Status: "now", Theater: "clients"}},
		Missions:  []registry.Mission{{Title: "Ship login", Status: "now", Campaign: "iOS App"}},
	}); err != nil {
		t.Fatal(err)
	}

	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/roadmap", "test-web-token", "")
	if w.Code != 200 {
		t.Fatalf("GET /api/roadmap = %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Missions []struct {
			Title   string `json:"title"`
			Theater string `json:"theater"`
		} `json:"missions"`
		Campaigns []struct {
			Title   string `json:"title"`
			Theater string `json:"theater"`
		} `json:"campaigns"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v: %s", err, w.Body.String())
	}
	foundMission := false
	for _, m := range body.Missions {
		if m.Title == "Ship login" {
			foundMission = true
			if m.Theater != "clients" {
				t.Errorf("mission theater = %q, want %q", m.Theater, "clients")
			}
		}
	}
	if !foundMission {
		t.Fatalf("mission not found in response: %+v", body.Missions)
	}
	foundCampaign := false
	for _, c := range body.Campaigns {
		if c.Title == "iOS App" {
			foundCampaign = true
			if c.Theater != "clients" {
				t.Errorf("campaign theater = %q, want %q", c.Theater, "clients")
			}
		}
	}
	if !foundCampaign {
		t.Fatalf("campaign not found in response: %+v", body.Campaigns)
	}
}

// TestWebRoadmapTheaterProgressField proves the cross-project
// `theater_progress` rollup (theater synergy #2's web/mobile half, task
// claude-th-progress-ui) actually reaches GET /api/roadmap, the same way
// TestWebRoadmapTheaterField above proves the per-mission/campaign
// `theater` field does. internal/contract's TestRoadmapTypesMirrorRoadmap
// Package (RoadmapTheaterProgress/TheaterRollupRow) only proves the TYPES
// stay in structural sync; it says nothing about whether handleRoadmap
// actually COMPUTES and attaches the rollup.
func TestWebRoadmapTheaterProgressField(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	wd := t.TempDir()
	if err := os.WriteFile(filepath.Join(wd, "commandem.toml"), []byte("name = \"ClientsCo\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "ClientsCo", WorkingDir: wd}); err != nil {
		t.Fatal(err)
	}
	if err := registry.WriteRoadmap(wd, registry.Roadmap{
		Campaigns: []registry.Campaign{{Title: "iOS App", Status: "now", Theater: "clients"}},
		Missions:  []registry.Mission{{Title: "Ship login", Status: "now", Campaign: "iOS App"}},
	}); err != nil {
		t.Fatal(err)
	}

	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/roadmap", "test-web-token", "")
	if w.Code != 200 {
		t.Fatalf("GET /api/roadmap = %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		TheaterProgress []struct {
			Theater        string   `json:"theater"`
			Projects       []string `json:"projects"`
			MissionsDone   int      `json:"missions_done"`
			MissionsTotal  int      `json:"missions_total"`
			CampaignsDone  int      `json:"campaigns_done"`
			CampaignsTotal int      `json:"campaigns_total"`
		} `json:"theater_progress"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v: %s", err, w.Body.String())
	}
	if len(body.TheaterProgress) != 1 {
		t.Fatalf("theater_progress = %+v, want exactly one row", body.TheaterProgress)
	}
	row := body.TheaterProgress[0]
	if row.Theater != "clients" {
		t.Errorf("theater = %q, want %q", row.Theater, "clients")
	}
	if len(row.Projects) != 1 || row.Projects[0] != "ClientsCo" {
		t.Errorf("projects = %v, want [ClientsCo]", row.Projects)
	}
	if row.MissionsTotal != 1 || row.MissionsDone != 0 {
		t.Errorf("missions_done/total = %d/%d, want 0/1", row.MissionsDone, row.MissionsTotal)
	}
	if row.CampaignsTotal != 1 || row.CampaignsDone != 0 {
		t.Errorf("campaigns_done/total = %d/%d, want 0/1", row.CampaignsDone, row.CampaignsTotal)
	}
}

// TestWebRoadmapTheaterProgressOmittedWithoutTheaters proves the field is
// absent (never an empty array) when no registered project declares a
// theater -- mirroring cmd/commandem/roadmap.go's bare `roadmap --json`
// omit-when-empty contract on this web/mobile surface too.
func TestWebRoadmapTheaterProgressOmittedWithoutTheaters(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	wd := t.TempDir()
	if err := os.WriteFile(filepath.Join(wd, "commandem.toml"), []byte("name = \"NoTheater\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "NoTheater", WorkingDir: wd}); err != nil {
		t.Fatal(err)
	}

	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/roadmap", "test-web-token", "")
	if w.Code != 200 {
		t.Fatalf("GET /api/roadmap = %d: %s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v: %s", err, w.Body.String())
	}
	if _, ok := body["theater_progress"]; ok {
		t.Errorf("theater_progress present with no theaters declared: %v", body["theater_progress"])
	}
}
