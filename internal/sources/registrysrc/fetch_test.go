package registrysrc

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/identity"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
)

// registerFixture registers a minimal project directly into the isolated
// registry (COMMANDEM_HOME must already be set by the caller), mirroring
// internal/snapshot's registerProject helper so Fetch/FetchWithConfigs are
// exercised against the real on-disk read path rather than only via
// assemble's injected fixtures.
func registerFixture(t *testing.T, name, workingDir string) {
	t.Helper()
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: workingDir}); err != nil {
		t.Fatalf("Register(%s): %v", name, err)
	}
}

// --- Available ---

func TestAvailable_TrueWithRegisteredProject(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	registerFixture(t, "Alpha", t.TempDir())
	if !Available() {
		t.Error("Available() = false with a registered project, want true")
	}
}

func TestAvailable_FalseWithEmptyRegistry(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if Available() {
		t.Error("Available() = true with no registered projects, want false")
	}
}

// --- stampIcons ---

func TestStampIcons_SetsIconImageWhenFound(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Alpha.png"), []byte("fake-png-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	ps := []project.Project{{Name: "Alpha"}, {Name: "Bravo"}}
	stampIcons(ps, dir)
	if ps[0].IconImage == "" {
		t.Error("Alpha should have a stamped IconImage")
	}
	if ps[1].IconImage != "" {
		t.Errorf("Bravo has no custom image, want empty IconImage, got %q", ps[1].IconImage)
	}
}

func TestStampIcons_NoOpWhenDirAbsent(t *testing.T) {
	ps := []project.Project{{Name: "Alpha"}}
	stampIcons(ps, filepath.Join(t.TempDir(), "does-not-exist"))
	if ps[0].IconImage != "" {
		t.Errorf("IconImage = %q, want empty when the icons dir doesn't exist", ps[0].IconImage)
	}
}

// --- Fetch / FetchWithConfigs: end-to-end against the real support dir ---

func TestFetch_ReturnsRegisteredProjects(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	registerFixture(t, "Alpha", t.TempDir())
	registerFixture(t, "Bravo", t.TempDir())

	ps, err := Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(ps) != 2 {
		t.Fatalf("Fetch returned %d projects, want 2", len(ps))
	}
}

func TestFetchWithConfigs_ReturnsConfigsAlongsideProjects(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	registerFixture(t, "Alpha", t.TempDir())

	ps, configs, err := FetchWithConfigs(context.Background())
	if err != nil {
		t.Fatalf("FetchWithConfigs: %v", err)
	}
	if len(ps) != 1 || len(configs) != 1 {
		t.Fatalf("got %d projects / %d configs, want 1/1", len(ps), len(configs))
	}
	if configs[0].Name != "Alpha" {
		t.Errorf("configs[0].Name = %q, want Alpha", configs[0].Name)
	}
}

func TestFetchWithConfigs_RegistryErrorPropagates(t *testing.T) {
	// No HOME/COMMANDEM_HOME override at all would resolve to the real
	// support dir, which is unsafe to touch from a test; instead simulate
	// the "can't resolve a registry dir" error path by pointing COMMANDEM_HOME
	// at a path that is itself a FILE, so Dir()'s join is poisoned and
	// registry.Load -> LoadFrom(dir) fails to stat/read it as a directory.
	home := t.TempDir()
	blocker := filepath.Join(home, "blocker")
	if err := os.WriteFile(blocker, []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	// COMMANDEM_HOME itself must resolve to a file so support.Path("projects")
	// tries to join under a non-directory base.
	t.Setenv("COMMANDEM_HOME", blocker)

	_, _, err := FetchWithConfigs(context.Background())
	if err == nil {
		t.Fatal("FetchWithConfigs with an unreadable registry dir should error, got nil")
	}
}

// TestFetchWithConfigs_CheckStoreLoadErrorIsNonFatal proves the
// checks.LoadStore() error path (store = nil) is non-fatal to the whole
// fetch: registry enumeration alone is enough to return projects, just
// without any CheckOK/CheckResults state. Forced by making
// check_state.json a DIRECTORY, so os.ReadFile fails with something other
// than ErrNotExist (the one LoadStoreAt error branch that isn't the
// self-healing corrupt-JSON quarantine path).
func TestFetchWithConfigs_CheckStoreLoadErrorIsNonFatal(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	registerFixture(t, "Alpha", t.TempDir())
	if err := os.MkdirAll(checks.StorePath(), 0o755); err != nil {
		t.Fatal(err)
	}

	ps, _, err := FetchWithConfigs(context.Background())
	if err != nil {
		t.Fatalf("FetchWithConfigs should tolerate a broken check store, got error: %v", err)
	}
	if len(ps) != 1 {
		t.Fatalf("want 1 project, got %d", len(ps))
	}
	if ps[0].CheckOK != nil {
		t.Errorf("CheckOK = %v, want nil (check store failed to load)", ps[0].CheckOK)
	}
}

func TestFetchWithConfigs_StampsGroupMembership(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	registerFixture(t, "Alpha", t.TempDir())
	registerFixture(t, "Loner", t.TempDir())
	if _, err := registry.SaveGroup(registry.Group{Name: "Core", Members: []string{"Alpha"}}); err != nil {
		t.Fatalf("SaveGroup: %v", err)
	}

	ps, _, err := FetchWithConfigs(context.Background())
	if err != nil {
		t.Fatalf("FetchWithConfigs: %v", err)
	}
	byName := map[string]project.Project{}
	for _, p := range ps {
		byName[p.Name] = p
	}
	if byName["Alpha"].Group != "Core" {
		t.Errorf("Alpha.Group = %q, want Core", byName["Alpha"].Group)
	}
	if byName["Loner"].Group != "" {
		t.Errorf("Loner.Group = %q, want empty (not a group member)", byName["Loner"].Group)
	}
}

func TestFetchWithConfigs_StampsCustomIcon(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	registerFixture(t, "Alpha", t.TempDir())
	if err := os.MkdirAll(identity.ImageDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(identity.ImageDir(), "Alpha.png"), []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}

	ps, _, err := FetchWithConfigs(context.Background())
	if err != nil {
		t.Fatalf("FetchWithConfigs: %v", err)
	}
	if len(ps) != 1 || ps[0].IconImage == "" {
		t.Fatalf("expected Alpha to have a stamped IconImage, got %+v", ps)
	}
}

func TestFetchWithConfigs_NoGroupsOrIconsIsHarmless(t *testing.T) {
	// No groups/ dir, no icons/ dir at all: GroupMap and stampIcons must
	// both degrade cleanly rather than erroring the whole fetch.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	registerFixture(t, "Solo", t.TempDir())

	ps, _, err := FetchWithConfigs(context.Background())
	if err != nil {
		t.Fatalf("FetchWithConfigs: %v", err)
	}
	if len(ps) != 1 || ps[0].Group != "" || ps[0].IconImage != "" {
		t.Fatalf("expected one ungrouped, icon-less project, got %+v", ps)
	}
}

// --- FetchWithConfigs: agent-state merge (legacy State + runtime AgentRun) ---

func TestFetchWithConfigs_MergesLegacyAgentState(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	registerFixture(t, "Alpha", t.TempDir())

	as, err := agents.LoadStore()
	if err != nil {
		t.Fatalf("agents.LoadStore: %v", err)
	}
	if err := as.Set(&agents.State{
		Project:      "Alpha",
		Task:         "legacy task",
		Phase:        agents.Planned,
		WaitingInput: true,
	}); err != nil {
		t.Fatalf("Set: %v", err)
	}

	ps, _, err := FetchWithConfigs(context.Background())
	if err != nil {
		t.Fatalf("FetchWithConfigs: %v", err)
	}
	if len(ps) != 1 {
		t.Fatalf("want 1 project, got %d", len(ps))
	}
	p := ps[0]
	if p.Agent == nil || p.Agent.Task != "legacy task" || p.Agent.Phase != string(agents.Planned) {
		t.Errorf("Agent = %+v, want legacy task/planned", p.Agent)
	}
	if p.Claude == nil || !p.Claude.WaitingInput {
		t.Errorf("Claude.WaitingInput should be true from the legacy State, got %+v", p.Claude)
	}
}

// TestFetchWithConfigs_MergesChatWaitingInputForNonClaudeAgent is the
// provider-neutral sibling of TestFetchWithConfigs_MergesLegacyAgentState
// (Mission 111 follow-up): a codex-only project has NO claude transcript, so
// Claude.WaitingInput can never carry the signal (nothing sets p.Claude for
// it at all). ChatWaitingInput/ChatWaitingAgent must still surface at the
// top level. Red before the fix (the field did not exist / was never
// stamped).
func TestFetchWithConfigs_MergesChatWaitingInputForNonClaudeAgent(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	registerFixture(t, "Beta", t.TempDir())

	as, err := agents.LoadStore()
	if err != nil {
		t.Fatalf("agents.LoadStore: %v", err)
	}
	if err := as.SetChatWaitingInput("Beta", "codex", true); err != nil {
		t.Fatalf("SetChatWaitingInput: %v", err)
	}

	ps, _, err := FetchWithConfigs(context.Background())
	if err != nil {
		t.Fatalf("FetchWithConfigs: %v", err)
	}
	if len(ps) != 1 {
		t.Fatalf("want 1 project, got %d", len(ps))
	}
	p := ps[0]
	if !p.ChatWaitingInput || p.ChatWaitingAgent != "codex" {
		t.Errorf("ChatWaitingInput/Agent = %v/%q, want true/codex", p.ChatWaitingInput, p.ChatWaitingAgent)
	}
	// Claude.WaitingInput must stay false/nil: a codex wait is not a claude
	// wait, and this project has no claude session at all.
	if p.Claude != nil && p.Claude.WaitingInput {
		t.Errorf("Claude.WaitingInput should stay false for a codex-only wait, got %+v", p.Claude)
	}
}

func TestFetchWithConfigs_NoAgentStateIsNoOp(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	registerFixture(t, "Alpha", t.TempDir())
	// No agents.json written at all.

	ps, _, err := FetchWithConfigs(context.Background())
	if err != nil {
		t.Fatalf("FetchWithConfigs: %v", err)
	}
	if len(ps) != 1 || ps[0].Agent != nil {
		t.Fatalf("expected no Agent status with an empty agent store, got %+v", ps)
	}
}

// TestFetchWithConfigs_RuntimeRunOverridesLegacyState proves the documented
// override: a more actionable runtime AgentRun (awaiting-approval) replaces
// a stale legacy `ask` State's Agent field, while the legacy state's
// Claude.WaitingInput stamp (a separate field) survives the override.
func TestFetchWithConfigs_RuntimeRunOverridesLegacyState(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	registerFixture(t, "Alpha", t.TempDir())

	as, err := agents.LoadStore()
	if err != nil {
		t.Fatalf("agents.LoadStore: %v", err)
	}
	if err := as.Set(&agents.State{
		Project:      "Alpha",
		Task:         "stale ask task",
		Phase:        agents.Planned,
		WaitingInput: true,
	}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := as.PutRun(&agents.AgentRun{
		RunID:      "run-1",
		Project:    "Alpha",
		Task:       "review this plan",
		Phase:      agents.AwaitingApproval,
		EnqueuedAt: time.Now(),
	}); err != nil {
		t.Fatalf("PutRun: %v", err)
	}

	ps, _, err := FetchWithConfigs(context.Background())
	if err != nil {
		t.Fatalf("FetchWithConfigs: %v", err)
	}
	if len(ps) != 1 {
		t.Fatalf("want 1 project, got %d", len(ps))
	}
	p := ps[0]
	if p.Agent == nil || p.Agent.Task != "review this plan" || p.Agent.RunID != "run-1" {
		t.Errorf("Agent = %+v, want the runtime run to win over the legacy state", p.Agent)
	}
	if p.Agent.Phase != string(agents.AwaitingApproval) {
		t.Errorf("Agent.Phase = %q, want %q", p.Agent.Phase, agents.AwaitingApproval)
	}
	// The legacy state's WaitingInput stamp is a side effect of the FIRST
	// branch and must survive the Agent override from the second.
	if p.Claude == nil || !p.Claude.WaitingInput {
		t.Errorf("Claude.WaitingInput should still be true after the run override, got %+v", p.Claude)
	}
}

// TestFetchWithConfigs_RuntimeRunWithNoLegacyState proves a project can get
// an Agent status purely from a runtime AgentRun with no legacy `ask` State
// at all (the as.Get branch misses, only mostActionableRun hits).
func TestFetchWithConfigs_RuntimeRunWithNoLegacyState(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	registerFixture(t, "Bravo", t.TempDir())

	as, err := agents.LoadStore()
	if err != nil {
		t.Fatalf("agents.LoadStore: %v", err)
	}
	if err := as.PutRun(&agents.AgentRun{
		RunID:      "run-2",
		Project:    "Bravo",
		Task:       "queued work",
		Phase:      agents.Queued,
		EnqueuedAt: time.Now(),
	}); err != nil {
		t.Fatalf("PutRun: %v", err)
	}

	ps, _, err := FetchWithConfigs(context.Background())
	if err != nil {
		t.Fatalf("FetchWithConfigs: %v", err)
	}
	if len(ps) != 1 || ps[0].Agent == nil || ps[0].Agent.RunID != "run-2" {
		t.Fatalf("expected Bravo's Agent to come from the runtime run alone, got %+v", ps)
	}
	if ps[0].Claude != nil {
		t.Errorf("Claude = %+v, want nil (no legacy WaitingInput stamp)", ps[0].Claude)
	}
}

// TestFetchWithConfigs_RunForOtherProjectDoesNotLeak proves
// mostActionableRun's per-project filter holds through the full
// FetchWithConfigs merge: a run belonging to a different project must never
// surface on this one.
func TestFetchWithConfigs_RunForOtherProjectDoesNotLeak(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	registerFixture(t, "Alpha", t.TempDir())
	registerFixture(t, "Bravo", t.TempDir())

	as, err := agents.LoadStore()
	if err != nil {
		t.Fatalf("agents.LoadStore: %v", err)
	}
	if err := as.PutRun(&agents.AgentRun{
		RunID:      "run-only-bravo",
		Project:    "Bravo",
		Phase:      agents.AwaitingApproval,
		EnqueuedAt: time.Now(),
	}); err != nil {
		t.Fatalf("PutRun: %v", err)
	}

	ps, _, err := FetchWithConfigs(context.Background())
	if err != nil {
		t.Fatalf("FetchWithConfigs: %v", err)
	}
	byName := map[string]project.Project{}
	for _, p := range ps {
		byName[p.Name] = p
	}
	if byName["Alpha"].Agent != nil {
		t.Errorf("Alpha.Agent = %+v, want nil (the run belongs to Bravo)", byName["Alpha"].Agent)
	}
	if byName["Bravo"].Agent == nil || byName["Bravo"].Agent.RunID != "run-only-bravo" {
		t.Errorf("Bravo.Agent = %+v, want run-only-bravo", byName["Bravo"].Agent)
	}
}

// --- assemble: remaining field-mapping gaps (TokenBudget, long-running
// inspection, AttentionRules, IconEmoji) ---

func TestAssemble_TokenBudgetField(t *testing.T) {
	configs := []registry.ProjectConfig{
		{Name: "Budgeted", WorkingDir: t.TempDir(), BudgetTokensWeek: 50000},
		{Name: "Unbudgeted", WorkingDir: t.TempDir()},
	}
	ps := assemble(context.Background(), configs, nil)
	byName := map[string]project.Project{}
	for _, p := range ps {
		byName[p.Name] = p
	}
	budgeted := byName["Budgeted"].TokenBudget
	if budgeted == nil || budgeted.Limit != 50000 || budgeted.Window != "7d" {
		t.Errorf("Budgeted.TokenBudget = %+v, want Limit=50000 Window=7d", budgeted)
	}
	if byName["Unbudgeted"].TokenBudget != nil {
		t.Errorf("Unbudgeted.TokenBudget = %+v, want nil (BudgetTokensWeek<=0)", byName["Unbudgeted"].TokenBudget)
	}
}

func TestAssemble_AttentionRulesField(t *testing.T) {
	configs := []registry.ProjectConfig{{
		Name:       "Fussy",
		WorkingDir: t.TempDir(),
		Attention: registry.AttentionConfig{
			StaleBranchDays:     7,
			MaxUncommittedFiles: 20,
			RequireRecentCommit: "14d",
		},
	}}
	ps := assemble(context.Background(), configs, nil)
	if len(ps) != 1 {
		t.Fatalf("want 1 project, got %d", len(ps))
	}
	got := ps[0].AttentionRules
	if got.StaleBranchDays != 7 || got.MaxUncommittedFiles != 20 || got.RequireRecentCommit != "14d" {
		t.Errorf("AttentionRules = %+v, want {7 20 14d}", got)
	}
}

func TestAssemble_IconEmojiAndIdentityFields(t *testing.T) {
	configs := []registry.ProjectConfig{{Name: "Emoji Co", WorkingDir: t.TempDir(), IconEmoji: "🚀"}}
	ps := assemble(context.Background(), configs, nil)
	if len(ps) != 1 {
		t.Fatalf("want 1 project, got %d", len(ps))
	}
	p := ps[0]
	if p.IconEmoji != "🚀" {
		t.Errorf("IconEmoji = %q, want the rocket emoji", p.IconEmoji)
	}
	if p.IconColor == "" {
		t.Error("IconColor should be deterministically stamped, got empty")
	}
	if p.Monogram == "" {
		t.Error("Monogram should be deterministically stamped, got empty")
	}
}

// TestAssemble_LongRunningProjectNoProcessMatch exercises the
// cfg.IsLongRunning() branch (process_pattern set): with no process on the
// machine actually matching the pattern, longrun.Inspect should return a
// clean empty State (no error, no RunningPID), and assemble must not treat
// that as an error.
func TestAssemble_LongRunningProjectNoProcessMatch(t *testing.T) {
	configs := []registry.ProjectConfig{{
		Name:           "Daemon",
		WorkingDir:     t.TempDir(),
		ProcessPattern: "definitely-not-a-real-running-process-pattern-xyz123",
	}}
	ps := assemble(context.Background(), configs, nil)
	if len(ps) != 1 {
		t.Fatalf("want 1 project, got %d", len(ps))
	}
	p := ps[0]
	if p.RunningPID != nil {
		t.Errorf("RunningPID = %v, want nil (no matching process)", p.RunningPID)
	}
	if p.Error != "" {
		t.Errorf("Error = %q, want empty (an absent process is not an error)", p.Error)
	}
}

// TestAssemble_NonLongRunningProjectSkipsInspect proves a project without
// process_pattern never calls into longrun.Inspect's fields at all (the
// IsLongRunning()==false branch).
func TestAssemble_NonLongRunningProjectSkipsInspect(t *testing.T) {
	configs := []registry.ProjectConfig{{Name: "Plain", WorkingDir: t.TempDir()}}
	ps := assemble(context.Background(), configs, nil)
	if len(ps) != 1 {
		t.Fatalf("want 1 project, got %d", len(ps))
	}
	if ps[0].RunningPID != nil || ps[0].RunningElapsed != "" || ps[0].LastCompletion != "" {
		t.Errorf("non-long-running project has long-run fields set: %+v", ps[0])
	}
}

// TestAssemble_LongRunningProjectLogGlobErrorSurfacesAsProjectError exercises
// the lr.Error != "" branch: a malformed log_glob pattern makes
// longrun.Inspect return a State with a non-empty Error (filepath.Glob's
// ErrBadPattern), which assemble must surface on the project itself.
func TestAssemble_LongRunningProjectLogGlobErrorSurfacesAsProjectError(t *testing.T) {
	configs := []registry.ProjectConfig{{
		Name:           "Daemon",
		WorkingDir:     t.TempDir(),
		ProcessPattern: "definitely-not-a-real-running-process-pattern-xyz123",
		LogGlob:        "[", // malformed glob pattern -> filepath.Glob ErrBadPattern
	}}
	ps := assemble(context.Background(), configs, nil)
	if len(ps) != 1 {
		t.Fatalf("want 1 project, got %d", len(ps))
	}
	if ps[0].Error == "" {
		t.Error("Error should be populated from the malformed log_glob, got empty")
	}
}

// --- assemble: the store-lookup-miss branch (store non-nil but no Report
// recorded yet for this specific project) ---

func TestAssemble_StorePresentButNoReportForProject(t *testing.T) {
	dir := t.TempDir()
	storePath := filepath.Join(dir, "check_state.json")
	cs, err := checks.LoadStoreAt(storePath)
	if err != nil {
		t.Fatalf("LoadStoreAt: %v", err)
	}
	// A report for an unrelated project only -- "Lonely" has none.
	if err := cs.Set("Other", &checks.Report{
		ProjectName: "Other",
		Results:     []checks.Result{{Name: "build", OK: true}},
	}); err != nil {
		t.Fatal(err)
	}
	configs := []registry.ProjectConfig{{
		Name:         "Lonely",
		WorkingDir:   t.TempDir(),
		CheckCommand: "true",
	}}
	ps := assemble(context.Background(), configs, cs)
	if len(ps) != 1 {
		t.Fatalf("want 1 project, got %d", len(ps))
	}
	if ps[0].CheckOK != nil {
		t.Errorf("CheckOK = %v, want nil (store has no report for this project)", ps[0].CheckOK)
	}
}
