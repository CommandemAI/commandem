package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

func linkRuns(t *testing.T, c *cli) []struct {
	Task         string `json:"task"`
	MissionID    string `json:"mission_id"`
	MissionBasis string `json:"mission_basis"`
	MissionRef   string `json:"mission_ref"`
} {
	t.Helper()
	out, stderr, code := c.run("queue", "--json")
	if code != 0 {
		t.Fatalf("queue: %d %s", code, stderr)
	}
	var payload struct {
		Runs []struct {
			Task         string `json:"task"`
			MissionID    string `json:"mission_id"`
			MissionBasis string `json:"mission_basis"`
			MissionRef   string `json:"mission_ref"`
		} `json:"runs"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatal(err)
	}
	return payload.Runs
}

// A launch names a Mission, says there is none, or is recorded as not asked.
func TestMissionOrExplicitNone(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("mc")
	if _, stderr, code := c.run("roadmap", "mc", "--add", "A thing to do"); code != 0 {
		t.Fatalf("roadmap add: %d %s", code, stderr)
	}
	out, _, _ := c.run("roadmap", "mc", "--json")
	i := strings.Index(out, `"m-`)
	if i < 0 {
		t.Fatalf("no Mission id in %s", out)
	}
	id := out[i+1 : i+1+10]

	if _, stderr, code := c.run("enqueue", "mc", "with a mission", "--mission", id); code != 0 {
		t.Fatalf("--mission: %d %s", code, stderr)
	}
	if _, stderr, code := c.run("enqueue", "mc", "explicitly none", "--no-mission"); code != 0 {
		t.Fatalf("--no-mission: %d %s", code, stderr)
	}
	_, stderr, code := c.run("enqueue", "mc", "neither flag")
	if code != 0 || !strings.Contains(stderr, "no Mission given") {
		t.Fatalf("neither flag must warn and proceed (exit 0), got %d %q", code, stderr)
	}
	if _, _, code := c.run("enqueue", "mc", "both", "--mission", id, "--no-mission"); code != 2 {
		t.Fatalf("both flags must exit 2, got %d", code)
	}
	if _, stderr, code := c.runEnv([]string{"COMMANDEM_REQUIRE_MISSION=1"}, "enqueue", "mc", "required"); code != 2 || !strings.Contains(stderr, "require_mission") {
		t.Fatalf("neither + require must exit 2, got %d %q", code, stderr)
	}
	got := map[string][3]string{}
	for _, r := range linkRuns(t, c) {
		got[r.Task] = [3]string{r.MissionID, r.MissionBasis, r.MissionRef}
	}
	if g := got["with a mission"]; g[0] != id || g[1] != "flag" || !strings.HasSuffix(g[2], "@"+id) {
		t.Errorf("--mission run: %v", g)
	}
	if g := got["explicitly none"]; g[0] != "" || g[1] != "none" {
		t.Errorf("--no-mission run: %v", g)
	}
	if g := got["neither flag"]; g[0] != "" || g[1] != "" {
		t.Errorf("a launch that was never asked must read unknown (no basis): %v", g)
	}
	if _, ok := got["both"]; ok {
		t.Error("a refused launch created a run (both)")
	}
	if _, ok := got["required"]; ok {
		t.Error("a refused launch created a run (require)")
	}
}
