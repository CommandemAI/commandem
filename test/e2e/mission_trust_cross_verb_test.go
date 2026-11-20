// Fable's Plan-dashboard finding 1 (2026-11-19): `roadmap --board --json`
// and `roadmap <project> --json` graded the same Mission differently. 120
// Commandem Missions read declared_done in the project verb and legacy on
// the board, so a fleet "Done with proof" tile and a project one would
// disagree. The board fed missionstep a Mission stripped to id and status,
// so PredatesTracking saw no comments and always answered legacy. This case
// pins one trust_state per id across both verbs, on a repo whose Missions
// cover each branch of that rule.
package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRoadmapTrustStateAgreesAcrossBoardAndProject(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("alpha")

	// m-a1a1a1a1 lands through a trailer committed 2026-01-01, which sets
	// the project's earliest-trailer cutoff. m-b2b2b2b2 was marked done with
	// activity after that cutoff (declared_done); m-c3c3c3c3 only before it
	// (legacy); m-d4d4d4d4 has no comments (legacy).
	writeF(t, filepath.Join(dir, "commandem.toml"), `name = "alpha"

[[mission]]
  id = "m-a1a1a1a1"
  title = "Landed through a trailer"
  status = "now"

[[mission]]
  id = "m-b2b2b2b2"
  title = "Done after the convention, no evidence"
  status = "done"

  [[mission.comment]]
    text = "marked done"
    at = "2026-06-01T12:00:00Z"

[[mission]]
  id = "m-c3c3c3c3"
  title = "Done before the convention"
  status = "done"

  [[mission.comment]]
    text = "old work"
    at = "2025-01-01T12:00:00Z"

[[mission]]
  id = "m-d4d4d4d4"
  title = "Done with no comments"
  status = "done"
`)
	missionStepRunGit(t, dir, "add", "-A")
	commit := exec.Command("git", "-C", dir, "commit", "-q", "-m", "feat: land it\n\nMission: m-a1a1a1a1")
	commit.Env = append(os.Environ(),
		"GIT_AUTHOR_DATE=2026-01-01T12:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T12:00:00Z")
	if out, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}

	type row struct {
		ID      string `json:"id"`
		Project string `json:"project"`
		Step    *struct {
			Step       string `json:"step"`
			TrustState string `json:"trust_state"`
		} `json:"step,omitempty"`
	}
	read := func(args ...string) map[string]string {
		t.Helper()
		out, stderr, code := c.run(args...)
		if code != 0 {
			t.Fatalf("%s exit %d: %s", strings.Join(args, " "), code, stderr)
		}
		var decoded struct {
			Missions []row `json:"missions"`
		}
		if err := json.Unmarshal([]byte(out), &decoded); err != nil {
			t.Fatalf("decode %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		got := map[string]string{}
		for _, m := range decoded.Missions {
			if m.Project != "" && m.Project != "alpha" {
				continue
			}
			if m.Step == nil {
				t.Fatalf("%s: Mission %s has no step", strings.Join(args, " "), m.ID)
			}
			got[m.ID] = m.Step.TrustState
		}
		return got
	}
	project := read("roadmap", "alpha", "--json")
	board := read("roadmap", "--board", "--json")

	want := map[string]string{
		"m-a1a1a1a1": "claimed",
		"m-b2b2b2b2": "declared_done",
		"m-c3c3c3c3": "legacy",
		"m-d4d4d4d4": "legacy",
	}
	for id, state := range want {
		if project[id] != state {
			t.Errorf("roadmap alpha --json: %s trust_state = %q, want %q", id, project[id], state)
		}
		if board[id] != project[id] {
			t.Errorf("%s trust_state differs across verbs: board %q, project %q", id, board[id], project[id])
		}
	}
	if len(board) != len(want) || len(project) != len(want) {
		t.Errorf("Mission count: board %d, project %d, want %d", len(board), len(project), len(want))
	}
}
