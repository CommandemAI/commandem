package squadron

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func queueFixture(t *testing.T, dirs ...string) (*Squadron, time.Time) {
	t.Helper()
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	s := New("Board", "Project", now)
	s.Queue = &TaskQueue{Enabled: true}
	s.PlannedTasks = []PlannedTask{{Ref: "10", Title: "Later"}, {Ref: "2", Title: "First"}}
	for i, dir := range dirs {
		s.Members = append(s.Members, Member{ID: string(rune('a' + i)), WorkbenchDir: dir, PID: i + 1, JoinedAt: now, HeartbeatAt: now})
	}
	return s, now
}

func TestQueueCompletionClaimsAndFinishesOnce(t *testing.T) {
	s, now := queueFixture(t, "/bench/a")
	first, err := s.ClaimNext("a", now, ClaimConstraints{})
	if err != nil || first.Next == nil || first.Next.Ref != "2" {
		t.Fatalf("first claim = %+v, %v", first, err)
	}
	next, err := s.CompleteAndClaim("a", ClaimToken{"2", 1}, TaskCompletion{Check: "go test"}, now, ClaimConstraints{})
	if err != nil || next.Next == nil || next.Next.Ref != "10" {
		t.Fatalf("completion = %+v, %v", next, err)
	}
	if len(s.Events) != 2 || s.Events[1].Kind != EventQueueCompletion || !strings.Contains(s.Events[1].Detail, "took 10") {
		t.Fatalf("events = %+v", s.Events)
	}
	final, err := s.CompleteAndClaim("a", ClaimToken{"10", 1}, TaskCompletion{}, now, ClaimConstraints{})
	if err != nil || !final.Finished || s.FinishedAt == nil || s.Queue.FinishedAt == nil {
		t.Fatalf("final completion = %+v, %v", final, err)
	}
	_, _ = s.ClaimNext("a", now.Add(time.Second), ClaimConstraints{})
	finishes := 0
	for i, event := range s.Events {
		if event.Seq != uint64(i+1) {
			t.Fatalf("event sequence = %+v", s.Events)
		}
		if event.Kind == EventQueueFinish {
			finishes++
		}
	}
	if finishes != 1 || s.PlannedTasks[1].Result != "claimed" || s.PlannedTasks[1].Check != "go test" {
		t.Fatalf("finished board = %+v, events = %+v", s.PlannedTasks, s.Events)
	}
}

func TestQueueDeadReclaimFencesOldAttempt(t *testing.T) {
	s, now := queueFixture(t, "/bench/a", "/bench/b")
	_, _ = s.ClaimNext("a", now, ClaimConstraints{})
	later := now.Add(time.Hour)
	live := ObserveClaims(s, later, Deps{PIDAlive: func(int, string) bool { return true }})
	got, err := s.ClaimNext("b", later, ClaimConstraints{Observations: live})
	if err != nil || got.Next == nil || got.Next.Ref != "10" || !strings.Contains(s.Events[len(s.Events)-2].Detail, "still alive") {
		t.Fatalf("stale but live claim = %+v, %v", got, err)
	}
	s, now = queueFixture(t, "/bench/a", "/bench/b")
	_, _ = s.ClaimNext("a", now, ClaimConstraints{})
	dead := ObserveClaims(s, later, Deps{PIDAlive: func(pid int, _ string) bool { return pid != 1 }})
	s.Members[0].HeartbeatAt = later
	got, err = s.ClaimNext("b", later, ClaimConstraints{Observations: dead})
	if err != nil || got.Next == nil || got.Next.Ref != "10" {
		t.Fatalf("concurrent heartbeat must fence dead observation: %+v, %v", got, err)
	}
	if err := s.ReleaseTask("10", later); err != nil {
		t.Fatal(err)
	}
	dead = ObserveClaims(s, later, Deps{PIDAlive: func(pid int, _ string) bool { return pid != 1 }})
	got, err = s.ClaimNext("b", later, ClaimConstraints{Observations: dead})
	if err != nil || got.Next == nil || got.Next.Ref != "2" || got.Next.Attempts != 2 {
		t.Fatalf("dead reclaim = %+v, %v", got, err)
	}
	for _, member := range []string{"a", "b"} {
		if _, err := s.CompleteAndClaim(member, ClaimToken{"2", 1}, TaskCompletion{}, later, ClaimConstraints{}); !errors.Is(err, ErrClaimExpired) {
			t.Fatalf("old token for %s: %v", member, err)
		}
	}
}

func TestQueueSingleWriterAndFailurePause(t *testing.T) {
	s, now := queueFixture(t, "/bench/shared", "/bench/shared/.")
	got, _ := s.ClaimNext("a", now, ClaimConstraints{})
	if got.Next == nil {
		t.Fatal("first writer did not claim")
	}
	got, err := s.ClaimNext("b", now, ClaimConstraints{})
	if err != nil || got.Next != nil || !strings.Contains(got.BlockedReason, "already holds") {
		t.Fatalf("second writer = %+v, %v", got, err)
	}
	for _, token := range []ClaimToken{{"2", 1}, {"2", 2}, {"10", 1}} {
		got, err = s.CompleteAndClaim("a", token, TaskCompletion{Failure: "test failed"}, now, ClaimConstraints{})
		if err != nil {
			t.Fatal(err)
		}
	}
	if got.Next != nil || s.Queue.PausedAt == nil || s.Queue.ConsecutiveFailures != 3 || s.PlannedTasks[1].State != TaskFailed {
		t.Fatalf("failure pause = %+v, queue = %+v, board = %+v", got, s.Queue, s.PlannedTasks)
	}
	if err := s.Resume(now); err != nil {
		t.Fatal(err)
	}
	got, err = s.ClaimNext("b", now, ClaimConstraints{})
	if err != nil || got.Next == nil || got.Next.Ref != "10" || got.Next.Attempts != 2 {
		t.Fatalf("resume = %+v, %v", got, err)
	}
}

func TestQueueStoreSerializesCompetingClaims(t *testing.T) {
	s, now := queueFixture(t, "/bench/a", "/bench/b", "/bench/c", "/bench/d", "/bench/e", "/bench/f", "/bench/g", "/bench/h")
	s.PlannedTasks = s.PlannedTasks[:1]
	store := OpenAt(t.TempDir())
	if err := store.Create(s); err != nil {
		t.Fatal(err)
	}
	type result struct {
		out QueueOutcome
		err error
	}
	results := make(chan result, len(s.Members))
	for _, member := range s.Members {
		go func(id string) {
			var out QueueOutcome
			err := store.Update(s.ID, func(current *Squadron) error {
				var err error
				out, err = current.ClaimNext(id, now, ClaimConstraints{UsageKnown: true})
				return err
			})
			results <- result{out, err}
		}(member.ID)
	}
	claims := 0
	for range s.Members {
		got := <-results
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.out.Next != nil {
			claims++
		}
	}
	current, err := store.Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if claims != 1 || current.PlannedTasks[0].Attempts != 1 || current.PlannedTasks[0].State != TaskClaimed {
		t.Fatalf("accepted %d claims for one task: %+v", claims, current.PlannedTasks)
	}
}

func TestQueueStopConditionsAllowCompletionWithoutNext(t *testing.T) {
	for _, tc := range []struct {
		name   string
		limits ClaimConstraints
		pause  bool
		want   string
	}{
		{name: "operator pause", pause: true, want: "paused"},
		{name: "global stop", limits: ClaimConstraints{GlobalStop: true}, want: "global stop"},
		{name: "account limit", limits: ClaimConstraints{UsageKnown: true, UsageLimited: true}, want: "usage limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, now := queueFixture(t, "/bench/a")
			claim, err := s.ClaimNext("a", now, ClaimConstraints{})
			if err != nil || claim.Next == nil {
				t.Fatalf("first claim = %+v, %v", claim, err)
			}
			if tc.pause {
				if err := s.SetPause(now, "Owner review"); err != nil {
					t.Fatal(err)
				}
			}
			out, err := s.CompleteAndClaim("a", ClaimToken{claim.Next.Ref, claim.Next.Attempts}, TaskCompletion{}, now, tc.limits)
			if err != nil || out.Next != nil || !strings.Contains(out.BlockedReason, tc.want) {
				t.Fatalf("completion = %+v, %v", out, err)
			}
			if s.PlannedTasks[1].State != TaskDone || s.FinishedAt != nil {
				t.Fatalf("stop must preserve completion and keep the board open: %+v", s.PlannedTasks)
			}
			if tc.limits.UsageLimited && s.Member("a").Status != StatusWaitingOwner {
				t.Fatalf("member did not wait for owner: %+v", s.Member("a"))
			}
		})
	}
}

func TestQueueResumeProtectsExistingManualAssignment(t *testing.T) {
	s, now := queueFixture(t, "/bench/a", "/bench/b")
	s.Queue = nil
	s.Members[0].TaskRef = "2"
	err := s.Resume(now)
	if err == nil || !strings.Contains(err.Error(), "a still holds manual task 2") || s.Queue != nil {
		t.Fatalf("resume bypassed live manual assignment: queue = %+v, error = %v", s.Queue, err)
	}
	if err := s.Leave("a", true, "finished the manual assignment", now); err != nil {
		t.Fatal(err)
	}
	if err := s.Resume(now); err != nil || !s.Queue.Enabled {
		t.Fatalf("resume after member left = %+v, %v", s.Queue, err)
	}
}

func TestQueueJoinAndBeatCannotBypassClaim(t *testing.T) {
	s, now := queueFixture(t, "/bench/a")
	ref := "2"
	if _, err := s.Join(JoinInput{ID: "b", TaskRef: ref}, now); err == nil {
		t.Fatal("join bypassed the enabled queue")
	}
	if _, _, err := s.Beat(BeatInput{ID: "a", TaskRef: &ref}, now); err == nil {
		t.Fatal("beat bypassed the enabled queue")
	}
	if out, err := s.ClaimNext("a", now, ClaimConstraints{}); err != nil || out.Next == nil {
		t.Fatalf("claim = %+v, %v", out, err)
	}
	if _, _, err := s.Beat(BeatInput{ID: "a", TaskRef: &ref}, now); err != nil {
		t.Fatalf("beat on the active claim failed: %v", err)
	}
}

func TestQueueResumeRequiresMissionBoard(t *testing.T) {
	s, now := queueFixture(t, "/bench/a")
	s.Queue, s.PlannedTasks = nil, nil
	if err := s.Resume(now); err == nil || s.Queue != nil || s.FinishedAt != nil {
		t.Fatalf("resume configured an empty board: queue = %+v, error = %v", s.Queue, err)
	}
	if err := s.LinkMission("Project@m-123", []PlannedTask{{Ref: "1", Title: "First"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Resume(now); err != nil || !s.Queue.Enabled {
		t.Fatalf("resume after linking = %+v, %v", s.Queue, err)
	}
}

func TestQueueLeaveFencesClaimBeforeSameMemberRejoins(t *testing.T) {
	s, now := queueFixture(t, "/bench/a")
	first, err := s.ClaimNext("a", now, ClaimConstraints{})
	if err != nil || first.Next == nil {
		t.Fatalf("first claim = %+v, %v", first, err)
	}
	if err := s.Leave("a", true, "worker exited", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Join(JoinInput{ID: "a"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteAndClaim("a", ClaimToken{"2", 1}, TaskCompletion{}, now, ClaimConstraints{}); !errors.Is(err, ErrClaimExpired) {
		t.Fatalf("old claim after rejoin = %v", err)
	}
	next, err := s.ClaimNext("a", now, ClaimConstraints{})
	if err != nil || next.Next == nil || next.Next.Ref != "2" || next.Next.Attempts != 2 {
		t.Fatalf("new claim after rejoin = %+v, %v", next, err)
	}
}

func TestQueuePidlessStaleClaimRequiresKnownInventory(t *testing.T) {
	s, now := queueFixture(t, "/bench/shared", "/bench/shared")
	s.Members[0].PID = 0
	if out, err := s.ClaimNext("a", now, ClaimConstraints{}); err != nil || out.Next == nil {
		t.Fatalf("claim = %+v, %v", out, err)
	}
	later := now.Add(time.Hour)
	deps := Deps{DirBusy: func(string) bool { return false }}
	out, err := s.ClaimNext("b", later, ClaimConstraints{Observations: ObserveClaims(s, later, deps)})
	if err != nil || out.Next != nil || s.PlannedTasks[1].ClaimedBy != "a" {
		t.Fatalf("unavailable inventory recovered a claim: %+v, %v", out, err)
	}
	deps.ClaimInventoryKnown = func(Member) bool { return true }
	out, err = s.ClaimNext("b", later, ClaimConstraints{Observations: ObserveClaims(s, later, deps)})
	if err != nil || out.Next == nil || out.Next.Ref != "2" || out.Next.Attempts != 2 {
		t.Fatalf("known idle inventory did not recover claim: %+v, %v", out, err)
	}
}

func TestQueueOneWriterThroughWorkbenchAliases(t *testing.T) {
	checkout := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(checkout, alias); err != nil {
		t.Fatal(err)
	}
	s, now := queueFixture(t, checkout, alias)
	if out, err := s.ClaimNext("a", now, ClaimConstraints{}); err != nil || out.Next == nil {
		t.Fatalf("first claim = %+v, %v", out, err)
	}
	if out, err := s.ClaimNext("b", now, ClaimConstraints{}); err != nil || out.Next != nil ||
		!strings.Contains(out.BlockedReason, "this workbench") {
		t.Fatalf("alias claim = %+v, %v", out, err)
	}
}
