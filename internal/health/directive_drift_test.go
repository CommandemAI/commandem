package health

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Fixture project with a stale managed block: flagged stale, fix names brief.
func TestDirectiveDriftFlagsStaleBlock(t *testing.T) {
	f := briefGuardNewFixture(t, false, true, true)
	if r := checkDirectiveDrift(briefGuardProject, f.project); r.Status != StatusPass || r.State != "current" {
		t.Fatalf("fresh fixture must be current: %+v", r)
	}
	briefGuardWrite(t, brief.DirectivesPath(), briefGuardNew)
	r := checkDirectiveDrift(briefGuardProject, f.project)
	if r.Name != "directive_drift" || r.Status != StatusSkip || r.StatusReason != ReasonStale || r.State != "stale" ||
		!strings.Contains(r.FixHint, "commandem brief --apply "+briefGuardProject) {
		t.Fatalf("stale block not flagged: %+v", r)
	}
	raw, _ := json.Marshal(r)
	if !strings.Contains(string(raw), `"state":"stale"`) {
		t.Errorf("state missing from the additive wire: %s", raw)
	}
}

// Dirty tracked guidance defers the sync; the cause is named.
func TestDirectiveDriftReportsDirtyGuidanceDeferred(t *testing.T) {
	f := briefGuardNewFixture(t, false, true, true)
	briefGuardWrite(t, brief.DirectivesPath(), briefGuardNew)
	briefGuardDirty(t, f, "CLAUDE.md", "unstaged")
	before := briefGuardSnapshot(t, f)
	r := checkDirectiveDrift(briefGuardProject, f.project)
	if r.Status != StatusSkip || r.StatusReason != ReasonStale || r.State != "deferred" || !strings.Contains(r.Message, "dirty_tracked_guidance") {
		t.Fatalf("dirty guidance must be deferred with its cause: %+v", r)
	}
	briefGuardAssertPreserved(t, f, before)
}

func TestDirectiveDriftMissingBlock(t *testing.T) {
	f := briefGuardNewFixture(t, false, false, false)
	for _, n := range briefGuardNames {
		briefGuardWrite(t, f.project+"/"+n, "# prose only\n")
	}
	if r := checkDirectiveDrift(briefGuardProject, f.project); r.State != "missing" || r.Status != StatusFail {
		t.Fatalf("a file with no managed block is missing: %+v", r)
	}
}

func TestWorkbenchHasNoDriftCheck(t *testing.T) {
	f := briefGuardNewFixture(t, false, false, false)
	hp := RunProjectChecks(registry.ProjectConfig{Name: "wb", WorkingDir: f.project, Tags: []string{"agent-worktree"}})
	for _, c := range hp.Checks {
		if c.Name == "directive_drift" {
			t.Fatalf("workbench inherits from trunk; it must not carry the check: %+v", c)
		}
	}
	hp = RunProjectChecks(registry.ProjectConfig{Name: briefGuardProject, WorkingDir: f.project})
	found := false
	for _, c := range hp.Checks {
		found = found || c.Name == "directive_drift"
	}
	if !found {
		t.Fatal("an ordinary project must carry the directive_drift check")
	}
}

func TestSummarizeDriftCountsAndListsOnlyDrifted(t *testing.T) {
	mk := func(name, state string) Project {
		return Project{ProjectName: name, Checks: []Result{{Name: "directive_drift", State: state, Message: state + " msg"}}}
	}
	rep := SummarizeDrift([]Project{mk("a", "current"), mk("b", "stale"), mk("c", "deferred"), mk("d", "deferred"), {ProjectName: "wb"}})
	if rep.Counts["current"] != 1 || rep.Counts["stale"] != 1 || rep.Counts["deferred"] != 2 || rep.Counts["missing"] != 0 {
		t.Fatalf("counts: %+v", rep.Counts)
	}
	if len(rep.Projects) != 3 || rep.Projects[0].Name != "b" {
		t.Fatalf("entries: %+v", rep.Projects)
	}
}

// A brief --apply deferral is a finding at once; a later identical record
// keeps it as one entry and other checks' findings survive the single-check
// write.
func TestRecordFindingSurfacesDeferralWithoutDroppingOthers(t *testing.T) {
	briefGuardNewFixture(t, false, false, false)
	now := time.Now()
	other := Result{Name: "git_clean", Status: StatusFail, Message: "2 uncommitted change(s)"}
	if err := SaveState(State{SchemaVersion: CurrentSchemaVersion, Projects: map[string]ProjectState{"p": UpdateFindings(ProjectState{}, []Result{other}, now)}}); err != nil {
		t.Fatal(err)
	}
	d := DeferredDriftResult("p", "dirty_tracked_guidance")
	for i := 0; i < 2; i++ {
		if err := RecordFinding("p", d, now); err != nil {
			t.Fatal(err)
		}
	}
	open := map[string]int{}
	for _, f := range LoadState().Projects["p"].Findings {
		if f.ResolvedAt == nil {
			open[f.Check]++
		}
	}
	if open["directive_drift"] != 1 || open["git_clean"] != 1 {
		t.Fatalf("open findings: %v", open)
	}
	if err := RecordFinding("p", Result{Name: "directive_drift", Status: StatusPass}, now); err != nil {
		t.Fatal(err)
	}
	for _, f := range LoadState().Projects["p"].Findings {
		if f.Check == "directive_drift" && f.ResolvedAt == nil {
			t.Fatal("a passing record must resolve the finding")
		}
	}
}

// Fleet account parity is silent without named accounts and flags a named
// Claude home that lacks settings.json and memory the default has.
func TestFleetChecksFlagAccountHomeMissingSettingsAndMemory(t *testing.T) {
	briefGuardNewFixture(t, false, false, false)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	for _, c := range FleetChecks() {
		if c.Name == "account_parity" {
			t.Fatalf("no named account, no parity item: %+v", c)
		}
	}
	briefGuardWrite(t, home+"/.claude/settings.json", "{}")
	briefGuardWrite(t, home+"/.claude/projects/-p1/memory/m.md", "m")
	if _, err := agentaccount.Add("claude", "work"); err != nil {
		t.Fatal(err)
	}
	var got *Result
	for _, c := range FleetChecks() {
		if c.Name == "account_parity" {
			c := c
			got = &c
		}
	}
	if got == nil || got.Status != StatusSkip || got.StatusReason != ReasonStale || !strings.Contains(got.Message, "work lacks settings.json") ||
		!strings.Contains(got.Message, "memory for 1 of 1") {
		t.Fatalf("parity gap not flagged: %+v", got)
	}
}
