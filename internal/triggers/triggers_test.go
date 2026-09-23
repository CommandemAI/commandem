package triggers

import (
	"github.com/CommandemAI/commandem/internal/project"
	"os"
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
