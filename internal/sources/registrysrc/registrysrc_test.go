package registrysrc

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
)

// TestStampGroups materializes group membership onto projects from a
// project->group index: members get their group, non-members stay
// ungrouped, and an empty index is a no-op.
func TestStampGroups(t *testing.T) {
	ps := []project.Project{{Name: "polaris"}, {Name: "beacon"}, {Name: "loner"}}
	stampGroups(ps, map[string]string{"polaris": "Personal", "beacon": "Personal"})
	if ps[0].Group != "Personal" || ps[1].Group != "Personal" {
		t.Errorf("members not stamped: %q, %q", ps[0].Group, ps[1].Group)
	}
	if ps[2].Group != "" {
		t.Errorf("non-member should stay ungrouped, got %q", ps[2].Group)
	}
	// Empty index is a no-op (no panic, nothing stamped).
	ps2 := []project.Project{{Name: "x", Group: ""}}
	stampGroups(ps2, nil)
	if ps2[0].Group != "" {
		t.Errorf("nil index should leave Group empty, got %q", ps2[0].Group)
	}
}

// TestStampAttentionExclusion pins the pure merge against registry.
// ResolveAttentionExcluded: a project whose tags match the effective
// exclude list is stamped AttentionExcluded + the matching tag; a
// non-matching project is left untouched; a config shorter than ps (should
// never happen in practice -- assemble appends one project per config) is
// handled without a panic.
func TestStampAttentionExclusion(t *testing.T) {
	ps := []project.Project{
		{Name: "project0", Tags: []string{"research-fixture"}},
		{Name: "real-project", Tags: []string{"backend"}},
		{Name: "override", Tags: []string{"research-fixture"}},
	}
	configs := []registry.ProjectConfig{
		{Name: "project0"},
		{Name: "real-project"},
		// This project opts OUT of the global default via its own
		// [attention] exclude_tags = [], even though it carries the tag.
		{Name: "override", Attention: registry.AttentionConfig{ExcludeTags: []string{}}},
	}
	stampAttentionExclusion(ps, configs, []string{"research-fixture"})

	if !ps[0].AttentionExcluded || ps[0].AttentionExcludedTag != "research-fixture" {
		t.Errorf("project0 not excluded: %+v", ps[0])
	}
	if ps[1].AttentionExcluded {
		t.Errorf("real-project should not be excluded: %+v", ps[1])
	}
	if ps[2].AttentionExcluded {
		t.Errorf("override should opt out of exclusion via its own manifest: %+v", ps[2])
	}

	// Fewer configs than projects must not panic (defensive only; assemble's
	// real contract always keeps them in lockstep).
	stampAttentionExclusion(ps, configs[:1], []string{"research-fixture"})
}

// TestFetchWithConfigs_AttentionExclusionDefaultsAndManifestOverride is the
// end-to-end path through the real (hermetic, temp-HOME) settings.toml +
// registry manifest: with no settings.toml at all, a project tagged
// research-fixture is excluded by the built-in default; a project whose own
// manifest sets [attention] exclude_tags = [] stays un-excluded even when it
// carries the same tag.
func TestFetchWithConfigs_AttentionExclusionDefaultsAndManifestOverride(t *testing.T) {
	t.Setenv("COMMANDEM_TEMP_ATTENTION", "1") // about tag exclusion; its fixtures live in /tmp
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("COMMANDEM_HOME", dir)
	regDir := filepath.Join(dir, "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(regDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("fixture.toml", `
name = "project0"
working_dir = "/tmp/project0"
tags = ["research-fixture"]
`)
	write("overridden.toml", `
name = "overridden-fixture"
working_dir = "/tmp/overridden-fixture"
tags = ["research-fixture"]

[attention]
exclude_tags = []
`)
	write("plain.toml", `
name = "plain"
working_dir = "/tmp/plain"
`)

	ps, _, err := FetchWithConfigs(context.Background())
	if err != nil {
		t.Fatalf("FetchWithConfigs: %v", err)
	}
	byName := map[string]project.Project{}
	for _, p := range ps {
		byName[p.Name] = p
	}
	if got := byName["project0"]; !got.AttentionExcluded || got.AttentionExcludedTag != "research-fixture" {
		t.Errorf("project0: got %+v, want AttentionExcluded=true tag=research-fixture (built-in default)", got)
	}
	if got := byName["overridden-fixture"]; got.AttentionExcluded {
		t.Errorf("overridden-fixture: got %+v, want AttentionExcluded=false (manifest override)", got)
	}
	if got := byName["plain"]; got.AttentionExcluded {
		t.Errorf("plain: got %+v, want AttentionExcluded=false (no matching tag)", got)
	}
}

// TestAssemble_IntegratesRegistryAndCheckStore exercises the real
// primary read path end-to-end: a fixture registry + a fixture check
// store flow through assemble into the merged project view. This is
// the integration test that would have caught the phase-11e
// stale-check regression (a passing-but-old check must stay quiet,
// not synthesize a failure).
func TestAssemble_IntegratesRegistryAndCheckStore(t *testing.T) {
	dir := t.TempDir()

	regDir := filepath.Join(dir, "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(regDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("alpha.toml", `name = "Alpha"
working_dir = "/tmp/alpha"
check_command = "true"
check_interval_minutes = 15
`)
	write("bravo.toml", `name = "Bravo"
working_dir = "/tmp/bravo"
check_command = "false"
check_interval_minutes = 15
`)

	configs, err := registry.LoadFrom(regDir)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if len(configs) != 2 {
		t.Fatalf("expected 2 configs, got %d", len(configs))
	}

	storePath := filepath.Join(dir, "check_state.json")
	store, err := checks.LoadStoreAt(storePath)
	if err != nil {
		t.Fatalf("LoadStoreAt: %v", err)
	}
	// Alpha: passing check recorded a while ago (stale by wall clock).
	// Must remain a non-error, CheckOK=true project — the regression.
	if err := store.Set("Alpha", &checks.Report{
		ProjectName: "Alpha",
		Results:     []checks.Result{{Name: "build", OK: true}},
		ExitCode:    0,
		StartedAt:   time.Now().Add(-72 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	// Bravo: a genuinely failing check.
	if err := store.Set("Bravo", &checks.Report{
		ProjectName: "Bravo",
		Results:     []checks.Result{{Name: "build", OK: false}},
		ExitCode:    1,
		StartedAt:   time.Now().Add(-10 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	projects := assemble(context.Background(), configs, store)
	if len(projects) != 2 {
		t.Fatalf("assemble returned %d projects, want 2", len(projects))
	}

	byName := map[string]int{}
	for i, p := range projects {
		byName[p.Name] = i
	}

	alpha := projects[byName["Alpha"]]
	if alpha.Error != "" {
		t.Errorf("Alpha.Error = %q, want empty (stale must not synthesize error)", alpha.Error)
	}
	if alpha.CheckOK == nil || !*alpha.CheckOK {
		t.Errorf("Alpha.CheckOK = %v, want true (passing check, even if old)", alpha.CheckOK)
	}

	bravo := projects[byName["Bravo"]]
	if bravo.CheckOK == nil || *bravo.CheckOK {
		t.Errorf("Bravo.CheckOK = %v, want false (failing check)", bravo.CheckOK)
	}
	if len(bravo.CheckResults) != 1 || bravo.CheckResults[0].OK {
		t.Errorf("Bravo.CheckResults unexpected: %+v", bravo.CheckResults)
	}
}

// TestAssemble_NoStoreYet: registry has projects but no check has run.
// Projects should enumerate with CheckOK nil (renders "(no check yet)"),
// not error.
func TestAssemble_NoStoreYet(t *testing.T) {
	dir := t.TempDir()
	regDir := filepath.Join(dir, "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(regDir, "solo.toml"),
		[]byte("name = \"Solo\"\nworking_dir = \"/tmp/solo\"\ncheck_command = \"true\"\n"),
		0o644); err != nil {
		t.Fatal(err)
	}
	configs, err := registry.LoadFrom(regDir)
	if err != nil {
		t.Fatal(err)
	}

	projects := assemble(context.Background(), configs, nil)
	if len(projects) != 1 {
		t.Fatalf("want 1 project, got %d", len(projects))
	}
	if projects[0].CheckOK != nil {
		t.Errorf("CheckOK = %v, want nil (no check has run)", projects[0].CheckOK)
	}
	if projects[0].Error != "" {
		t.Errorf("Error = %q, want empty", projects[0].Error)
	}
}

// TestAssemble_EmptyRegistry: an empty projects dir produces zero
// projects and no error. The caller decides whether to fall back.
func TestAssemble_EmptyRegistry(t *testing.T) {
	regDir := filepath.Join(t.TempDir(), "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	configs, err := registry.LoadFrom(regDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(configs) != 0 {
		t.Fatalf("want 0 configs from empty dir, got %d", len(configs))
	}
	projects := assemble(context.Background(), configs, nil)
	if len(projects) != 0 {
		t.Fatalf("want 0 projects, got %d", len(projects))
	}
}

// TestAssemble_DirMissing flags a project whose working_dir doesn't exist
// (moved/renamed) so the app can offer a "Locate..." repoint.
func TestAssemble_DirMissing(t *testing.T) {
	existing := t.TempDir() // a real dir
	configs := []registry.ProjectConfig{
		{Name: "here", WorkingDir: existing},
		{Name: "gone", WorkingDir: filepath.Join(existing, "does-not-exist-xyz")},
	}
	byName := map[string]project.Project{}
	for _, p := range assemble(context.Background(), configs, nil) {
		byName[p.Name] = p
	}
	if byName["here"].DirMissing {
		t.Error("existing dir wrongly flagged DirMissing")
	}
	if !byName["gone"].DirMissing {
		t.Error("missing dir not flagged DirMissing")
	}
}

// TestAssemble_NonexistentRegistry: a missing directory returns nil,nil
// from LoadFrom (not an error), and assemble handles the empty slice.
func TestAssemble_NonexistentRegistry(t *testing.T) {
	configs, err := registry.LoadFrom(filepath.Join(t.TempDir(), "does-not-exist"))
	if err != nil {
		t.Fatalf("LoadFrom nonexistent dir should return nil,nil: %v", err)
	}
	if configs != nil {
		t.Fatalf("want nil configs, got %v", configs)
	}
	projects := assemble(context.Background(), nil, nil)
	if len(projects) != 0 {
		t.Fatalf("want 0 projects from nil configs, got %d", len(projects))
	}
}

// TestLoadFrom_MalformedTOML: a registry dir with an unparseable TOML
// file should return an error, not silently skip.
// A malformed toml is skipped (not fatal): LoadFrom returns no error and
// no configs; LoadFromCollect reports the file as invalid. One bad
// registration must not blank every surface that reads the registry.
func TestLoadFrom_MalformedTOML(t *testing.T) {
	regDir := filepath.Join(t.TempDir(), "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(regDir, "bad.toml"),
		[]byte("this is not valid toml = [[["), 0o644); err != nil {
		t.Fatal(err)
	}
	configs, err := registry.LoadFrom(regDir)
	if err != nil {
		t.Fatalf("malformed toml should be skipped, not fatal: %v", err)
	}
	if len(configs) != 0 {
		t.Fatalf("expected 0 configs, got %d", len(configs))
	}
	if _, invalid, _ := registry.LoadFromCollect(regDir); len(invalid) != 1 {
		t.Fatalf("expected 1 invalid file reported, got %d", len(invalid))
	}
}

// A TOML that parses but lacks required name/working_dir is skipped and
// reported, not fatal.
func TestLoadFrom_MissingRequiredFields(t *testing.T) {
	regDir := filepath.Join(t.TempDir(), "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(regDir, "nowd.toml"),
		[]byte("name = \"NoWorkDir\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	configs, err := registry.LoadFrom(regDir)
	if err != nil {
		t.Fatalf("missing working_dir should be skipped, not fatal: %v", err)
	}
	if len(configs) != 0 {
		t.Fatalf("expected 0 configs, got %d", len(configs))
	}
	if _, invalid, _ := registry.LoadFromCollect(regDir); len(invalid) != 1 {
		t.Fatalf("expected 1 invalid file reported, got %d", len(invalid))
	}
}

// A TOML with working_dir but no name is skipped and reported.
func TestLoadFrom_MissingName(t *testing.T) {
	regDir := filepath.Join(t.TempDir(), "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(regDir, "noname.toml"),
		[]byte("working_dir = \"/tmp/x\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	configs, err := registry.LoadFrom(regDir)
	if err != nil {
		t.Fatalf("missing name should be skipped, not fatal: %v", err)
	}
	if len(configs) != 0 {
		t.Fatalf("expected 0 configs, got %d", len(configs))
	}
	if _, invalid, _ := registry.LoadFromCollect(regDir); len(invalid) != 1 {
		t.Fatalf("expected 1 invalid file reported, got %d", len(invalid))
	}
}

// TestAssemble_FieldMapping verifies every static field flows from
// registry config through assemble into the project view.
func TestAssemble_FieldMapping(t *testing.T) {
	regDir := filepath.Join(t.TempDir(), "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `name = "Widget"
working_dir = "/home/dev/widget"
check_command = "make test"
check_interval_minutes = 30
log_glob = "logs/*.log"
`
	if err := os.WriteFile(filepath.Join(regDir, "widget.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	configs, err := registry.LoadFrom(regDir)
	if err != nil {
		t.Fatal(err)
	}
	projects := assemble(context.Background(), configs, nil)
	if len(projects) != 1 {
		t.Fatalf("want 1 project, got %d", len(projects))
	}
	p := projects[0]
	if p.Name != "Widget" {
		t.Errorf("Name = %q, want Widget", p.Name)
	}
	if p.WorkingDir != "/home/dev/widget" {
		t.Errorf("WorkingDir = %q, want /home/dev/widget", p.WorkingDir)
	}
	if !p.IsPeriodic {
		t.Error("IsPeriodic = false, want true (check_command present)")
	}
	if p.LogGlob != "logs/*.log" {
		t.Errorf("LogGlob = %q, want logs/*.log", p.LogGlob)
	}
}

// TestAssemble_NonPeriodicProject: a project without check_command
// should have IsPeriodic=false and nil CheckOK even with a store.
func TestAssemble_NonPeriodicProject(t *testing.T) {
	regDir := filepath.Join(t.TempDir(), "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `name = "Plain"
working_dir = "/tmp/plain"
`
	if err := os.WriteFile(filepath.Join(regDir, "plain.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	configs, err := registry.LoadFrom(regDir)
	if err != nil {
		t.Fatal(err)
	}
	projects := assemble(context.Background(), configs, nil)
	if len(projects) != 1 {
		t.Fatalf("want 1, got %d", len(projects))
	}
	if projects[0].IsPeriodic {
		t.Error("IsPeriodic should be false without check_command")
	}
	if projects[0].CheckOK != nil {
		t.Errorf("CheckOK = %v, want nil for non-periodic project", projects[0].CheckOK)
	}
}

// TestAssemble_MultipleCheckResults: a project with multiple check
// results should surface all of them in CheckResults.
func TestAssemble_MultipleCheckResults(t *testing.T) {
	dir := t.TempDir()
	regDir := filepath.Join(dir, "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `name = "Multi"
working_dir = "/tmp/multi"
check_command = "make test"
check_interval_minutes = 10
`
	if err := os.WriteFile(filepath.Join(regDir, "multi.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	configs, err := registry.LoadFrom(regDir)
	if err != nil {
		t.Fatal(err)
	}
	storePath := filepath.Join(dir, "check_state.json")
	cs, err := checks.LoadStoreAt(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := cs.Set("Multi", &checks.Report{
		ProjectName: "Multi",
		Results: []checks.Result{
			{Name: "lint", OK: true},
			{Name: "test", OK: false},
			{Name: "build", OK: true},
		},
		ExitCode:  1,
		StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	projects := assemble(context.Background(), configs, cs)
	if len(projects) != 1 {
		t.Fatalf("want 1, got %d", len(projects))
	}
	p := projects[0]
	if p.CheckOK == nil || *p.CheckOK {
		t.Errorf("CheckOK = %v, want false (one failing result)", p.CheckOK)
	}
	if len(p.CheckResults) != 3 {
		t.Fatalf("want 3 CheckResults, got %d", len(p.CheckResults))
	}
	// Verify order preserved.
	if p.CheckResults[0].Name != "lint" || !p.CheckResults[0].OK {
		t.Errorf("CheckResults[0] = %+v, want lint/true", p.CheckResults[0])
	}
	if p.CheckResults[1].Name != "test" || p.CheckResults[1].OK {
		t.Errorf("CheckResults[1] = %+v, want test/false", p.CheckResults[1])
	}
}

// TestAssemble_RegistrySortedByName: LoadFrom returns configs sorted
// by name, and assemble preserves that order.
func TestAssemble_RegistrySortedByName(t *testing.T) {
	regDir := filepath.Join(t.TempDir(), "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Files named to produce a different filesystem order than name order.
	for _, pair := range [][2]string{
		{"zzz.toml", `name = "Alpha"` + "\n" + `working_dir = "/tmp/a"` + "\n"},
		{"aaa.toml", `name = "Zeta"` + "\n" + `working_dir = "/tmp/z"` + "\n"},
		{"mmm.toml", `name = "Mid"` + "\n" + `working_dir = "/tmp/m"` + "\n"},
	} {
		if err := os.WriteFile(filepath.Join(regDir, pair[0]), []byte(pair[1]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	configs, err := registry.LoadFrom(regDir)
	if err != nil {
		t.Fatal(err)
	}
	projects := assemble(context.Background(), configs, nil)
	if len(projects) != 3 {
		t.Fatalf("want 3, got %d", len(projects))
	}
	if projects[0].Name != "Alpha" || projects[1].Name != "Mid" || projects[2].Name != "Zeta" {
		t.Errorf("order = [%s, %s, %s], want [Alpha, Mid, Zeta]",
			projects[0].Name, projects[1].Name, projects[2].Name)
	}
}

// TestLoadFrom_SkipsNonTOML: non-.toml files and subdirectories in the
// registry dir are silently skipped.
func TestLoadFrom_SkipsNonTOML(t *testing.T) {
	regDir := filepath.Join(t.TempDir(), "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A valid TOML.
	if err := os.WriteFile(filepath.Join(regDir, "good.toml"),
		[]byte("name = \"Good\"\nworking_dir = \"/tmp/good\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A .json file (should be ignored).
	if err := os.WriteFile(filepath.Join(regDir, "notes.json"),
		[]byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A subdirectory (should be ignored).
	if err := os.MkdirAll(filepath.Join(regDir, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	configs, err := registry.LoadFrom(regDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(configs) != 1 {
		t.Fatalf("want 1 config (only .toml), got %d", len(configs))
	}
	if configs[0].Name != "Good" {
		t.Errorf("Name = %q, want Good", configs[0].Name)
	}
}

// --- runPriority / mostActionableRun unit tests ---

func TestRunPriority(t *testing.T) {
	cases := []struct {
		phase agents.Phase
		want  int
	}{
		{agents.AwaitingApproval, 4},
		{agents.AwaitingContextReview, 4},
		{agents.Killed, 4},
		{agents.Planning, 3},
		{agents.Executing, 3},
		{agents.Queued, 2},
		{agents.Done, 1},
		{agents.Failed, 1},
		{agents.Phase("unknown"), 0},
	}
	for _, tc := range cases {
		got := runPriority(tc.phase)
		if got != tc.want {
			t.Errorf("runPriority(%q) = %d, want %d", tc.phase, got, tc.want)
		}
	}
}

func TestMostActionableRun_NilOnEmpty(t *testing.T) {
	if got := mostActionableRun(nil, "proj"); got != nil {
		t.Errorf("expected nil for empty runs, got %+v", got)
	}
}

func TestMostActionableRun_FiltersProject(t *testing.T) {
	runs := []*agents.AgentRun{
		{RunID: "1", Project: "other", Phase: agents.AwaitingApproval},
		{RunID: "2", Project: "target", Phase: agents.Queued},
	}
	got := mostActionableRun(runs, "target")
	if got == nil || got.RunID != "2" {
		t.Errorf("expected run 2 for target, got %+v", got)
	}
}

func TestMostActionableRun_HigherPriorityWins(t *testing.T) {
	now := time.Now()
	runs := []*agents.AgentRun{
		{RunID: "q", Project: "p", Phase: agents.Queued, EnqueuedAt: now},
		{RunID: "a", Project: "p", Phase: agents.AwaitingApproval, EnqueuedAt: now},
		{RunID: "d", Project: "p", Phase: agents.Done, EndedAt: now},
	}
	got := mostActionableRun(runs, "p")
	if got == nil || got.RunID != "a" {
		t.Errorf("expected awaiting-approval run, got %+v", got)
	}
}

func TestMostActionableRun_TiebreakByRecency(t *testing.T) {
	t1 := time.Now().Add(-time.Hour)
	t2 := time.Now()
	runs := []*agents.AgentRun{
		{RunID: "old", Project: "p", Phase: agents.Queued, EnqueuedAt: t1},
		{RunID: "new", Project: "p", Phase: agents.Queued, EnqueuedAt: t2},
	}
	got := mostActionableRun(runs, "p")
	if got == nil || got.RunID != "new" {
		t.Errorf("expected newer run on tiebreak, got %+v", got)
	}
}

func TestRunStamp_PreferEndedThenStartedThenEnqueued(t *testing.T) {
	now := time.Now()
	r := &agents.AgentRun{
		EnqueuedAt: now.Add(-3 * time.Hour),
		StartedAt:  now.Add(-2 * time.Hour),
		EndedAt:    now.Add(-1 * time.Hour),
	}
	if got := runStamp(r); !got.Equal(r.EndedAt) {
		t.Errorf("runStamp with all fields = %v, want EndedAt %v", got, r.EndedAt)
	}
	r.EndedAt = time.Time{}
	if got := runStamp(r); !got.Equal(r.StartedAt) {
		t.Errorf("runStamp without EndedAt = %v, want StartedAt %v", got, r.StartedAt)
	}
	r.StartedAt = time.Time{}
	if got := runStamp(r); !got.Equal(r.EnqueuedAt) {
		t.Errorf("runStamp with only EnqueuedAt = %v, want %v", got, r.EnqueuedAt)
	}
}

func TestEphemeralReason(t *testing.T) {
	cases := []struct {
		dir     string
		missing bool
		want    string
	}{
		{"/tmp/scratch", false, "temporary folder"},
		{"/private/tmp/x/y", false, "temporary folder"},
		{"/var/folders/ab/cd/T/test123", false, "temporary folder"},
		{"/private/var/folders/ab/T/x", false, "temporary folder"},
		{"/Users/me/Code/real", true, "missing folder"},
		{"/Users/me/Code/real", false, ""},
		{"/tmpfoo/real", false, ""}, // prefix match must respect the path boundary
		{"/Users/me/tmp/real", false, ""},
	}
	for _, c := range cases {
		if got := EphemeralReason(c.dir, c.missing); got != c.want {
			t.Errorf("EphemeralReason(%q, %v) = %q, want %q", c.dir, c.missing, got, c.want)
		}
	}
	t.Setenv("COMMANDEM_TEMP_ATTENTION", "1")
	if got := EphemeralReason("/tmp/scratch", true); got != "" {
		t.Errorf("opt-out env must disable the exclusion, got %q", got)
	}
}

func TestStampAttentionExclusionEphemeral(t *testing.T) {
	ps := []project.Project{
		{Name: "scratch", WorkingDir: "/tmp/scratch"},
		{Name: "gone", WorkingDir: "/Users/me/Code/gone", DirMissing: true},
		{Name: "real", WorkingDir: "/Users/me/Code/real"},
	}
	cfgs := make([]registry.ProjectConfig, len(ps))
	stampAttentionExclusion(ps, cfgs, nil)
	if !ps[0].AttentionExcluded || ps[0].AttentionExcludedTag != "temporary folder" {
		t.Errorf("temp project not excluded: %+v", ps[0])
	}
	if !ps[1].AttentionExcluded || ps[1].AttentionExcludedTag != "missing folder" {
		t.Errorf("missing project not excluded: %+v", ps[1])
	}
	if ps[2].AttentionExcluded {
		t.Errorf("real project must stay attention-eligible: %+v", ps[2])
	}
}
