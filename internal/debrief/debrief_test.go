package debrief

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/registry"
)

var update = flag.Bool("update", false, "rewrite golden files")

var now = time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)

type fakeGit struct {
	exists  bool
	merged  bool
	files   []FileStat
	baseErr error
	dirty   string
	toml    map[string]string // rev -> commandem.toml
}

func (f fakeGit) HeadName() string                           { return "main" }
func (f fakeGit) BranchExists(string) (bool, error)          { return f.exists, nil }
func (f fakeGit) Base(string) (string, bool, error)          { return "basesha", f.merged, f.baseErr }
func (f fakeGit) Numstat(string, string) ([]FileStat, error) { return f.files, nil }
func (f fakeGit) WorktreeDirty(string) string {
	if f.dirty == "" {
		return "unknown"
	}
	return f.dirty
}
func (f fakeGit) Show(rev, path string) ([]byte, bool, error) {
	s, ok := f.toml[rev]
	return []byte(s), ok, nil
}

func baseRun() *agents.AgentRun {
	return &agents.AgentRun{RunID: "r-1", Project: "Demo", Task: "Add the widget", Phase: agents.Done,
		Agent: "claude", Model: "sonnet", StartedAt: now.Add(-10 * time.Minute), EndedAt: now.Add(-5 * time.Minute)}
}
func baseReceipt() *agents.Receipt {
	return &agents.Receipt{RunID: "r-1", Project: "Demo", Task: "Add the widget", Reason: "sentinel", Turns: 4,
		DurationS: 300, FinishedAt: now.Add(-5 * time.Minute)}
}

func findNext(d Debrief, id string) Next {
	for _, n := range d.Next {
		if n.ID == id {
			return n
		}
	}
	panic("no next " + id)
}

func TestNoGateReadsNoneAndUnverifiedNeverSuccess(t *testing.T) {
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: baseReceipt()})
	if d.Gate.State != "none" {
		t.Fatalf("gate = %q, want none", d.Gate.State)
	}
	text := Render(d)
	if !strings.Contains(text, "Unverified") || strings.Contains(strings.ToLower(text), "gate:      passed") {
		t.Fatalf("human text must say unverified, got:\n%s", text)
	}
	if len(d.FailureSummary) != 0 {
		t.Fatalf("clean done run should have no failure lines: %v", d.FailureSummary)
	}
}

func TestVacuousGateBothShapes(t *testing.T) {
	rc := baseReceipt()
	rc.Gate = &gatecontract.GateResult{ContractID: "g1", Status: gatecontract.ResultVacuous, FinishedAt: now.Add(-time.Hour)}
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc})
	if d.Gate.State != "vacuous" || d.Gate.EvidenceAgeSeconds != 3600-0 {
		// receipt finished 5 minutes ago but gate time wins
		t.Fatalf("gate %+v", d.Gate)
	}
	rc2 := baseReceipt()
	rc2.VacuousVerify = true
	d2 := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc2})
	if d2.Gate.State != "vacuous" {
		t.Fatalf("legacy vacuous = %q", d2.Gate.State)
	}
	if !strings.Contains(Render(d2), "Unverified") {
		t.Fatal("vacuous must read unverified")
	}
}

func TestGateMapping(t *testing.T) {
	cases := map[gatecontract.ResultStatus]string{
		gatecontract.ResultPassed: "passed", gatecontract.ResultRejected: "failed", gatecontract.ResultTampered: "failed",
		gatecontract.ResultInconclusive: "unknown", gatecontract.ResultInfrastructureError: "unknown",
	}
	for st, want := range cases {
		rc := baseReceipt()
		rc.Gate = &gatecontract.GateResult{ContractID: "g", Status: st, Claims: []gatecontract.ClaimResult{{ClaimID: "c1", Status: st, Statement: "s"}}}
		if got := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc}).Gate.State; got != want {
			t.Errorf("%s -> %q, want %q", st, got, want)
		}
	}
}

func TestConfiguredGateWithoutRecordIsIncomplete(t *testing.T) {
	run := baseRun()
	run.VerifyCmd = "go test ./..."
	d := Build(Inputs{Now: now, Run: run})
	if d.Gate.State != "unknown" || d.Evidence.State != "incomplete" {
		t.Fatalf("gate=%s evidence=%s", d.Gate.State, d.Evidence.State)
	}
}

func TestTouchedRulesAndKnownChanges(t *testing.T) {
	rc := baseReceipt()
	rc.Branch = "agent/x"
	g := fakeGit{exists: true, dirty: "no", files: []FileStat{
		{"main.go", 10, 2}, {".commandem/gates/g.json", 3, 0}, {"commandem.toml", 1, 1}, {"sub/policy.toml", 1, 0}}}
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc, Registered: true, Git: g})
	c := d.Changes
	if c.State != "known" || c.Files != 4 || c.Insertions != 15 || c.Deletions != 3 || c.LeftDirty != "no" {
		t.Fatalf("changes %+v", c)
	}
	if len(c.TouchedRules) != 3 || c.TouchedRules[0] != ".commandem/gates/g.json" {
		t.Fatalf("touched %v", c.TouchedRules)
	}
}

func TestUnknownDiffIsNotAnEmptyList(t *testing.T) {
	rc := baseReceipt()
	rc.Branch = "agent/x"
	rc.DiffStat = " 2 files changed, 5 insertions(+), 1 deletion(-)"
	// merged into HEAD: paths unrecoverable
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc, Registered: true, Git: fakeGit{exists: true, merged: true}})
	if d.Changes.State != "unknown" || d.Changes.Files != 2 || d.Changes.Insertions != 5 || d.Changes.Deletions != 1 {
		t.Fatalf("%+v", d.Changes)
	}
	if d.Evidence.State != "incomplete" {
		t.Fatalf("evidence %s", d.Evidence.State)
	}
	// branch gone
	d = Build(Inputs{Now: now, Run: baseRun(), Receipt: rc, Registered: true, Git: fakeGit{exists: false}})
	if d.Changes.State != "unknown" || findNext(d, "merge").Available {
		t.Fatalf("gone: %+v merge=%+v", d.Changes, findNext(d, "merge"))
	}
	// unregistered project
	d = Build(Inputs{Now: now, Run: baseRun(), Receipt: rc})
	if d.Changes.State != "unknown" {
		t.Fatal("unregistered must be unknown")
	}
}

func TestMergedEmptyBranchIsNone(t *testing.T) {
	rc := baseReceipt()
	rc.Branch = "agent/x" // empty DiffStat: the run changed nothing
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc, Registered: true, Git: fakeGit{exists: true, merged: true}})
	if d.Changes.State != "none" {
		t.Fatalf("state %s", d.Changes.State)
	}
}

func TestNonWorktreeRunIsUnknownNotClean(t *testing.T) {
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: baseReceipt()})
	if d.Changes.State != "unknown" || d.Changes.LeftDirty != "unknown" || d.Changes.Branch != "" {
		t.Fatalf("%+v", d.Changes)
	}
	if n := findNext(d, "merge"); n.Available {
		t.Fatal("merge needs a branch")
	}
}

func TestRunningRunAndMissingReceipt(t *testing.T) {
	run := baseRun()
	run.Phase, run.EndedAt = agents.Executing, time.Time{}
	d := Build(Inputs{Now: now, Run: run})
	if d.Evidence.State != "incomplete" || len(d.Evidence.Missing) == 0 {
		t.Fatalf("%+v", d.Evidence)
	}
	if d.Result.Phase != "executing" {
		t.Fatal(d.Result.Phase)
	}
	// finished, no receipt
	d = Build(Inputs{Now: now, Run: baseRun()})
	if d.Evidence.State != "incomplete" || !strings.Contains(strings.Join(d.Evidence.Missing, "|"), "no receipt") {
		t.Fatalf("%+v", d.Evidence)
	}
	// receipt-only
	d = Build(Inputs{Now: now, Receipt: baseReceipt()})
	if d.Evidence.State != "incomplete" || d.RunID != "r-1" {
		t.Fatalf("%+v", d)
	}
	// nothing readable
	d = Build(Inputs{Now: now, ReceiptsErr: errors.New("boom")})
	if d.Evidence.State != "unknown" {
		t.Fatal(d.Evidence.State)
	}
}

func TestAuditUnreadable(t *testing.T) {
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: baseReceipt(), AuditErr: errors.New("permission denied")})
	if d.Evidence.State != "incomplete" || !strings.Contains(strings.Join(d.Evidence.Missing, "|"), "audit") {
		t.Fatalf("%+v", d.Evidence)
	}
}

const tomlBefore = "[[mission]]\nid = \"m-aaaaaaaa\"\ntitle = \"T\"\nstatus = \"now\"\n"
const tomlAfter = "[[mission]]\nid = \"m-aaaaaaaa\"\ntitle = \"T\"\nstatus = \"done\"\n"

func missionInputs(gate gatecontract.ResultStatus, withGate bool) Inputs {
	run := baseRun()
	run.MissionRef = "Demo@m-aaaaaaaa"
	rc := baseReceipt()
	rc.Branch = "agent/x"
	if withGate {
		rc.Gate = &gatecontract.GateResult{ContractID: "g", Status: gate}
	}
	return Inputs{Now: now, Run: run, Receipt: rc, Registered: true, MissionsFound: true, MissionProject: "Demo",
		Missions: []registry.Mission{{Id: "m-aaaaaaaa", Title: "Ship it", Status: "now", Issue: 42}},
		Git: fakeGit{exists: true, files: []FileStat{{"commandem.toml", 1, 1}},
			toml: map[string]string{"agent/x": tomlAfter, "basesha": tomlBefore}}}
}

func TestMissionStatusChangeAndGateBacking(t *testing.T) {
	// The branch itself edited commandem.toml (a rule file), so even a passed
	// outcome gate does not back the done.
	d := Build(missionInputs(gatecontract.ResultPassed, true))
	if d.Mission.ChangedDuringRun != "yes" || d.Mission.ChangedTo != "done" || d.Mission.BackedByGate != "no" {
		t.Fatalf("%+v", d.Mission)
	}
	// Same change, no rule file in the numstat: a passed outcome gate backs it.
	in := missionInputs(gatecontract.ResultPassed, true)
	in.Receipt.Gate.Claims = []gatecontract.ClaimResult{{ClaimID: "c", Status: gatecontract.ResultPassed}}
	in.Git = fakeGit{exists: true, files: []FileStat{{"main.go", 1, 0}},
		toml: map[string]string{"agent/x": tomlAfter, "basesha": tomlBefore}}
	if d := Build(in); d.Mission.BackedByGate != "yes" {
		t.Fatalf("passed outcome gate with no rule files should back: %+v", d.Mission)
	}
	// A verify-command pass is the run's own check, not a task gate.
	in = missionInputs("", false)
	in.Receipt.Reason = "verified"
	in.Git = fakeGit{exists: true, files: []FileStat{{"main.go", 1, 0}},
		toml: map[string]string{"agent/x": tomlAfter, "basesha": tomlBefore}}
	if d := Build(in); d.Gate.State != "passed" || d.Mission.BackedByGate != "no" {
		t.Fatalf("verify command must not back a Mission: %+v %+v", d.Gate, d.Mission)
	}
	d = Build(missionInputs("", false))
	if d.Mission.ChangedDuringRun != "yes" || d.Mission.BackedByGate != "no" {
		t.Fatalf("no gate must not back a done: %+v", d.Mission)
	}
	// status unchanged in the branch: cannot prove "no"
	in = missionInputs("", false)
	in.Git = fakeGit{exists: true, toml: map[string]string{"agent/x": tomlBefore, "basesha": tomlBefore}}
	d = Build(in)
	if d.Mission.ChangedDuringRun != "unknown" || d.Mission.Note == "" {
		t.Fatalf("%+v", d.Mission)
	}
	if d.AskedFor.MissionTitle != "Ship it" {
		t.Fatal("mission title missing")
	}
}

func TestNoMissionLink(t *testing.T) {
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: baseReceipt()})
	if d.Mission.ChangedDuringRun != "unknown" || findNext(d, "mark_done").Available || findNext(d, "park").Available {
		t.Fatal("no Mission: plan choices must be unavailable")
	}
}

func TestMarkDoneDisclosesIssueClose(t *testing.T) {
	in := missionInputs("", false)
	in.Git = nil
	d := Build(in)
	n := findNext(d, "mark_done")
	if !n.Available || !strings.Contains(n.SideEffects, "#42") || !strings.Contains(n.SideEffects, "close") {
		t.Fatalf("%+v", n)
	}
	want := []string{"commandem", "roadmap", "Demo", "--set", "1", "--expect-id", "m-aaaaaaaa", "--status", "done"}
	if strings.Join(n.Argv, " ") != strings.Join(want, " ") {
		t.Fatalf("argv %v", n.Argv)
	}
	if !strings.Contains(n.SideEffects, "No passing gate") {
		t.Fatal("must disclose that no gate backs it")
	}
}

func TestRetryAvailabilityMatchesVerb(t *testing.T) {
	check := func(mut func(*agents.AgentRun), want bool) {
		run := baseRun()
		run.Phase = agents.Failed
		mut(run)
		n := findNext(Build(Inputs{Now: now, Run: run, Receipt: baseReceipt()}), "retry")
		if n.Available != want {
			t.Errorf("available=%v want %v (%s)", n.Available, want, n.UnavailableReason)
		}
		if !n.Available && n.UnavailableReason == "" {
			t.Error("unavailable needs a reason")
		}
	}
	check(func(*agents.AgentRun) {}, true)
	check(func(r *agents.AgentRun) { r.Phase = agents.Killed }, true)
	check(func(r *agents.AgentRun) { r.Phase = agents.Done }, false)
	check(func(r *agents.AgentRun) { r.Node = "box" }, false)
	check(func(r *agents.AgentRun) { r.Kind = "conduct" }, false)
}

func TestFailureSummaryFromRecordedFactsOnly(t *testing.T) {
	run := baseRun()
	run.Phase, run.Err = agents.Failed, "exit 1 token sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"
	rc := baseReceipt()
	rc.Reason, rc.VerifyFails, rc.TestsRestored = "max-turns", 3, 1
	rc.Gate = &gatecontract.GateResult{ContractID: "g", Status: gatecontract.ResultRejected,
		Claims: []gatecontract.ClaimResult{{ClaimID: "c1", Status: gatecontract.ResultRejected, Statement: "tests pass", Detail: "2 failing"}}}
	d := Build(Inputs{Now: now, Run: run, Receipt: rc})
	joined := strings.Join(d.FailureSummary, "\n")
	for _, w := range []string{"Run failed", "max-turns", "did not pass", "2 failing", "restored"} {
		if !strings.Contains(joined, w) {
			t.Errorf("missing %q in\n%s", w, joined)
		}
	}
	if strings.Contains(joined, "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789") {
		t.Fatal("secret leaked")
	}
	if strings.Contains(strings.ToLower(joined), "avoidable") {
		t.Fatal("never claim avoidable")
	}
	if d.Result.StoppedBy != "turn_cap" {
		t.Fatal(d.Result.StoppedBy)
	}
}

func TestTaskRedactedAndBounded(t *testing.T) {
	run := baseRun()
	run.Task = "use key sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789 " + strings.Repeat("x", 2000)
	d := Build(Inputs{Now: now, Run: run, Receipt: baseReceipt()})
	if strings.Contains(d.AskedFor.Task, "abcdefghijklmnop") || len([]rune(d.AskedFor.Task)) > maxTask {
		t.Fatalf("task not redacted/bounded: %q", d.AskedFor.Task)
	}
}

func TestIsRulePath(t *testing.T) {
	yes := []string{"commandem.toml", "pkg/commandem.toml", ".commandem/gates/a.json", ".commandem/policy.toml", "policy.toml",
		".claude/settings.json", ".claude/settings.local.json", ".claude/hooks/x.sh", ".pre-commit-config.yaml", "scripts/git-hooks/pre-push", ".githooks/pre-commit"}
	no := []string{"main.go", "docs/commandem-notes.md", "internal/policy/policy.go", ".claude/agents/a.md", "README.md"}
	for _, p := range yes {
		if !IsRulePath(p) {
			t.Errorf("%s should match", p)
		}
	}
	for _, p := range no {
		if IsRulePath(p) {
			t.Errorf("%s should not match", p)
		}
	}
}

func TestCostStates(t *testing.T) {
	rc := baseReceipt()
	if d := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc}); d.Cost.State != "not_reported" {
		t.Fatal(d.Cost)
	}
	rc.CostUSD = 1.25
	if d := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc}); d.Cost.State != "reported" || d.Cost.USD != 1.25 || d.Cost.Turns == nil || *d.Cost.Turns != 4 {
		t.Fatal(d.Cost)
	}
}

func TestJSONHasNoNullArraysAndEnumsClosed(t *testing.T) {
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: baseReceipt()})
	b, _ := json.Marshal(Wrapper{d})
	for _, bad := range []string{`"touched_rules":null`, `"missing":null`, `"failure_summary":null`, `"next":null`, `"argv":null`} {
		if strings.Contains(string(b), bad) {
			t.Errorf("found %s", bad)
		}
	}
	in := func(v string, set []string) bool {
		for _, s := range set {
			if s == v {
				return true
			}
		}
		return false
	}
	if !in(d.Gate.State, GateStates) || !in(d.Changes.State, ChangeStates) || !in(d.Evidence.State, EvidenceStates) || !in(d.Result.StoppedBy, StoppedByValues) {
		t.Fatal("enum outside closed set")
	}
	for _, n := range d.Next {
		if !in(n.ID, NextIDs) {
			t.Fatal(n.ID)
		}
	}
}

// goldenInputs is a deliberately rich fixture: failed run, worktree branch,
// rule-file touch, Mission linked to an issue, gate rejected.
func goldenInputs() Inputs {
	in := missionInputs(gatecontract.ResultRejected, true)
	in.Run.Phase, in.Run.Err = agents.Failed, "verify gate rejected the run"
	in.Run.WorktreeBranch = "agent/x"
	in.Receipt.Reason, in.Receipt.VerifyFails, in.Receipt.CostUSD = "max-turns", 2, 3.5
	in.Receipt.Gate.Claims = []gatecontract.ClaimResult{{ClaimID: "tests", Status: gatecontract.ResultRejected, Statement: "go test passes", Detail: "2 failing"}}
	in.Receipt.Gate.FinishedAt = now.Add(-6 * time.Minute)
	in.Git = fakeGit{exists: true, dirty: "no", files: []FileStat{{"main.go", 10, 2}, {".commandem/gates/g.json", 3, 0}}}
	return in
}

func TestGoldenJSON(t *testing.T) {
	b, err := json.MarshalIndent(Wrapper{Build(goldenInputs())}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	const path = "testdata/debrief.golden.json"
	if *update {
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(b) {
		t.Fatalf("JSON shape drifted from %s (rerun with -update if intended):\n%s", path, b)
	}
}

// Shapes copied from the keys real receipts.jsonl rows carry (reason,
// verify_fails, vacuous_verify, graded/grade_detail); no real content.
func TestLegacyReceiptVerificationSources(t *testing.T) {
	type tc struct {
		name  string
		mut   func(*agents.Receipt)
		run   func(*agents.AgentRun)
		state string
		src   string
	}
	cases := []tc{
		{"verified", func(r *agents.Receipt) { r.Reason = "verified" }, nil, "passed", "verify_command"},
		{"verified after rejections", func(r *agents.Receipt) { r.Reason = "verified"; r.VerifyFails = 2 }, nil, "passed", "verify_command"},
		{"sentinel no verify", func(r *agents.Receipt) { r.Reason = "sentinel" }, nil, "none", "none"},
		{"rejected never passed", func(r *agents.Receipt) { r.Reason = "max-turns"; r.VerifyFails = 3 }, func(a *agents.AgentRun) { a.VerifyCmd = "make test" }, "failed", "verify_command"},
		{"rejected, run settings absent", func(r *agents.Receipt) { r.Reason = "max-turns"; r.VerifyFails = 3 }, nil, "failed", "unknown"},
		{"vacuous flag", func(r *agents.Receipt) { r.Reason = "verified"; r.VacuousVerify = true }, nil, "vacuous", "verify_command"},
		{"until", func(r *agents.Receipt) { r.Reason = "until" }, nil, "passed", "until_command"},
		{"graded pass only", func(r *agents.Receipt) { r.Reason = "error"; r.Graded = "pass" }, nil, "unknown", "grade"},
		{"graded fail only", func(r *agents.Receipt) { r.Reason = "error"; r.Graded = "fail"; r.GradeDetail = "build broke" }, nil, "failed", "grade"},
		{"budget, run gone", func(r *agents.Receipt) { r.Reason = "budget" }, func(a *agents.AgentRun) {}, "unknown", "unknown"},
		{"budget, nothing stored", func(r *agents.Receipt) { r.Reason = "budget" }, nil, "unknown", "unknown"},
		{"budget, verify configured", func(r *agents.Receipt) { r.Reason = "budget" }, func(a *agents.AgentRun) { a.VerifyCmd = "make test" }, "unknown", "unknown"},
	}
	for _, c := range cases {
		rc := baseReceipt()
		c.mut(rc)
		run := baseRun()
		if c.name == "budget, run gone" {
			run = nil
		} else if c.run != nil {
			c.run(run)
		}
		d := Build(Inputs{Now: now, Run: run, Receipt: rc})
		if d.Gate.State != c.state || d.Gate.Source != c.src {
			t.Errorf("%s: got %s/%s want %s/%s", c.name, d.Gate.State, d.Gate.Source, c.state, c.src)
		}
		if (d.Gate.State == "none" || d.Gate.State == "unknown" || d.Gate.State == "vacuous") && !strings.Contains(Render(d), "Unverified") {
			t.Errorf("%s: must read unverified", c.name)
		}
	}
}

func TestNextStepsAreSafeAndHonest(t *testing.T) {
	in := missionInputs("", false)
	in.Git = nil
	d := Build(in)
	md := findNext(d, "mark_done")
	if strings.Join(md.Argv, " ") != "commandem roadmap Demo --set 1 --expect-id m-aaaaaaaa --status done" || !md.Runnable {
		t.Fatalf("%v", md.Argv)
	}
	nt := findNext(d, "new_task")
	if nt.Runnable || nt.NeedsInput == "" || strings.Contains(strings.Join(nt.Argv, " "), "<") {
		t.Fatalf("new_task must not look runnable: %+v", nt)
	}
	if !strings.Contains(findNext(d, "retry").SideEffects, "Mission link") {
		t.Fatal("retry must say what happens to the Mission link")
	}
	// merge/discard need an affirmative branch check
	in = missionInputs("", false)
	in.Git = nil
	if findNext(Build(in), "merge").Available || findNext(Build(in), "discard").Available {
		t.Fatal("unconfirmed branch must not offer merge/discard")
	}
	if !findNext(Build(missionInputs("", false)), "merge").Available {
		t.Fatal("confirmed branch should offer merge")
	}
	// a leading dash is never passed as a positional
	run := baseRun()
	run.Project = "-rf"
	if n := findNext(Build(Inputs{Now: now, Run: run, Receipt: baseReceipt()}), "new_task"); n.Available {
		t.Fatal("flag-like project must be refused")
	}
}

func TestTouchedRulesTruncationAndCase(t *testing.T) {
	rc := baseReceipt()
	rc.Branch = "agent/x"
	var files []FileStat
	for i := 0; i < 25; i++ {
		files = append(files, FileStat{".commandem/gates/g" + strings.Repeat("x", i) + ".json", 1, 0})
	}
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc, Registered: true, Git: fakeGit{exists: true, files: files}})
	if len(d.Changes.TouchedRules) != 20 || !d.Changes.TouchedRulesTruncated || d.Changes.BaseNote == "" {
		t.Fatalf("%d %v %q", len(d.Changes.TouchedRules), d.Changes.TouchedRulesTruncated, d.Changes.BaseNote)
	}
	for _, p := range []string{"Policy.toml", "COMMANDEM.TOML", ".MCP.json", "AGENTS.md", "docs/CLAUDE.md", ".github/workflows/ci.yml"} {
		if !IsRulePath(p) {
			t.Errorf("%s should match", p)
		}
	}
}

func TestGradeNeverBacksMissionDone(t *testing.T) {
	in := missionInputs("", false)
	in.Receipt.Reason, in.Receipt.Graded = "error", "pass"
	d := Build(in)
	if d.Gate.Source != "grade" || d.Gate.State != "unknown" || d.Mission.BackedByGate != "no" {
		t.Fatalf("%s %s %s", d.Gate.Source, d.Gate.State, d.Mission.BackedByGate)
	}
}

func TestCostReadsBudgetKeysByName(t *testing.T) {
	rc := baseReceipt()
	rc.CostUSD = 0.40
	c := costFrom(rc, map[string]any{"cumulative_usd": 3.25}, map[string]any{"max_budget_usd": 5.0, "unreported_turns": 2})
	if c.State != "reported" || c.USD != 3.25 || c.CapUSD != 5 || c.UnreportedTurns != 2 || !strings.Contains(c.Note, "not fully reported") {
		t.Fatalf("%+v", c)
	}
	// No budget keys: unchanged behaviour, and no note.
	c = costFrom(rc, rc, baseRun())
	if c.USD != 0.40 || c.CapUSD != 0 || c.Note != "" {
		t.Fatalf("%+v", c)
	}
	// Run-level spend is used when the receipt has no cumulative total.
	c = costFrom(baseReceipt(), baseReceipt(), map[string]any{"spent_usd": 1.5})
	if c.State != "reported" || c.USD != 1.5 {
		t.Fatalf("%+v", c)
	}
}

func TestBudgetStopNamesCapAndSpend(t *testing.T) {
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: func() *agents.Receipt { r := baseReceipt(); r.Reason = "budget"; r.CostUSD = 2; return r }()})
	d.Cost.CapUSD, d.Cost.Note = 5, "cost not fully reported: 1 turn(s) reported no cost, so the total may be low"
	lines := failureSummary(Inputs{Receipt: baseReceipt()}, d)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "$5.00 budget cap") || !strings.Contains(joined, "$2.00 reported spent") || !strings.Contains(joined, "not fully reported") {
		t.Fatalf("%s", joined)
	}
}

func TestRetryEffectsMentionCapAndDroppedMission(t *testing.T) {
	e := retryEffects(5)
	if !strings.Contains(e, "$5.00 budget cap is kept") || !strings.Contains(e, "fresh budget") || !strings.Contains(e, "Mission link is dropped") {
		t.Fatal(e)
	}
	if strings.Contains(retryEffects(0), "budget cap") {
		t.Fatal("no cap, no cap text")
	}
}

// Seed run 1793828461 (autopilot, --max-budget-usd 1): the AgentRun record
// carries no cap, so cap_usd read 0 for a run that had a $1 cap. The receipt
// now records the configured cap and Debrief reads it when the run has none;
// a cap recorded on the run still wins.
func TestCostCapFallsBackToTheReceipt(t *testing.T) {
	rc := baseReceipt()
	rc.BudgetCapUSD = 1
	if c := buildCost(rc, baseRun()); c.CapUSD != 1 {
		t.Fatalf("receipt cap ignored: %+v", c)
	}
	if c := costFrom(rc, rc, map[string]any{"max_budget_usd": 3.0}); c.CapUSD != 3 {
		t.Fatalf("run cap must win over the receipt: %+v", c)
	}
	if c := buildCost(baseReceipt(), baseRun()); c.CapUSD != 0 {
		t.Fatalf("no cap anywhere must stay 0: %+v", c)
	}
}

// Seed run 1793828387: reason gate-rejected read stopped_by "unknown". The
// agent's turn ended by itself and the gate's verdict then ended the run, so
// the gate is what stopped it. A gate that could not run is an error, and an
// unrecognised reason stays unknown.
func TestStoppedByNamesTheGateForGateVerdicts(t *testing.T) {
	for reason, want := range map[string]string{
		"gate-rejected":             "gate",
		"gate-tampered":             "gate",
		"gate-vacuous":              "gate",
		"gate-inconclusive":         "gate",
		"gate-infrastructure-error": "error",
		"gate-something-new":        "unknown",
	} {
		if got := stoppedBy(reason, nil); got != want {
			t.Errorf("stoppedBy(%q) = %q, want %q", reason, got, want)
		}
	}
}

// A run stored in permission mode default and ending with no changes says the
// mode may be why, instead of reading as the agent deciding to do nothing.
func TestDefaultModeNoChangesNamesTheMode(t *testing.T) {
	run := baseRun()
	run.Mode = "default"
	d := Build(Inputs{Now: now, Run: run, Receipt: baseReceipt()})
	if !strings.Contains(d.Changes.BaseNote, "stored permission mode is default") {
		t.Fatalf("no mode note: %q", d.Changes.BaseNote)
	}
	run.Mode = "acceptEdits"
	if d := Build(Inputs{Now: now, Run: run, Receipt: baseReceipt()}); d.Changes.BaseNote != "" {
		t.Fatalf("note leaked onto an acceptEdits run: %q", d.Changes.BaseNote)
	}
}

// Real gated run 1793833529 (approve path, passed outcome gate, two agent
// turns): turns read 0 and stopped_by read unknown. Runner receipts record no
// turn count, so it is unknown (null), not 0; and a run whose passed outcome
// gate is what let it finish says the gate ended it.
func TestRunnerReceiptTurnsAreUnknownNotZero(t *testing.T) {
	rc := baseReceipt()
	rc.Kind, rc.Turns = "runner", 0
	if c := buildCost(rc, baseRun()); c.Turns != nil {
		t.Fatalf("runner receipt turns = %v, want unknown (nil)", *c.Turns)
	}
	rc.Kind, rc.Turns = "autopilot", 4
	if c := buildCost(rc, baseRun()); c.Turns == nil || *c.Turns != 4 {
		t.Fatalf("autopilot turns = %v, want 4", c.Turns)
	}
	rc.Turns = 0
	if c := buildCost(rc, baseRun()); c.Turns == nil || *c.Turns != 0 {
		t.Fatalf("autopilot with zero recorded turns must stay 0: %v", c.Turns)
	}
}

func TestPassedOutcomeGateEndedTheRun(t *testing.T) {
	run, rc := baseRun(), baseReceipt()
	rc.Kind, rc.Reason, rc.Turns = "runner", "done", 0
	rc.Gate = &gatecontract.GateResult{ContractID: "g", Status: gatecontract.ResultPassed, FinishedAt: now.Add(-5 * time.Minute),
		Claims: []gatecontract.ClaimResult{{ClaimID: "c", Status: gatecontract.ResultPassed}}}
	run.GateContractID = "g"
	d := Build(Inputs{Now: now, Run: run, Receipt: rc})
	if d.Gate.State != "passed" || d.Gate.Source != "outcome_gate" {
		t.Fatalf("fixture gate = %+v", d.Gate)
	}
	if d.Result.StoppedBy != "gate" {
		t.Fatalf("stopped_by = %q, want gate", d.Result.StoppedBy)
	}
	// No gate: still unknown, never invented.
	d = Build(Inputs{Now: now, Run: baseRun(), Receipt: func() *agents.Receipt { r := baseReceipt(); r.Kind, r.Reason = "runner", "done"; return r }()})
	if d.Result.StoppedBy != "unknown" {
		t.Fatalf("ungated stopped_by = %q, want unknown", d.Result.StoppedBy)
	}
}

// Review 7: only the runner/approve path ends a run through its gate verdict. A
// sentinel-finished autopilot run with a passed outcome gate stays "goal", and
// a done autopilot-kind receipt does not borrow the rule.
func TestStoppedByGateRuleIsRunnerOnly(t *testing.T) {
	gate := &gatecontract.GateResult{ContractID: "g", Status: gatecontract.ResultPassed, FinishedAt: now.Add(-5 * time.Minute),
		Claims: []gatecontract.ClaimResult{{ClaimID: "c", Status: gatecontract.ResultPassed}}}
	run := baseRun()
	run.GateContractID = "g"
	rc := baseReceipt()
	rc.Kind, rc.Reason, rc.Gate = "autopilot", "sentinel", gate
	if d := Build(Inputs{Now: now, Run: run, Receipt: rc}); d.Result.StoppedBy != "goal" {
		t.Fatalf("sentinel autopilot with passed gate = %q, want goal", d.Result.StoppedBy)
	}
	rc.Reason = "done"
	if d := Build(Inputs{Now: now, Run: run, Receipt: rc}); d.Result.StoppedBy != "unknown" {
		t.Fatalf("autopilot-kind done = %q, want unknown (rule is runner-only)", d.Result.StoppedBy)
	}
}

func TestCostCodexEstimateIsSeparateFromReportedCost(t *testing.T) {
	run, rc := baseRun(), baseReceipt()
	run.Agent, run.Model = "codex", "gpt-6.1-sol"
	zero := int64(0)
	rc.Agent, rc.Model, rc.InTokens, rc.OutTokens, rc.InCachedTokens = "codex", "gpt-6.1-sol", 1_000_000, 100_000, &zero
	d := Build(Inputs{Now: now, Run: run, Receipt: rc})
	if d.Cost.State != "not_reported" || d.Cost.USD != 0 {
		t.Fatalf("estimate must not become reported cost: %+v", d.Cost)
	}
	if d.Cost.EstUSD == nil || *d.Cost.EstUSD < 2.99 || *d.Cost.EstUSD > 3.01 || d.Cost.EstBasis == "" {
		t.Fatalf("missing estimate: %+v", d.Cost)
	}
	rc.InCachedTokens = nil
	d = Build(Inputs{Now: now, Run: run, Receipt: rc})
	if d.Cost.EstUSD != nil || d.Cost.EstState != "cache_split_unknown" {
		t.Fatalf("no recorded split must not price: %+v", d.Cost)
	}
	rc.InCachedTokens = &zero
	rc.Model = "gpt-nope"
	d = Build(Inputs{Now: now, Run: run, Receipt: rc})
	if d.Cost.EstUSD != nil || d.Cost.EstState != "unknown_model" {
		t.Fatalf("unknown model must not price: %+v", d.Cost)
	}
	rc.Agent, rc.Model = "claude", "sonnet"
	if d := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc}); d.Cost.EstUSD != nil || d.Cost.EstState != "" {
		t.Fatalf("claude must carry no estimate: %+v", d.Cost)
	}
}

func TestRenderShowsCodexEstimateLabel(t *testing.T) {
	run, rc := baseRun(), baseReceipt()
	zero := int64(0)
	run.Agent, rc.Agent, rc.Model, rc.InTokens, rc.InCachedTokens = "codex", "codex", "gpt-6-sol", 1_000_000, &zero
	out := Render(Build(Inputs{Now: now, Run: run, Receipt: rc}))
	if !strings.Contains(out, "about $2.00 at list price (estimate)") {
		t.Fatal(out)
	}
}

func TestCostJSONOmitsUSDWhenNotReported(t *testing.T) {
	nr, _ := json.Marshal(Cost{State: "not_reported"})
	if strings.Contains(string(nr), `"usd"`) {
		t.Errorf("not_reported must omit usd: %s", nr)
	}
	r, _ := json.Marshal(Cost{State: "reported", USD: 0})
	if !strings.Contains(string(r), `"usd":0`) {
		t.Errorf("reported keeps usd even at zero: %s", r)
	}
	var back Cost
	if err := json.Unmarshal(nr, &back); err != nil || back.State != "not_reported" {
		t.Errorf("round trip: %v %+v", err, back)
	}
}
