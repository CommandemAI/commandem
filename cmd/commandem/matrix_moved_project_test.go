package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// U4: sessions recorded under a project's previous path still belong to it.
func TestMovedProjectMapsThroughPreviousPaths(t *testing.T) {
	home, cfg, profiles, _ := matrixFixture(t)
	oldPath := filepath.Join(home, "project-before-move")
	// The registry record gains previous_paths (loaded from TOML, as on disk).
	regDir := filepath.Join(home, "registry")
	body := fmt.Sprintf("name = %q\nworking_dir = %q\nprevious_paths = [%q]\n", "Project", cfg[0].WorkingDir, oldPath)
	writeMatrixFixture(t, filepath.Join(regDir, "Project.toml"), body)
	configs, err := registry.LoadFrom(regDir)
	if err != nil || len(configs) != 1 {
		t.Fatalf("load registry: %v %v", configs, err)
	}

	// A transcript recorded under the old folder, plus one with no cwd at all
	// whose folder name matches the new path uniquely.
	claudeProjects := filepath.Join(profiles["claude"][0].Home, "projects")
	line := func(cwd string) string {
		cwdField := ""
		if cwd != "" {
			cwdField = `"cwd":"` + cwd + `",`
		}
		return strings.Join([]string{
			`{"type":"user",` + cwdField + `"uuid":"u1","message":{"role":"user","content":"moved alpha"},"timestamp":"2026-09-03T10:00:00Z"}`,
			`{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"text","text":"one"}]},"timestamp":"2026-09-03T10:00:01Z"}`,
			`{"type":"user","uuid":"u2","message":{"role":"user","content":"moved beta"},"timestamp":"2026-09-03T10:00:02Z"}`,
			`{"type":"assistant","uuid":"a2","message":{"role":"assistant","content":[{"type":"text","text":"two"}]},"timestamp":"2026-09-03T10:00:03Z"}`,
		}, "\n") + "\n"
	}
	writeMatrixFixture(t, filepath.Join(claudeProjects, claude.EncodePath(oldPath), "moved.jsonl"), line(oldPath))
	writeMatrixFixture(t, filepath.Join(claudeProjects, claude.EncodePath(cfg[0].WorkingDir), "nocwd.jsonl"), line(""))
	writeMatrixFixture(t, profiles["codex"][0].Home+"/sessions/2026/09/03/rollout-old.jsonl",
		`{"timestamp":"2026-09-03T11:00:00Z","type":"session_meta","payload":{"id":"x-old","cwd":"`+oldPath+`"}}
{"timestamp":"2026-09-03T11:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"moved gamma"}}
{"timestamp":"2026-09-03T11:00:02Z","type":"event_msg","payload":{"type":"agent_message","message":"done"}}
`)

	stats := &sessiongraph.BuildStats{}
	data, _, _, _, err := refreshMatrixIndex(filepath.Join(home, "idx.json"), configs, profiles, stats)
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]bool{}
	for _, d := range data {
		titles[d.ID] = true
	}
	for _, want := range []string{"moved", "nocwd", "x-old"} {
		if !titles[want] {
			t.Errorf("session %q recorded under the old path was excluded: %v", want, titles)
		}
	}
	if err := os.RemoveAll(oldPath); err != nil {
		t.Fatal(err)
	}
}
