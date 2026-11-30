package main

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
)

func TestSquadronAutoQueueClaimsAfterDone(t *testing.T) {
	swarmTestHome(t)
	now := time.Now().UTC()
	s := squadron.New("Selected board", "Example", now)
	s.PlannedTasks = []squadron.PlannedTask{
		{Ref: "1", Title: "First assignment"},
		{Ref: "2", Title: "Second assignment"},
	}
	if _, err := s.Join(squadron.JoinInput{ID: "worker", Role: "builder"}, now); err != nil {
		t.Fatal(err)
	}
	other := squadron.New("Separate board", "Example", now)
	other.PlannedTasks = []squadron.PlannedTask{{Ref: "1", Title: "Other board assignment"}}
	for _, row := range []*squadron.Squadron{s, other} {
		if err := squadron.Open().Create(row); err != nil {
			t.Fatal(err)
		}
	}

	if code, out := execVerb(t, "squadron", "queue", s.ID, "--resume"); code != 0 {
		t.Errorf("resume board: exit %d: %s", code, out)
	}
	if code, out := execVerb(t, "squadron", "claim", s.ID, "--as", "worker"); code != 0 || !strings.Contains(out, "First assignment") {
		t.Errorf("first claim: exit %d: %s", code, out)
	}
	if code, out := execVerb(t, "squadron", "done", s.ID, "--as", "worker", "--task-ref", "1", "--attempt", "1"); code != 0 || !strings.Contains(out, "Second assignment") {
		t.Errorf("finishing the first task should hand the worker the next one: exit %d: %s", code, out)
	}
	if code, out := execVerb(t, "squadron", "queue", s.ID, "--pause"); code != 0 {
		t.Errorf("pause board: exit %d: %s", code, out)
	}
	if code, out := execVerb(t, "squadron", "done", s.ID, "--as", "worker", "--task-ref", "2", "--attempt", "1"); code != 0 || strings.Contains(out, "Other board assignment") {
		t.Errorf("finishing in a paused board must not take work from another board: exit %d: %s", code, out)
	}
}

func TestSquadronClosedLimitKeepsOpenAndMostRecentlyClosed(t *testing.T) {
	swarmTestHome(t)
	now := time.Now().UTC()
	open := squadron.New("Open board", "Example", now)
	recent := squadron.New("Older board closed recently", "Example", now.Add(-2*time.Hour))
	stale := squadron.New("Newer board closed earlier", "Example", now.Add(-time.Hour))
	if err := recent.Close(now); err != nil {
		t.Fatal(err)
	}
	if err := stale.Close(now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	for _, row := range []*squadron.Squadron{open, recent, stale} {
		if err := squadron.Open().Create(row); err != nil {
			t.Fatal(err)
		}
	}
	code, out := execVerb(t, "squadron", "ls", "--json", "--all", "--brief", "--closed-limit", "1")
	if code != 0 || !strings.Contains(out, open.ID) || !strings.Contains(out, recent.ID) || strings.Contains(out, stale.ID) {
		t.Fatalf("expected open board and newest closure: exit %d: %s", code, out)
	}
}

// An ambient COMMANDEM_SQUADRON may be a handle, as the other call sites
// accept. The coordinator heartbeat must still refresh the record.
func TestSquadronCoordinatorBeatResolvesAHandle(t *testing.T) {
	swarmTestHome(t)
	old := time.Now().UTC().Add(-2 * time.Hour)
	s := squadron.New("Release lanes", "Example", old)
	if _, err := s.Join(squadron.JoinInput{ID: "lead", Role: "coordinator"}, old); err != nil {
		t.Fatal(err)
	}
	s.Coordinator = "lead"
	if err := squadron.Open().Create(s); err != nil {
		t.Fatal(err)
	}
	loaded, err := squadron.Open().Load(s.ID)
	if err != nil || loaded.Handle == "" {
		t.Fatalf("fixture needs a handle: %v %+v", err, loaded)
	}
	before := loaded.Member("lead").HeartbeatAt
	for _, ref := range []string{s.ID, loaded.Handle, "Release lanes"} {
		t.Run(ref, func(t *testing.T) {
			t.Setenv("COMMANDEM_SQUADRON", ref)
			t.Setenv("COMMANDEM_SQUADRON_MEMBER", "lead")
			squadronCoordinatorBeat()
			got, err := squadron.Open().Load(s.ID)
			if err != nil {
				t.Fatal(err)
			}
			after := got.Member("lead").HeartbeatAt
			if !after.After(before) {
				t.Fatalf("ref %q did not refresh the coordinator heartbeat: %v -> %v", ref, before, after)
			}
			before = after.Add(-time.Hour) // make the next ref's beat count as stale again
			_ = squadron.Open().Update(s.ID, func(sq *squadron.Squadron) error {
				sq.Member("lead").HeartbeatAt = before
				return nil
			})
		})
	}
}
