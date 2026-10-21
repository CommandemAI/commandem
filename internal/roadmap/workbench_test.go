package roadmap

// These controls intentionally use only the existing aggregate APIs. A
// workbench's cloned manifest must not become a second project roadmap in
// the default fleet view, while explicit access to that manifest remains.
import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func aggregateWorkbenchFixture(t *testing.T) (taggedDir, migratedDir string) {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "CFFIXED_USER_HOME"} {
		t.Setenv(key, home)
	}
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("POLARIS_HOME", "")
	cloned := "[[campaign]]\nid=\"c-00000001\"\ntitle=\"Launch\"\nstatus=\"now\"\n" +
		"[[mission]]\nid=\"m-00000001\"\ntitle=\"Already shipped\"\nstatus=\"done\"\ncampaign=\"Launch\"\n" +
		"[[mission]]\nid=\"m-00000002\"\ntitle=\"Current work\"\nstatus=\"now\"\ncampaign=\"Launch\"\n"
	register := func(name, relative, body string, tags []string) string {
		dir := filepath.Join(home, relative)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		manifest := fmt.Sprintf("name = %q\nworking_dir = %q\n\n%s", name, dir, body)
		if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir, Tags: tags}); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	register("Primary", "projects/primary", cloned, nil)
	// The registration tag works independently of the worktree path layout.
	taggedDir = register("Primary-codex", "projects/tagged-lane", cloned, []string{workbench.Tag})
	// Older registrations may have no tag but retain the real worktree layout.
	migratedDir = register("MigratedLane", "worktrees/primary-agent", cloned, nil)
	// Similar naming alone must never cause an ordinary project to disappear.
	register("Ordinary-codex", "projects/ordinary-codex",
		"[[mission]]\nid=\"m-00000003\"\ntitle=\"Ordinary work\"\nstatus=\"now\"\n", []string{"backend"})
	if !workbench.IsLaneProject([]string{workbench.Tag}, taggedDir) || !workbench.IsLaneProject(nil, migratedDir) || workbench.IsLaneProject([]string{"backend"}, filepath.Join(home, "projects/ordinary-codex")) {
		t.Fatal("fixture does not discriminate the existing tag/path workbench predicate")
	}
	return taggedDir, migratedDir
}

func TestAggregateRoadmapDefaultBoardHidesWorkbenchProjects(t *testing.T) {
	aggregateWorkbenchFixture(t)
	cards, campaigns := BoardData()
	if len(cards) != 3 {
		t.Errorf("default BoardData returned %d Missions, want 3 primary/ordinary Missions without cloned workbench roadmaps", len(cards))
	}
	if len(campaigns) != 1 || campaigns[0].Project != "Primary" || campaigns[0].MissionsDone != 1 || campaigns[0].MissionsTotal != 2 {
		t.Errorf("default campaigns include cloned workbench identity or changed primary totals: %+v", campaigns)
	}
	seen := map[string]bool{}
	for _, card := range cards {
		seen[card.Project] = true
		if card.Project != "Primary" && card.Project != "Ordinary-codex" {
			t.Errorf("default board exposed workbench project %q", card.Project)
		}
	}
	if !seen["Primary"] || !seen["Ordinary-codex"] {
		t.Errorf("default board lost an ordinary project: %v", seen)
	}
	if got := Board(); len(got) != 3 {
		t.Errorf("legacy Board wrapper returned %d Missions, want the same 3 default-visible Missions", len(got))
	}
}

func TestAggregateRoadmapDefaultRollupHidesWorkbenchProjects(t *testing.T) {
	aggregateWorkbenchFixture(t)
	rows, done, total, active := Rollup()
	if len(rows) != 2 || done != 1 || total != 3 || active != 2 {
		t.Errorf("default rollup duplicated workbench roadmap state: rows=%d done=%d total=%d active=%d, want 2/1/3/2", len(rows), done, total, active)
	}
	seen := map[string]bool{}
	for _, row := range rows {
		seen[row.Project] = true
		if row.Project != "Primary" && row.Project != "Ordinary-codex" {
			t.Errorf("default rollup exposed workbench project %q", row.Project)
		}
	}
	if !seen["Primary"] || !seen["Ordinary-codex"] {
		t.Errorf("default rollup lost an ordinary project: %v", seen)
	}
}

func TestAggregateRoadmapExplicitWorkbenchProgressRemainsAvailable(t *testing.T) {
	tagged, migrated := aggregateWorkbenchFixture(t)
	for _, dir := range []string{tagged, migrated} {
		now, done, total := Progress(dir)
		if now != "Current work" || done != 1 || total != 2 {
			t.Errorf("explicit workbench Progress lost its manifest: now=%q done=%d total=%d, want Current work/1/2", now, done, total)
		}
	}
}

func TestAggregateRoadmapWorkbenchOptionsAndScopedHiddenCounts(t *testing.T) {
	aggregateWorkbenchFixture(t)
	cases := []struct {
		name                                                string
		opts                                                Options
		cards, campaigns, rows, done, total, active, hidden int
	}{
		{name: "default", cards: 3, campaigns: 1, rows: 2, done: 1, total: 3, active: 2, hidden: 2},
		{name: "include", opts: Options{IncludeWorkbenches: true}, cards: 7, campaigns: 3, rows: 4, done: 3, total: 7, active: 4},
		{name: "scope-before-count", opts: Options{ProjectNames: map[string]bool{"Primary": true, "Primary-codex": true}},
			cards: 2, campaigns: 1, rows: 1, done: 1, total: 2, active: 1, hidden: 1},
		{name: "scoped-include", opts: Options{IncludeWorkbenches: true, ProjectNames: map[string]bool{"Primary": true, "Primary-codex": true}},
			cards: 4, campaigns: 2, rows: 2, done: 2, total: 4, active: 2},
		{name: "empty-scope", opts: Options{ProjectNames: map[string]bool{}}},
		{name: "empty-scope-include", opts: Options{IncludeWorkbenches: true, ProjectNames: map[string]bool{}}},
		{name: "lane-only-scope", opts: Options{ProjectNames: map[string]bool{"MigratedLane": true}}, hidden: 1},
		{name: "lane-only-include", opts: Options{IncludeWorkbenches: true, ProjectNames: map[string]bool{"MigratedLane": true}},
			cards: 2, campaigns: 1, rows: 1, done: 1, total: 2, active: 1},
		{name: "false-membership-excludes", opts: Options{ProjectNames: map[string]bool{"Primary": true, "Primary-codex": false}},
			cards: 2, campaigns: 1, rows: 1, done: 1, total: 2, active: 1},
		{name: "canonical-names-only", opts: Options{ProjectNames: map[string]bool{"primary": true}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cards, campaigns, hidden := BoardDataWithOptions(tc.opts)
			if len(cards) != tc.cards || len(campaigns) != tc.campaigns || hidden != tc.hidden {
				t.Errorf("board cards/campaigns/hidden = %d/%d/%d, want %d/%d/%d", len(cards), len(campaigns), hidden, tc.cards, tc.campaigns, tc.hidden)
			}
			rows, done, total, active, hidden := RollupWithOptions(tc.opts)
			if len(rows) != tc.rows || done != tc.done || total != tc.total || active != tc.active || hidden != tc.hidden {
				t.Errorf("rollup rows/done/total/active/hidden = %d/%d/%d/%d/%d, want %d/%d/%d/%d/%d", len(rows), done, total, active, hidden, tc.rows, tc.done, tc.total, tc.active, tc.hidden)
			}
			for _, card := range cards {
				if tc.opts.ProjectNames != nil && !tc.opts.ProjectNames[card.Project] {
					t.Errorf("board escaped caller project scope: %q", card.Project)
				}
			}
		})
	}
}

func TestAggregateRoadmapSelectProjectsIsPureAndUsesExistingPredicate(t *testing.T) {
	root := t.TempDir()
	configs := []registry.ProjectConfig{
		{Name: "Tagged", WorkingDir: filepath.Join(root, "uncreated", "tagged"), Tags: []string{"backend", workbench.Tag}},
		{Name: "Migrated", WorkingDir: filepath.Join(root, "uncreated", "worktrees", "lane") + string(os.PathSeparator)},
		{Name: "Ordinary-codex", WorkingDir: filepath.Join(root, "uncreated", "projects", "worktrees-project"), Tags: []string{"backend"}},
		{Name: "Ordinary", WorkingDir: filepath.Join(root, "uncreated", "ordinary")},
	}
	before := fmt.Sprintf("%#v", configs)
	cases := []struct {
		name   string
		opts   Options
		want   string
		hidden int
	}{
		{name: "default", want: "Ordinary-codex|Ordinary", hidden: 2},
		{name: "include", opts: Options{IncludeWorkbenches: true}, want: "Tagged|Migrated|Ordinary-codex|Ordinary"},
		{name: "scoped", opts: Options{ProjectNames: map[string]bool{"Tagged": true, "Ordinary": true}}, want: "Ordinary", hidden: 1},
		{name: "scoped-include", opts: Options{IncludeWorkbenches: true, ProjectNames: map[string]bool{"Migrated": true, "Ordinary": true}}, want: "Migrated|Ordinary"},
		{name: "empty", opts: Options{ProjectNames: map[string]bool{}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kept, hidden := SelectProjects(configs, tc.opts)
			var names []string
			for _, c := range kept {
				names = append(names, c.Name)
			}
			if got := strings.Join(names, "|"); got != tc.want || hidden != tc.hidden {
				t.Errorf("selected/hidden = %q/%d, want %q/%d", got, hidden, tc.want, tc.hidden)
			}
			if after := fmt.Sprintf("%#v", configs); after != before {
				t.Fatal("project selection mutated its input")
			}
		})
	}
	if _, err := os.Stat(filepath.Join(root, "uncreated")); !os.IsNotExist(err) {
		t.Fatalf("pure selection created or depended on a fixture filesystem tree: %v", err)
	}
}

func TestAggregateRoadmapExcludedDependencyIsNotReportedMissing(t *testing.T) {
	taggedDir, _ := aggregateWorkbenchFixture(t)
	primary := filepath.Join(filepath.Dir(taggedDir), "primary", "commandem.toml")
	data, err := os.ReadFile(primary)
	if err != nil {
		t.Fatal(err)
	}
	ordinary, lane := "Ordinary-codex@m-00000003", "Primary-codex@m-00000002"
	unknown, missing := "Unknown@m-00000004", "Primary@m-000000ff"
	// The source is in the selected project. Targets outside the view must
	// not be inspected or described as missing, including an unregistered
	// out-of-scope project whose registration status the view cannot reveal.
	data = append(data, []byte(fmt.Sprintf("depends_on = [%q, %q, %q, %q, %q]\n", ordinary, lane, unknown, missing, "broken"))...)
	if err := os.WriteFile(primary, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name             string
		opts             Options
		uninspected      []string
		genuinelyMissing []string
	}{
		{name: "scoped", opts: Options{ProjectNames: map[string]bool{"Primary": true, "Primary-codex": true}},
			uninspected: []string{ordinary, lane, unknown}, genuinelyMissing: []string{missing}},
		{name: "default", uninspected: []string{lane}, genuinelyMissing: []string{missing, unknown}},
		{name: "include", opts: Options{IncludeWorkbenches: true}, genuinelyMissing: []string{missing, unknown}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cards, _, _ := BoardDataWithOptions(tc.opts)
			var source *MissionCard
			for i := range cards {
				if cards[i].Project == "Primary" && cards[i].ID == "m-00000002" {
					source = &cards[i]
					break
				}
			}
			if source == nil || len(source.DependsOn) != 5 {
				t.Fatalf("fixture source/dependency treatment missing: %+v", source)
			}
			for _, target := range tc.uninspected {
				var found string
				for _, issue := range source.DependencyIssues {
					if strings.Contains(issue, target) {
						found = issue
						break
					}
				}
				if found == "" || strings.Contains(found, "missing") || (!strings.Contains(found, "outside") && !strings.Contains(found, "excluded")) || (!strings.Contains(found, "not inspected") && !strings.Contains(found, "uninspected")) {
					t.Errorf("dependency %s was not inspected in this view, must explicitly say outside/excluded and uninspected: %q", target, found)
				}
			}
			for _, target := range tc.genuinelyMissing {
				if !containsString(source.DependencyIssues, "missing dependency: "+target) {
					t.Errorf("genuinely missing target lost its existing warning: target=%s issues=%v", target, source.DependencyIssues)
				}
			}
			if !containsString(source.DependencyIssues, "invalid dependency: broken") {
				t.Errorf("invalid dependency lost its existing warning: %v", source.DependencyIssues)
			}
			if tc.opts.IncludeWorkbenches {
				for _, issue := range source.DependencyIssues {
					if strings.Contains(issue, ordinary) || strings.Contains(issue, lane) {
						t.Errorf("opt-in board failed to resolve a visible existing target: %q", issue)
					}
				}
			}
		})
	}
}
