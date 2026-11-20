package roadmap

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// mkProject writes a manifest with the given missions into a fresh working dir and
// registers it, returning the working dir.
func mkProject(t *testing.T, name, missions string) string {
	t.Helper()
	wd := t.TempDir()
	body := fmt.Sprintf("name = %q\nworking_dir = %q\n\n%s", name, wd, missions)
	if err := os.WriteFile(filepath.Join(wd, "commandem.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: wd}); err != nil {
		t.Fatal(err)
	}
	return wd
}

func TestProgress(t *testing.T) {
	wd := t.TempDir()
	manifest := "name = \"P\"\n[[phase]]\ntitle=\"A\"\nstatus=\"done\"\n[[phase]]\ntitle=\"Ship\"\nstatus=\"now\"\n[[phase]]\ntitle=\"C\"\nstatus=\"next\"\n"
	os.WriteFile(filepath.Join(wd, "commandem.toml"), []byte(manifest), 0o644)
	now, done, total := Progress(wd)
	if now != "Ship" || done != 1 || total != 3 {
		t.Errorf("Progress = (%q,%d,%d), want (Ship,1,3)", now, done, total)
	}
	if n, d, tot := Progress(t.TempDir()); n != "" || d != 0 || tot != 0 {
		t.Errorf("no-manifest Progress = (%q,%d,%d), want empty", n, d, tot)
	}
}

func TestRollupAndBoard(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// Active project (has a "now" mission), 1/2 done.
	mkProject(t, "Active", "[[milestone]]\ntitle=\"Launch\"\nstatus=\"now\"\nwhy=\"Reach users\"\n[[phase]]\nid=\"m-12abcdef\"\ntitle=\"done1\"\nstatus=\"done\"\nmilestone=\"Launch\"\n[[phase]]\ntitle=\"go\"\nstatus=\"now\"\nmilestone=\"Launch\"\n")
	// Idle project (no "now"), 1/1 done -> complete.
	mkProject(t, "Idle", "[[phase]]\ntitle=\"shipped\"\nstatus=\"done\"\n")

	rows, done, total, active := Rollup()
	if len(rows) != 2 {
		t.Fatalf("Rollup rows = %d, want 2: %+v", len(rows), rows)
	}
	// Active sorts first (has a "now" mission).
	if rows[0].Project != "Active" || rows[0].Now != "go" {
		t.Errorf("row[0] = %+v, want Active/now=go first", rows[0])
	}
	// "go" has no stamped id, so NowRef falls back to the legacy ordinal
	// form -- it is the 2nd mission in Active's manifest.
	if rows[0].NowRef != "Active#2" {
		t.Errorf("row[0].NowRef = %q, want legacy ordinal Active#2", rows[0].NowRef)
	}
	// Idle has no "now" mission, so NowRef must stay empty rather than
	// naming a stale/arbitrary mission.
	if rows[1].Project != "Idle" || rows[1].NowRef != "" {
		t.Errorf("row[1] = %+v, want Idle with empty NowRef", rows[1])
	}
	if done != 2 || total != 3 || active != 1 {
		t.Errorf("aggregates = done %d total %d active %d, want 2/3/1", done, total, active)
	}

	cards := Board()
	if len(cards) != 3 { // 2 + 1 phases across the two projects
		t.Fatalf("Board cards = %d, want 3: %+v", len(cards), cards)
	}
	// The 1-based Index maps a drag to `roadmap <p> --set N`.
	for _, c := range cards {
		if c.Index < 1 {
			t.Errorf("card index must be 1-based, got %d for %+v", c.Index, c)
		}
	}
	missionCards, campaigns := BoardData()
	for _, card := range missionCards {
		if card.Title == "done1" && card.ID != "m-12abcdef" {
			t.Errorf("BoardData Mission durable id = %q, want m-12abcdef", card.ID)
		}
	}
	if len(campaigns) != 1 {
		t.Fatalf("BoardData milestones = %d, want 1: %+v", len(campaigns), campaigns)
	}
	got := campaigns[0]
	if got.Project != "Active" || got.Index != 1 || got.Title != "Launch" ||
		got.MissionsDone != 1 || got.MissionsTotal != 2 {
		t.Errorf("milestone = %+v, want Active M1 Launch with 1/2 phases done", got)
	}
}

// TestRollupNowRefDurableID is the companion to TestRollupAndBoard's legacy-
// ordinal assertion: when the manifest HAS stamped the "now" mission with a
// stable id, NowRef must use the durable "Project@m-xxxxxxxx" form (the same
// convention missionCardRef uses for the kanban board) rather than the
// ordinal fallback -- the form a chat draft embeds so the turn anchors to
// the durable Mission identity, not a position that reordering would break.
func TestRollupNowRefDurableID(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mkProject(t, "Durable", "[[phase]]\nid=\"m-fed79cd3\"\ntitle=\"Ship it\"\nstatus=\"now\"\n")

	rows, _, _, _ := Rollup()
	if len(rows) != 1 {
		t.Fatalf("Rollup rows = %d, want 1: %+v", len(rows), rows)
	}
	if rows[0].Now != "Ship it" || rows[0].NowRef != "Durable@m-fed79cd3" {
		t.Errorf("row = %+v, want now=%q now_ref=%q", rows[0], "Ship it", "Durable@m-fed79cd3")
	}
}

func TestAttachedGatePrefersMissionRefThenDurableIDThenProjectDefault(t *testing.T) {
	gates := []missionGate{
		{id: "default", readiness: "preflighted"},
		{id: "m-12345678", readiness: "draft"},
		{id: "special", missionRef: "Demo@m-12345678", readiness: "stale"},
	}
	if got, ok := attachedGate(gates, "Demo@m-12345678", "m-12345678"); !ok || got.id != "special" {
		t.Fatalf("exact mission ref = %+v, %v", got, ok)
	}
	if got, ok := attachedGate(gates, "Demo@m-87654321", "m-12345678"); !ok || got.id != "m-12345678" {
		t.Fatalf("durable id = %+v, %v", got, ok)
	}
	if got, ok := attachedGate(gates, "Demo@m-87654321", "m-87654321"); !ok || got.id != "default" {
		t.Fatalf("project default = %+v, %v", got, ok)
	}
}

func TestAnnotateDependencyIssuesNamesMissingInvalidAndCrossProjectCycle(t *testing.T) {
	cards := []MissionCard{
		{Project: "A", ID: "m-11111111", Index: 1, DependsOn: []string{"B@m-22222222", "broken"}},
		{Project: "B", ID: "m-22222222", Index: 1, DependsOn: []string{"A@m-11111111"}},
		{Project: "C", ID: "m-33333333", Index: 1, DependsOn: []string{"D@m-44444444"}},
	}
	got := AnnotateDependencyIssues(cards)
	if !containsString(got[0].DependencyIssues, "invalid dependency: broken") {
		t.Fatalf("invalid ref not surfaced: %+v", got[0].DependencyIssues)
	}
	cycle := "dependency cycle: A@m-11111111 -> B@m-22222222 -> A@m-11111111"
	if !containsString(got[0].DependencyIssues, cycle) || !containsString(got[1].DependencyIssues, cycle) {
		t.Fatalf("cross-project cycle not attached to both members: A=%+v B=%+v", got[0].DependencyIssues, got[1].DependencyIssues)
	}
	if !containsString(got[2].DependencyIssues, "missing dependency: D@m-44444444") {
		t.Fatalf("missing ref not surfaced: %+v", got[2].DependencyIssues)
	}
	if len(cards[0].DependencyIssues) != 0 {
		t.Fatal("AnnotateDependencyIssues mutated its input")
	}
}

func TestAnnotateDependencyIssuesLegacyRefSurvivesUnrelatedReorder(t *testing.T) {
	cards := []MissionCard{
		{Project: "P", ID: "m-aaaaaaaa", Index: 2, DependsOn: []string{"P#1"}},
		{Project: "P", ID: "m-bbbbbbbb", Index: 1},
	}
	got := AnnotateDependencyIssues(cards)
	if len(got[0].DependencyIssues) != 0 {
		t.Fatalf("resolvable legacy ref was treated as broken: %+v", got[0].DependencyIssues)
	}
	// Durable refs resolve by id, independent of the target's display index.
	cards[0].DependsOn = []string{"P@m-bbbbbbbb"}
	cards[1].Index = 9
	got = AnnotateDependencyIssues(cards)
	if len(got[0].DependencyIssues) != 0 {
		t.Fatalf("durable ref broke after reorder: %+v", got[0].DependencyIssues)
	}
}

// TestBoardDataResolvesMissionTheaterFromCampaign is the companion to
// internal/registry's TestCampaignTheaterRoundTrips: Theater lives on
// registry.Campaign, but the Plan board renders MISSION cards, which carry
// no Campaign link of their own prior to this fix (the board showed nothing
// about theaters, the gap the coordinator's task named). BoardDataWithOptions
// must resolve each mission's own Campaign (a title string) to that
// Campaign's Theater and attach it to the card, matching the lookup
// cmd/commandem/opsource.go's opMissionInTheater performs for
// `op plan --theater`. A mission with no Campaign, or whose Campaign
// declares no Theater, must get an empty Theater rather than erroring or
// inheriting an unrelated one.
func TestBoardDataResolvesMissionTheaterFromCampaign(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mkProject(t, "ClientsCo",
		"[[campaign]]\ntitle=\"iOS App\"\nstatus=\"now\"\ntheater=\"clients\"\n"+
			"[[campaign]]\ntitle=\"Internal Tools\"\nstatus=\"now\"\n"+
			"[[mission]]\ntitle=\"Ship login\"\nstatus=\"now\"\ncampaign=\"iOS App\"\n"+
			"[[mission]]\ntitle=\"Fix CI\"\nstatus=\"now\"\ncampaign=\"Internal Tools\"\n"+
			"[[mission]]\ntitle=\"Unaligned\"\nstatus=\"now\"\n")

	cards, campaigns := BoardData()
	byTitle := map[string]MissionCard{}
	for _, c := range cards {
		byTitle[c.Title] = c
	}
	if got := byTitle["Ship login"].Theater; got != "clients" {
		t.Errorf("mission in a themed campaign: Theater = %q, want %q", got, "clients")
	}
	if got := byTitle["Fix CI"].Theater; got != "" {
		t.Errorf("mission in an untheme campaign: Theater = %q, want empty", got)
	}
	if got := byTitle["Unaligned"].Theater; got != "" {
		t.Errorf("mission with no campaign: Theater = %q, want empty", got)
	}

	byCampaignTitle := map[string]CampaignCard{}
	for _, c := range campaigns {
		byCampaignTitle[c.Title] = c
	}
	if got := byCampaignTitle["iOS App"].Theater; got != "clients" {
		t.Errorf("CampaignCard Theater = %q, want %q", got, "clients")
	}
	if got := byCampaignTitle["Internal Tools"].Theater; got != "" {
		t.Errorf("CampaignCard Theater = %q, want empty", got)
	}
}

// Mission m-3dcd3ddc: a Mission's effective deadline is its own due, else its
// Campaign's. The board card carries its Campaign title and that Campaign's
// due so the Timeline can inherit without a client-side join; the card's own
// `due` stays exactly the Mission's own value.
func TestBoardDataCarriesCampaignAndCampaignDue(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mkProject(t, "DueCo",
		"[[campaign]]\ntitle=\"Launch\"\nstatus=\"now\"\ndue=\"2026-12-01\"\n"+
			"[[campaign]]\ntitle=\"Undated\"\nstatus=\"now\"\n"+
			"[[mission]]\ntitle=\"Inherits\"\nstatus=\"now\"\ncampaign=\"Launch\"\n"+
			"[[mission]]\ntitle=\"Own due\"\nstatus=\"now\"\ncampaign=\"Launch\"\ndue=\"2026-11-25\"\n"+
			"[[mission]]\ntitle=\"Undated campaign\"\nstatus=\"now\"\ncampaign=\"Undated\"\n"+
			"[[mission]]\ntitle=\"Loose\"\nstatus=\"now\"\n")

	cards, _ := BoardData()
	byTitle := map[string]MissionCard{}
	for _, c := range cards {
		byTitle[c.Title] = c
	}
	if c := byTitle["Inherits"]; c.Campaign != "Launch" || c.CampaignDue != "2026-12-01" || c.Due != "" {
		t.Errorf("Inherits: campaign=%q campaign_due=%q due=%q, want Launch/2026-12-01/empty", c.Campaign, c.CampaignDue, c.Due)
	}
	if c := byTitle["Own due"]; c.Due != "2026-11-25" || c.CampaignDue != "2026-12-01" {
		t.Errorf("Own due: due=%q campaign_due=%q", c.Due, c.CampaignDue)
	}
	if c := byTitle["Undated campaign"]; c.Campaign != "Undated" || c.CampaignDue != "" {
		t.Errorf("Undated campaign: campaign=%q campaign_due=%q", c.Campaign, c.CampaignDue)
	}
	if c := byTitle["Loose"]; c.Campaign != "" || c.CampaignDue != "" {
		t.Errorf("Loose: campaign=%q campaign_due=%q, want empty", c.Campaign, c.CampaignDue)
	}
}
