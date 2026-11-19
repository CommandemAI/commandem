package launch

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
)

func byName(ls []Limit) map[string]Limit {
	m := map[string]Limit{}
	for _, l := range ls {
		m[l.Name] = l
	}
	return m
}

// Every agent x path combination, each label read off the adapter code (see
// the Limits doc comment). A wrong label here is the failure this verb exists
// to prevent, so the table is explicit rather than derived.
func TestLimitsEnforcementTable(t *testing.T) {
	type want struct{ writes, egress, commands, turns, budget string }
	cases := []struct {
		name string
		in   LimitInput
		want want
	}{
		{"claude autopilot plain", LimitInput{Via: ViaAutopilot, Agent: "claude", MaxTurns: 25, MaxBudgetUSD: 10},
			want{None, DenyList, DenyList, RunCap, RunCap}},
		{"claude autopilot worktree is not a write boundary", LimitInput{Via: ViaAutopilot, Agent: "claude", Worktree: true, MaxTurns: 5, MaxBudgetUSD: 2},
			want{None, DenyList, DenyList, RunCap, RunCap}},
		{"claude autopilot sandbox", LimitInput{Via: ViaAutopilot, Agent: "claude", Sandbox: true, MaxTurns: 25, MaxBudgetUSD: 10},
			want{KernelSandbox, KernelSandbox, DenyList, RunCap, RunCap}},
		{"claude autopilot uncapped budget", LimitInput{Via: ViaAutopilot, Agent: "claude", MaxTurns: 25, MaxBudgetUSD: 0},
			want{None, DenyList, DenyList, RunCap, None}},
		{"claude enqueue", LimitInput{Via: ViaEnqueue, Agent: "claude"},
			want{None, DenyList, DenyList, None, RunCap}},
		{"codex autopilot", LimitInput{Via: ViaAutopilot, Agent: "codex", MaxTurns: 25, MaxBudgetUSD: 10},
			want{AgentSandbox, AgentSandbox, AgentSandbox, RunCap, Unknown}},
		{"codex enqueue", LimitInput{Via: ViaEnqueue, Agent: "codex"},
			want{AgentSandbox, AgentSandbox, AgentSandbox, None, Unknown}},
		{"gemini autopilot", LimitInput{Via: ViaAutopilot, Agent: "gemini", MaxTurns: 25, MaxBudgetUSD: 10},
			want{AgentSandbox, AgentSandbox, AgentSandbox, RunCap, Unknown}},
		{"antigravity is not verified", LimitInput{Via: ViaAutopilot, Agent: "antigravity", MaxTurns: 25, MaxBudgetUSD: 10},
			want{Unknown, Unknown, Unknown, RunCap, Unknown}},
		{"goose has no sandbox", LimitInput{Via: ViaAutopilot, Agent: "goose", MaxTurns: 25, MaxBudgetUSD: 10},
			want{None, None, None, RunCap, Unknown}},
		{"local is chat-only", LimitInput{Via: ViaEnqueue, Agent: "local"},
			want{None, None, None, None, Unknown}},
		{"unmapped agent", LimitInput{Via: ViaAutopilot, Agent: "acp:foo", MaxTurns: 25, MaxBudgetUSD: 10},
			want{Unknown, Unknown, Unknown, RunCap, Unknown}},
		{"unresolved agent", LimitInput{Via: ViaEnqueue, Agent: ""},
			want{Unknown, Unknown, Unknown, None, Unknown}},
		{"case and space tolerant", LimitInput{Via: ViaAutopilot, Agent: " Codex ", MaxTurns: 3, MaxBudgetUSD: 1},
			want{AgentSandbox, AgentSandbox, AgentSandbox, RunCap, Unknown}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ls := Limits(c.in)
			if len(ls) != 5 {
				t.Fatalf("want 5 limits, got %d", len(ls))
			}
			m := byName(ls)
			got := want{m[LimitWrites].EnforcedBy, m[LimitEgress].EnforcedBy, m[LimitCommands].EnforcedBy, m[LimitTurns].EnforcedBy, m[LimitBudget].EnforcedBy}
			if got != c.want {
				t.Errorf("enforced_by = %+v, want %+v", got, c.want)
			}
			for _, l := range ls {
				if l.Value == "" || l.Note == "" {
					t.Errorf("%s: value and note must always be stated: %+v", l.Name, l)
				}
			}
		})
	}
}

// The deny list must always be called best-effort, never a boundary.
func TestDenyListIsLabelledBestEffort(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		for _, l := range Limits(LimitInput{Via: ViaAutopilot, Agent: "claude", Sandbox: sandbox, MaxTurns: 1}) {
			if l.EnforcedBy == DenyList && !strings.Contains(l.Note, "best-effort") {
				t.Errorf("sandbox=%v %s: deny_list note must say best-effort: %q", sandbox, l.Name, l.Note)
			}
		}
	}
}

func TestKernelSandboxOnlyWhenSandboxInEffect(t *testing.T) {
	for _, agent := range []string{"claude", "codex", "gemini", "antigravity", "goose", "local", "", "api:x"} {
		for _, via := range []string{ViaEnqueue, ViaAutopilot} {
			for _, l := range Limits(LimitInput{Via: via, Agent: agent, MaxTurns: 1, MaxBudgetUSD: 1}) {
				if l.EnforcedBy == KernelSandbox {
					t.Errorf("%s/%s %s claims kernel_sandbox without --sandbox", agent, via, l.Name)
				}
			}
		}
	}
}

func TestEnqueueBudgetMatchesAgentsBackstop(t *testing.T) {
	if ClaudeInvocationBudgetUSD != agents.MaxBudgetUSD {
		t.Fatalf("launch says $%s per claude invocation, agents.MaxBudgetUSD is %s", ClaudeInvocationBudgetUSD, agents.MaxBudgetUSD)
	}
}

func TestDoneMeans(t *testing.T) {
	t.Run("no gate is plain text, never success", func(t *testing.T) {
		d := Done(GateFacts{Via: ViaEnqueue})
		if d.State != DoneNoGate || !strings.Contains(d.Plain, "nothing will check this") {
			t.Fatalf("%+v", d)
		}
	})
	t.Run("unreadable catalog is not reported as no attached gate", func(t *testing.T) {
		d := Done(GateFacts{LoadError: "bad json"})
		if d.State != DoneNoGate || d.Reviewed != "unknown" || !strings.Contains(d.Plain, "could not be read") {
			t.Fatalf("%+v", d)
		}
	})
	t.Run("bound preflighted gate", func(t *testing.T) {
		d := Done(GateFacts{Found: true, ID: "g1", Reviewed: true, Readiness: "preflighted", Bound: true, Via: ViaEnqueue})
		if d.State != DoneGate || d.Gate != "g1" || d.Reviewed != Yes || d.Preflighted != Yes {
			t.Fatalf("%+v", d)
		}
	})
	t.Run("stale gate is not bound", func(t *testing.T) {
		d := Done(GateFacts{Found: true, ID: "g1", Reviewed: true, Readiness: "stale", Via: ViaEnqueue})
		if d.State != DoneNoGate || d.Preflighted != No || !strings.Contains(d.Plain, "stale") {
			t.Fatalf("%+v", d)
		}
	})
	t.Run("autopilot never runs Gates", func(t *testing.T) {
		d := Done(GateFacts{Found: true, ID: "g1", Reviewed: true, Readiness: "preflighted", Via: ViaAutopilot})
		if d.State != DoneNoGate || !strings.Contains(d.Plain, "does not run Gates") {
			t.Fatalf("%+v", d)
		}
	})
}

func TestHistory(t *testing.T) {
	rs := []ReceiptFact{
		{Project: "p", MissionRef: "p@m-1", Reason: "verified", CostUSD: 1.5},
		{Project: "p", MissionRef: "p@m-1", Reason: "budget", CostUSD: 4},
		{Project: "p", MissionRef: "p@m-1", Reason: "sentinel"},
		{Project: "p", MissionRef: "p@m-1", Reason: "sentinel", GateStatus: "passed"},
		{Project: "p", MissionRef: "p@m-2", Reason: "error", CostUSD: 99},
		{Project: "other", MissionRef: "p@m-1", Reason: "error"},
	}
	h := BuildHistory("p", "p@m-1", rs)
	if h.State != HistoryKnown || h.Scope != ScopeMission || h.Runs != 4 || h.Passed != 2 || h.Failed != 1 || h.Unchecked != 1 {
		t.Fatalf("%+v", h)
	}
	if len(h.CostRangeUSD) != 2 || h.CostRangeUSD[0] != 1.5 || h.CostRangeUSD[1] != 4 || h.CostReportedRuns != 2 {
		t.Fatalf("cost %+v", h)
	}
	if h.Label != HistoryLabel {
		t.Fatal("label")
	}
	// No Mission receipts: fall back to the project and say so.
	h = BuildHistory("p", "p@m-9", rs)
	if h.Scope != ScopeProject || h.Runs != 5 {
		t.Fatalf("%+v", h)
	}
	// Nothing at all: none, and cost is unknown (nil), not zero.
	h = BuildHistory("zzz", "zzz@m-1", rs)
	if h.State != HistoryNone || h.Runs != 0 || h.CostRangeUSD != nil {
		t.Fatalf("%+v", h)
	}
	// Runs that reported no cost leave the range unknown.
	h = BuildHistory("p", "p@m-1", []ReceiptFact{{Project: "p", MissionRef: "p@m-1", Reason: "sentinel"}})
	if h.CostRangeUSD != nil || h.CostReportedRuns != 0 {
		t.Fatalf("%+v", h)
	}
}

func sample() Launch {
	l := Launch{SchemaVersion: 1, Project: "p", MissionRef: "p@m-1", Via: ViaEnqueue,
		Goal: Goal{Title: "t", Tasks: []Task{}}, Limits: Limits(LimitInput{Via: ViaEnqueue, Agent: "claude"}),
		Who: Who{Agent: "claude"}, History: BuildHistory("p", "p@m-1", nil), Notes: []string{}, Argv: []string{"commandem", "enqueue"}}
	l.Stamp()
	return l
}

func TestRevisionNamesWhatChanged(t *testing.T) {
	l := sample()
	if err := CheckRevision(l.Revision, l); err != nil {
		t.Fatalf("same facts must match: %v", err)
	}
	cases := map[string]func(*Launch){
		"goal":       func(x *Launch) { x.Goal.Title = "other" },
		"done_means": func(x *Launch) { x.DoneMeans.State = DoneGate },
		"limits":     func(x *Launch) { x.Limits[0].EnforcedBy = KernelSandbox },
		"who":        func(x *Launch) { x.Who.Agent = "codex" },
		"argv":       func(x *Launch) { x.Argv = append(x.Argv, "--gate") },
		"policy":     func(x *Launch) { x.Policy.FloorMode = "disclosed" },
		"target":     func(x *Launch) { x.MissionRef = "p@m-2" },
		"notes":      func(x *Launch) { x.Notes = []string{"new"} },
	}
	for section, mutate := range cases {
		cur := sample()
		mutate(&cur)
		err := CheckRevision(l.Revision, cur)
		if err == nil || !strings.Contains(err.Error(), section) {
			t.Errorf("%s: want a mismatch naming it, got %v", section, err)
		}
		if err != nil && strings.Contains(err.Error(), "goal") && section != "goal" {
			t.Errorf("%s: error blames unrelated section: %v", section, err)
		}
	}
	for _, bad := range []string{"", "abc", strings.Repeat("x", 65)} {
		if err := CheckRevision(bad, l); err == nil || !strings.Contains(err.Error(), "not a revision") {
			t.Errorf("malformed %q: %v", bad, err)
		}
	}
}

func TestCleanRedactsAndBounds(t *testing.T) {
	got := Clean("key sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789 ok\x00\x07", 500)
	if strings.Contains(got, "sk-ant") || strings.ContainsAny(got, "\x00\x07") {
		t.Fatalf("not cleaned: %q", got)
	}
	long := Clean(strings.Repeat("é", 300), 50)
	if n := len([]rune(long)); n != 50+len([]rune(TruncatedMark)) || !strings.HasSuffix(long, TruncatedMark) {
		t.Fatalf("bound: %d %q", n, long)
	}
}

func TestMissionGoalBoundsAndTaskText(t *testing.T) {
	m := registry.Mission{Title: "Ship", Note: strings.Repeat("n", 5000)}
	for i := 0; i < MaxTasks+5; i++ {
		m.Tasks = append(m.Tasks, registry.MissionTask{Title: "task"})
	}
	m.Tasks[0].Done = true
	m.Tasks[1].State = registry.TaskStateAsk
	m.Tasks[2].State = registry.TaskStateSkip
	g := MissionGoal(m)
	if len(g.Tasks) != MaxTasks || g.TasksOmitted != 5 || len([]rune(g.Note)) > MaxNoteRunes+len([]rune(TruncatedMark)) {
		t.Fatalf("bounds: %d %d %d", len(g.Tasks), g.TasksOmitted, len(g.Note))
	}
	if g.Tasks[0].Status != "done" || g.Tasks[1].Status != "ask" || g.Tasks[2].Status != "skip" || g.Tasks[3].Status != "pending" {
		t.Fatalf("%+v", g.Tasks[:4])
	}
	txt := TaskText(g)
	if !strings.Contains(txt, "Stop and ask") || !strings.Contains(txt, "5 further tasks omitted") {
		t.Fatalf("task text: %q", txt)
	}
}

// History is context, not authorization: a run finishing between preview and
// execute must not invalidate the revision.
func TestRevisionIgnoresHistory(t *testing.T) {
	l := sample()
	cur := sample()
	cur.History = BuildHistory("p", "p@m-1", []ReceiptFact{{Project: "p", MissionRef: "p@m-1", Reason: "verified", CostUSD: 2}})
	if cur.History.Runs != 1 {
		t.Fatal("fixture")
	}
	if err := CheckRevision(l.Revision, cur); err != nil {
		t.Fatalf("history change invalidated the revision: %v", err)
	}
	cur.Limits[0].EnforcedBy = KernelSandbox
	if err := CheckRevision(l.Revision, cur); err == nil || !strings.Contains(err.Error(), "limits") {
		t.Fatalf("a limit change must still invalidate: %v", err)
	}
}

func argsOf(t *testing.T, agent, mode string) string {
	t.Helper()
	a, ok := agents.LookupTurnAgent(agent)
	if !ok {
		t.Fatalf("no adapter %s", agent)
	}
	return strings.Join(a.Command(context.Background(), t.TempDir(), "", "task", "", mode, "").Args, " ")
}

// The labels are tied to what the adapters really produce, so changing an
// adapter fails the card's test instead of leaving the card stale.
func TestLabelsTrackTheAdaptersRealBehaviour(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	mode := agents.UnattendedAgentMode

	codex := argsOf(t, "codex", mode)
	if !strings.Contains(codex, "-s workspace-write") {
		t.Fatalf("codex no longer runs workspace-write unattended: %s", codex)
	}
	if got := byName(Limits(LimitInput{Via: ViaAutopilot, Agent: "codex"}))[LimitWrites].EnforcedBy; got != AgentSandbox {
		t.Fatalf("codex writes label %s", got)
	}
	// An unattended bypass request must still be capped to the sandbox.
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if capped := argsOf(t, "codex", "bypassPermissions"); strings.Contains(capped, "danger-full-access") {
		t.Fatalf("an unattended codex run can reach full access: %s", capped)
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "")

	gem := argsOf(t, "gemini", mode)
	if !strings.Contains(gem, " -s ") || strings.Contains(gem, "--yolo") {
		t.Fatalf("gemini unattended args changed: %s", gem)
	}
	if got := byName(Limits(LimitInput{Via: ViaAutopilot, Agent: "gemini"}))[LimitEgress].EnforcedBy; got != AgentSandbox {
		t.Fatalf("gemini egress label %s", got)
	}

	if ag := argsOf(t, "antigravity", mode); !strings.Contains(ag, "--sandbox") {
		t.Fatalf("antigravity no longer passes --sandbox: %s", ag)
	}
	if note := byName(Limits(LimitInput{Via: ViaAutopilot, Agent: "antigravity"}))[LimitWrites].Note; !strings.Contains(note, "--sandbox") {
		t.Fatalf("antigravity note should name the flag it relies on: %s", note)
	}
}

func TestClaudeLabelsTrackClaudeArgsAndModes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	args := strings.Join(agents.ClaudeArgsFor(dir, agents.ExecuteModeFor("plan")), " ")
	if agents.ExecuteModeFor("plan") != "acceptEdits" || !strings.Contains(args, "--permission-mode acceptEdits") {
		t.Fatalf("enqueue no longer executes in acceptEdits: %s", args)
	}
	if !strings.Contains(args, "--max-budget-usd "+ClaudeInvocationBudgetUSD) {
		t.Fatalf("per-invocation budget backstop changed: %s", args)
	}
	if !strings.Contains(args, "Bash(git push:*)") {
		t.Fatalf("default floor no longer denies git push: %s", args)
	}
	enq := byName(Limits(LimitInput{Via: ViaEnqueue, Agent: "claude"}))[LimitCommands]
	if !strings.Contains(enq.Note, "acceptEdits") || strings.Contains(enq.Value, "every tool") {
		t.Fatalf("enqueue commands must describe acceptEdits, not bypass: %+v", enq)
	}
	ap := byName(Limits(LimitInput{Via: ViaAutopilot, Agent: "claude"}))[LimitCommands]
	if !strings.Contains(ap.Note, "bypassPermissions") {
		t.Fatalf("autopilot commands must name bypassPermissions: %+v", ap)
	}
}

func TestPolicyLiftsAndAddedDeniesAreNamed(t *testing.T) {
	in := LimitInput{Via: ViaAutopilot, Agent: "claude", MaxTurns: 3,
		Policy: Policy{Lifted: []string{"git push (global policy)"}, Added: []string{"make deploy (project policy)"}, FloorMode: "disclosed"}}
	m := byName(Limits(in))
	if !strings.Contains(m[LimitEgress].Note, "LIFTS: git push") || false {
		t.Fatalf("egress: %+v", m[LimitEgress])
	}
	if !strings.Contains(m[LimitEgress].Value, "except what your policy lifts") || !strings.Contains(m[LimitEgress].Note, "disclosed") {
		t.Fatalf("egress value should not claim the full floor: %+v", m[LimitEgress])
	}
	if !strings.Contains(m[LimitCommands].Note, "make deploy") {
		t.Fatalf("commands: %+v", m[LimitCommands])
	}
}

func TestFailoverNamesTheFallbackAgentsLimits(t *testing.T) {
	got := FallbackAgents([]string{"account:work", "agent:Codex@team", "model:x", "agent:codex"})
	if len(got) != 2 || got[0] != "codex" {
		t.Fatalf("%v", got)
	}
	m := byName(Limits(LimitInput{Via: ViaAutopilot, Agent: "claude", MaxTurns: 3, FallbackAgents: []string{"codex"}}))
	if !strings.Contains(m[LimitWrites].Note, "codex: agent_sandbox") || !strings.Contains(m[LimitEgress].Note, "limits.failover") {
		t.Fatalf("writes: %+v", m[LimitWrites])
	}
}

func TestKernelSandboxNoteStatesItsScope(t *testing.T) {
	for _, l := range Limits(LimitInput{Via: ViaAutopilot, Agent: "claude", Sandbox: true}) {
		if l.EnforcedBy == KernelSandbox && !strings.Contains(l.Note, "transcript helper") {
			t.Errorf("%s: kernel_sandbox note must state it excludes claude's detached helper: %s", l.Name, l.Note)
		}
	}
}

func TestCodexNetworkAndRootsAreHedged(t *testing.T) {
	m := byName(Limits(LimitInput{Via: ViaAutopilot, Agent: "codex", CodexExtraRoots: "/tmp/gocache"}))
	if !strings.Contains(m[LimitEgress].Value, "by codex's default") || !strings.Contains(m[LimitEgress].Note, "codex configuration can change it") {
		t.Fatalf("egress: %+v", m[LimitEgress])
	}
	if !strings.Contains(m[LimitWrites].Note, "/tmp/gocache") {
		t.Fatalf("writes should name extra roots: %+v", m[LimitWrites])
	}
}

func TestEnqueueTurnsAreNotClaimedAsACap(t *testing.T) {
	l := byName(Limits(LimitInput{Via: ViaEnqueue, Agent: "claude", TurnTimeout: "20m0s"}))[LimitTurns]
	if l.EnforcedBy != None || !strings.Contains(l.Note, "20m0s") || !strings.Contains(l.Note, "ESCALATE") {
		t.Fatalf("%+v", l)
	}
	if agents.TurnTimeout().String() != "20m0s" {
		t.Logf("turn timeout is %s (env override); card text uses the live value", agents.TurnTimeout())
	}
}

func TestCleanStripsBidiAndMarksTruncation(t *testing.T) {
	got := Clean("a\u202eb\u200bc\u2066d\ufeffe", 100)
	if got != "abcde" {
		t.Fatalf("%q", got)
	}
	cut := Clean(strings.Repeat("x", 100), 10)
	if !strings.HasSuffix(cut, TruncatedMark) {
		t.Fatalf("%q", cut)
	}
}

func TestUnknownHistoryIsNotNone(t *testing.T) {
	h := UnknownHistory()
	if h.State != HistoryUnknown || h.State == HistoryNone || h.Label != HistoryLabel {
		t.Fatalf("%+v", h)
	}
}

func TestRevisionCoversPolicyAndLaunchable(t *testing.T) {
	l := sample()
	cur := sample()
	cur.Policy.Lifted = []string{"git push (global policy)"}
	if err := CheckRevision(l.Revision, cur); err == nil || !strings.Contains(err.Error(), "policy") {
		t.Fatalf("a policy change must invalidate: %v", err)
	}
	cur = sample()
	cur.Launchable, cur.BlockedReason = false, "x"
	if err := CheckRevision(l.Revision, cur); err == nil || !strings.Contains(err.Error(), "target") {
		t.Fatalf("launchable change must invalidate: %v", err)
	}
	cur = sample()
	cur.Who.FallbackAgents = []string{"codex"}
	if err := CheckRevision(l.Revision, cur); err == nil || !strings.Contains(err.Error(), "who") {
		t.Fatalf("a fallback agent change must invalidate: %v", err)
	}
	cur = sample()
	cur.Who.FailoverLinks = []string{"account:work"}
	if err := CheckRevision(l.Revision, cur); err == nil || !strings.Contains(err.Error(), "who") {
		t.Fatalf("an account failover link change must invalidate: %v", err)
	}
}

var _ = os.Getenv

func TestRunCapBudgetLabels(t *testing.T) {
	c := byName(Limits(LimitInput{Via: ViaEnqueue, Agent: "claude", RunCapUSD: 1}))[LimitBudget]
	if c.EnforcedBy != RunCap || c.Value != "$1.00 per run" {
		t.Fatalf("claude: %+v", c)
	}
	x := byName(Limits(LimitInput{Via: ViaEnqueue, Agent: "codex", RunCapUSD: 1}))[LimitBudget]
	if x.EnforcedBy != Unknown || !strings.Contains(x.Note, "refuses the flag") {
		t.Fatalf("a cap on an agent that may report no cost must not claim enforcement: %+v", x)
	}
	turns := byName(Limits(LimitInput{Via: ViaEnqueue, Agent: "claude", RunCapUSD: 1}))[LimitTurns]
	if turns.EnforcedBy != None || !strings.Contains(turns.Note, "run cost cap") {
		t.Fatalf("turns: %+v", turns)
	}
}

func TestHistoryCodexEstimateRange(t *testing.T) {
	z := int64(0)
	rs := []ReceiptFact{
		{Project: "p", MissionRef: "p@m-1", Reason: "sentinel", Agent: "codex", Model: "gpt-6-sol", InTokens: 1_000_000, InCachedTokens: &z},
		{Project: "p", MissionRef: "p@m-1", Reason: "sentinel", Agent: "codex", Model: "gpt-6-sol", InTokens: 2_000_000, InCachedTokens: &z},
		{Project: "p", MissionRef: "p@m-1", Reason: "sentinel", Agent: "codex", Model: "gpt-6-sol", InTokens: 9_000_000}, // no split: not priced
		{Project: "p", MissionRef: "p@m-1", Reason: "sentinel", Agent: "codex", Model: "gpt-unknown", InTokens: 5, InCachedTokens: &z},
	}
	h := BuildHistory("p", "p@m-1", rs)
	if h.CostRangeUSD != nil || h.CostReportedRuns != 0 {
		t.Fatalf("estimate leaked into reported cost: %+v", h)
	}
	if len(h.EstCostRangeUSD) != 2 || h.EstCostRangeUSD[0] != 2 || h.EstCostRangeUSD[1] != 4 || h.EstCostRuns != 2 {
		t.Fatalf("est range: %+v", h)
	}
}
