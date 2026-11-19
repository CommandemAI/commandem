package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

func TestAnnotateBoardLocalCommentCountsUsesStableTargets(t *testing.T) {
	cards := []roadmap.MissionCard{
		{Project: "Demo", ID: "m-1234abcd", Index: 1},
		{Project: "Demo", ID: "m-87654321", Index: 2},
		{Project: "Other", ID: "m-1234abcd", Index: 1},
	}
	campaigns := []roadmap.CampaignCard{{Project: "Demo", ID: "c-1234abcd", Index: 1}}
	counts := []collabsync.ThreadCount{
		{Target: collabsync.TargetRef{Kind: collabsync.TargetMission, ProjectID: "Demo", ObjectID: "m-1234abcd"}, Count: 3},
		{Target: collabsync.TargetRef{Kind: collabsync.TargetCampaign, ProjectID: "Demo", ObjectID: "c-1234abcd"}, Count: 2},
		{Target: collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "Demo", ObjectID: "Demo"}, Count: 7},
	}

	annotateBoardLocalCommentCounts(cards, campaigns, counts)

	if cards[0].LocalCommentCount != 3 || cards[1].LocalCommentCount != 0 || cards[2].LocalCommentCount != 0 {
		t.Fatalf("mission counts crossed a stable target boundary: %+v", cards)
	}
	if campaigns[0].LocalCommentCount != 2 {
		t.Fatalf("campaign count = %d, want 2", campaigns[0].LocalCommentCount)
	}
}

func missionTitles(ps []registry.Mission) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.Title)
	}
	return b.String()
}

func TestMoveMission(t *testing.T) {
	mk := func(s string) []registry.Mission {
		out := make([]registry.Mission, len(s))
		for i := range s {
			out[i] = registry.Mission{Title: string(s[i])}
		}
		return out
	}
	cases := []struct {
		start    string
		from, to int
		want     string
	}{
		{"ABCD", 0, 2, "BCAD"}, // first -> 3rd
		{"ABCD", 2, 0, "CABD"}, // 3rd -> first
		{"ABC", 0, 2, "BCA"},
		{"ABC", 2, 0, "CAB"},
		{"ABC", 1, 1, "ABC"}, // no-op
	}
	for _, c := range cases {
		if got := missionTitles(moveMission(mk(c.start), c.from, c.to)); got != c.want {
			t.Errorf("moveMission(%s, %d, %d) = %s, want %s", c.start, c.from, c.to, got, c.want)
		}
	}
}

func TestNormStatus(t *testing.T) {
	cases := []struct{ in, fallback, want string }{
		{"NOW", "next", "now"},
		{" done ", "next", "done"},
		{"next", "later", "next"},
		{"later", "now", "later"},
		{"bogus", "next", "next"},
		{"", "later", "later"},
	}
	for _, c := range cases {
		if got := normStatus(c.in, c.fallback); got != c.want {
			t.Errorf("normStatus(%q, %q) = %q, want %q", c.in, c.fallback, got, c.want)
		}
	}
}

func TestStatusMark(t *testing.T) {
	if !strings.HasPrefix(statusMark("done"), "[x]") {
		t.Errorf("done: %q", statusMark("done"))
	}
	if !strings.Contains(statusMark("now"), "NOW") {
		t.Errorf("now: %q", statusMark("now"))
	}
	if !strings.HasPrefix(statusMark("next"), "[ ]") {
		t.Errorf("next: %q", statusMark("next"))
	}
	if !strings.Contains(statusMark("bogus"), "later") {
		t.Errorf("fallback: %q", statusMark("bogus"))
	}
}

func TestProgressBar(t *testing.T) {
	if n := strings.Count(progressBar(10, 10, 10), "#"); n != 10 {
		t.Errorf("10/10 filled = %d, want 10", n)
	}
	if n := strings.Count(progressBar(0, 10, 10), "#"); n != 0 {
		t.Errorf("0/10 filled = %d, want 0", n)
	}
	if n := strings.Count(progressBar(5, 10, 10), "#"); n != 5 {
		t.Errorf("5/10 filled = %d, want 5", n)
	}
	if n := strings.Count(progressBar(0, 0, 4), "#"); n != 0 {
		t.Errorf("0/0 must not panic + be empty, got %d filled", n)
	}
	if n := strings.Count(progressBar(99, 10, 10), "#"); n != 10 {
		t.Errorf("overflow should cap at width, got %d", n)
	}
	if b := progressBar(3, 10, 10); !strings.HasPrefix(b, "[") || !strings.HasSuffix(b, "]") {
		t.Errorf("bar should be bracket-wrapped: %q", b)
	}
}

func TestRoadmapMemoryQuery(t *testing.T) {
	missions := []registry.Mission{
		{Title: "Done thing", Status: "done"},
		{Title: "Current work", Status: "now"},
		{Title: "Next A", Status: "next"},
		{Title: "Later stuff", Status: "later"},
	}
	q := roadmapMemoryQuery("MyProj", missions)
	for _, want := range []string{"MyProj", "Current work", "Next A"} {
		if !strings.Contains(q, want) {
			t.Errorf("query %q missing %q", q, want)
		}
	}
	if strings.Contains(q, "Done thing") || strings.Contains(q, "Later stuff") {
		t.Errorf("query should exclude done/later phases: %q", q)
	}
	// No active (now/next) phases -> empty query (nothing to seed on).
	if got := roadmapMemoryQuery("X", []registry.Mission{{Title: "a", Status: "done"}}); got != "" {
		t.Errorf("no active phases should yield empty query, got %q", got)
	}
}

func TestFindRoadmapDoc(t *testing.T) {
	// No doc -> nil.
	empty := t.TempDir()
	if findRoadmapDoc(empty, "") != nil {
		t.Error("empty dir should have no roadmap doc")
	}
	// Root ROADMAP.md wins by convention.
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ROADMAP.md"), []byte("# Plan\n- ship it"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := findRoadmapDoc(root, "")
	if d == nil || d.Path != "ROADMAP.md" || !strings.Contains(d.Content, "ship it") {
		t.Errorf("root ROADMAP.md not resolved: %+v", d)
	}
	// docs/ROADMAP.md fallback.
	nested := t.TempDir()
	if err := os.MkdirAll(filepath.Join(nested, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "docs", "ROADMAP.md"), []byte("# Docs plan"), 0o644); err != nil {
		t.Fatal(err)
	}
	if d := findRoadmapDoc(nested, ""); d == nil || d.Path != filepath.Join("docs", "ROADMAP.md") {
		t.Errorf("docs/ROADMAP.md fallback not resolved: %+v", d)
	}
	// An explicit non-convention path (roadmap_doc) is honored FIRST.
	custom := t.TempDir()
	if err := os.MkdirAll(filepath.Join(custom, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join("docs", "ENGINE_ROADMAP.md")
	if err := os.WriteFile(filepath.Join(custom, rel), []byte("# Engine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if d := findRoadmapDoc(custom, rel); d == nil || d.Path != rel || !strings.Contains(d.Content, "Engine") {
		t.Errorf("explicit roadmap_doc not honored: %+v", d)
	}
}

// TestRoadmapNextAction walks the deterministic proactive ladder: no
// milestones -> build the backbone; an active milestone with a "now"/"next"
// phase -> that phase; a milestone with no phases -> add one.
func TestRoadmapNextAction(t *testing.T) {
	cases := []struct {
		name string
		road registry.Roadmap
		want string // substring the next action must contain
	}{
		{
			name: "no milestones prompts to define goals",
			road: registry.Roadmap{},
			want: "Define the Campaigns",
		},
		{
			name: "active milestone with a now phase",
			road: registry.Roadmap{
				Campaigns: []registry.Campaign{{Title: "Ship", Status: "now"}},
				Missions: []registry.Mission{
					{Title: "Docs", Status: "now", Campaign: "Ship"},
					{Title: "Later", Status: "later", Campaign: "Ship"},
				},
			},
			want: `Finish "Docs" (supports "Ship")`,
		},
		{
			name: "active milestone with only a next phase",
			road: registry.Roadmap{
				Campaigns: []registry.Campaign{{Title: "Ship", Status: "now"}},
				Missions:  []registry.Mission{{Title: "Kickoff", Status: "next", Campaign: "Ship"}},
			},
			want: `Start "Kickoff" (supports "Ship")`,
		},
		{
			name: "active milestone with no phases",
			road: registry.Roadmap{
				Campaigns: []registry.Campaign{{Title: "Ship", Status: "now"}},
			},
			want: "has no Missions",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := roadmapNextAction(c.road)
			if !strings.Contains(got, c.want) {
				t.Errorf("nextAction = %q, want substring %q", got, c.want)
			}
		})
	}
}

// TestResolveCampaignRef: numeric index, exact title, substring, and a
// verbatim keep for a not-yet-created milestone.
func TestResolveCampaignRef(t *testing.T) {
	ms := []registry.Campaign{{Title: "Ship publicly"}, {Title: "Prove the moat"}}
	cases := map[string]string{
		"2":             "Prove the moat",
		"Ship publicly": "Ship publicly",
		"moat":          "Prove the moat",
		"":              "",
		"Future goal":   "Future goal", // unmatched -> kept verbatim
	}
	for in, want := range cases {
		if got := resolveCampaignRef(in, ms); got != want {
			t.Errorf("resolveCampaignRef(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMergeSharedMissionsLayersLocalBeneathDedup(t *testing.T) {
	base := []registry.Mission{{Title: "Shared A"}, {Title: "Shared B"}}
	// A member that duplicated the base plus one of its own.
	local := []registry.Mission{{Title: "Shared A"}, {Title: "Shared B"}, {Title: "Local C"}}
	got := mergeSharedMissions(base, local)
	if titles := missionTitles(got); titles != "Shared AShared BLocal C" {
		t.Fatalf("merge = %q; want base then local-only (deduped by title)", titles)
	}
	// local_phase_count derivation: display - base.
	if lc := len(got) - len(base); lc != 1 {
		t.Fatalf("local count = %d; want 1", lc)
	}
	// No sharing (empty base) is identity.
	if got := mergeSharedMissions(nil, local); len(got) != 3 {
		t.Fatalf("empty base = %d phases; want 3 (identity)", len(got))
	}
	// Title match is case/space-insensitive so a cosmetically-different copy
	// still collapses.
	base2 := []registry.Mission{{Title: "Ship It"}}
	local2 := []registry.Mission{{Title: "  ship it  "}, {Title: "Only Mine"}}
	if titles := missionTitles(mergeSharedMissions(base2, local2)); titles != "Ship ItOnly Mine" {
		t.Fatalf("case/space dedup failed: %q", titles)
	}
}

func TestMergeSharedCampaignsDedup(t *testing.T) {
	base := []registry.Campaign{{Title: "M1"}}
	local := []registry.Campaign{{Title: "M1"}, {Title: "M2"}}
	got := mergeSharedCampaigns(base, local)
	if len(got) != 2 || got[0].Title != "M1" || got[1].Title != "M2" {
		t.Fatalf("merge milestones = %+v; want [M1 M2]", got)
	}
}

func TestSortMissionsForJSON(t *testing.T) {
	// Authored order: statuses deliberately NOT in workflow order, titles NOT
	// alphabetical, so each mode produces a distinct, checkable result.
	authored := []registry.Mission{
		{Title: "Charlie", Status: "done"},
		{Title: "Alpha", Status: "next"},
		{Title: "Bravo", Status: "now"},
		{Title: "Delta", Status: "later"},
	}

	cases := []struct {
		mode string
		want string // concatenated titles in the resulting order
	}{
		// "order" (and the empty/unknown fallback) preserve authored order.
		{"order", "CharlieAlphaBravoDelta"},
		{"", "CharlieAlphaBravoDelta"},
		{"bogus", "CharlieAlphaBravoDelta"},
		// "name" sorts case-insensitively by title.
		{"name", "AlphaBravoCharlieDelta"},
		// "NAME" -- mode is case-insensitive.
		{"NAME", "AlphaBravoCharlieDelta"},
		// "status" sorts by workflow rank now->next->later->done.
		{"status", "BravoAlphaDeltaCharlie"},
	}
	for _, c := range cases {
		got := missionTitles(sortMissionsForJSON(authored, c.mode))
		if got != c.want {
			t.Errorf("sortMissionsForJSON(mode=%q) = %q; want %q", c.mode, got, c.want)
		}
	}

	// Invariant: the caller's slice is never reordered (a copy is sorted), so
	// the manifest order the CLI edits phases by 1-indexed position is intact.
	if got := missionTitles(authored); got != "CharlieAlphaBravoDelta" {
		t.Fatalf("sortMissionsForJSON mutated its input: authored is now %q", got)
	}
}

func TestRoadmapMissionJSONIdentityAfterSort(t *testing.T) {
	missions := []registry.Mission{
		{Id: "m-01234567", Title: "Done", Status: "done"},
		{Title: "Legacy", Status: "now"},
	}
	views := roadmap.MissionViews(t.TempDir(), missions)
	views = sortMissionItems(views, "status", func(p roadmap.MissionView) registry.Mission { return p.Mission })
	data, err := json.Marshal(views)
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0]["title"] != "Legacy" || got[0]["index"] != float64(2) || got[0]["id"] != "" || got[1]["index"] != float64(1) || got[1]["id"] != "m-01234567" {
		t.Fatalf("JSON identities = %s", data)
	}
	if missions[1].Id != "" {
		t.Fatal("JSON read assigned ID")
	}
}

func TestRoadmapPlanningFieldsAndDependencyCanonicalization(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	writeProject := func(name, id string) string {
		t.Helper()
		dir := t.TempDir()
		body := "name = \"" + name + "\"\nworking_dir = \"" + dir + "\"\n\n[[mission]]\nid = \"" + id + "\"\ntitle = \"Work\"\nstatus = \"next\"\n"
		if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	writeProject("Target", "m-12345678")
	sourceDir := writeProject("Source", "m-87654321")

	code, output := execVerb(t, "roadmap", "Source", "--set", "1", "--priority", "2", "--estimate", "m", "--planned-start", "2026-09-25", "--planned-end", "2026-10-02", "--depends-on", "Target#1,Remote@m-abcdef12")
	if code != 0 {
		t.Fatalf("roadmap planning edit failed: code=%d output=%q", code, output)
	}
	if !strings.Contains(output, "target project is not registered locally") {
		t.Fatalf("unvalidated remote dependency warning missing: %q", output)
	}
	manifest, err := registry.LoadManifest(sourceDir)
	if err != nil {
		t.Fatal(err)
	}
	mission := manifest.Missions[0]
	if mission.Priority == nil || *mission.Priority != 2 || mission.Estimate != "M" || mission.PlannedStart != "2026-09-25" || mission.PlannedEnd != "2026-10-02" {
		t.Fatalf("planning fields = %+v", mission)
	}
	if got := strings.Join(mission.DependsOn, ","); got != "Target@m-12345678,Remote@m-abcdef12" {
		t.Fatalf("dependencies = %q", got)
	}

	code, _ = execVerb(t, "roadmap", "Source", "--set", "1", "--estimate", "XXL")
	if code == 0 {
		t.Fatal("invalid estimate was accepted")
	}
	after, err := registry.LoadManifest(sourceDir)
	if err != nil {
		t.Fatal(err)
	}
	if after.Missions[0].Estimate != "M" {
		t.Fatalf("failed validation mutated manifest: %+v", after.Missions[0])
	}
}
