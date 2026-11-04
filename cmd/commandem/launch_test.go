package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/launch"
)

const launchMissionID = "m-0000000a"

func launchFixture(t *testing.T) (project, ref, root string) {
	t.Helper()
	opGateFixtureEnv(t)
	body := "check_command = \"true\"\n\n[[mission]]\nid = \"" + launchMissionID + "\"\ntitle = \"Add the widget\"\nstatus = \"now\"\n" +
		"note = \"Token sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789 must not leak\"\n\n[[mission.task]]\ntitle = \"write tests\"\n"
	root = opGitProject(t, "launchp", body)
	return "launchp", "launchp@" + launchMissionID, root
}

func launchPreview(t *testing.T, args ...string) launch.Launch {
	t.Helper()
	code, out := execVerbStdout(t, append([]string{"launch"}, append(args, "--json")...)...)
	if code != 0 {
		t.Fatalf("launch preview exit %d: %s", code, out)
	}
	var w struct {
		Launch launch.Launch `json:"launch"`
	}
	if err := json.Unmarshal([]byte(out), &w); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	return w.Launch
}

func queuedRuns(t *testing.T) []*agents.AgentRun {
	t.Helper()
	s, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	return s.ListRuns()
}

func recordDispatch(t *testing.T, passthrough bool) *[][]string {
	t.Helper()
	var calls [][]string
	orig := launchDispatch
	launchDispatch = func(argv []string) int {
		calls = append(calls, append([]string(nil), argv...))
		if passthrough {
			return orig(argv)
		}
		return 0
	}
	t.Cleanup(func() { launchDispatch = orig })
	return &calls
}

func TestLaunchPreviewWritesNothingSpendsNothingAndRedacts(t *testing.T) {
	project, ref, root := launchFixture(t)
	provider, marker := opFakeClaudeNeverCalled(t)
	t.Setenv("COMMANDEM_CLAUDE_BIN", provider)
	calls := recordDispatch(t, true)
	l := launchPreview(t, project, "--mission", launchMissionID)
	if l.SchemaVersion != 1 || l.MissionRef != ref || l.Via != "enqueue" || l.Project != project {
		t.Fatalf("identity: %+v", l)
	}
	if l.Revision == "" || len(l.Limits) != 5 || l.History.Label != launch.HistoryLabel {
		t.Fatalf("shape: %+v", l)
	}
	if l.DoneMeans.State != launch.DoneNoGate || !strings.Contains(l.DoneMeans.Plain, "nothing will check this") {
		t.Fatalf("done_means: %+v", l.DoneMeans)
	}
	all, _ := json.Marshal(l)
	if strings.Contains(string(all), "sk-ant-api03") {
		t.Fatal("secret in the note leaked into the preview")
	}
	if n := len(queuedRuns(t)); n != 0 {
		t.Fatalf("preview queued %d runs", n)
	}
	if len(*calls) != 0 {
		t.Fatalf("preview delegated: %v", *calls)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("preview spawned an agent: %v", err)
	}
	if got := opGateGit(t, root, "status", "--porcelain"); got != "" {
		t.Fatalf("preview changed project files: %s", got)
	}
}

// --execute must reach the SAME cmdEnqueue a typed `commandem enqueue` does:
// the run it stages is field-for-field the run the direct verb stages, it
// always carries the Mission, and with --via enqueue no agent is spawned. Stdin
// is empty: a matching revision is the confirmation, nothing prompts.
func TestLaunchExecuteViaEnqueueIsTheEnqueuePathAndSpawnsNothing(t *testing.T) {
	project, ref, _ := launchFixture(t)
	provider, marker := opFakeClaudeNeverCalled(t)
	t.Setenv("COMMANDEM_CLAUDE_BIN", provider)
	devnull, _ := os.Open(os.DevNull)
	oldStdin := os.Stdin
	os.Stdin = devnull
	t.Cleanup(func() { os.Stdin = oldStdin; devnull.Close() })

	l := launchPreview(t, project, "--mission", launchMissionID)
	calls := recordDispatch(t, true)
	code, out := execVerb(t, "launch", project, "--mission", launchMissionID, "--execute", "--revision", l.Revision)
	if code != 0 {
		t.Fatalf("execute exit %d: %s", code, out)
	}
	if len(*calls) != 1 || (*calls)[0][1] != "enqueue" {
		t.Fatalf("not delegated to enqueue: %v", *calls)
	}
	argv := strings.Join((*calls)[0], "\x00")
	if !strings.Contains(argv, "--mission\x00"+ref) {
		t.Fatalf("argv lost --mission: %v", (*calls)[0])
	}
	runs := queuedRuns(t)
	if len(runs) != 1 {
		t.Fatalf("want 1 staged run, got %d", len(runs))
	}
	got := runs[0]
	if got.MissionRef != ref || got.Phase != agents.Queued || got.Project != project || !got.Unattended {
		t.Fatalf("staged run: %+v", got)
	}
	// Same code path: run the direct verb with the same task and compare.
	task := l.Argv[len(l.Argv)-1]
	if c, o := execVerb(t, "enqueue", project, task, "--mission", ref); c != 0 {
		t.Fatalf("direct enqueue exit %d: %s", c, o)
	}
	var direct *agents.AgentRun
	for _, r := range queuedRuns(t) {
		if r.RunID != got.RunID {
			direct = r
		}
	}
	if direct == nil {
		t.Fatal("direct enqueue staged nothing")
	}
	if direct.Mode != got.Mode || direct.Role != got.Role || direct.Task != got.Task || direct.MissionRef != got.MissionRef ||
		direct.Unattended != got.Unattended || direct.Phase != got.Phase || direct.Agent != got.Agent || direct.VerifyCmd != got.VerifyCmd {
		t.Fatalf("launch and enqueue diverge:\n launch: %+v\n direct: %+v", got, direct)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("--via enqueue spawned an agent: %v", err)
	}
}

func TestLaunchExecuteRefusesWithoutOrWithStaleRevision(t *testing.T) {
	project, _, root := launchFixture(t)
	calls := recordDispatch(t, true)
	if code, out := execVerb(t, "launch", project, "--mission", launchMissionID, "--execute"); code != 2 || !strings.Contains(out, "needs --revision") {
		t.Fatalf("no revision: exit %d: %s", code, out)
	}
	if code, out := execVerb(t, "launch", project, "--mission", launchMissionID, "--execute", "--revision", "nonsense"); code != 2 || !strings.Contains(out, "not a revision") {
		t.Fatalf("bad revision: exit %d: %s", code, out)
	}
	l := launchPreview(t, project, "--mission", launchMissionID)
	// The Mission changes after the preview was read.
	manifest := filepath.Join(root, "commandem.toml")
	b, _ := os.ReadFile(manifest)
	if err := os.WriteFile(manifest, []byte(strings.Replace(string(b), "Add the widget", "Add the gadget", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "launch", project, "--mission", launchMissionID, "--execute", "--revision", l.Revision)
	if code != 2 || !strings.Contains(out, "changed since the preview") || !strings.Contains(out, "goal") {
		t.Fatalf("stale: exit %d: %s", code, out)
	}
	if len(*calls) != 0 || len(queuedRuns(t)) != 0 {
		t.Fatalf("a refused launch started something: %v / %d runs", *calls, len(queuedRuns(t)))
	}
}

func TestLaunchExecuteRefusedUnderUnattendedAndPluginGates(t *testing.T) {
	project, _, _ := launchFixture(t)
	l := launchPreview(t, project, "--mission", launchMissionID)
	for _, tc := range []struct {
		env  string
		gate func([]string) (bool, int)
	}{
		{"COMMANDEM_AGENT_RUN", agentSelfGate},
		{"COMMANDEM_PLUGIN", pluginFleetGate},
	} {
		t.Run(tc.env, func(t *testing.T) {
			t.Setenv(tc.env, "1")
			if refused, _ := tc.gate([]string{"launch", project, "--mission", launchMissionID, "--execute", "--revision", l.Revision}); !refused {
				t.Fatal("top-level gate let launch --execute through")
			}
			if refused, _ := tc.gate([]string{"launch", project, "--mission", launchMissionID, "--json"}); refused {
				t.Fatal("the read-only preview must stay available")
			}
			// Defense in depth: the verb itself also refuses, even when a
			// caller skips the top-level gate.
			calls := recordDispatch(t, true)
			if code, _ := execVerb(t, "launch", project, "--mission", launchMissionID, "--execute", "--revision", l.Revision); code == 0 {
				t.Fatal("verb accepted --execute under the gate")
			}
			if len(*calls) != 0 || len(queuedRuns(t)) != 0 {
				t.Fatal("work started under the gate")
			}
		})
	}
}

func TestLaunchViaAutopilotDelegatesWithMissionAndInternalYes(t *testing.T) {
	project, ref, _ := launchFixture(t)
	l := launchPreview(t, project, "--mission", launchMissionID, "--via", "autopilot", "--max-turns", "7", "--max-budget-usd", "3")
	calls := recordDispatch(t, false)
	if code, out := execVerb(t, "launch", project, "--mission", launchMissionID, "--via", "autopilot", "--max-turns", "7", "--max-budget-usd", "3", "--execute", "--revision", l.Revision); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls: %v", *calls)
	}
	a := strings.Join((*calls)[0], " ")
	for _, want := range []string{"commandem autopilot", "--mission " + ref, "--max-turns 7", "--max-budget-usd 3", "--yes"} {
		if !strings.Contains(a, want) {
			t.Errorf("argv missing %q: %s", want, a)
		}
	}
	lim := map[string]launch.Limit{}
	for _, x := range l.Limits {
		lim[x.Name] = x
	}
	if lim["turns"].Value != "7" || lim["budget"].Value != "$3.00" || lim["writes"].EnforcedBy != launch.None {
		t.Fatalf("limits: %+v", lim)
	}
}

func TestLaunchRefusesWhatItCouldNotHonour(t *testing.T) {
	project, _, _ := launchFixture(t)
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"no mission", []string{"launch", project}, "needs --mission"},
		{"unknown mission", []string{"launch", project, "--mission", "m-ffffffff"}, "does not resolve"},
		{"enqueue cannot carry caps", []string{"launch", project, "--mission", launchMissionID, "--max-turns", "3"}, "applies only with --via autopilot"},
		{"enqueue cannot carry sandbox", []string{"launch", project, "--mission", launchMissionID, "--sandbox"}, "applies only with --via autopilot"},
		{"bad via", []string{"launch", project, "--mission", launchMissionID, "--via", "swarm"}, "use enqueue or autopilot"},
		{"autopilot non-claude has no verifier", []string{"launch", project, "--mission", launchMissionID, "--via", "autopilot", "--agent", "codex"}, "--verify is required"},
		{"revision without execute", []string{"launch", project, "--mission", launchMissionID, "--revision", "x"}, "only applies with --execute"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := execVerb(t, tc.args...)
			if code == 0 || !strings.Contains(out, tc.want) {
				t.Fatalf("exit %d, want refusal containing %q: %s", code, tc.want, out)
			}
		})
	}
}

// Done-means reuses op plan's gate selection by MissionRef, reads readiness
// without running any control, and binds only a preflighted gate (enqueue
// --gate with its frozen revision).
func TestLaunchDoneMeansReusesMissionGateWithoutRunningIt(t *testing.T) {
	opGateFixtureEnv(t)
	root := opGateFixtureProject(t, "launchg", launchMissionID, "Gate me", "")
	gateMarker := filepath.Join(t.TempDir(), "gate-executed")
	contract := opGateFixtureContract(t, root, "launchg", launchMissionID, "mission-outcome.json", "touch '"+gateMarker+"'\ntrue")
	l := launchPreview(t, "launchg", "--mission", launchMissionID)
	if l.DoneMeans.State != launch.DoneGate || l.DoneMeans.Gate != contract.ID || l.DoneMeans.Reviewed != "yes" || l.DoneMeans.Preflighted != "yes" {
		t.Fatalf("done_means: %+v", l.DoneMeans)
	}
	joined := strings.Join(l.Argv, " ")
	if !strings.Contains(joined, "--gate "+contract.ID+" --gate-revision "+contract.Revision) {
		t.Fatalf("a preflighted gate must be bound on the enqueue argv: %v", l.Argv)
	}
	if _, err := os.Stat(gateMarker); !os.IsNotExist(err) {
		t.Fatal("preview ran a gate control")
	}
	// Autopilot never runs Gates: the same gate must not read as checking.
	ap := launchPreview(t, "launchg", "--mission", launchMissionID, "--via", "autopilot")
	if ap.DoneMeans.State != launch.DoneNoGate || !strings.Contains(ap.DoneMeans.Plain, "does not run Gates") {
		t.Fatalf("autopilot done_means: %+v", ap.DoneMeans)
	}
	// And the bound gate really reaches enqueue through launch --execute.
	if code, out := execVerb(t, "launch", "launchg", "--mission", launchMissionID, "--execute", "--revision", l.Revision); code != 0 {
		t.Fatalf("execute exit %d: %s", code, out)
	}
	runs := queuedRuns(t)
	if len(runs) != 1 || runs[0].GateContractID != contract.ID || runs[0].GateContractRevision != contract.Revision {
		t.Fatalf("gate not frozen on the staged run: %+v", runs)
	}
}

func TestLaunchHistoryComesFromReceiptsAndIsLabelled(t *testing.T) {
	project, ref, _ := launchFixture(t)
	for _, r := range []agents.Receipt{
		{Project: project, Task: "t", Kind: "autopilot", Reason: "verified", CostUSD: 2, MissionRef: ref},
		{Project: project, Task: "t", Kind: "autopilot", Reason: "budget", CostUSD: 5, MissionRef: ref},
	} {
		if err := agents.AppendReceipt(r); err != nil {
			t.Fatal(err)
		}
	}
	l := launchPreview(t, project, "--mission", launchMissionID)
	h := l.History
	if h.State != "known" || h.Scope != "mission" || h.Runs != 2 || h.Passed != 1 || h.Failed != 1 || h.Label != launch.HistoryLabel ||
		len(h.CostRangeUSD) != 2 || h.CostRangeUSD[0] != 2 || h.CostRangeUSD[1] != 5 {
		t.Fatalf("history: %+v", h)
	}
	raw, _ := json.Marshal(l)
	for _, banned := range []string{"predicted", "goal_risk", "GoalRisk", "expected_cost"} {
		if strings.Contains(string(raw), banned) {
			t.Errorf("preview carries %q", banned)
		}
	}
}

// A ready gate in a file enqueue --gate could not load is not promised.
func TestLaunchDoesNotPromiseAGateEnqueueCannotLoad(t *testing.T) {
	opGateFixtureEnv(t)
	root := opGateFixtureProject(t, "launchh", launchMissionID, "Gate me", "")
	opGateFixtureContract(t, root, "launchh", launchMissionID, "arbitrary-name.json", "true")
	l := launchPreview(t, "launchh", "--mission", launchMissionID)
	if l.DoneMeans.State != launch.DoneNoGate || !strings.Contains(l.DoneMeans.Plain, "cannot be bound") {
		t.Fatalf("done_means: %+v", l.DoneMeans)
	}
	if strings.Contains(strings.Join(l.Argv, " "), "--gate") {
		t.Fatalf("argv binds a gate enqueue would refuse: %v", l.Argv)
	}
}

// A run finishing between preview and execute leaves the launch valid; the
// gate changing does not.
func TestLaunchRevisionSurvivesNewReceiptButNotGateChange(t *testing.T) {
	opGateFixtureEnv(t)
	root := opGateFixtureProject(t, "launchr", launchMissionID, "Rev me", "")
	l := launchPreview(t, "launchr", "--mission", launchMissionID)
	if err := agents.AppendReceipt(agents.Receipt{Project: "launchr", Task: "t", Kind: "autopilot", Reason: "verified", CostUSD: 1, MissionRef: "launchr@" + launchMissionID}); err != nil {
		t.Fatal(err)
	}
	after := launchPreview(t, "launchr", "--mission", launchMissionID)
	if after.History.Runs != 1 || after.Revision != l.Revision {
		t.Fatalf("history moved the revision: runs=%d %s vs %s", after.History.Runs, after.Revision, l.Revision)
	}
	opGateFixtureContract(t, root, "launchr", launchMissionID, "mission-outcome.json", "true")
	code, out := execVerb(t, "launch", "launchr", "--mission", launchMissionID, "--execute", "--revision", l.Revision)
	if code != 2 || !strings.Contains(out, "done_means") {
		t.Fatalf("a new gate must invalidate the preview: exit %d: %s", code, out)
	}
	if len(queuedRuns(t)) != 0 {
		t.Fatal("refused launch staged a run")
	}
}
