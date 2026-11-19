package roadmap

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func task(title, state string) registry.MissionTask {
	var t registry.MissionTask
	t.Title = title
	registry.SetTaskState(&t, state)
	return t
}

func fourStateTasks() []registry.MissionTask {
	return []registry.MissionTask{
		task("write the parser", registry.TaskStatePending),
		task("ship the writer", registry.TaskStateDone),
		task("decide the flag name", registry.TaskStateAsk),
		task("port to Windows", registry.TaskStateSkip),
	}
}

// The load-bearing round-trip: issue-body task list <-> [[mission.task]] states,
// for ALL FOUR states (GitHub's checkbox only has two; ask/skip ride a hidden
// marker comment that must survive the trip).
func TestTaskListRoundTrip(t *testing.T) {
	tasks := fourStateTasks()
	body := UpsertTaskBlock("Some issue prose.", tasks)
	got := ParseTaskList(body)
	if len(got) != len(tasks) {
		t.Fatalf("round-trip length = %d, want %d\nbody:\n%s", len(got), len(tasks), body)
	}
	for i := range tasks {
		if got[i].Title != tasks[i].Title {
			t.Errorf("task %d title = %q, want %q", i, got[i].Title, tasks[i].Title)
		}
		if got[i].TaskState() != tasks[i].TaskState() {
			t.Errorf("task %d state = %q, want %q", i, got[i].TaskState(), tasks[i].TaskState())
		}
	}
}

func TestRenderTaskListShape(t *testing.T) {
	got := RenderTaskList(fourStateTasks())
	want := "- [ ] write the parser\n" +
		"- [x] ship the writer\n" +
		"- [ ] decide the flag name <!-- commandem:ask -->\n" +
		"- [ ] port to Windows <!-- commandem:skip -->"
	if got != want {
		t.Errorf("RenderTaskList =\n%q\nwant\n%q", got, want)
	}
}

// A GitHub-side CHECK of an ask/skip task means done -- the box wins over the
// marker. Also: CRLF bodies and "*" bullets parse.
func TestParseTaskListGitHubEdits(t *testing.T) {
	body := taskBlockStart + "\r\n" +
		"- [x] decide the flag name <!-- commandem:ask -->\r\n" +
		"* [X] star bullet\r\n" +
		taskBlockEnd
	got := ParseTaskList(body)
	if len(got) != 2 {
		t.Fatalf("parsed %d tasks, want 2", len(got))
	}
	if got[0].Title != "decide the flag name" || got[0].TaskState() != registry.TaskStateDone {
		t.Errorf("checked ask task = %q/%q, want done", got[0].Title, got[0].TaskState())
	}
	if got[1].Title != "star bullet" || !got[1].Done {
		t.Errorf("star bullet = %+v, want checked", got[1])
	}
}

// Parsing is strict to the managed block: prose task lists elsewhere in an
// issue body are never mistaken for roadmap state.
func TestParseTaskListNoBlock(t *testing.T) {
	if got := ParseTaskList("- [ ] a prose checklist\n- [x] not ours"); got != nil {
		t.Errorf("parsed %d tasks from an unmanaged body, want none", len(got))
	}
}

func TestUpsertTaskBlockPreservesProse(t *testing.T) {
	orig := UpsertTaskBlock("The note.", []registry.MissionTask{task("one", registry.TaskStatePending)})
	// A human adds prose on GitHub around the managed block.
	withProse := "Hand-written intro.\n\n" + orig + "\n\nHand-written outro."
	updated := UpsertTaskBlock(withProse, []registry.MissionTask{task("one", registry.TaskStateDone)})
	for _, want := range []string{"Hand-written intro.", "Hand-written outro.", "The note.", "- [x] one"} {
		if !strings.Contains(updated, want) {
			t.Errorf("updated body lost %q:\n%s", want, updated)
		}
	}
	if strings.Contains(updated, "- [ ] one") {
		t.Errorf("stale checklist line survived the rewrite:\n%s", updated)
	}
	// Empty tasks removes the block, keeping the prose.
	removed := UpsertTaskBlock(updated, nil)
	if strings.Contains(removed, taskBlockStartPrefix) {
		t.Errorf("empty task list should remove the block:\n%s", removed)
	}
	if !strings.Contains(removed, "Hand-written outro.") {
		t.Errorf("block removal lost prose:\n%s", removed)
	}
}

// A block inserted into a promote-shaped body lands between the note and the
// "---" footer, keeping the note -> tasks -> footer reading order.
func TestUpsertTaskBlockBeforeFooter(t *testing.T) {
	body := "The note.\n\n---\n" + RenderStatusFooter("now", "")
	got := UpsertTaskBlock(body, []registry.MissionTask{task("one", registry.TaskStatePending)})
	iBlock := strings.Index(got, taskBlockStartPrefix)
	iFooter := strings.Index(got, footerPrefix)
	if iBlock < 0 || iFooter < 0 || iBlock > iFooter {
		t.Errorf("block not inserted before the footer:\n%s", got)
	}
	if !strings.HasPrefix(got, "The note.") {
		t.Errorf("note no longer leads the body:\n%s", got)
	}
}

func TestUpsertStatusFooter(t *testing.T) {
	// Replaces in place, current spelling.
	body := "Note.\n\n---\n" + RenderStatusFooter("now", "")
	got := UpsertStatusFooter(body, "done", "2026-09-01")
	if !strings.Contains(got, "Commandem roadmap Mission (status: done, due 2026-09-01).") {
		t.Errorf("footer not rewritten:\n%s", got)
	}
	if strings.Count(got, "roadmap Mission (status: ") != 1 {
		t.Errorf("footer duplicated:\n%s", got)
	}
	// Recognizes + rebrands the legacy spelling.
	legacy := "Note.\n\n---\nPolaris roadmap phase (status: next)."
	got = UpsertStatusFooter(legacy, "now", "")
	if !strings.Contains(got, "Commandem roadmap Mission (status: now).") || strings.Contains(got, "Polaris roadmap") {
		t.Errorf("legacy footer not rebranded:\n%s", got)
	}
	// Appends when absent.
	got = UpsertStatusFooter("Just a note.", "next", "")
	if !strings.Contains(got, "---\nCommandem roadmap Mission (status: next).") {
		t.Errorf("footer not appended:\n%s", got)
	}
}

func TestFingerprint(t *testing.T) {
	tasks := fourStateTasks()
	a := Fingerprint("T", "now", "", tasks)
	if a != Fingerprint("T", "now", "", fourStateTasks()) {
		t.Error("fingerprint not stable")
	}
	if a == Fingerprint("T", "done", "", tasks) {
		t.Error("status change did not alter the fingerprint")
	}
	flipped := fourStateTasks()
	registry.SetTaskState(&flipped[0], registry.TaskStateDone)
	if a == Fingerprint("T", "now", "", flipped) {
		t.Error("task-state change did not alter the fingerprint")
	}
	if a == Fingerprint("T", "now", "2026-01-01", tasks) {
		t.Error("due change did not alter the fingerprint")
	}
}

func TestMergeGitHubTasks(t *testing.T) {
	local := []registry.MissionTask{
		task("a", registry.TaskStatePending),
		task("b", registry.TaskStateAsk),
		task("dup", registry.TaskStatePending),
		task("dup", registry.TaskStatePending),
	}
	github := []registry.MissionTask{
		task("a", registry.TaskStateDone),                // checked on GitHub
		task("b (edited title)", registry.TaskStateDone), // title drifted -> ignored
		task("dup", registry.TaskStateDone),              // first dup only
	}
	merged, changed := MergeGitHubTasks(local, github)
	if !changed {
		t.Fatal("merge reported no change")
	}
	if merged[0].TaskState() != registry.TaskStateDone {
		t.Errorf("task a = %q, want done", merged[0].TaskState())
	}
	if merged[1].TaskState() != registry.TaskStateAsk {
		t.Errorf("title-drifted task b = %q, want untouched ask", merged[1].TaskState())
	}
	if merged[2].TaskState() != registry.TaskStateDone || merged[3].TaskState() != registry.TaskStatePending {
		t.Errorf("dup matching wrong: %q/%q, want done/pending", merged[2].TaskState(), merged[3].TaskState())
	}
	if _, changed := MergeGitHubTasks(local, nil); changed {
		t.Error("empty GitHub side reported a change")
	}
}

func TestGitHubChecklistRoundTripKeepsTaskIdentityLocal(t *testing.T) {
	local := []registry.MissionTask{
		{Id: "t-11111111", Title: "first"},
		{Id: "t-22222222", Title: "second", State: registry.TaskStateAsk},
	}
	body := UpsertTaskBlock("Issue prose", local)
	if strings.Contains(body, "t-11111111") || strings.Contains(body, "t-22222222") {
		t.Fatalf("local task identity leaked into GitHub body:\n%s", body)
	}
	remote := ParseTaskList(strings.Replace(body, "- [ ] first", "- [x] first", 1))
	if len(remote) != 2 || remote[0].Id != "" || remote[1].Id != "" {
		t.Fatalf("remote parser invented task identity: %+v", remote)
	}
	merged, changed := MergeGitHubTasks(local, remote)
	if !changed || !merged[0].Done || merged[0].Id != "t-11111111" || merged[1].Id != "t-22222222" {
		t.Fatalf("GitHub state merge retargeted local task ids: %+v", merged)
	}
}

// TestReconcileConflictPolicy pins the MIGRATION + firstSync + closed-invariant
// behavior of the field-level merge for missions carrying only the OLD one-hash
// stamp (SyncBaseline == nil). Rewritten 2026-10-13 for the field-level merge
// (owner decision "auto-merge with rules + one batched card for true
// conflicts"); the field-level rules themselves are TestReconcileFieldLevelMerge.
//
// Deliberate assertion change from the pre-merge policy: the old "diverged
// closed issue must be a no-op" case (which silently DROPPED every other
// field's reconciliation) is replaced below by "closed + reactivated preserves
// status but STILL merges tasks" -- the reopen/never-push-to-a-closed-issue
// invariant is unchanged, but a closed pass no longer blocks task/due/title
// reconciliation (the bug the memo's decision addendum names).
func TestReconcileConflictPolicy(t *testing.T) {
	mk := func(status, stamp string, tasks ...registry.MissionTask) registry.Mission {
		return registry.Mission{Id: "m-00000001", Title: "T", Status: status, Issue: 7, SyncHash: stamp, Tasks: tasks}
	}
	openBody := func(tasks ...registry.MissionTask) string { return UpsertTaskBlock("note", tasks) }

	t.Run("never-synced seeds the baseline by pushing", func(t *testing.T) {
		act := Reconcile(mk("now", "", task("one", registry.TaskStatePending)), IssueSide{Body: "old body"}, RememberedRules{})
		if !act.Push || act.Close {
			t.Fatalf("want seed push without close, got %+v", act)
		}
		if act.Merged.SyncBaseline == nil {
			t.Errorf("first sync must seed a baseline, got nil: %+v", act.Merged)
		}
	})

	t.Run("locally done closes the open issue (migration touched)", func(t *testing.T) {
		act := Reconcile(mk("done", "stale-stamp"), IssueSide{Body: "b"}, RememberedRules{})
		if !act.Push || !act.Close {
			t.Errorf("want push+close, got %+v", act)
		}
	})

	t.Run("migration touched: done wins (cannot attribute), pushes + seeds", func(t *testing.T) {
		// Old-scheme stamp (no SyncBaseline): we cannot attribute the change to a
		// side, so the owner's "done wins from either side, full stop" applies --
		// the app's local ask yields to GitHub's done. The mission pushes (it is
		// locally touched) and the baseline seeds so the next pass attributes.
		stamp := Fingerprint("T", "now", "", []registry.MissionTask{task("one", registry.TaskStatePending)})
		mission := mk("now", stamp, task("one", registry.TaskStateAsk))
		act := Reconcile(mission, IssueSide{Body: openBody(task("one", registry.TaskStateDone))}, RememberedRules{})
		if !act.Push {
			t.Fatalf("migration-touched mission must push: %+v", act)
		}
		if len(act.Conflicts) != 0 {
			t.Errorf("nil baseline must not conflict (cannot attribute): %+v", act.Conflicts)
		}
		if act.Merged.Tasks[0].TaskState() != registry.TaskStateDone {
			t.Errorf("done must win on migration, task = %q want done", act.Merged.Tasks[0].TaskState())
		}
		if act.Merged.SyncBaseline == nil {
			t.Errorf("migration pass must seed the baseline: %+v", act.Merged)
		}
	})

	t.Run("untouched migration: GitHub checkbox pulls back (the e2e regression)", func(t *testing.T) {
		// A freshly `--promote`d mission is here on its next sync (SyncHash stamped
		// by promote, no baseline). An UNTOUCHED local side must still take a
		// GitHub-side checkbox tick -- the old --pull half. Fix-1-too-broad
		// ("no baseline => app wins") wrongly dropped this and broke
		// TestRoadmapGitHubSync; the pull is restored.
		mission := mk("now", "", task("one", registry.TaskStatePending))
		mission.SyncHash = MissionFingerprint(mission) // untouched since the old stamp
		act := Reconcile(mission, IssueSide{Body: openBody(task("one", registry.TaskStateDone))}, RememberedRules{})
		if act.Push {
			t.Fatalf("untouched migration must not push: %+v", act)
		}
		if act.Merged.Tasks[0].TaskState() != registry.TaskStateDone {
			t.Errorf("untouched migration must PULL the GitHub check, got %q", act.Merged.Tasks[0].TaskState())
		}
		// Fix 2: the pass also seeds the baseline + writes.
		if !act.Changed || act.Merged.SyncBaseline == nil {
			t.Errorf("migration pass must seed the baseline and write: %+v", act)
		}
	})

	t.Run("untouched migration: a non-done GitHub edit pulls too (--pull half)", func(t *testing.T) {
		// Not just done: an untouched migration mission pulls a GitHub-side move
		// to any state (here ask), mirroring the old MergeGitHubTasks pull.
		mission := mk("now", "", task("one", registry.TaskStatePending))
		mission.SyncHash = MissionFingerprint(mission)
		act := Reconcile(mission, IssueSide{Body: openBody(task("one", registry.TaskStateAsk))}, RememberedRules{})
		if act.Push || act.Merged.Tasks[0].TaskState() != registry.TaskStateAsk {
			t.Errorf("untouched migration must pull the non-done edit (ask): %+v", act)
		}
	})

	t.Run("migration quiet pass seeds the baseline (Fix 2)", func(t *testing.T) {
		// A mission on the OLD one-hash scheme, both sides quiet. advanceBaseline
		// recomputes the same fingerprint, so pre-Fix-2 Changed was false and the
		// freshly seeded baseline was discarded forever. Now !baselineKnown forces
		// the write exactly once.
		mission := mk("now", "", task("one", registry.TaskStateDone))
		mission.SyncHash = MissionFingerprint(mission)
		act := Reconcile(mission, IssueSide{Body: openBody(task("one", registry.TaskStateDone))}, RememberedRules{})
		if act.Push {
			t.Errorf("quiet migration must not push: %+v", act)
		}
		if !act.Changed {
			t.Fatalf("Fix 2: a quiet migration pass must write to seed the baseline, got Changed=false")
		}
		if act.Merged.SyncBaseline == nil {
			t.Errorf("baseline must be seeded: %+v", act.Merged)
		}
	})

	t.Run("closed issue marks an unsynced phase done (pull back-compat)", func(t *testing.T) {
		act := Reconcile(mk("now", ""), IssueSide{Closed: true}, RememberedRules{}) // never synced
		if act.Push || !act.MarkDone || !act.Changed || act.Merged.Status != "done" {
			t.Errorf("want markdone pull to done, got %+v", act)
		}
	})

	t.Run("closed + reactivated preserves status but still merges tasks (the fix)", func(t *testing.T) {
		// A BASELINE-KNOWN reactivation (baseline status was done; local moved it
		// to now) while the issue is closed. The invariant holds: no reopen, no
		// push, status NOT reverted to done. The FIX: a GitHub checkbox edit still
		// merges in (githubChanged && !localChanged) -- a closed pass no longer
		// drops every other field.
		mission := registry.Mission{Id: "m-00000001", Title: "T", Status: "now", Issue: 7,
			Tasks: []registry.MissionTask{task("one", registry.TaskStatePending)},
			SyncBaseline: &registry.MissionSyncBaseline{Title: "T", Status: "done",
				Tasks: []registry.MissionTaskBaseline{{Title: "one", State: registry.TaskStatePending}}}}
		mission.SyncHash = MissionFingerprint(mission)
		stamp := mission.SyncHash
		gh := IssueSide{Closed: true, Body: openBody(task("one", registry.TaskStateDone))}
		act := Reconcile(mission, gh, RememberedRules{})
		if act.Push || act.MarkDone {
			t.Fatalf("closed reactivation must not push or mark done: %+v", act)
		}
		if act.Merged.Status != "now" {
			t.Errorf("reactivated status reverted: %q, want now", act.Merged.Status)
		}
		if act.Merged.Tasks[0].TaskState() != registry.TaskStateDone {
			t.Errorf("closed pass dropped the task merge: %q, want done", act.Merged.Tasks[0].TaskState())
		}
		if act.Merged.SyncHash != stamp {
			t.Errorf("diverged mission must NOT advance its stamp: %q != %q", act.Merged.SyncHash, stamp)
		}
	})

	t.Run("closed issue still merges checkbox edits for an untouched phase", func(t *testing.T) {
		// BASELINE-KNOWN untouched phase: the GitHub checkbox merges (the closed
		// pass reconciles tasks).
		mission := registry.Mission{Id: "m-00000002", Title: "T", Status: "done", Issue: 7,
			Tasks: []registry.MissionTask{task("one", registry.TaskStatePending)},
			SyncBaseline: &registry.MissionSyncBaseline{Title: "T", Status: "done",
				Tasks: []registry.MissionTaskBaseline{{Title: "one", State: registry.TaskStatePending}}}}
		mission.SyncHash = MissionFingerprint(mission)
		gh := IssueSide{Closed: true, Body: openBody(task("one", registry.TaskStateDone))}
		act := Reconcile(mission, gh, RememberedRules{})
		if act.Push || !act.Changed || !act.Merged.Tasks[0].Done {
			t.Errorf("closed-issue checkbox merge missing: %+v", act)
		}
	})
}

// TestReconcileFieldLevelMerge exercises each of the five owner-specified field
// rules against a REAL per-field baseline (the three-way merge), including both
// "only one side changed" and "both changed to the same resolved value", plus
// the cross-field auto-merge, the one true-conflict class, and remembered-rule
// resolution.
func TestReconcileFieldLevelMerge(t *testing.T) {
	// base builds a synced mission + its matching baseline (SyncHash set so the
	// mission is neither firstSync nor migration).
	base := func(m registry.Mission) registry.Mission {
		b := &registry.MissionSyncBaseline{Title: m.Title, Status: m.Status, Due: m.Due}
		for _, t := range m.Tasks {
			b.Tasks = append(b.Tasks, registry.MissionTaskBaseline{Title: t.Title, State: t.TaskState()})
		}
		m.Id = "m-aaaa0001"
		m.Issue = 7
		m.SyncBaseline = b
		m.SyncHash = MissionFingerprint(m)
		return m
	}
	// edit returns a copy of m with f applied (the LOCAL post-baseline edit).
	withTasks := func(tasks ...registry.MissionTask) []registry.MissionTask { return tasks }
	openBody := func(tasks ...registry.MissionTask) string { return UpsertTaskBlock("note", tasks) }
	bodyWithFooter := func(status, due string, tasks ...registry.MissionTask) string {
		return UpsertStatusFooter(UpsertTaskBlock("note", tasks), status, due)
	}

	t.Run("Fix 1: app-side uncheck is honored, not reverted to done", func(t *testing.T) {
		// Baseline done, local UNCHECKED to pending, GitHub still done (unchanged).
		// Pre-fix, done-wins fired on gs==done and silently reverted the uncheck.
		// Now: only local changed (vs baseline), so local (pending) wins.
		m := base(registry.Mission{Title: "T", Status: "now", Tasks: withTasks(task("x", registry.TaskStateDone))})
		m.Tasks[0] = task("x", registry.TaskStatePending) // local uncheck
		act := Reconcile(m, IssueSide{Body: openBody(task("x", registry.TaskStateDone))}, RememberedRules{})
		if len(act.Conflicts) != 0 {
			t.Fatalf("an uncheck is not a conflict: %+v", act.Conflicts)
		}
		if act.Merged.Tasks[0].TaskState() != registry.TaskStatePending {
			t.Errorf("uncheck reverted: task = %q, want pending", act.Merged.Tasks[0].TaskState())
		}
	})

	t.Run("Fix 1 mirror: a GitHub uncheck of a locally-unchanged done task is ignored", func(t *testing.T) {
		// Baseline done, local still done (unchanged), GitHub unchecked to pending.
		// The app still shows done, so done wins and the app's value is kept --
		// GitHub's stale uncheck does NOT override (the e2e's app-wins case). This
		// is the MIRROR of the local-uncheck carve-out and must not regress.
		m := base(registry.Mission{Title: "T", Status: "now", Tasks: withTasks(task("x", registry.TaskStateDone))})
		act := Reconcile(m, IssueSide{Body: openBody(task("x", registry.TaskStatePending))}, RememberedRules{})
		if len(act.Conflicts) != 0 {
			t.Fatalf("a GitHub uncheck is not a conflict: %+v", act.Conflicts)
		}
		if act.Merged.Tasks[0].TaskState() != registry.TaskStateDone {
			t.Errorf("GitHub uncheck overrode local done: task = %q, want done", act.Merged.Tasks[0].TaskState())
		}
	})

	t.Run("Fix 1: done still wins when BOTH sides changed", func(t *testing.T) {
		// baseline pending, local -> done, github -> skip: both changed, done wins.
		m := base(registry.Mission{Title: "T", Status: "now", Tasks: withTasks(task("x", registry.TaskStatePending))})
		m.Tasks[0] = task("x", registry.TaskStateDone)
		act := Reconcile(m, IssueSide{Body: openBody(task("x", registry.TaskStateSkip))}, RememberedRules{})
		if len(act.Conflicts) != 0 || act.Merged.Tasks[0].TaskState() != registry.TaskStateDone {
			t.Fatalf("both-changed done must win, no conflict: %+v", act)
		}
	})

	t.Run("Fix 1: two different non-done states both-changed stays a conflict", func(t *testing.T) {
		m := base(registry.Mission{Title: "T", Status: "now", Tasks: withTasks(task("x", registry.TaskStatePending))})
		m.Tasks[0] = task("x", registry.TaskStateAsk)
		act := Reconcile(m, IssueSide{Body: openBody(task("x", registry.TaskStateSkip))}, RememberedRules{})
		if len(act.Conflicts) != 1 {
			t.Fatalf("two non-done both-changed must still conflict: %+v", act.Conflicts)
		}
	})

	t.Run("Fix 2: baseline-KNOWN quiet pass stays a no-op (Changed=false)", func(t *testing.T) {
		// The case Fix 2 must NOT touch: a mission that ALREADY has a baseline,
		// both sides quiet -> no write.
		m := base(registry.Mission{Title: "T", Status: "now", Tasks: withTasks(task("x", registry.TaskStateDone))})
		act := Reconcile(m, IssueSide{Body: openBody(task("x", registry.TaskStateDone))}, RememberedRules{})
		if act.Push || act.Changed {
			t.Errorf("baseline-known quiet pass must be a no-op, got %+v", act)
		}
	})

	t.Run("task done-wins: only local done", func(t *testing.T) {
		m := base(registry.Mission{Title: "T", Status: "now", Tasks: withTasks(task("x", registry.TaskStatePending))})
		m.Tasks[0] = task("x", registry.TaskStateDone) // local changed to done
		act := Reconcile(m, IssueSide{Body: openBody(task("x", registry.TaskStatePending))}, RememberedRules{})
		if len(act.Conflicts) != 0 || act.Merged.Tasks[0].TaskState() != registry.TaskStateDone || !act.Push {
			t.Fatalf("local-done should push done, no conflict: %+v", act)
		}
	})

	t.Run("task done-wins: only GitHub done pulls, no push", func(t *testing.T) {
		m := base(registry.Mission{Title: "T", Status: "now", Tasks: withTasks(task("x", registry.TaskStatePending))})
		act := Reconcile(m, IssueSide{Body: openBody(task("x", registry.TaskStateDone))}, RememberedRules{})
		if len(act.Conflicts) != 0 || act.Merged.Tasks[0].TaskState() != registry.TaskStateDone || act.Push {
			t.Fatalf("github-done should pull done without push: %+v", act)
		}
	})

	t.Run("task done-wins: both done (same resolved value)", func(t *testing.T) {
		m := base(registry.Mission{Title: "T", Status: "now", Tasks: withTasks(task("x", registry.TaskStatePending))})
		m.Tasks[0] = task("x", registry.TaskStateDone)
		act := Reconcile(m, IssueSide{Body: openBody(task("x", registry.TaskStateDone))}, RememberedRules{})
		if len(act.Conflicts) != 0 || act.Merged.Tasks[0].TaskState() != registry.TaskStateDone {
			t.Fatalf("both-done must resolve done, no conflict: %+v", act)
		}
	})

	t.Run("task done-wins even when the other side moved it to ask", func(t *testing.T) {
		m := base(registry.Mission{Title: "T", Status: "now", Tasks: withTasks(task("x", registry.TaskStatePending))})
		m.Tasks[0] = task("x", registry.TaskStateAsk) // local -> ask
		act := Reconcile(m, IssueSide{Body: openBody(task("x", registry.TaskStateDone))}, RememberedRules{})
		if len(act.Conflicts) != 0 || act.Merged.Tasks[0].TaskState() != registry.TaskStateDone {
			t.Fatalf("done must win over ask, no conflict: %+v", act)
		}
	})

	t.Run("task TRUE conflict: two different non-done states", func(t *testing.T) {
		m := base(registry.Mission{Title: "T", Status: "now", Tasks: withTasks(task("x", registry.TaskStatePending))})
		m.Tasks[0] = task("x", registry.TaskStateAsk)                      // local -> ask
		gh := IssueSide{Body: openBody(task("x", registry.TaskStateSkip))} // github -> skip
		act := Reconcile(m, gh, RememberedRules{})
		if len(act.Conflicts) != 1 {
			t.Fatalf("want exactly one conflict, got %d: %+v", len(act.Conflicts), act.Conflicts)
		}
		c := act.Conflicts[0]
		if c.Field != ConflictTaskState || c.TaskTitle != "x" || c.Local != registry.TaskStateAsk || c.GitHub != registry.TaskStateSkip {
			t.Errorf("conflict summary wrong: %+v", c)
		}
		if act.Push {
			t.Errorf("must not push with an unresolved conflict: %+v", act)
		}
		if act.Merged.SyncHash != m.SyncHash {
			t.Errorf("conflict must NOT advance the baseline: %q != %q", act.Merged.SyncHash, m.SyncHash)
		}
		if act.Merged.Tasks[0].TaskState() != registry.TaskStateAsk {
			t.Errorf("conflicted task must be left at local, got %q", act.Merged.Tasks[0].TaskState())
		}
	})

	t.Run("remembered rule resolves the task conflict (asked once)", func(t *testing.T) {
		m := base(registry.Mission{Title: "T", Status: "now", Tasks: withTasks(task("x", registry.TaskStatePending))})
		m.Tasks[0] = task("x", registry.TaskStateAsk)
		gh := IssueSide{Body: openBody(task("x", registry.TaskStateSkip))}
		// Run 1: no rule -> conflict.
		if act := Reconcile(m, gh, RememberedRules{}); len(act.Conflicts) != 1 {
			t.Fatalf("run 1 expected a conflict, got %+v", act.Conflicts)
		}
		// Run 2: ByKind app -> no conflict, keep local ask.
		act := Reconcile(m, gh, RememberedRules{ByKind: map[string]string{ConflictTaskState: ConflictSideApp}})
		if len(act.Conflicts) != 0 || act.Merged.Tasks[0].TaskState() != registry.TaskStateAsk {
			t.Fatalf("remembered app should resolve to local ask, no conflict: %+v", act)
		}
		// github side resolves to skip.
		act = Reconcile(m, gh, RememberedRules{ByKind: map[string]string{ConflictTaskState: ConflictSideGitHub}})
		if len(act.Conflicts) != 0 || act.Merged.Tasks[0].TaskState() != registry.TaskStateSkip {
			t.Fatalf("remembered github should resolve to skip: %+v", act)
		}
		// one-shot ByConflict reports the consumed key.
		key := conflictKey(m, ConflictTaskState, "x")
		act = Reconcile(m, gh, RememberedRules{ByConflict: map[string]string{key: ConflictSideApp}})
		if len(act.Conflicts) != 0 || len(act.ResolvedConflictKeys) != 1 || act.ResolvedConflictKeys[0] != key {
			t.Fatalf("one-shot resolution not reported: %+v", act)
		}
	})

	t.Run("status app-wins on an open issue", func(t *testing.T) {
		m := base(registry.Mission{Title: "T", Status: "next"})
		m.Status = "now" // local status change
		act := Reconcile(m, IssueSide{Body: bodyWithFooter("next", "")}, RememberedRules{})
		if len(act.Conflicts) != 0 || act.Merged.Status != "now" || !act.Push {
			t.Fatalf("status must stay app-owned and push: %+v", act)
		}
	})

	t.Run("title app-wins; both changed preserves GitHub title as a comment", func(t *testing.T) {
		m := base(registry.Mission{Title: "Old", Status: "now"})
		m.Title = "LocalNew" // local changed
		gh := IssueSide{Title: "GitHubNew", Body: openBody()}
		act := Reconcile(m, gh, RememberedRules{})
		if act.Merged.Title != "LocalNew" {
			t.Errorf("app must win the title, got %q", act.Merged.Title)
		}
		if act.GitHubTitlePreserved != "GitHubNew" {
			t.Errorf("GitHub title not preserved: %q", act.GitHubTitlePreserved)
		}
		found := false
		for _, c := range act.Merged.Comments {
			if c.Text == "GitHub edit preserved: GitHubNew" {
				found = true
			}
		}
		if !found {
			t.Errorf("preservation comment missing: %+v", act.Merged.Comments)
		}
	})

	t.Run("title only-github-changed: app wins, no comment", func(t *testing.T) {
		m := base(registry.Mission{Title: "Old", Status: "now"}) // local unchanged
		gh := IssueSide{Title: "GitHubNew", Body: openBody()}
		act := Reconcile(m, gh, RememberedRules{})
		if act.Merged.Title != "Old" || act.GitHubTitlePreserved != "" || len(act.Merged.Comments) != 0 {
			t.Fatalf("only-github title must be app-wins with no comment: %+v", act)
		}
	})

	t.Run("due earlier-wins when both changed (local earlier)", func(t *testing.T) {
		m := base(registry.Mission{Title: "T", Status: "now", Due: "2026-12-01"})
		m.Due = "2026-11-01"
		gh := IssueSide{Body: bodyWithFooter("now", "2026-11-15"), Due: "2026-11-15"}
		act := Reconcile(m, gh, RememberedRules{})
		if act.Merged.Due != "2026-11-01" {
			t.Fatalf("earlier local due must win: %q", act.Merged.Due)
		}
	})

	t.Run("due earlier-wins when both changed (github earlier)", func(t *testing.T) {
		m := base(registry.Mission{Title: "T", Status: "now", Due: "2026-12-01"})
		m.Due = "2026-12-15"
		gh := IssueSide{Body: bodyWithFooter("now", "2026-11-01"), Due: "2026-11-01"}
		act := Reconcile(m, gh, RememberedRules{})
		if act.Merged.Due != "2026-11-01" {
			t.Fatalf("earlier github due must win: %q", act.Merged.Due)
		}
	})

	t.Run("due only-github-changed is pulled in", func(t *testing.T) {
		m := base(registry.Mission{Title: "T", Status: "now", Due: "2026-12-01"})
		gh := IssueSide{Body: bodyWithFooter("now", "2026-11-01"), Due: "2026-11-01"}
		act := Reconcile(m, gh, RememberedRules{})
		if act.Merged.Due != "2026-11-01" || act.Push {
			t.Fatalf("only-github due should pull without push: %+v", act)
		}
	})

	t.Run("due both changed to the same value (no conflict)", func(t *testing.T) {
		m := base(registry.Mission{Title: "T", Status: "now", Due: "2026-12-01"})
		m.Due = "2026-11-01"
		gh := IssueSide{Body: bodyWithFooter("now", "2026-11-01"), Due: "2026-11-01"}
		act := Reconcile(m, gh, RememberedRules{})
		if len(act.Conflicts) != 0 || act.Merged.Due != "2026-11-01" {
			t.Fatalf("same due must resolve cleanly: %+v", act)
		}
	})

	t.Run("different fields, different sides: both auto-merge, no conflict", func(t *testing.T) {
		m := base(registry.Mission{Title: "T", Status: "now", Due: "2026-12-01", Tasks: withTasks(task("x", registry.TaskStatePending))})
		m.Due = "2026-11-01" // local changed due
		// github checked the box (github changed the task) but left due alone.
		gh := IssueSide{Body: bodyWithFooter("now", "2026-12-01", task("x", registry.TaskStateDone)), Due: "2026-12-01"}
		act := Reconcile(m, gh, RememberedRules{})
		if len(act.Conflicts) != 0 {
			t.Fatalf("different-field edits must not conflict: %+v", act.Conflicts)
		}
		if act.Merged.Due != "2026-11-01" || act.Merged.Tasks[0].TaskState() != registry.TaskStateDone {
			t.Fatalf("both edits must land: due=%q task=%q", act.Merged.Due, act.Merged.Tasks[0].TaskState())
		}
	})
}
