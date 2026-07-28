package triggers

import (
	"github.com/CommandemAI/commandem/internal/project"
	"os"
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
