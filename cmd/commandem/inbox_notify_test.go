package main

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/runreview"
)

// TestInboxKilledRunsAreNeverNotifyWorthy pins the Phase 1 finding: a
// killed run is ALWAYS a deliberate owner stop (never a crash), so its
// inbox item must carry Notify=false -- it still appears in the inbox/
// activity surfaces, it just never raises a notification.
func TestInboxKilledRunsAreNeverNotifyWorthy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutRun(&agents.AgentRun{
		RunID: "killed-1", Project: "Commandem", Task: "do a thing",
		Phase: agents.Killed, Unattended: true,
		EndedAt: time.Now().Add(-time.Minute), Err: "killed via commandem kill",
	}); err != nil {
		t.Fatal(err)
	}

	items := inboxRuns(time.Now().Add(-48 * time.Hour))
	if len(items) != 1 {
		t.Fatalf("inboxRuns() = %d items, want 1", len(items))
	}
	if items[0].Notify {
		t.Fatal("killed run item has Notify=true, want false (always a deliberate stop)")
	}
	if items[0].Episode == "" {
		t.Fatal("killed run item has empty Episode (dedup key required)")
	}
}

// The new lifetime is cut over at journal birth, not binary launch: an old
// stop remains hidden until an explicit born-before-stop projection applies.
func TestInboxOldKilledRunsKeepLegacyWindowUntilBirth(t *testing.T) {
	groundworkHome(t)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutRun(&agents.AgentRun{
		RunID: "killed-old", Project: "Commandem", Task: "ancient history",
		Phase: agents.Killed, Unattended: true,
		EndedAt: time.Now().Add(-72 * time.Hour), Err: "killed via commandem kill",
	}); err != nil {
		t.Fatal(err)
	}

	items := inboxRuns(time.Now().Add(-48 * time.Hour))
	if len(items) != 0 {
		t.Fatalf("old pre-journal stop reappeared: %+v", items)
	}
	memory := &runreview.Memory{}
	memory.SetBirth(time.Now().Add(-7 * 24 * time.Hour))
	restore := runreview.UseBackend(memory)
	defer restore()
	items = inboxRuns(time.Now().Add(-48 * time.Hour))
	if len(items) != 1 || items[0].Notify {
		t.Fatalf("post-birth old stop must remain quiet and visible: %+v", items)
	}
}

// TestInboxFailedRunNotifyFollowsDispatchKind pins the fan-out-subtask
// distinction on the real inbox path: an owner-dispatched failed run
// (Kind=="") notifies; a failed orchestrate/conduct fan-out subtask does
// not (it is reviewed through its batch's own receipt).
func TestInboxFailedRunNotifyFollowsDispatchKind(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutRun(&agents.AgentRun{
		RunID: "failed-direct", Project: "Commandem", Task: "direct dispatch",
		Phase: agents.Failed, Kind: "",
		EndedAt: time.Now().Add(-time.Minute), Err: "boom",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.PutRun(&agents.AgentRun{
		RunID: "failed-fanout", Project: "Commandem", Task: "fanout subtask",
		Phase: agents.Failed, Kind: "orchestrate",
		EndedAt: time.Now().Add(-time.Minute), Err: "boom",
	}); err != nil {
		t.Fatal(err)
	}

	items := inboxRuns(time.Now().Add(-48 * time.Hour))
	if len(items) != 2 {
		t.Fatalf("inboxRuns() = %d items, want 2", len(items))
	}
	byRef := map[string]inboxItem{}
	for _, it := range items {
		byRef[it.Ref] = it
	}
	if !byRef["failed-direct"].Notify {
		t.Error("direct-dispatch failed run has Notify=false, want true")
	}
	if byRef["failed-fanout"].Notify {
		t.Error("orchestrate fan-out failed run has Notify=true, want false")
	}
}
