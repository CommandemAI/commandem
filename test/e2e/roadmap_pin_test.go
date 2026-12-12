// the roadmap pin sort design note (internal): owner-pinned Missions/Campaigns are
// OWNER VIEW STATE, written to the support dir's roadmap_pins.json, never
// to commandem.toml. These blackbox cases drive `roadmap --pin/--unpin/
// --pin-campaign/--unpin-campaign` against the real shipped binary and
// confirm the additive `pinned` field surfaces on both the single-project
// `roadmap <project> --json` and the fleet-wide `roadmap --board --json`.
package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

type roadmapPinJSON struct {
	Campaigns []struct {
		ID     string `json:"id"`
		Title  string `json:"title"`
		Pinned bool   `json:"pinned"`
	} `json:"campaigns"`
	Missions []struct {
		ID     string `json:"id"`
		Title  string `json:"title"`
		Pinned bool   `json:"pinned"`
	} `json:"missions"`
}

func readRoadmapPinJSON(t *testing.T, c *cli, project string) roadmapPinJSON {
	t.Helper()
	out, stderr, code := c.run("roadmap", project, "--json")
	if code != 0 {
		t.Fatalf("roadmap --json exit %d: %s", code, stderr)
	}
	var decoded roadmapPinJSON
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode roadmap --json: %v\n%s", err, out)
	}
	return decoded
}

// TestRoadmapPinMissionRoundTrip pins Mission 1, confirms the single-project
// JSON view carries "pinned":true, unpins it, and confirms the field is
// gone again (additive-field contract: unpinned == omitted, not false).
func TestRoadmapPinMissionRoundTrip(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	if _, stderr, code := c.run("roadmap", "alpha", "--add", "Ship the thing", "--status", "now"); code != 0 {
		t.Fatalf("roadmap --add exit %d: %s", code, stderr)
	}

	before := readRoadmapPinJSON(t, c, "alpha")
	if len(before.Missions) != 1 || before.Missions[0].Pinned {
		t.Fatalf("expected one unpinned Mission before --pin, got %+v", before.Missions)
	}

	out, stderr, code := c.run("roadmap", "alpha", "--pin", "1")
	if code != 0 {
		t.Fatalf("roadmap --pin 1 exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, "Pinned") {
		t.Errorf("expected a confirmation naming the pin, got %q", out)
	}

	pinned := readRoadmapPinJSON(t, c, "alpha")
	if len(pinned.Missions) != 1 || !pinned.Missions[0].Pinned {
		t.Fatalf("expected the Mission pinned after --pin 1, got %+v", pinned.Missions)
	}

	// --json shape for the pin action itself.
	jsonOut, stderr, code := c.run("roadmap", "alpha", "--unpin", "1", "--json")
	if code != 0 {
		t.Fatalf("roadmap --unpin 1 --json exit %d: %s", code, stderr)
	}
	var unpinResp struct {
		Project string `json:"project"`
		Results []struct {
			Action string `json:"action"`
			Kind   string `json:"kind"`
			Index  int    `json:"index"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &unpinResp); err != nil {
		t.Fatalf("decode --unpin --json: %v\n%s", err, jsonOut)
	}
	if unpinResp.Project != "alpha" || len(unpinResp.Results) != 1 ||
		unpinResp.Results[0].Action != "unpin" || unpinResp.Results[0].Kind != "mission" || unpinResp.Results[0].Index != 1 {
		t.Fatalf("unexpected --unpin --json shape: %+v", unpinResp)
	}

	after := readRoadmapPinJSON(t, c, "alpha")
	if len(after.Missions) != 1 || after.Missions[0].Pinned {
		t.Fatalf("expected the Mission unpinned again, got %+v", after.Missions)
	}
}

// TestRoadmapPinCampaignRoundTrip mirrors the Mission case for Campaigns,
// using the --pin-campaign/--unpin-campaign flags (naming consistent with
// the existing --set-campaign convention).
func TestRoadmapPinCampaignRoundTrip(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("beta")

	if _, stderr, code := c.run("roadmap", "beta", "--add-campaign", "Grow the moat"); code != 0 {
		t.Fatalf("roadmap --add-campaign exit %d: %s", code, stderr)
	}

	if _, stderr, code := c.run("roadmap", "beta", "--pin-campaign", "1"); code != 0 {
		t.Fatalf("roadmap --pin-campaign 1 exit %d: %s", code, stderr)
	}
	pinned := readRoadmapPinJSON(t, c, "beta")
	if len(pinned.Campaigns) != 1 || !pinned.Campaigns[0].Pinned {
		t.Fatalf("expected the Campaign pinned after --pin-campaign 1, got %+v", pinned.Campaigns)
	}

	if _, stderr, code := c.run("roadmap", "beta", "--unpin-campaign", "1"); code != 0 {
		t.Fatalf("roadmap --unpin-campaign 1 exit %d: %s", code, stderr)
	}
	after := readRoadmapPinJSON(t, c, "beta")
	if len(after.Campaigns) != 1 || after.Campaigns[0].Pinned {
		t.Fatalf("expected the Campaign unpinned again, got %+v", after.Campaigns)
	}
}

// TestRoadmapPinOutOfRangeFails proves --pin never silently no-ops on a bad
// index -- it fails loudly with a nonzero exit, the same as --set/--rm do.
func TestRoadmapPinOutOfRangeFails(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("gamma")

	if _, stderr, code := c.run("roadmap", "gamma", "--pin", "1"); code == 0 {
		t.Fatalf("expected --pin 1 to fail with no Missions, got exit 0 (stderr %q)", stderr)
	}
}

// TestRoadmapPinSurvivesMove proves the whole point of keying pins by
// durable id rather than position: pin Mission 1, move it to position 2,
// and confirm the SAME Mission (now at index 2) still reads pinned.
func TestRoadmapPinSurvivesMove(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("delta")

	if _, stderr, code := c.run("roadmap", "delta", "--add", "First", "--status", "now"); code != 0 {
		t.Fatalf("roadmap --add First exit %d: %s", code, stderr)
	}
	if _, stderr, code := c.run("roadmap", "delta", "--add", "Second", "--status", "next"); code != 0 {
		t.Fatalf("roadmap --add Second exit %d: %s", code, stderr)
	}
	if _, stderr, code := c.run("roadmap", "delta", "--pin", "1"); code != 0 {
		t.Fatalf("roadmap --pin 1 exit %d: %s", code, stderr)
	}

	before := readRoadmapPinJSON(t, c, "delta")
	if len(before.Missions) != 2 || before.Missions[0].Title != "First" || !before.Missions[0].Pinned {
		t.Fatalf("expected First pinned at index 0 before move, got %+v", before.Missions)
	}

	if _, stderr, code := c.run("roadmap", "delta", "--move", "1", "--to", "2"); code != 0 {
		t.Fatalf("roadmap --move 1 --to 2 exit %d: %s", code, stderr)
	}

	after := readRoadmapPinJSON(t, c, "delta")
	if len(after.Missions) != 2 {
		t.Fatalf("expected 2 Missions after move, got %+v", after.Missions)
	}
	var first *struct {
		ID     string `json:"id"`
		Title  string `json:"title"`
		Pinned bool   `json:"pinned"`
	}
	for i := range after.Missions {
		if after.Missions[i].Title == "First" {
			first = &after.Missions[i]
		}
	}
	if first == nil {
		t.Fatalf("First Mission missing after move: %+v", after.Missions)
	}
	if !first.Pinned {
		t.Errorf("First Mission should STILL be pinned after --move (ref survives reorder), got unpinned: %+v", after.Missions)
	}
}

// TestRoadmapBoardShowsPinned proves the fleet-wide `--board --json` path
// (BoardData) carries the same additive pinned field for a Mission card.
func TestRoadmapBoardShowsPinned(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("epsilon")

	if _, stderr, code := c.run("roadmap", "epsilon", "--add", "Board me", "--status", "now"); code != 0 {
		t.Fatalf("roadmap --add exit %d: %s", code, stderr)
	}
	if _, stderr, code := c.run("roadmap", "epsilon", "--pin", "1"); code != 0 {
		t.Fatalf("roadmap --pin 1 exit %d: %s", code, stderr)
	}

	out, stderr, code := c.run("roadmap", "--board", "--json")
	if code != 0 {
		t.Fatalf("roadmap --board --json exit %d: %s", code, stderr)
	}
	var board struct {
		Missions []struct {
			Project string `json:"project"`
			Title   string `json:"title"`
			Pinned  bool   `json:"pinned"`
		} `json:"missions"`
	}
	if err := json.Unmarshal([]byte(out), &board); err != nil {
		t.Fatalf("decode --board --json: %v\n%s", err, out)
	}
	found := false
	for _, m := range board.Missions {
		if m.Project == "epsilon" && m.Title == "Board me" {
			found = true
			if !m.Pinned {
				t.Errorf("expected epsilon's pinned Mission card to carry pinned:true, got %+v", m)
			}
		}
	}
	if !found {
		t.Fatalf("epsilon's Mission card not found on the board: %s", out)
	}
}
