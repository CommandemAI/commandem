// Mission m-3dcd3ddc: the deadline-aware Timeline reads three things from
// the CLI, all additive. step.landed_at is the landing commit's committer
// time; a board card carries its Campaign title and that Campaign's due so
// the Mission can inherit a deadline; and a Campaign due date can be set,
// cleared and validated through `--set-campaign N --due`.
package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type deadlineCardJSON struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Due         string `json:"due"`
	Campaign    string `json:"campaign"`
	CampaignDue string `json:"campaign_due"`
	Step        *struct {
		Step      string `json:"step"`
		LandedSHA string `json:"landed_sha"`
		LandedAt  string `json:"landed_at"`
		CheckedAt string `json:"checked_at"`
	} `json:"step"`
}

func TestRoadmapDeadlineFieldsAndCampaignDue(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("alpha")

	for _, args := range [][]string{
		{"roadmap", "alpha", "--add-campaign", "Launch", "--status", "now"},
		{"roadmap", "alpha", "--add", "Ship it", "--status", "now", "--supports", "Launch"},
	} {
		if _, stderr, code := c.run(args...); code != 0 {
			t.Fatalf("%v exit %d: %s", args, code, stderr)
		}
	}
	id := missionIDFromRoadmap(t, c, "alpha")

	// Campaign due: invalid is refused with nothing written, valid is set.
	if _, stderr, code := c.run("roadmap", "alpha", "--set-campaign", "1", "--due", "next friday"); code == 0 || !strings.Contains(stderr, "YYYY-MM-DD") {
		t.Fatalf("invalid --due accepted: exit %d stderr %q", code, stderr)
	}
	if _, stderr, code := c.run("roadmap", "alpha", "--set-campaign", "1", "--due", "2026-12-01"); code != 0 {
		t.Fatalf("--set-campaign --due exit %d: %s", code, stderr)
	}

	// Land the Mission at a pinned time.
	writeF(t, filepath.Join(dir, "x.txt"), "x\n")
	missionStepRunGit(t, dir, "add", "-A")
	commit := exec.Command("git", "-C", dir, "commit", "-q", "-m", "feat: ship it\n\nMission: "+id)
	commit.Env = append(os.Environ(), "GIT_COMMITTER_DATE=2026-11-18T15:04:05Z", "GIT_AUTHOR_DATE=2026-11-18T15:04:05Z")
	if out, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	sha := missionStepRunGit(t, dir, "rev-parse", "HEAD")

	// Project view: step.landed_at, and the Campaign's due.
	out, stderr, code := c.run("roadmap", "alpha", "--json")
	if code != 0 {
		t.Fatalf("roadmap --json exit %d: %s", code, stderr)
	}
	var project struct {
		Missions  []deadlineCardJSON `json:"missions"`
		Campaigns []struct {
			Title string `json:"title"`
			Due   string `json:"due"`
		} `json:"campaigns"`
	}
	if err := json.Unmarshal([]byte(out), &project); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if len(project.Campaigns) != 1 || project.Campaigns[0].Due != "2026-12-01" {
		t.Fatalf("campaign due not written: %+v", project.Campaigns)
	}
	if len(project.Missions) != 1 || project.Missions[0].Step == nil {
		t.Fatalf("missing mission step: %s", out)
	}
	if s := project.Missions[0].Step; s.LandedSHA != sha || s.LandedAt != "2026-11-18T15:04:05Z" {
		t.Errorf("roadmap --json step landed_sha=%q landed_at=%q, want %s at 2026-11-18T15:04:05Z", s.LandedSHA, s.LandedAt, sha)
	}
	if s := project.Missions[0].Step; s.CheckedAt != "" {
		t.Errorf("checked_at %q on a Mission no verifier saw", s.CheckedAt)
	}

	// Board view: the same landed_at, plus the inherited deadline inputs.
	out, stderr, code = c.run("roadmap", "--board", "--json")
	if code != 0 {
		t.Fatalf("roadmap --board --json exit %d: %s", code, stderr)
	}
	var board struct {
		Missions []deadlineCardJSON `json:"missions"`
	}
	if err := json.Unmarshal([]byte(out), &board); err != nil {
		t.Fatalf("decode board: %v\n%s", err, out)
	}
	var card *deadlineCardJSON
	for i := range board.Missions {
		if board.Missions[i].ID == id {
			card = &board.Missions[i]
		}
	}
	if card == nil {
		t.Fatalf("board is missing %s: %s", id, out)
	}
	if card.Campaign != "Launch" || card.CampaignDue != "2026-12-01" || card.Due != "" {
		t.Errorf("board card campaign=%q campaign_due=%q due=%q, want Launch/2026-12-01/empty", card.Campaign, card.CampaignDue, card.Due)
	}
	if card.Step == nil || card.Step.LandedAt != "2026-11-18T15:04:05Z" {
		t.Errorf("board card step = %+v, want landed_at 2026-11-18T15:04:05Z", card.Step)
	}

	// Clearing the Campaign due removes the inherited deadline.
	if _, stderr, code := c.run("roadmap", "alpha", "--set-campaign", "1", "--due", ""); code != 0 {
		t.Fatalf("clear --due exit %d: %s", code, stderr)
	}
	out, _, _ = c.run("roadmap", "--board", "--json")
	if strings.Contains(out, `"campaign_due"`) {
		t.Errorf("campaign_due still present after clearing: %s", out)
	}
}
