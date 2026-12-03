package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/writewindow"
)

func TestWindowHoldMissionUsesBaseRoadmapAndSurvivesRelease(t *testing.T) {
	wbpruneHome(t)
	base := wbpruneRepo(t, "fixture")
	slot := filepath.Join(t.TempDir(), "codex-1")
	wbpruneGit(t, base, nil, "worktree", "add", "-b", "agent/codex-1", slot)
	if _, err := registry.Register(registry.ProjectConfig{Name: "fixture-codex-1", WorkingDir: slot}); err != nil {
		t.Fatal(err)
	}
	manifest := strings.Replace(missionFlagFixtureManifest, "MissionFlag Fixture", "fixture", 1)
	if err := os.WriteFile(filepath.Join(base, registry.ManifestName), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}

	code, out := execVerbStdout(t, "window", "hold", "fixture-codex-1", "--reason", "linked hold", "--mission", "fixture#1", "--json")
	if code != 0 {
		t.Fatalf("linked hold exit=%d: %s", code, out)
	}
	var result struct {
		Window writewindow.Lease `json:"window"`
	}
	const want = "fixture@m-1234abcd"
	if err := json.Unmarshal([]byte(out), &result); err != nil || result.Window.Project != "fixture" || result.Window.MissionRef != want {
		t.Fatalf("window hold = %+v, %v", result.Window, err)
	}
	if code, out := execVerb(t, "window", "show", "fixture"); code != 0 || !strings.Contains(out, want) {
		t.Fatalf("show did not report canonical link: %d %s", code, out)
	}
	result.Window = writewindow.Lease{}
	if code, out := execVerbStdout(t, "window", "release", "fixture", "--reason", "finished", "--json"); code != 0 {
		t.Fatalf("release failed: %d %s", code, out)
	} else if err := json.Unmarshal([]byte(out), &result); err != nil || result.Window.State != writewindow.Released || result.Window.MissionRef != want {
		t.Fatalf("window release = %+v, %v", result.Window, err)
	}
}

func TestWindowMissionRefusalsDoNotWrite(t *testing.T) {
	wbpruneHome(t)
	base := wbpruneRepo(t, "fixture")
	manifest := strings.Replace(missionFlagFixtureManifest, "MissionFlag Fixture", "fixture", 1)
	if err := os.WriteFile(filepath.Join(base, registry.ManifestName), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ action, ref string }{
		{"open", "fixture@m-1234abcd"},
		{"release", "fixture@m-1234abcd"},
		{"hold", "other@m-1234abcd"},
		{"hold", "fixture@m-00000000"},
		{"hold", ""},
	} {
		if code, out := execVerb(t, "window", tc.action, "fixture", "--reason", "fixture", "--mission", tc.ref); code == 0 {
			t.Fatalf("window %s accepted --mission %q: %s", tc.action, tc.ref, out)
		}
	}
	if got, err := writewindow.Default().Read("fixture"); err != nil || got != (writewindow.Lease{}) {
		t.Fatalf("invalid command wrote state: %+v, %v", got, err)
	}
}
