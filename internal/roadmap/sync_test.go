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

// The conflict policy: THE APP WINS; GitHub-side edits apply only while the
// mission is untouched since its stamp.
func TestReconcileConflictPolicy(t *testing.T) {
	mk := func(status, stamp string, tasks ...registry.MissionTask) registry.Mission {
		return registry.Mission{Title: "T", Status: status, Issue: 7, SyncHash: stamp, Tasks: tasks}
	}
	openBody := func(tasks ...registry.MissionTask) string {
		return UpsertTaskBlock("note", tasks)
	}

	t.Run("touched local pushes (app wins) even when GitHub also edited", func(t *testing.T) {
		// Stamp was taken when the task was pending; locally it became ask
		// (touched), and on GitHub someone checked it. App wins -> push.
		stamp := Fingerprint("T", "now", "", []registry.MissionTask{task("one", registry.TaskStatePending)})
		mission := mk("now", stamp, task("one", registry.TaskStateAsk))
		gh := IssueSide{Body: openBody(task("one", registry.TaskStateDone))}
		act := Reconcile(mission, gh)
		if !act.Push || act.Tasks != nil {
			t.Errorf("want push with no pull, got %+v", act)
		}
		if act.NewStamp != MissionFingerprint(mission) {
			t.Errorf("push stamp = %q, want local fingerprint", act.NewStamp)
		}
	})

	t.Run("untouched local pulls GitHub checkbox edits", func(t *testing.T) {
		mission := mk("now", "", task("one", registry.TaskStatePending))
		mission.SyncHash = MissionFingerprint(mission) // untouched since last sync
		gh := IssueSide{Body: openBody(task("one", registry.TaskStateDone))}
		act := Reconcile(mission, gh)
		if act.Push {
			t.Fatalf("untouched phase must not push: %+v", act)
		}
		if !act.Changed || len(act.Tasks) != 1 || act.Tasks[0].TaskState() != registry.TaskStateDone {
			t.Errorf("checkbox edit not pulled: %+v", act)
		}
		if act.NewStamp != Fingerprint("T", "now", "", act.Tasks) {
			t.Errorf("pull stamp = %q, want merged fingerprint", act.NewStamp)
		}
	})

	t.Run("both sides quiet is a no-op", func(t *testing.T) {
		mission := mk("now", "", task("one", registry.TaskStateDone))
		mission.SyncHash = MissionFingerprint(mission)
		act := Reconcile(mission, IssueSide{Body: openBody(task("one", registry.TaskStateDone))})
		if act.Push || act.Changed {
			t.Errorf("want no-op, got %+v", act)
		}
	})

	t.Run("never-synced seeds by pushing", func(t *testing.T) {
		act := Reconcile(mk("now", "", task("one", registry.TaskStatePending)), IssueSide{Body: "old body"})
		if !act.Push || act.Close {
			t.Errorf("want seed push without close, got %+v", act)
		}
	})

	t.Run("locally done closes the open issue", func(t *testing.T) {
		act := Reconcile(mk("done", "stale-stamp"), IssueSide{Body: "b"})
		if !act.Push || !act.Close {
			t.Errorf("want push+close, got %+v", act)
		}
	})

	t.Run("closed issue marks an untouched phase done (pull back-compat)", func(t *testing.T) {
		mission := mk("now", "") // never synced: closed->done still applies (old --pull)
		act := Reconcile(mission, IssueSide{Closed: true})
		if act.Push || !act.MarkDone || !act.Changed {
			t.Errorf("want markdone pull, got %+v", act)
		}
		if act.NewStamp != Fingerprint("T", "done", "", nil) {
			t.Errorf("stamp must reflect the post-pull state, got %q", act.NewStamp)
		}
	})

	t.Run("closed issue never reopens and never overrides a touched phase", func(t *testing.T) {
		// The mission was re-activated locally (touched) while the issue is
		// closed: sync does NOTHING -- no reopen, no pull, stamp untouched.
		stamp := Fingerprint("T", "done", "", nil)
		mission := mk("now", stamp)
		act := Reconcile(mission, IssueSide{Closed: true})
		if act.Push || act.Changed || act.MarkDone || act.NewStamp != "" {
			t.Errorf("diverged closed issue must be a no-op, got %+v", act)
		}
	})

	t.Run("closed issue still merges checkbox edits for an untouched phase", func(t *testing.T) {
		mission := mk("done", "", task("one", registry.TaskStatePending))
		mission.SyncHash = MissionFingerprint(mission)
		gh := IssueSide{Closed: true, Body: openBody(task("one", registry.TaskStateDone))}
		act := Reconcile(mission, gh)
		if act.Push || !act.Changed || len(act.Tasks) != 1 || !act.Tasks[0].Done {
			t.Errorf("closed-issue checkbox merge missing: %+v", act)
		}
	})
}
