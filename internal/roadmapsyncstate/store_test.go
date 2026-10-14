package roadmapsyncstate

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/roadmap"
)

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
}

func pcm(project, mission, key, task, local, github string) PendingConflict {
	return PendingConflict{
		Project: project, Field: roadmap.ConflictTaskState, Key: key,
		MissionID: mission, MissionTitle: "T", Issue: 7, TaskTitle: task,
		Local: local, GitHub: github, DetectedAt: time.Now().UTC(),
	}
}

func pc(project, key, task, local, github string) PendingConflict {
	return pcm(project, "m-1", key, task, local, github)
}

func TestReplaceMissionConflictsScopesPerMissionAndClears(t *testing.T) {
	isolate(t)
	// Two missions in project A each hold a conflict; a mission in B too.
	if err := ReplaceMissionConflicts("A", "m-1", []PendingConflict{pcm("A", "m-1", "A:m-1:task_state:x", "x", "ask", "skip")}); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceMissionConflicts("A", "m-2", []PendingConflict{pcm("A", "m-2", "A:m-2:task_state:y", "y", "ask", "skip")}); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceMissionConflicts("B", "m-9", []PendingConflict{pcm("B", "m-9", "B:m-9:task_state:z", "z", "ask", "skip")}); err != nil {
		t.Fatal(err)
	}
	if got := ListConflicts(); len(got) != 3 {
		t.Fatalf("want 3 conflicts, got %d", len(got))
	}
	// Mission m-1 reconciles with no conflict this pass (resolved): it clears,
	// but m-2 (a DIFFERENT mission, think "skipped / unreachable this pass") and
	// B's mission are untouched -- the whole-project-clear hazard avoided.
	if err := ReplaceMissionConflicts("A", "m-1", nil); err != nil {
		t.Fatal(err)
	}
	got := ListConflicts()
	if len(got) != 2 {
		t.Fatalf("clearing only m-1 should leave 2, got %d: %+v", len(got), got)
	}
	for _, c := range got {
		if c.MissionID == "m-1" {
			t.Fatalf("m-1 should have cleared: %+v", got)
		}
	}
}

func TestFindAndRemoveConflict(t *testing.T) {
	isolate(t)
	key := "A:task_state:x"
	if err := ReplaceMissionConflicts("A", "m-1", []PendingConflict{pc("A", key, "x", "ask", "skip")}); err != nil {
		t.Fatal(err)
	}
	c, ok := FindConflict(key)
	if !ok || c.TaskTitle != "x" || c.Local != "ask" || c.GitHub != "skip" {
		t.Fatalf("find failed: %+v %v", c, ok)
	}
	if _, ok := FindConflict("nope"); ok {
		t.Fatal("found a nonexistent conflict")
	}
	if err := RemoveConflict(key); err != nil {
		t.Fatal(err)
	}
	if _, ok := FindConflict(key); ok {
		t.Fatal("conflict survived removal")
	}
	if err := RemoveConflict("nope"); err != nil {
		t.Fatalf("removing a missing key must be a benign no-op, got %v", err)
	}
}

func TestRememberedRulesRoundTripAndScope(t *testing.T) {
	isolate(t)
	if err := RememberKind("A", roadmap.ConflictTaskState, roadmap.ConflictSideApp); err != nil {
		t.Fatal(err)
	}
	if err := RememberConflict("A", "A:task_state:x", roadmap.ConflictSideGitHub); err != nil {
		t.Fatal(err)
	}
	ra := LoadRules("A")
	if ra.ByKind[roadmap.ConflictTaskState] != roadmap.ConflictSideApp {
		t.Errorf("by-kind not persisted: %+v", ra.ByKind)
	}
	if ra.ByConflict["A:task_state:x"] != roadmap.ConflictSideGitHub {
		t.Errorf("by-conflict not persisted: %+v", ra.ByConflict)
	}
	// Per-project isolation: project B sees nothing.
	if rb := LoadRules("B"); len(rb.ByKind) != 0 || len(rb.ByConflict) != 0 {
		t.Errorf("rules leaked across projects: %+v", rb)
	}
	// One-shot clears; the persistent by-kind rule survives.
	if err := ClearOneShotRules("A", []string{"A:task_state:x"}); err != nil {
		t.Fatal(err)
	}
	ra = LoadRules("A")
	if len(ra.ByConflict) != 0 {
		t.Errorf("one-shot not cleared: %+v", ra.ByConflict)
	}
	if ra.ByKind[roadmap.ConflictTaskState] != roadmap.ConflictSideApp {
		t.Errorf("clearing a one-shot must not touch by-kind: %+v", ra.ByKind)
	}
}

func TestRememberRejectsBadSide(t *testing.T) {
	isolate(t)
	if err := RememberKind("A", roadmap.ConflictTaskState, "sideways"); err == nil {
		t.Fatal("expected an error for a non-app/github side")
	}
}

func TestPollHealthLatestPerProjectAndRejectsUnknown(t *testing.T) {
	isolate(t)
	if err := RecordPollHealth("A", PollResultUnreachable); err != nil {
		t.Fatal(err)
	}
	if err := RecordPollHealth("A", PollResultOK); err != nil { // overwrites the earlier failure
		t.Fatal(err)
	}
	if err := RecordPollHealth("B", PollResultError); err != nil {
		t.Fatal(err)
	}
	obs := LoadPollHealth()
	byProject := map[string]string{}
	for _, o := range obs {
		byProject[o.Project] = o.Result
	}
	if byProject["A"] != PollResultOK {
		t.Errorf("A should have cleared to ok, got %q", byProject["A"])
	}
	if byProject["B"] != PollResultError {
		t.Errorf("B should be error, got %q", byProject["B"])
	}
	if err := RecordPollHealth("A", "frobnicated"); err == nil {
		t.Fatal("expected an unknown-result error")
	}
}

func TestSchemaCeilingRefusesRewrite(t *testing.T) {
	isolate(t)
	// Stamp a conflicts file one version ahead; a record call must refuse.
	ahead := `{"schema_version": 999, "conflicts": []}`
	if err := os.WriteFile(conflictsPath(), []byte(ahead), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceMissionConflicts("A", "m-1", []PendingConflict{pc("A", "k", "x", "ask", "skip")}); err == nil {
		t.Fatal("expected a schema-ceiling refusal")
	}
}

func TestCorruptFileQuarantined(t *testing.T) {
	isolate(t)
	if err := os.WriteFile(conflictsPath(), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A read self-heals to empty rather than erroring, and quarantines the bytes.
	if got := ListConflicts(); len(got) != 0 {
		t.Fatalf("corrupt file should read empty, got %+v", got)
	}
	// A subsequent write succeeds (the corrupt file was quarantined, not blocking).
	if err := ReplaceMissionConflicts("A", "m-1", []PendingConflict{pc("A", "k", "x", "ask", "skip")}); err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob(conflictsPath() + ".corrupt*")
	if len(matches) == 0 {
		t.Error("expected a .corrupt quarantine file")
	}
}

func TestRateLimitEstimateAndVerdict(t *testing.T) {
	// Memo's worked examples at a 15-minute cadence (4 polls/hour, 3 GETs each).
	cases := []struct {
		bindings int
		interval time.Duration
		hourly   int
		ok       bool
	}{
		{20, 15 * time.Minute, 240, true},    // comfortable
		{100, 15 * time.Minute, 1200, true},  // still under the 2500 safe cap
		{500, 15 * time.Minute, 6000, false}, // over the whole 5000 budget
		{250, 15 * time.Minute, 3000, false}, // over the 2500 safe cap (headroom guard)
		{20, time.Minute, 3600, false},       // a 1-minute cadence multiplies by 15x
		{0, 15 * time.Minute, 0, true},       // no bindings -> free
	}
	for _, c := range cases {
		if got := EstimateHourlyGETs(c.bindings, c.interval); got != c.hourly {
			t.Errorf("EstimateHourlyGETs(%d, %s) = %d, want %d", c.bindings, c.interval, got, c.hourly)
		}
		v := Verdict(c.bindings, c.interval)
		if v.OK != c.ok {
			t.Errorf("Verdict(%d, %s).OK = %v (hourly=%d, cap=%d), want %v",
				c.bindings, c.interval, v.OK, v.HourlyGETs, v.SafeCap, c.ok)
		}
	}
	if v := Verdict(100, 15*time.Minute); v.SafeCap != 2500 || v.Budget != 5000 {
		t.Errorf("verdict budget/cap = %d/%d, want 2500/5000", v.SafeCap, v.Budget)
	}
}

// Fix 5: a stale one-shot (never consumed because the two sides converged) is
// pruned on a clean pass via the mission-scoped prefix, while OTHER missions'
// one-shots and the persistent by-kind rule survive -- so a later unrelated
// conflict on the same mission is not silently auto-resolved by the stale entry.
func TestClearMissionOneShotRulesByPrefix(t *testing.T) {
	isolate(t)
	// Mission m-1 has a one-shot and a by-kind rule; mission m-2 has its own
	// one-shot.
	if err := RememberConflict("P", "m-1:task_state:x", roadmap.ConflictSideApp); err != nil {
		t.Fatal(err)
	}
	if err := RememberKind("P", roadmap.ConflictTaskState, roadmap.ConflictSideGitHub); err != nil {
		t.Fatal(err)
	}
	if err := RememberConflict("P", "m-2:task_state:y", roadmap.ConflictSideApp); err != nil {
		t.Fatal(err)
	}
	if err := ClearMissionOneShotRules("P", "m-1:", LoadRules("P").ByConflict); err != nil {
		t.Fatal(err)
	}
	r := LoadRules("P")
	if _, ok := r.ByConflict["m-1:task_state:x"]; ok {
		t.Error("m-1 one-shot should have been pruned")
	}
	if r.ByConflict["m-2:task_state:y"] != roadmap.ConflictSideApp {
		t.Errorf("m-2 one-shot must survive, got %+v", r.ByConflict)
	}
	if r.ByKind[roadmap.ConflictTaskState] != roadmap.ConflictSideGitHub {
		t.Errorf("by-kind rule must survive a one-shot prune, got %+v", r.ByKind)
	}
	// An empty prefix is a benign no-op.
	if err := ClearMissionOneShotRules("P", "", nil); err != nil {
		t.Fatalf("empty prefix must be a no-op, got %v", err)
	}
}
