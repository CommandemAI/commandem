package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/roadmapsyncstate"
)

func seedConflict(t *testing.T, project, mission, key, task string) {
	t.Helper()
	rec := roadmapsyncstate.PendingConflict{
		Project: project, Field: roadmap.ConflictTaskState, Key: key,
		MissionID: mission, MissionTitle: "T", Issue: 7, TaskTitle: task,
		Local: "ask", GitHub: "skip", DetectedAt: time.Now().UTC(),
	}
	if err := roadmapsyncstate.ReplaceMissionConflicts(project, mission, []roadmapsyncstate.PendingConflict{rec}); err != nil {
		t.Fatal(err)
	}
}

// Every pending conflict folds into EXACTLY ONE inbox card, never one per
// conflict -- the owner decision's "one batched card".
func TestInboxRoadmapConflictsFoldsIntoOneCard(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	if got := inboxRoadmapConflicts(); len(got) != 0 {
		t.Fatalf("no conflicts should yield no card, got %+v", got)
	}

	seedConflict(t, "Alpha", "m-1", "Alpha:m-1:task_state:x", "x")
	items := inboxRoadmapConflicts()
	if len(items) != 1 {
		t.Fatalf("one conflict -> one card, got %d: %+v", len(items), items)
	}
	if items[0].Kind != "conflict" || items[0].Urgency != urgencyConflict {
		t.Errorf("card kind/urgency = %q/%d, want conflict/%d", items[0].Kind, items[0].Urgency, urgencyConflict)
	}

	// A SECOND conflict (even in another project) must NOT add a second card.
	seedConflict(t, "Beta", "m-9", "Beta:m-9:task_state:y", "y")
	items = inboxRoadmapConflicts()
	if len(items) != 1 {
		t.Fatalf("two conflicts must still be ONE card, got %d: %+v", len(items), items)
	}
	if !strings.Contains(items[0].Title, "2 roadmap sync conflict") {
		t.Errorf("card title should count 2 conflicts: %q", items[0].Title)
	}
	if !strings.Contains(items[0].Title, "2 project") {
		t.Errorf("card title should count 2 projects: %q", items[0].Title)
	}
	if items[0].Project != "" {
		t.Errorf("multi-project card should have no single project, got %q", items[0].Project)
	}
}

func TestClassifyPollHealth(t *testing.T) {
	cases := []struct {
		name string
		code int
		s    roadmapSyncSummary
		want string
	}{
		{"gh missing", 1, roadmapSyncSummary{GHMissing: true}, roadmapsyncstate.PollResultError},
		// Fix 4: a non-zero exit with an otherwise-ok-looking summary must be error,
		// not ok (runRoadmapPoll used to discard the code).
		{"nonzero exit", 1, roadmapSyncSummary{Linked: 2}, roadmapsyncstate.PollResultError},
		// Fix 4: a failed issue edit/close mid-pass is error.
		{"edit/close failed", 0, roadmapSyncSummary{Linked: 2, Synced: 1, Failed: 1}, roadmapsyncstate.PollResultError},
		{"all unreachable", 0, roadmapSyncSummary{Linked: 3, Skipped: 3}, roadmapsyncstate.PollResultUnreachable},
		{"some synced", 0, roadmapSyncSummary{Linked: 3, Skipped: 1, Synced: 2}, roadmapsyncstate.PollResultOK},
		{"all agree", 0, roadmapSyncSummary{Linked: 2}, roadmapsyncstate.PollResultOK},
	}
	for _, c := range cases {
		if got := classifyPollHealth(c.code, c.s); got != c.want {
			t.Errorf("%s: classifyPollHealth = %q, want %q", c.name, got, c.want)
		}
	}
}

// countLinkedBindings sums the Issue-linked Missions across the whole registry
// (the N the rate-limit guard reasons against), ignoring unlinked ones.
func TestCountLinkedBindings(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	mk := func(name string, linked, unlinked int) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, registry.ManifestName),
			[]byte("name = \""+name+"\"\nworking_dir = \""+dir+"\"\nforge = \"none\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		var missions []registry.Mission
		for i := 0; i < linked; i++ {
			missions = append(missions, registry.Mission{Title: "L", Status: "now", Issue: i + 1})
		}
		for i := 0; i < unlinked; i++ {
			missions = append(missions, registry.Mission{Title: "U", Status: "next"})
		}
		if err := registry.WriteRoadmap(dir, registry.Roadmap{Missions: missions}); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir, Forge: registry.ForgeNone}); err != nil {
			t.Fatal(err)
		}
	}
	mk("Alpha", 2, 1)
	mk("Beta", 3, 0)
	if got := countLinkedBindings(); got != 5 {
		t.Fatalf("countLinkedBindings = %d, want 5", got)
	}
}

// The install-time rate-limit guard refuses a cadence that would overrun the
// shared gh budget, WITHOUT installing anything (hermetic -- no launchd side
// effect on the refuse path).
func TestRoadmapPollInstallRefusesOverBudget(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName),
		[]byte("name = \"Big\"\nworking_dir = \""+dir+"\"\nforge = \"none\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var missions []registry.Mission
	for i := 0; i < 20; i++ { // 20 bindings @ 1m = 3600 GETs/hr > the 2500 safe cap
		missions = append(missions, registry.Mission{Title: "L", Status: "now", Issue: i + 1})
	}
	if err := registry.WriteRoadmap(dir, registry.Roadmap{Missions: missions}); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Big", WorkingDir: dir, Forge: registry.ForgeNone}); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "roadmap", "--poll-install", "--poll-interval", "1m")
	if code == 0 {
		t.Fatalf("over-budget install should be refused, got exit 0:\n%s", out)
	}
	if !strings.Contains(out, "safe cap") {
		t.Errorf("refusal should name the safe cap: %s", out)
	}
}

// Resolving a conflict with --remember persists a per-kind rule AND clears the
// pending entry; verified by then loading the rules back + re-checking detection
// twice (the pure merge no longer cards once the kind is remembered).
func TestRoadmapResolveConflictRemembersAndClears(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	key := "Demo:m-1:task_state:x"
	seedConflict(t, "Demo", "m-1", key, "x")

	code, out := execVerb(t, "roadmap", "--resolve-conflict", key, "--side", "github", "--remember")
	if code != 0 {
		t.Fatalf("resolve failed (exit %d):\n%s", code, out)
	}
	// Pending entry cleared.
	if _, ok := roadmapsyncstate.FindConflict(key); ok {
		t.Error("pending conflict should be cleared after resolution")
	}
	// Persistent by-kind rule recorded.
	rules := roadmapsyncstate.LoadRules("Demo")
	if rules.ByKind[roadmap.ConflictTaskState] != roadmap.ConflictSideGitHub {
		t.Errorf("remembered rule not persisted: %+v", rules.ByKind)
	}

	// The remembered rule is honored by the pure merge: the same two-non-done
	// conflict no longer cards, resolving to the github side (skip).
	b := &registry.MissionSyncBaseline{Title: "T", Status: "now",
		Tasks: []registry.MissionTaskBaseline{{Title: "x", State: registry.TaskStatePending}}}
	m := registry.Mission{Id: "m-1", Issue: 7, Title: "T", Status: "now",
		Tasks: []registry.MissionTask{taskState("x", registry.TaskStateAsk)}, SyncBaseline: b}
	m.SyncHash = roadmap.MissionFingerprint(m)
	gh := roadmap.IssueSide{Body: roadmap.UpsertTaskBlock("note", []registry.MissionTask{taskState("x", registry.TaskStateSkip)})}
	act := roadmap.Reconcile(m, gh, rules)
	if len(act.Conflicts) != 0 {
		t.Fatalf("remembered kind must stop carding, got %+v", act.Conflicts)
	}
	if act.Merged.Tasks[0].TaskState() != registry.TaskStateSkip {
		t.Errorf("remembered github side should resolve to skip, got %q", act.Merged.Tasks[0].TaskState())
	}
}

func TestRoadmapConflictsListJSON(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	seedConflict(t, "Demo", "m-1", "Demo:m-1:task_state:x", "x")
	code, out := execVerb(t, "roadmap", "--conflicts", "--json")
	if code != 0 {
		t.Fatalf("conflicts --json exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "Demo:m-1:task_state:x") || !strings.Contains(out, "\"total\": 1") {
		t.Errorf("conflicts JSON missing expected content:\n%s", out)
	}
}

func taskState(title, state string) registry.MissionTask {
	var t registry.MissionTask
	t.Title = title
	registry.SetTaskState(&t, state)
	return t
}

// Fix 3: applyMergedMission must NOT clobber the fresh comment thread. A comment
// added via `roadmap --add-comment` during the in-flight gh round-trip lands on
// the FRESH manifest; because MissionFingerprint excludes comments the mid-sync
// guard can't see it, so overwriting with the pre-sync snapshot would drop it.
func TestApplyMergedMissionPreservesFreshComments(t *testing.T) {
	now := "2026-10-13T00:00:00Z"
	// dst = the FRESH mission at write-back time, holding a comment added mid-sync.
	dst := registry.Mission{
		Title: "T", Status: "now",
		Comments: []registry.MissionComment{
			{Text: "pre-existing", At: "2026-10-12T00:00:00Z"},
			{Text: "added mid-sync", At: "2026-10-13T00:00:30Z"},
		},
	}
	// merged = the pre-sync snapshot the sync computed (stale comment view).
	merged := registry.Mission{
		Title: "T2", Status: "done", Due: "2026-11-01",
		Tasks:        []registry.MissionTask{taskState("x", registry.TaskStateDone)},
		Comments:     []registry.MissionComment{{Text: "pre-existing", At: "2026-10-12T00:00:00Z"}},
		SyncHash:     "h2",
		SyncBaseline: &registry.MissionSyncBaseline{Title: "T2", Status: "done"},
	}

	// No preserved title: the mid-sync comment must survive, nothing appended.
	d := dst
	applyMergedMission(&d, merged, now, "")
	if len(d.Comments) != 2 || d.Comments[1].Text != "added mid-sync" {
		t.Fatalf("mid-sync comment lost: %+v", d.Comments)
	}
	// Syncable fields still applied from merged.
	if d.Title != "T2" || d.Status != "done" || d.Due != "2026-11-01" || d.SyncHash != "h2" || d.SyncBaseline == nil {
		t.Errorf("syncable fields not applied: %+v", d)
	}

	// With a preserved title, exactly ONE comment is appended onto the FRESH thread.
	d2 := dst
	applyMergedMission(&d2, merged, now, "GitHubNew")
	if len(d2.Comments) != 3 {
		t.Fatalf("want 3 comments (2 fresh + 1 preserved), got %d: %+v", len(d2.Comments), d2.Comments)
	}
	if d2.Comments[2].Text != "GitHub edit preserved: GitHubNew" || d2.Comments[2].At != now {
		t.Errorf("preserved-title comment wrong: %+v", d2.Comments[2])
	}
}
