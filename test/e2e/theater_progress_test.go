// Theater synergy #2 ("Theater progress on Home and Week",
// orchestration/evidence/theater-synergies-20261029/DESIGN.md section 2):
// `commandem roadmap --json` and `commandem week --json` both gain an
// additive `theater_progress` field summarizing Mission/Campaign done/total
// per theater, across every member project. This drives the REAL compiled
// binary over two registered projects sharing a theater and asserts the
// field on both verbs' JSON envelopes.
package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type theaterProgressRow struct {
	Theater        string   `json:"theater"`
	Projects       []string `json:"projects"`
	MissionsDone   int      `json:"missions_done"`
	MissionsTotal  int      `json:"missions_total"`
	CampaignsDone  int      `json:"campaigns_done"`
	CampaignsTotal int      `json:"campaigns_total"`
}

// writeTheaterRepo registers a project (git repo + commandem.toml) whose
// manifest body is supplied verbatim, mirroring TestOpPlanTheaterScopes
// CandidatesAndDispatchesNothing's writeOpRepo helper.
func writeTheaterRepo(t *testing.T, c *cli, name, manifestBody string) string {
	t.Helper()
	repo := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(repo, "commandem.toml"), "name = \""+name+"\"\n\n"+manifestBody)
	writeF(t, filepath.Join(repo, "README.md"), "scratch theater-progress e2e repo\n")
	for _, a := range [][]string{
		{"init", "-q", "-b", "main"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, stderr, code := c.run("add", repo); code != 0 {
		t.Fatalf("add %s: exit %d: %s", name, code, stderr)
	}
	return repo
}

func setUpTheaterProjects(t *testing.T, c *cli) {
	t.Helper()
	writeTheaterRepo(t, c, "theater-e2e-alpha",
		"[[campaign]]\nid = \"c-alpha1\"\ntitle = \"Launch\"\nstatus = \"now\"\ntheater = \"web\"\n\n"+
			"[[campaign]]\nid = \"c-alpha2\"\ntitle = \"Polish\"\nstatus = \"done\"\ntheater = \"web\"\n\n"+
			"[[mission]]\nid = \"m-alpha1\"\ntitle = \"Build landing\"\nstatus = \"done\"\ncampaign = \"Launch\"\n\n"+
			"[[mission]]\nid = \"m-alpha2\"\ntitle = \"Ship landing\"\nstatus = \"now\"\ncampaign = \"Launch\"\n")
	writeTheaterRepo(t, c, "theater-e2e-beta",
		"[[campaign]]\nid = \"c-beta1\"\ntitle = \"Docs\"\nstatus = \"now\"\ntheater = \"web\"\n\n"+
			"[[mission]]\nid = \"m-beta1\"\ntitle = \"Write docs\"\nstatus = \"done\"\ncampaign = \"Docs\"\n\n"+
			"[[mission]]\nid = \"m-beta2\"\ntitle = \"Review docs\"\nstatus = \"now\"\ncampaign = \"Docs\"\n")
}

func assertWebTheaterRow(t *testing.T, rows []theaterProgressRow, source string) {
	t.Helper()
	var web *theaterProgressRow
	for i := range rows {
		if rows[i].Theater == "web" {
			web = &rows[i]
		}
	}
	if web == nil {
		t.Fatalf("%s theater_progress missing a %q row: %+v", source, "web", rows)
	}
	if len(web.Projects) != 2 || web.Projects[0] != "theater-e2e-alpha" || web.Projects[1] != "theater-e2e-beta" {
		t.Errorf("%s web.projects = %+v, want both member projects sorted", source, web.Projects)
	}
	// alpha: 1/2 Missions done. beta: 1/2 Missions done. Summed: 2/4.
	if web.MissionsDone != 2 || web.MissionsTotal != 4 {
		t.Errorf("%s web missions = %d/%d, want 2/4", source, web.MissionsDone, web.MissionsTotal)
	}
	// alpha's theater campaigns: Launch(now)+Polish(done) = 2 total, 1 done.
	// beta's: Docs(now) = 1 total, 0 done. Summed: 3 total, 1 done.
	if web.CampaignsDone != 1 || web.CampaignsTotal != 3 {
		t.Errorf("%s web campaigns = %d/%d, want 1/3", source, web.CampaignsDone, web.CampaignsTotal)
	}
}

// TestRoadmapJSONCarriesTheaterProgress drives `commandem roadmap --json`
// over two real registered projects sharing theater "web" and confirms the
// additive theater_progress field summarizes both correctly.
func TestRoadmapJSONCarriesTheaterProgress(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	setUpTheaterProjects(t, c)

	out, stderr, code := c.run("roadmap", "--json")
	if code != 0 {
		t.Fatalf("roadmap --json exit %d: %s", code, stderr)
	}
	var decoded struct {
		TheaterProgress []theaterProgressRow `json:"theater_progress"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode roadmap --json: %v\n%s", err, out)
	}
	assertWebTheaterRow(t, decoded.TheaterProgress, "roadmap --json")
}

// TestWeekJSONCarriesTheaterProgress is the same assertion against
// `commandem week --json`, proving the additive field followed the
// ExperimentCampaigns wiring precedent into the Week surface too.
func TestWeekJSONCarriesTheaterProgress(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	setUpTheaterProjects(t, c)

	out, stderr, code := c.run("week", "--json")
	if code != 0 {
		t.Fatalf("week --json exit %d: %s", code, stderr)
	}
	var decoded struct {
		TheaterProgress []theaterProgressRow `json:"theater_progress"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode week --json: %v\n%s", err, out)
	}
	assertWebTheaterRow(t, decoded.TheaterProgress, "week --json")
}

// TestRoadmapJSONOmitsTheaterProgressWithoutTheaters confirms the additive
// field is entirely ABSENT (not an empty array) when no registered project
// declares any theater -- the same "omitted, not false/empty" contract
// roadmap_pin_test.go already pins for the `pinned` field.
func TestRoadmapJSONOmitsTheaterProgressWithoutTheaters(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("no-theater-project")
	if _, stderr, code := c.run("roadmap", "no-theater-project", "--add", "Ship it", "--status", "now"); code != 0 {
		t.Fatalf("roadmap --add exit %d: %s", code, stderr)
	}

	out, stderr, code := c.run("roadmap", "--json")
	if code != 0 {
		t.Fatalf("roadmap --json exit %d: %s", code, stderr)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode roadmap --json: %v\n%s", err, out)
	}
	if _, ok := decoded["theater_progress"]; ok {
		t.Fatalf("theater_progress must be omitted with no theaters declared, got %s", decoded["theater_progress"])
	}
}

// TestTheaterProgressLabelsItsScope: the same theater is counted three ways
// (whole member-project Missions in roadmap/week, theater-declaring Campaigns
// only for Campaign counts, Campaign-scoped Missions in Plan), so every
// projection must say which scope it used. Counts stay unchanged.
func TestTheaterProgressLabelsItsScope(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	setUpTheaterProjects(t, c)

	for _, verb := range []string{"roadmap", "week"} {
		out, stderr, code := c.run(verb, "--json")
		if code != 0 {
			t.Fatalf("%s --json exit %d: %s", verb, code, stderr)
		}
		var decoded struct {
			TheaterProgress []struct {
				Theater       string `json:"theater"`
				MissionScope  string `json:"mission_scope"`
				CampaignScope string `json:"campaign_scope"`
				ProjectScope  string `json:"project_scope"`
			} `json:"theater_progress"`
		}
		if err := json.Unmarshal([]byte(out), &decoded); err != nil || len(decoded.TheaterProgress) != 1 {
			t.Fatalf("%s: decode err=%v rows=%d\n%s", verb, err, len(decoded.TheaterProgress), out)
		}
		r := decoded.TheaterProgress[0]
		if r.MissionScope == "" || r.CampaignScope == "" || r.ProjectScope != "all registered projects except hidden workbench lanes" {
			t.Errorf("%s: scope labels missing or wrong: %+v", verb, r)
		}
	}

	out, stderr, code := c.run("roadmap")
	if code != 0 {
		t.Fatalf("roadmap exit %d: %s", code, stderr)
	}
	for _, want := range []string{"Theater progress", "every Mission of each member project", "counts toward each", "hidden workbench lanes", "only Campaigns that declare this theater", "web  Missions 2/4, Campaigns 1/3"} {
		if !strings.Contains(out, want) {
			t.Errorf("roadmap text missing %q:\n%s", want, out)
		}
	}
}
