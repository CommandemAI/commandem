package triggers

import (
	"github.com/CommandemAI/commandem/internal/project"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMatch(t *testing.T) {
	cfg := Config{Rules: []Rule{
		{Name: "all", Project: "*", Do: "notify"},
		{Name: "polaris-checks", Project: "polaris", Contains: "check", Do: "slack"},
		{Name: "errors", Project: "", Contains: "error", Do: "enqueue", Task: "investigate"},
	}}

	// "*" + no contains -> always; "commandem"+"check" matches; "error" filter excludes.
	got := cfg.Match("Polaris", "OK (5 checks) -- review")
	names := map[string]bool{}
	for _, f := range got {
		names[f.Rule.Name] = true
	}
	if !names["all"] {
		t.Error("the * rule should always match")
	}
	if !names["polaris-checks"] {
		t.Error("commandem + 'check' reason should match (case-insensitive substring)")
	}
	if names["errors"] {
		t.Error("the error rule should NOT match a non-error reason")
	}

	// An error reason on a different project: * and errors fire, commandem-checks doesn't.
	got = cfg.Match("beacon", "error: build failed")
	names = map[string]bool{}
	for _, f := range got {
		names[f.Rule.Name] = true
	}
	if !names["all"] || !names["errors"] || names["polaris-checks"] {
		t.Errorf("error-on-beacon matched %v, want all+errors only", names)
	}
}

func TestScheduleParsingAndNextOccurrence(t *testing.T) {
	loc := time.FixedZone("fixture", -5*60*60)
	after := time.Date(2026, 9, 23, 9, 7, 30, 0, loc)
	cases := []struct {
		raw  string
		want time.Time
	}{
		{"@hourly", time.Date(2026, 9, 23, 10, 0, 0, 0, loc)},
		{"*/15 9-17 * * 1-5", time.Date(2026, 9, 23, 9, 15, 0, 0, loc)},
		{"0 0 * * 7", time.Date(2026, 9, 27, 0, 0, 0, 0, loc)},
	}
	for _, tc := range cases {
		got, err := NextScheduled(tc.raw, after)
		if err != nil || !got.Equal(tc.want) {
			t.Errorf("NextScheduled(%q) = %v, %v; want %v", tc.raw, got, err, tc.want)
		}
	}
	for _, raw := range []string{"@sometimes", "* * *", "61 * * * *", "*/0 * * * *"} {
		if _, err := ParseSchedule(raw); err == nil {
			t.Errorf("ParseSchedule(%q) unexpectedly succeeded", raw)
		}
	}
}

func TestScheduleRulesDoNotEnterEventMatcher(t *testing.T) {
	cfg := Config{Rules: []Rule{{Name: "morning", Schedule: "@daily", Do: "notify"}}}
	p := project.Project{Name: "Commandem"}
	if got := cfg.MatchProject(p, true, "attention", time.Time{}, time.Now()); len(got) != 0 {
		t.Fatalf("schedule leaked into event matcher: %+v", got)
	}
	if err := validate(Rule{Name: "mixed", Schedule: "@daily", Event: "attention", Do: "notify"}); err == nil {
		t.Fatal("mixed schedule/event rule should be refused")
	}
}

func TestRevisionAndDependencyWarnings(t *testing.T) {
	cfg := Config{Rules: []Rule{
		{Name: "a", Do: "notify", DependsOn: []string{"b", "missing"}},
		{Name: "b", Do: "notify", DependsOn: []string{"a"}},
	}}
	if rev := cfg.Revision(); !strings.HasPrefix(rev, "sha256:") || len(rev) != 71 {
		t.Fatalf("revision = %q", rev)
	}
	warnings := cfg.DependencyWarnings()
	if len(warnings["a"]) < 2 || len(warnings["b"]) < 1 {
		t.Fatalf("warnings = %#v", warnings)
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		rule Rule
		ok   bool
	}{
		{Rule{Do: "notify"}, true},
		{Rule{Do: "slack"}, true},
		{Rule{Do: "enqueue", Task: "do it"}, true},
		{Rule{Do: "enqueue"}, false}, // enqueue needs a task
		{Rule{Do: "shell"}, false},   // not an allowed action (no arbitrary shell)
		{Rule{Do: ""}, false},        // missing action
	}
	for _, c := range cases {
		err := validate(c.rule)
		if (err == nil) != c.ok {
			t.Errorf("validate(%+v) err=%v, want ok=%v", c.rule, err, c.ok)
		}
	}
}

func TestLoadAndScaffold(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// No file yet -> no rules, no error.
	if cfg, err := Load(); err != nil || len(cfg.Rules) != 0 {
		t.Fatalf("empty Load = %+v, %v; want no rules", cfg, err)
	}

	// Scaffold writes the example, and refuses to clobber without force.
	p, err := ScaffoldExample(false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("scaffold did not write the file: %v", err)
	}
	if _, err := ScaffoldExample(false); err == nil {
		t.Error("scaffold should refuse to overwrite without force")
	}
	if _, err := ScaffoldExample(true); err != nil {
		t.Errorf("scaffold --force should overwrite: %v", err)
	}

	// The scaffolded file parses and yields the notify-all rule.
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Rules) != 1 || cfg.Rules[0].Do != "notify" {
		t.Errorf("scaffolded rules = %+v, want one notify rule", cfg.Rules)
	}
}

func TestMatchProjectConditions(t *testing.T) {
	cfg := Config{Rules: []Rule{
		{Name: "stall-day", Event: "stalled", For: "24h", Do: "notify"},
		{Name: "att", Project: "beacon", Do: "notify"},
	}}
	now := time.Now()
	stalledP := project.Project{Name: "beacon",
		Claude: &project.ClaudeStatus{LastActivity: now.Add(-30 * time.Hour)}}
	// Not actually stalled per rules.Stalled (needs the stall inputs), so
	// the stalled rule must NOT fire on activity age alone.
	if fs := cfg.MatchProject(stalledP, false, "", time.Time{}, now); len(fs) != 0 {
		t.Errorf("non-stalled project fired: %+v", fs)
	}
	// Attention rule: fires when in attention, regardless of For (unset).
	if fs := cfg.MatchProject(stalledP, true, "agent plan awaits", time.Time{}, now); len(fs) != 1 || fs[0].Rule.Name != "att" {
		t.Errorf("attention rule wrong: %+v", fs)
	}
	// Attention + For: entry too recent -> no fire; old enough -> fire.
	cfg2 := Config{Rules: []Rule{{Name: "att24", Event: "attention", For: "24h", Do: "notify"}}}
	if fs := cfg2.MatchProject(stalledP, true, "x", now.Add(-1*time.Hour), now); len(fs) != 0 {
		t.Errorf("recent attention fired early: %+v", fs)
	}
	if fs := cfg2.MatchProject(stalledP, true, "x", now.Add(-25*time.Hour), now); len(fs) != 1 {
		t.Errorf("aged attention did not fire: %+v", fs)
	}
	// Unknown event never fires.
	cfg3 := Config{Rules: []Rule{{Name: "x", Event: "frobnicate", Do: "notify"}}}
	if fs := cfg3.MatchProject(stalledP, true, "x", time.Time{}, now); len(fs) != 0 {
		t.Errorf("unknown event fired: %+v", fs)
	}
}

// TestThresholdEvents covers the phase-93 user-defined threshold conditions:
// each fires only when the measured value has crossed `count`, reads only
// existing snapshot state, and never depends on attention.
func TestThresholdEvents(t *testing.T) {
	now := time.Now()

	// failing_checks: fire at 2 failing, not at 1.
	p2fail := project.Project{Name: "svc", CheckResults: []project.CheckResult{
		{Name: "lint", OK: false}, {Name: "test", OK: false}, {Name: "vet", OK: true},
	}}
	p1fail := project.Project{Name: "svc", CheckResults: []project.CheckResult{
		{Name: "lint", OK: false}, {Name: "test", OK: true},
	}}
	cfgChecks := Config{Rules: []Rule{{Name: "checks", Event: "failing_checks", Count: 2, Do: "notify"}}}
	if fs := cfgChecks.MatchProject(p2fail, false, "", time.Time{}, now); len(fs) != 1 {
		t.Errorf("2 failing checks should fire >=2 rule: %+v", fs)
	}
	if fs := cfgChecks.MatchProject(p1fail, false, "", time.Time{}, now); len(fs) != 0 {
		t.Errorf("1 failing check should NOT fire >=2 rule: %+v", fs)
	}

	// unpushed / behind / dirty_files read git state; nil git measures 0.
	gp := project.Project{Name: "repo", Git: &project.GitStatus{Ahead: 5, Behind: 1, DirtyFileCount: 12}}
	nogit := project.Project{Name: "repo"}
	cases := []struct {
		event string
		count int
		want  bool
	}{
		{"unpushed", 5, true},  // ahead 5 >= 5
		{"unpushed", 6, false}, // ahead 5 < 6
		{"behind", 1, true},    // behind 1 >= 1
		{"behind", 2, false},   // behind 1 < 2
		{"dirty_files", 10, true},
		{"dirty_files", 20, false},
	}
	for _, c := range cases {
		cfg := Config{Rules: []Rule{{Name: "r", Event: c.event, Count: c.count, Do: "notify"}}}
		got := len(cfg.MatchProject(gp, false, "", time.Time{}, now)) == 1
		if got != c.want {
			t.Errorf("%s count=%d fired=%v, want %v", c.event, c.count, got, c.want)
		}
		// nil git never fires a git threshold (measures 0, degrades gracefully).
		if fs := cfg.MatchProject(nogit, false, "", time.Time{}, now); len(fs) != 0 {
			t.Errorf("%s should not fire on a project with no git status: %+v", c.event, fs)
		}
	}

	// count<=0 is inert even though the switch reaches the threshold case.
	cfg0 := Config{Rules: []Rule{{Name: "zero", Event: "unpushed", Count: 0, Do: "notify"}}}
	if fs := cfg0.MatchProject(gp, false, "", time.Time{}, now); len(fs) != 0 {
		t.Errorf("count<=0 threshold should be inert: %+v", fs)
	}

	// The reported reason describes the crossing (surfaced in --dry-run / notify).
	fs := cfgChecks.MatchProject(p2fail, false, "", time.Time{}, now)
	if len(fs) != 1 || fs[0].Reason == "" {
		t.Fatalf("threshold firing should carry a descriptive reason: %+v", fs)
	}
}

// TestValidateThreshold pins the Load-time guard: a threshold event with a
// non-positive count is refused (catches the silent-never-fires misconfig).
func TestValidateThreshold(t *testing.T) {
	cases := []struct {
		rule Rule
		ok   bool
	}{
		{Rule{Do: "notify", Event: "failing_checks", Count: 1}, true},
		{Rule{Do: "notify", Event: "failing_checks", Count: 0}, false},
		{Rule{Do: "slack", Event: "unpushed", Count: 3}, true},
		{Rule{Do: "slack", Event: "unpushed"}, false},  // count defaults to 0
		{Rule{Do: "notify", Event: "attention"}, true}, // non-threshold: count irrelevant
	}
	for _, c := range cases {
		err := validate(c.rule)
		if (err == nil) != c.ok {
			t.Errorf("validate(%+v) err=%v, want ok=%v", c.rule, err, c.ok)
		}
	}
}

// TestThresholdDedup mirrors the watcher's per-episode dedup at the pure-eval
// level: the same crossing keeps matching (so the watcher's fired-set keeps it
// deduped) and stops matching once the measured value drops back below count
// (so the watcher re-arms it). It does not fire on a project that never crosses.
func TestThresholdDedup(t *testing.T) {
	now := time.Now()
	cfg := Config{Rules: []Rule{{Name: "ahead", Event: "unpushed", Count: 3, Do: "notify"}}}

	crossed := project.Project{Name: "repo", Git: &project.GitStatus{Ahead: 4}}
	below := project.Project{Name: "repo", Git: &project.GitStatus{Ahead: 1}}

	// While crossed, it matches every tick (the watcher's fired-set dedups the
	// repeats into one notification per episode).
	if len(cfg.MatchProject(crossed, false, "", time.Time{}, now)) != 1 {
		t.Error("crossed state should match")
	}
	if len(cfg.MatchProject(crossed, false, "", time.Time{}, now)) != 1 {
		t.Error("crossed state should keep matching (dedup lives in the watcher)")
	}
	// Once it drops below, it no longer matches -> the watcher re-arms it.
	if len(cfg.MatchProject(below, false, "", time.Time{}, now)) != 0 {
		t.Error("below-threshold state should stop matching so the rule re-arms")
	}
}

// TestMatchRunsLifecycleEvents covers Mission 847: each agent-run-lifecycle
// event matches only its own Phase (and, for budget_capped, Reason), reads
// nothing beyond the RunState it's given, and never matches an unrelated
// phase.
func TestMatchRunsLifecycleEvents(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name  string
		event string
		run   RunState
		want  bool
	}{
		{"started/match", "run_started", RunState{RunID: "r1", Project: "p", Phase: RunPhaseExecuting}, true},
		{"started/no-match-queued", "run_started", RunState{RunID: "r1", Project: "p", Phase: "queued"}, false},
		{"finished/match", "run_finished", RunState{RunID: "r1", Project: "p", Phase: RunPhaseDone}, true},
		{"finished/no-match-failed", "run_finished", RunState{RunID: "r1", Project: "p", Phase: RunPhaseFailed}, false},
		{"failed/match", "run_failed", RunState{RunID: "r1", Project: "p", Phase: RunPhaseFailed}, true},
		{"failed/no-match-done", "run_failed", RunState{RunID: "r1", Project: "p", Phase: RunPhaseDone}, false},
		{"verify-failed/match", "verify_failed", RunState{RunID: "r1", Project: "p", Phase: RunPhaseFailed, VerifyFailed: true}, true},
		{"verify-failed/no-match-ordinary-failure", "verify_failed", RunState{RunID: "r1", Project: "p", Phase: RunPhaseFailed, VerifyFailed: false}, false},
		{"verify-failed/no-match-wrong-phase", "verify_failed", RunState{RunID: "r1", Project: "p", Phase: RunPhaseDone, VerifyFailed: true}, false},
		{"budget/match", "budget_capped", RunState{RunID: "r1", Project: "p", Phase: RunPhaseDone, Reason: "budget"}, true},
		{"budget/no-match-plain-done", "budget_capped", RunState{RunID: "r1", Project: "p", Phase: RunPhaseDone, Reason: ""}, false},
		// A queued run's own enqueue --max-budget-usd cap stops it as Failed (so it
		// needs attention); budget_capped must fire for that too.
		{"budget/match-failed-by-run-cap", "budget_capped", RunState{RunID: "r1", Project: "p", Phase: RunPhaseFailed, Reason: "budget"}, true},
		{"budget/no-match-failed-other-reason", "budget_capped", RunState{RunID: "r1", Project: "p", Phase: RunPhaseFailed, Reason: "error"}, false},
		{"budget/no-match-executing", "budget_capped", RunState{RunID: "r1", Project: "p", Phase: RunPhaseExecuting, Reason: "budget"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := Config{Rules: []Rule{{Name: "r", Event: c.event, Do: "notify"}}}
			fs := cfg.MatchRuns([]RunState{c.run}, now)
			if got := len(fs) == 1; got != c.want {
				t.Fatalf("MatchRuns(%q, %+v) = %+v, want fired=%v", c.event, c.run, fs, c.want)
			}
			if c.want {
				if fs[0].RunID != c.run.RunID {
					t.Errorf("Firing.RunID = %q, want %q", fs[0].RunID, c.run.RunID)
				}
				if fs[0].Reason == "" {
					t.Error("a run-lifecycle firing should carry a descriptive reason")
				}
			}
		})
	}

	// A rule scoped to a different project never matches, same as every other
	// event family's project filter.
	cfg := Config{Rules: []Rule{{Name: "r", Project: "other", Event: "run_failed", Do: "notify"}}}
	if fs := cfg.MatchRuns([]RunState{{RunID: "r1", Project: "p", Phase: RunPhaseFailed}}, now); len(fs) != 0 {
		t.Errorf("project-scoped rule matched the wrong project: %+v", fs)
	}
}

// TestMatchRunsOwnerKilledFilter covers the notification-redesign doctrine:
// a run_killed rule excludes a DELIBERATE owner kill by default (so stopping
// a run on purpose doesn't also spam a notification), and includes it only
// when include_owner_killed is explicitly set.
func TestMatchRunsOwnerKilledFilter(t *testing.T) {
	now := time.Now()
	ownerKilledDirect := RunState{RunID: "r1", Project: "p", Phase: RunPhaseKilled, Err: "killed via commandem kill"}
	ownerKilledSwarm := RunState{RunID: "r2", Project: "p", Phase: RunPhaseKilled, Err: "killed via commandem kill --swarm"}
	ownerCancelled := RunState{RunID: "r3", Project: "p", Phase: RunPhaseKilled, Reason: "context_review_cancelled"}
	other := RunState{RunID: "r4", Project: "p", Phase: RunPhaseKilled, Err: "abandoned: worker pid 123 gone (crash/kill/reuse)"}

	defaultCfg := Config{Rules: []Rule{{Name: "k", Event: "run_killed", Do: "notify"}}}
	for _, r := range []RunState{ownerKilledDirect, ownerKilledSwarm, ownerCancelled} {
		if fs := defaultCfg.MatchRuns([]RunState{r}, now); len(fs) != 0 {
			t.Errorf("default run_killed should filter a deliberate owner kill %+v: %+v", r, fs)
		}
	}
	if fs := defaultCfg.MatchRuns([]RunState{other}, now); len(fs) != 1 {
		t.Errorf("a non-owner kill (abandoned worker) should still fire by default: %+v", fs)
	}

	includeCfg := Config{Rules: []Rule{{Name: "k", Event: "run_killed", Do: "notify", IncludeOwnerKilled: true}}}
	for _, r := range []RunState{ownerKilledDirect, ownerKilledSwarm, ownerCancelled, other} {
		if fs := includeCfg.MatchRuns([]RunState{r}, now); len(fs) != 1 {
			t.Errorf("include_owner_killed=true should fire on %+v: %+v", r, fs)
		}
	}
}

// TestMatchRunsAwaitingApprovalFor pins the duration gate: `for` measures
// time since the run started (the closest already-computed timestamp), the
// same `For` mechanism attention/stalled/idle rules already use.
func TestMatchRunsAwaitingApprovalFor(t *testing.T) {
	now := time.Now()
	cfg := Config{Rules: []Rule{{Name: "wait", Event: "awaiting_approval", For: "10m", Do: "notify"}}}
	recent := RunState{RunID: "r1", Project: "p", Phase: RunPhaseAwaitingApproval, StartedAt: now.Add(-1 * time.Minute)}
	aged := RunState{RunID: "r1", Project: "p", Phase: RunPhaseAwaitingApproval, StartedAt: now.Add(-15 * time.Minute)}
	if fs := cfg.MatchRuns([]RunState{recent}, now); len(fs) != 0 {
		t.Errorf("recent awaiting_approval fired early: %+v", fs)
	}
	if fs := cfg.MatchRuns([]RunState{aged}, now); len(fs) != 1 {
		t.Errorf("aged awaiting_approval did not fire: %+v", fs)
	}
	// No `for`: fires immediately, regardless of StartedAt.
	cfgNoFor := Config{Rules: []Rule{{Name: "wait-now", Event: "awaiting_approval", Do: "notify"}}}
	if fs := cfgNoFor.MatchRuns([]RunState{recent}, now); len(fs) != 1 {
		t.Errorf("awaiting_approval with no `for` should fire immediately: %+v", fs)
	}
	// The documented alias.
	cfgAlias := Config{Rules: []Rule{{Name: "wait-alias", Event: "approval_pending", Do: "notify"}}}
	if fs := cfgAlias.MatchRuns([]RunState{recent}, now); len(fs) != 1 {
		t.Errorf("approval_pending alias did not match: %+v", fs)
	}
}

// TestValidateRejectsUnknownEvent is the Load-time guard this Mission adds:
// a typo'd or unrecognized event name is refused rather than silently never
// firing (the prior behavior, still exercised by
// TestMatchProjectConditions's "frobnicate" case at the MatchProject layer).
func TestValidateRejectsUnknownEvent(t *testing.T) {
	cases := []struct {
		event string
		ok    bool
	}{
		{"", true},
		{"attention", true},
		{"stalled", true},
		{"idle", true},
		{"failing_checks", false}, // threshold event without a count
		{"run_started", true},
		{"run_finished", true},
		{"run_failed", true},
		{"verify_failed", true},
		{"run_killed", true},
		{"awaiting_approval", true},
		{"approval_pending", true},
		{"budget_capped", true},
		{"frobnicate", false},
		{"Run_Failed", true}, // case-insensitive
	}
	for _, c := range cases {
		rule := Rule{Name: "x", Event: c.event, Do: "notify"}
		if c.event == "failing_checks" {
			rule.Count = 0 // deliberately invalid: exercises the OTHER validate() guard
		}
		err := validate(rule)
		if (err == nil) != c.ok {
			t.Errorf("validate(event=%q) err=%v, want ok=%v", c.event, err, c.ok)
		}
	}
	// Load() itself refuses a config file with an unknown event.
	t.Setenv("HOME", t.TempDir())
	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	bad := []byte("[[rule]]\nname = \"x\"\nevent = \"frobnicate\"\ndo = \"notify\"\n")
	if err := os.WriteFile(p, bad, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Fatal("Load() should refuse an unknown event name")
	} else if !strings.Contains(err.Error(), "unknown event") {
		t.Errorf("Load() error = %v, want it to name the unknown event", err)
	}
}

// TestClosedActionSetHoldsForRunLifecycleEvents re-verifies the closed
// notify|slack|enqueue action set holds for every new event name -- adding a
// new EVENT must never open a new ACTION. No lifecycle event can be
// configured with an action outside the closed set.
func TestClosedActionSetHoldsForRunLifecycleEvents(t *testing.T) {
	for ev := range runEvents {
		for _, do := range []string{"execute", "kill", "approve", "shell", ""} {
			rule := Rule{Name: "x", Event: ev, Do: do}
			if err := validate(rule); err == nil {
				t.Errorf("event %q with do=%q should be refused (closed action set)", ev, do)
			}
		}
	}
}

func TestCatchAllNotifyWarnings(t *testing.T) {
	cfg := Config{Rules: []Rule{
		{Name: "notify-all", Project: "*", Do: "notify"},
		{Name: "blank-project", Project: "", Do: "notify"},
		{Name: "filtered-project", Project: "api", Do: "notify"},
		{Name: "filtered-contains", Project: "*", Contains: "failing", Do: "notify"},
		{Name: "slack-all", Project: "*", Do: "slack"},
		{Name: "off", Project: "*", Do: "notify", Disabled: true},
		{Name: "scheduled", Project: "*", Do: "notify", Schedule: "@daily"},
		{Name: "stalled-only", Project: "*", Do: "notify", Event: "stalled"},
	}}
	got := cfg.CatchAllNotifyWarnings()
	if len(got) != 2 || !strings.Contains(got[0], `"notify-all"`) || !strings.Contains(got[1], `"blank-project"`) {
		t.Fatalf("want warnings for notify-all and blank-project only, got %v", got)
	}
	if !strings.Contains(got[0], "only approvals interrupt") {
		t.Errorf("warning must name the override: %s", got[0])
	}
}
