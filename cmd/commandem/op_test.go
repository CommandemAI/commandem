package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
)

// opWriteProject writes a real commandem.toml (with an [op] eligibility
// table and [[mission]] entries) and registers it -- the same pattern
// TestRoadmapPlanningFieldsAndDependencyCanonicalization already uses, so
// `op plan` exercises the REAL registry.LoadManifest/ManifestPath path, not
// a mock.
func opWriteProject(t *testing.T, name string, tags []string, opMissions []string, missionsTOML string) string {
	t.Helper()
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("name = \"" + name + "\"\nworking_dir = \"" + dir + "\"\n")
	if len(tags) > 0 {
		b.WriteString("tags = [\"" + strings.Join(tags, "\", \"") + "\"]\n")
	}
	if len(opMissions) > 0 {
		b.WriteString("\n[op]\nmissions = [\"" + strings.Join(opMissions, "\", \"") + "\"]\n")
	}
	b.WriteString("\n" + missionsTOML)
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	// --tag filtering (candidateProjects/projectsMatchingTagGroup) reads the
	// REGISTRY entry's Tags, not the in-repo manifest's `tags = [...]` line
	// (the registry is read via registry.Load(), a separate store from
	// LoadManifest) -- so Tags must be passed into Register() too, matching
	// how the manifest line above is written for realism/LoadManifest.
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir, Tags: tags}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestOpVerbRegistersAllFlags(t *testing.T) {
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"op"})
	if err != nil || cmd == root {
		t.Fatal("op not registered")
	}
	if cmd.GroupID != "agent" {
		t.Fatalf("op category: %q", cmd.GroupID)
	}
	for _, name := range []string{"mission", "tag", "theater", "avg-cost", "runs-per-week", "fanout", "budget", "window", "name", "stage", "yes", "json", "md", "n", "all",
		"execute", "auto-integrate", "manual", "drop-lane", "add-lane", "stage-index", "lane", "agent", "model", "account", "if-route-revision", "node", "detach"} {
		if cmd.Flags().Lookup(name) == nil {
			t.Errorf("op missing flag %q", name)
		}
	}
	for _, name := range []string{"lane", "agent", "model", "account", "if-route-revision"} {
		flag := cmd.Flags().Lookup(name)
		if flag == nil || flag.Value.Type() != "string" || flag.DefValue != "" || flag.Hidden {
			t.Errorf("route --%s must be a visible string with an empty default: %+v", name, flag)
		}
	}
	flag := cmd.Flags().Lookup("mission")
	if flag == nil || flag.Value.Type() != "stringArray" || flag.DefValue != "[]" || flag.Hidden {
		t.Fatalf("op --mission must be a visible, repeatable exact selector with empty default: %+v", flag)
	}
}

// TestOpHelpDisclosesInstallerHookBehavior is audit finding #3's disclosure
// requirement (2026-10-15): `op -h` and the --execute flag's own help text
// must say plainly that a landed stage's fast-forward merge happens in the
// project's PRIMARY checkout and therefore fires that repo's post-merge
// hook (e.g. `make install`) -- not just a buried code comment.
func TestOpHelpDisclosesInstallerHookBehavior(t *testing.T) {
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"op"})
	if err != nil || cmd == root {
		t.Fatal("op not registered")
	}
	long := cmd.Long
	if !strings.Contains(long, "post-merge hook") {
		t.Errorf("op -h long description does not disclose the post-merge hook/installer behavior: %q", long)
	}
	execFlag := cmd.Flags().Lookup("execute")
	if execFlag == nil || !strings.Contains(execFlag.Usage, "post-merge hook") {
		usage := ""
		if execFlag != nil {
			usage = execFlag.Usage
		}
		t.Errorf("op --execute flag help does not disclose the post-merge hook/installer behavior: %q", usage)
	}
}

// TestOpPlanDispatchesNothing is the P2 acceptance test the coordinator
// named explicitly: `op plan` must spend nothing and dispatch nothing. The
// proof has two independent legs. (1) a structural one: op plan's own code
// (opsource.go, opPlan) never imports internal/agents/internal/autopilot or
// shells out, so the fleet's execution queue (agents.Store) and swarm store
// stay empty after even a --stage run -- asserted directly. (2) the
// "fake runner that fails if called" the coordinator asked for: a
// COMMANDEM_CLAUDE_BIN pointed at a script that writes a marker file and
// exits 1 if ever executed. If any future change to op plan accidentally
// added a dispatch call, this test would catch it two ways: a nonzero exit
// (the fake script failing) or the marker file existing.
func TestOpPlanDispatchesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	marker := filepath.Join(t.TempDir(), "fake-claude-was-called")
	fakeBin := filepath.Join(t.TempDir(), "fake-claude")
	script := "#!/bin/sh\ntouch " + marker + "\nexit 1\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fakeBin)

	opWriteProject(t, "demo", nil, []string{"m-0000000a"},
		"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship it\"\nstatus = \"now\"\n")

	code, out := execVerb(t, "op", "plan", "--stage", "--json", "--lane-max-usd", "3", "--lane-max-turns", "25")
	if code != 0 {
		t.Fatalf("op plan --stage failed: %d %s", code, out)
	}
	var planned struct {
		Plan struct {
			Operation operation.Operation `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &planned); err != nil {
		t.Fatal(err)
	}
	saved, err := operation.Open().Load(planned.Plan.Operation.ID)
	if err != nil || len(saved.Stages) != 1 || len(saved.Stages[0].Lanes) != 1 {
		t.Fatalf("saved lane: %v %v", saved, err)
	}
	lane := saved.Stages[0].Lanes[0]
	if lane.MaxBudgetUSD != 3 || lane.MaxTurns != 25 {
		t.Fatalf("saved cap = $%g / %d turns", lane.MaxBudgetUSD, lane.MaxTurns)
	}
	if code, out := execVerb(t, "op", "adjust", saved.ID, "--lane", lane.ID, "--lane-max-usd", "2", "--lane-max-turns", "12"); code != 0 {
		t.Fatalf("adjust cap: %d %s", code, out)
	}
	saved, err = operation.Open().Load(saved.ID)
	if err != nil || saved.Stages[0].Lanes[0].MaxBudgetUSD != 2 || saved.Stages[0].Lanes[0].MaxTurns != 12 {
		t.Fatalf("adjusted cap: %v %v", saved, err)
	}
	for _, bad := range [][]string{{"--lane-max-usd", "6"}, {"--lane-max-turns", "26"}} {
		if code, _ := execVerb(t, append([]string{"op", "plan"}, bad...)...); code == 0 {
			t.Fatalf("cap above backstop accepted: %v", bad)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("op plan invoked the fake claude binary -- it must dispatch NOTHING")
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(store.ListRuns()); n != 0 {
		t.Fatalf("op plan --stage created %d AgentRun(s); want 0 (plan stages a DRAFT OPERATION record only)", n)
	}
}

func TestOpPlanRespectsEligibilityAndTagFilter(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	// Eligible, no tag filter applied: should appear.
	opWriteProject(t, "eligible", []string{"client-a"}, []string{"m-0000000a"},
		"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Eligible now\"\nstatus = \"now\"\n")
	// Has a Mission but NO [op] table at all: must not appear (opt-in).
	opWriteProject(t, "not-opted-in", []string{"client-a"}, nil,
		"[[mission]]\nid = \"m-0000000b\"\ntitle = \"Never marked eligible\"\nstatus = \"now\"\n")
	// Eligible but status "later": must not appear (saturate's own
	// now/next-only exclusion, reused).
	opWriteProject(t, "not-now-or-next", []string{"client-a"}, []string{"m-0000000c"},
		"[[mission]]\nid = \"m-0000000c\"\ntitle = \"Someday\"\nstatus = \"later\"\n")
	// Eligible and now, but a DIFFERENT tag.
	opWriteProject(t, "other-tag", []string{"client-b"}, []string{"m-0000000d"},
		"[[mission]]\nid = \"m-0000000d\"\ntitle = \"Wrong tag\"\nstatus = \"now\"\n")

	code, out := execVerb(t, "op", "plan", "--json")
	if code != 0 {
		t.Fatalf("op plan: %d %s", code, out)
	}
	var env struct {
		Plan struct {
			Operation struct {
				Stages []struct {
					Lanes []struct {
						Project string `json:"project"`
					} `json:"lanes"`
				} `json:"stages"`
			} `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	var projects []string
	for _, s := range env.Plan.Operation.Stages {
		for _, l := range s.Lanes {
			projects = append(projects, l.Project)
		}
	}
	// No --tag filter: every eligible, now/next-status project qualifies,
	// "eligible" (tag client-a) AND "other-tag" (tag client-b) both --
	// "not-opted-in" (no [op] table) and "not-now-or-next" (status later)
	// are the only two actually excluded.
	wantUntagged := map[string]bool{"eligible": true, "other-tag": true}
	if len(projects) != len(wantUntagged) {
		t.Fatalf("untagged plan candidates = %v, want %v", projects, wantUntagged)
	}
	for _, p := range projects {
		if !wantUntagged[p] {
			t.Fatalf("untagged plan candidates = %v, want %v", projects, wantUntagged)
		}
	}

	// Now scope with --tag client-b: only the "other-tag" project qualifies.
	code, out = execVerb(t, "op", "plan", "--tag", "client-b", "--json")
	if code != 0 {
		t.Fatalf("op plan --tag: %d %s", code, out)
	}
	env.Plan.Operation.Stages = nil
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	projects = nil
	for _, s := range env.Plan.Operation.Stages {
		for _, l := range s.Lanes {
			projects = append(projects, l.Project)
		}
	}
	if len(projects) != 1 || projects[0] != "other-tag" {
		t.Fatalf("--tag client-b candidates = %v, want exactly [other-tag]", projects)
	}
}

// TestOpPlanTheaterScopesCandidates is the P4 case (task t-34453b15,
// docs/design-operation-runner.md owner decision 5): `op plan --theater
// <name>` must scope candidates to Missions whose own Campaign declares
// that theater, COMPOSING (intersecting) with the existing [op] eligibility
// table and --tag -- never replacing either.
func TestOpPlanTheaterScopesCandidates(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	// Two projects whose Campaign both declare theater "clients".
	opWriteProject(t, "clients-ios", []string{"regionA"}, []string{"m-0000000a"},
		"[[campaign]]\ntitle = \"iOS App\"\ntheater = \"clients\"\n\n"+
			"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship iOS\"\nstatus = \"now\"\ncampaign = \"iOS App\"\n")
	opWriteProject(t, "clients-android", []string{"regionB"}, []string{"m-0000000b"},
		"[[campaign]]\ntitle = \"Android App\"\ntheater = \"clients\"\n\n"+
			"[[mission]]\nid = \"m-0000000b\"\ntitle = \"Ship Android\"\nstatus = \"now\"\ncampaign = \"Android App\"\n")
	// A Campaign in a DIFFERENT theater: must never be swept in.
	opWriteProject(t, "internal-tools", nil, []string{"m-0000000c"},
		"[[campaign]]\ntitle = \"Internal Tools\"\ntheater = \"internal-only\"\n\n"+
			"[[mission]]\nid = \"m-0000000c\"\ntitle = \"Internal thing\"\nstatus = \"now\"\ncampaign = \"Internal Tools\"\n")
	// Eligible and now, but the Mission names NO Campaign at all: a theater
	// filter must exclude it (it belongs to no theater), not error.
	opWriteProject(t, "no-campaign", nil, []string{"m-0000000d"},
		"[[mission]]\nid = \"m-0000000d\"\ntitle = \"Campaign-less\"\nstatus = \"now\"\n")

	planProjects := func(t *testing.T, args ...string) []string {
		t.Helper()
		code, out := execVerb(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, out)
		}
		var env struct {
			Plan struct {
				Theater   string `json:"theater"`
				Operation struct {
					Theater string `json:"theater"`
					Stages  []struct {
						Lanes []struct {
							Project string `json:"project"`
						} `json:"lanes"`
					} `json:"stages"`
				} `json:"operation"`
			} `json:"plan"`
		}
		if err := json.Unmarshal([]byte(out), &env); err != nil {
			t.Fatalf("decode: %v\n%s", err, out)
		}
		if env.Plan.Theater != env.Plan.Operation.Theater {
			t.Fatalf("top-level theater metadata %q disagrees with the frozen Operation.Theater %q", env.Plan.Theater, env.Plan.Operation.Theater)
		}
		var projects []string
		for _, s := range env.Plan.Operation.Stages {
			for _, l := range s.Lanes {
				projects = append(projects, l.Project)
			}
		}
		sort.Strings(projects)
		return projects
	}

	// --theater clients alone: both clients-* projects, nothing else.
	got := planProjects(t, "op", "plan", "--theater", "clients", "--json")
	want := []string{"clients-android", "clients-ios"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("--theater clients candidates = %v, want %v", got, want)
	}

	// --theater clients composed (intersected) with --tag regionA: only the
	// one project that satisfies BOTH filters, proving intersection rather
	// than either filter alone winning.
	got = planProjects(t, "op", "plan", "--theater", "clients", "--tag", "regionA", "--json")
	want = []string{"clients-ios"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("--theater clients --tag regionA candidates = %v, want %v", got, want)
	}

	// No --theater at all: every eligible project, including the
	// campaign-less and other-theater ones -- unscoped behavior is
	// byte-for-byte unchanged by this feature's existence.
	got = planProjects(t, "op", "plan", "--json")
	want = []string{"clients-android", "clients-ios", "internal-tools", "no-campaign"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unscoped candidates = %v, want %v", got, want)
	}

	// --stage persists Theater onto the draft record (the same "frozen at
	// plan time" treatment Name/Week already get), and `op show --json`
	// (a later, separate read) still reports it -- proving it is actually
	// stored, not just echoed by this one `op plan` response.
	code, out := execVerb(t, "op", "plan", "--theater", "clients", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --stage: %d %s", code, out)
	}
	var staged struct {
		Plan struct {
			Operation struct {
				ID string `json:"id"`
			} `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &staged); err != nil {
		t.Fatalf("decode staged plan: %v\n%s", err, out)
	}
	code, out = execVerb(t, "op", "show", staged.Plan.Operation.ID, "--json")
	if code != 0 {
		t.Fatalf("op show: %d %s", code, out)
	}
	var shown struct {
		Operation struct {
			Theater string `json:"theater"`
		} `json:"operation"`
	}
	if err := json.Unmarshal([]byte(out), &shown); err != nil {
		t.Fatalf("decode op show: %v\n%s", err, out)
	}
	if shown.Operation.Theater != "clients" {
		t.Fatalf("op show Operation.Theater = %q, want %q (frozen plan input did not persist)", shown.Operation.Theater, "clients")
	}
}

// TestOpPlanTheaterExcludesWorkbenchLane is the pre-demo audit fix
// (2026-10-29): `op plan --theater web-presence` counted an
// agent-workbench lane (e.g. "tester-project-codex-card-baselines") as a
// SECOND candidate project, because a workbench is a COPY of its base
// project's manifest -- Campaign/theater and all -- and opCandidates had
// no lane exclusion. `roadmap --json`'s theater_progress already excluded
// the lane via a different path (internal/roadmap's workbench-hiding
// Options), so the two surfaces disagreed on the same registry state.
// This pins the fix at the op candidate source (opsource.go's opCandidates
// loop, via internal/workbench.IsLaneProject).
func TestOpPlanTheaterExcludesWorkbenchLane(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	campaignAndMission := "[[campaign]]\ntitle = \"Web Presence\"\ntheater = \"web-presence\"\n\n" +
		"[[mission]]\nid = \"m-0000000e\"\ntitle = \"Ship the site\"\nstatus = \"now\"\ncampaign = \"Web Presence\"\n"
	opWriteProject(t, "tester-project", nil, []string{"m-0000000e"}, campaignAndMission)
	// Same op-eligible Mission id, same Campaign/theater, tagged as a
	// workbench lane -- exactly what `commandem workbench new` produces
	// (a registered project whose commandem.toml is a copy of its base's).
	opWriteProject(t, "tester-project-codex-card-baselines", []string{"agent-worktree"}, []string{"m-0000000e"}, campaignAndMission)

	code, out := execVerb(t, "op", "plan", "--theater", "web-presence", "--json")
	if code != 0 {
		t.Fatalf("op plan --theater web-presence: exit %d: %s", code, out)
	}
	var env struct {
		Plan struct {
			Operation struct {
				Stages []struct {
					Lanes []struct {
						Project string `json:"project"`
					} `json:"lanes"`
				} `json:"stages"`
			} `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	var projects []string
	for _, s := range env.Plan.Operation.Stages {
		for _, l := range s.Lanes {
			projects = append(projects, l.Project)
		}
	}
	sort.Strings(projects)
	want := []string{"tester-project"}
	if !reflect.DeepEqual(projects, want) {
		t.Fatalf("--theater web-presence candidates = %v, want %v (the workbench lane must be excluded)", projects, want)
	}
}

// TestOpPlanUnknownTheaterIsRefused proves the actionable-error requirement:
// a typo'd or nonexistent --theater name must fail loudly (naming the
// theaters that DO exist), never silently produce an empty plan a user
// could mistake for "this theater has no current work."
func TestOpPlanUnknownTheaterIsRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	opWriteProject(t, "clients-ios", nil, []string{"m-0000000a"},
		"[[campaign]]\ntitle = \"iOS App\"\ntheater = \"clients\"\n\n"+
			"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship iOS\"\nstatus = \"now\"\ncampaign = \"iOS App\"\n")

	code, out := execVerb(t, "op", "plan", "--theater", "nonexistent")
	if code == 0 {
		t.Fatalf("op plan --theater nonexistent unexpectedly succeeded: %s", out)
	}
	if !strings.Contains(out, "nonexistent") || !strings.Contains(out, "clients") {
		t.Fatalf("op plan --theater nonexistent error = %q, want it to name the bad value and the theater that DOES exist", out)
	}
}

// TestOpPlanUnknownTheaterWhenNoneDeclaredIsRefused covers the OTHER branch
// of the actionable error: no project anywhere declares ANY theater yet, so
// the message must say that plainly rather than printing an empty "known
// theaters:" list.
func TestOpPlanUnknownTheaterWhenNoneDeclaredIsRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	opWriteProject(t, "demo", nil, []string{"m-0000000a"},
		"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship it\"\nstatus = \"now\"\n")

	code, out := execVerb(t, "op", "plan", "--theater", "anything")
	if code == 0 {
		t.Fatalf("op plan --theater anything unexpectedly succeeded: %s", out)
	}
	if !strings.Contains(out, "anything") {
		t.Fatalf("op plan --theater anything error = %q, want it to name the bad value", out)
	}
}

// TestOpPlanUnscopedCarriesPerCandidateTheater is theater synergy #5's
// routing test: EVEN AN UNSCOPED `op plan` (no --theater flag at all) must
// thread each Mission's own Campaign.Theater onto its Lane/routing
// projection, because a Mission's theater membership is a property of its
// own Campaign -- never ambiguous (a Campaign names exactly one theater) --
// and an owner should not have to pass --theater just to SEE which lanes
// will route through a theater's declared binding.
func TestOpPlanUnscopedCarriesPerCandidateTheater(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	opWriteProject(t, "clients-ios", nil, []string{"m-0000000a"},
		"[[campaign]]\ntitle = \"iOS App\"\ntheater = \"clients\"\n\n"+
			"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship iOS\"\nstatus = \"now\"\ncampaign = \"iOS App\"\n")
	opWriteProject(t, "no-campaign", nil, []string{"m-0000000b"},
		"[[mission]]\nid = \"m-0000000b\"\ntitle = \"Campaign-less\"\nstatus = \"now\"\n")

	code, out := execVerb(t, "op", "plan", "--json")
	if code != 0 {
		t.Fatalf("op plan: %d %s", code, out)
	}
	var env struct {
		Plan struct {
			Operation struct {
				Stages []struct {
					Lanes []struct {
						Project string `json:"project"`
						Theater string `json:"theater"`
					} `json:"lanes"`
				} `json:"stages"`
			} `json:"operation"`
			Routing []struct {
				MissionRef string `json:"mission_ref"`
				Theater    string `json:"theater"`
			} `json:"routing"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	laneTheater := map[string]string{}
	for _, s := range env.Plan.Operation.Stages {
		for _, l := range s.Lanes {
			laneTheater[l.Project] = l.Theater
		}
	}
	if laneTheater["clients-ios"] != "clients" {
		t.Fatalf("clients-ios lane theater = %q, want %q (unscoped plan must still carry it)", laneTheater["clients-ios"], "clients")
	}
	if laneTheater["no-campaign"] != "" {
		t.Fatalf("no-campaign lane theater = %q, want empty", laneTheater["no-campaign"])
	}
	routeTheater := map[string]string{}
	for _, r := range env.Plan.Routing {
		routeTheater[r.MissionRef] = r.Theater
	}
	if routeTheater["clients-ios@m-0000000a"] != "clients" {
		t.Fatalf("routing projection theater = %q, want %q", routeTheater["clients-ios@m-0000000a"], "clients")
	}
	if routeTheater["no-campaign@m-0000000b"] != "" {
		t.Fatalf("routing projection theater = %q, want empty", routeTheater["no-campaign@m-0000000b"])
	}
}

// TestOpPlanTheaterDispatchesNothing is the TestOpPlanDispatchesNothing
// pattern applied to the new flag: a theater-scoped `op plan --stage` must
// still spend and dispatch NOTHING. COMMANDEM_CLAUDE_BIN points at a fake
// claude that writes a marker and exits 1 if ever invoked.
func TestOpPlanTheaterDispatchesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	marker := filepath.Join(t.TempDir(), "fake-claude-was-called")
	fakeBin := filepath.Join(t.TempDir(), "fake-claude")
	script := "#!/bin/sh\ntouch " + marker + "\nexit 1\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fakeBin)

	opWriteProject(t, "clients-ios", nil, []string{"m-0000000a"},
		"[[campaign]]\ntitle = \"iOS App\"\ntheater = \"clients\"\n\n"+
			"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship iOS\"\nstatus = \"now\"\ncampaign = \"iOS App\"\n")

	code, out := execVerb(t, "op", "plan", "--theater", "clients", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --theater clients --stage failed: %d %s", code, out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("op plan --theater invoked the fake claude binary -- it must dispatch NOTHING")
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(store.ListRuns()); n != 0 {
		t.Fatalf("op plan --theater --stage created %d AgentRun(s); want 0 (plan stages a DRAFT OPERATION record only)", n)
	}
}

func TestOpPlanStageStartPauseResumeStop(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	opRouteFixturePrivateClaudeCatalog(t)
	opWriteProject(t, "demo", nil, []string{"m-0000000a"},
		"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship it\"\nstatus = \"now\"\n")

	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("plan --stage: %d %s", code, out)
	}
	var planEnv struct {
		Plan struct {
			Operation struct {
				ID string `json:"id"`
			} `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &planEnv); err != nil {
		t.Fatalf("decode plan: %v\n%s", err, out)
	}
	id := planEnv.Plan.Operation.ID
	if id == "" {
		t.Fatal("no operation id staged")
	}

	assertStatus := func(want string) {
		t.Helper()
		code, out := execVerb(t, "op", "status", id, "--json")
		if code != 0 {
			t.Fatalf("op status: %d %s", code, out)
		}
		var s struct {
			Status struct {
				Status string `json:"status"`
			} `json:"status"`
		}
		if err := json.Unmarshal([]byte(out), &s); err != nil {
			t.Fatalf("decode status: %v\n%s", err, out)
		}
		if s.Status.Status != want {
			t.Fatalf("status = %q, want %q", s.Status.Status, want)
		}
	}
	assertStatus("draft")

	// Starting a second time (still draft the first time through) succeeds;
	// starting again afterward must refuse (not draft anymore).
	if code, out := execVerb(t, "op", "start", id, "--yes"); code != 0 {
		t.Fatalf("op start: %d %s", code, out)
	}
	assertStatus("scheduled")
	if code, out := execVerb(t, "op", "start", id, "--yes"); code == 0 {
		t.Fatalf("second op start succeeded; want a refusal (not draft): %s", out)
	}

	if code, out := execVerb(t, "op", "pause", id); code != 0 {
		t.Fatalf("op pause: %d %s", code, out)
	}
	assertStatus("paused")

	if code, out := execVerb(t, "op", "resume", id); code != 0 {
		t.Fatalf("op resume: %d %s", code, out)
	}
	assertStatus("scheduled")

	if code, out := execVerb(t, "op", "stop", id); code != 0 {
		t.Fatalf("op stop: %d %s", code, out)
	}
	assertStatus("stopped")
}

func TestOpSelfGateRefusesMutatingActionsInsideUnattendedRun(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	opWriteProject(t, "demo", nil, []string{"m-0000000a"},
		"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship it\"\nstatus = \"now\"\n")
	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("plan --stage: %d %s", code, out)
	}
	var planEnv struct {
		Plan struct {
			Operation struct {
				ID string `json:"id"`
			} `json:"operation"`
		} `json:"plan"`
	}
	_ = json.Unmarshal([]byte(out), &planEnv)
	id := planEnv.Plan.Operation.ID

	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	for _, args := range [][]string{
		{"op", "start", id, "--yes"},
		{"op", "pause", id},
		{"op", "resume", id},
		{"op", "adjust", id},
	} {
		if code, out := execVerb(t, args...); code == 0 || !strings.Contains(out, "refused inside an unattended agent") {
			t.Fatalf("%v: expected a self-gate refusal, got code=%d out=%s", args, code, out)
		}
	}
	// A brake is never gated.
	if code, out := execVerb(t, "op", "stop", id); code != 0 {
		t.Fatalf("op stop must never be self-gated: %d %s", code, out)
	}
	// Reads are never gated.
	for _, args := range [][]string{{"op", "ls"}, {"op", "show", id}, {"op", "status", id}, {"op", "report", id}} {
		if code, out := execVerb(t, args...); code != 0 {
			t.Fatalf("%v: a read must never be self-gated: %d %s", args, code, out)
		}
	}
}

// opStagedID stages a one-lane draft operation against a freshly registered
// project and returns its id.
func opStagedID(t *testing.T, project string) string {
	t.Helper()
	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("plan --stage: %d %s", code, out)
	}
	var planEnv struct {
		Plan struct {
			Operation struct {
				ID string `json:"id"`
			} `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &planEnv); err != nil {
		t.Fatalf("decode plan: %v\n%s", err, out)
	}
	if planEnv.Plan.Operation.ID == "" {
		t.Fatalf("no operation id staged (project %q wired correctly?): %s", project, out)
	}
	return planEnv.Plan.Operation.ID
}

func TestOpAdjustDropsAPendingLane(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	opWriteProject(t, "demo", nil, []string{"m-0000000a"},
		"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship it\"\nstatus = \"now\"\n")
	id := opStagedID(t, "demo")

	code, out := execVerb(t, "op", "show", id, "--json")
	if code != 0 {
		t.Fatalf("op show: %d %s", code, out)
	}
	var env struct {
		Operation operation.Operation `json:"operation"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if len(env.Operation.Stages) == 0 || len(env.Operation.Stages[0].Lanes) == 0 {
		t.Fatalf("expected at least one lane: %+v", env.Operation)
	}
	laneID := env.Operation.Stages[0].Lanes[0].ID

	if code, out := execVerb(t, "op", "adjust", id, "--drop-lane", laneID); code != 0 {
		t.Fatalf("op adjust --drop-lane: %d %s", code, out)
	}
	code, out = execVerb(t, "op", "show", id, "--json")
	if code != 0 {
		t.Fatalf("op show after drop: %d %s", code, out)
	}
	env.Operation = operation.Operation{}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("decode after drop: %v\n%s", err, out)
	}
	if env.Operation.Stages[0].Lanes[0].State != operation.LaneSkipped {
		t.Fatalf("lane state = %q, want skipped", env.Operation.Stages[0].Lanes[0].State)
	}

	// Dropping the same (now-skipped) lane again must refuse -- adjust only
	// edits a lane still in LanePlanned.
	if code, _ := execVerb(t, "op", "adjust", id, "--drop-lane", laneID); code == 0 {
		t.Fatal("dropping an already-skipped lane should refuse")
	}
}

func TestOpAdjustAddsALaneToAPendingStage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	opWriteProject(t, "demo", nil, []string{"m-0000000a"},
		"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship it\"\nstatus = \"now\"\n")
	opWriteProject(t, "other", nil, nil, "")
	id := opStagedID(t, "demo")

	code, out := execVerb(t, "op", "adjust", id, "--add-lane", "other=do the thing", "--stage-index", "0", "--json")
	if code != 0 {
		t.Fatalf("op adjust --add-lane: %d %s", code, out)
	}

	code, out = execVerb(t, "op", "show", id, "--json")
	if code != 0 {
		t.Fatalf("op show: %d %s", code, out)
	}
	var env struct {
		Operation operation.Operation `json:"operation"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	found := false
	for _, l := range env.Operation.Stages[0].Lanes {
		if l.Project == "other" && l.Task == "do the thing" && l.State == operation.LanePlanned {
			found = true
		}
	}
	if !found {
		t.Fatalf("added lane not found: %+v", env.Operation.Stages[0].Lanes)
	}

	// An unresolvable project is refused outright, not silently added.
	if code, _ := execVerb(t, "op", "adjust", id, "--add-lane", "does-not-exist=task", "--stage-index", "0"); code == 0 {
		t.Fatal("adding a lane for an unregistered project should refuse")
	}
}

func TestOpUnknownActionExitsTwo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	code, out := execVerb(t, "op", "bogus-action")
	if code != 2 || !strings.Contains(out, "unknown op action") {
		t.Fatalf("op bogus-action = %d %q", code, out)
	}
}
