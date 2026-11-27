package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/teamboard"
)

const orgManifest = `name = "demo"

[[mission]]
id = "m-aaaaaaaa"
title = "Ship the thing"
status = "now"
note = "PRIVATE-NOTE-MARKER"

[[mission.task]]
title = "first"
done = true

[[mission.task]]
id = "t-ask1"
title = "Pick the vendor"
state = "ask"
step_kind = "decision"
ask_excerpt = "PRIVATE-EXCERPT-MARKER"
`

func writeOrgProject(t *testing.T, extra string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(orgManifest+extra), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestOrgBoardProjectsOnlyAllowedFields(t *testing.T) {
	dir := writeOrgProject(t, "")
	board, _, err := orgBoardFor(dir, teamboard.Titles, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(board)
	if strings.Contains(string(raw), "PRIVATE-") {
		t.Fatalf("notes or excerpts reached the board: %s", raw)
	}
	m := board.Missions[0]
	if m.ID != "m-aaaaaaaa" || m.Title != "Ship the thing" || m.TasksDone != 1 || m.TasksTotal != 2 || m.OpenSteps != 1 || m.Steps[0].Title != "Pick the vendor" {
		t.Fatalf("unexpected projection: %+v", m)
	}
	states, _, err := orgBoardFor(dir, teamboard.States, false, nil)
	if err != nil || states.Missions[0].Title != "" || states.Missions[0].Steps[0].Title != "" {
		t.Fatalf("level states must carry no titles: %+v %v", states, err)
	}
}

func TestOrgBoardRefusesRestrictedProjects(t *testing.T) {
	for _, extra := range []string{"\n[privacy]\nclassification = \"restricted\"\n", "\n[privacy]\nrestricted_paths = [\"secrets/\"]\n"} {
		if _, _, err := orgBoardFor(writeOrgProject(t, extra), teamboard.Titles, false, nil); err == nil {
			t.Fatalf("a restricted project must not be shareable (%q)", extra)
		}
	}
}

func TestOrgOnlyReadVerbsRunUnattended(t *testing.T) {
	want := map[string]bool{"status": true, "ls": true, "board": true, "push": true, "pull": true}
	if len(orgReadOnlyVerbs) != len(want) {
		t.Fatalf("read-only verbs changed: %v", orgReadOnlyVerbs)
	}
	for v := range want {
		if !orgReadOnlyVerbs[v] {
			t.Fatalf("%s must run unattended", v)
		}
	}
}
