package admiral

import (
	"errors"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
)

func TestClaimRelaunchWorkOnlyAssignsAnIdleLaneOnce(t *testing.T) {
	now := time.Date(2026, 12, 6, 16, 0, 0, 0, time.UTC)
	board := squadron.New("Beta", "Project", now)
	board.Queue = &squadron.TaskQueue{Enabled: true}
	board.PlannedTasks = []squadron.PlannedTask{
		{Ref: "1", Title: "First"},
		{Ref: "2", Title: "Second"},
	}
	board.Members = []squadron.Member{
		{ID: "idle", Agent: "codex", ChatAddress: "codex@idle", SessionID: "idle-session", Status: squadron.StatusRunning, WorkbenchDir: t.TempDir(), JoinedAt: now, HeartbeatAt: now},
		{ID: "busy", Agent: "codex", ChatAddress: "codex@busy", SessionID: "busy-session", Status: squadron.StatusRunning, WorkbenchDir: t.TempDir(), JoinedAt: now, HeartbeatAt: now},
	}
	store := squadron.OpenAt(t.TempDir())
	if err := store.Create(board); err != nil {
		t.Fatal(err)
	}
	idle := []rules.AdmIdleLane{{Key: "codex@idle", Project: "Project", Agent: "codex", IdleSince: now}}
	var sent []string
	dispatch := func(_ string, member squadron.Member, task squadron.PlannedTask) error {
		sent = append(sent, member.ID+"/"+task.Ref)
		return nil
	}
	for range 2 {
		if err := claimRelaunchWork(store, board.ID, "launch-1", idle, now, dispatch); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 1 || sent[0] != "idle/1" {
		t.Fatalf("sent assignments = %v, want [idle/1]", sent)
	}
	if err := store.Update(board.ID, func(s *squadron.Squadron) error {
		if got := s.PlannedTasks[0]; got.ClaimedBy != "idle" || got.Attempts != 1 {
			t.Errorf("first task = %+v, want first claim by idle member", got)
		}
		if got := s.PlannedTasks[1]; got.ClaimedBy != "" || got.Attempts != 0 {
			t.Errorf("second task = %+v, want unclaimed", got)
		}
		member := s.Member("idle")
		if delivery := member.RelaunchDelivery; delivery == nil || !delivery.Staged {
			t.Fatalf("first claim did not retain its staging receipt: %+v", delivery)
		}
		_, err := s.CompleteAndClaim("idle", squadron.ClaimToken{Ref: "1", Attempt: 1},
			squadron.TaskCompletion{}, now, squadron.ClaimConstraints{GlobalStop: true})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := claimRelaunchWork(store, board.ID, "launch-1", idle, now.Add(time.Minute), dispatch); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 {
		t.Fatalf("replayed launch assigned another task after completion: %v", sent)
	}
}

func TestClaimRelaunchWorkRetriesTheSameDelivery(t *testing.T) {
	now := time.Date(2026, 12, 6, 16, 0, 0, 0, time.UTC)
	board := squadron.New("Beta", "Project", now)
	board.Queue = &squadron.TaskQueue{Enabled: true}
	board.PlannedTasks = []squadron.PlannedTask{{Ref: "1", Title: "First"}}
	board.Members = []squadron.Member{{
		ID: "idle", Agent: "codex", ChatAddress: "codex@idle", SessionID: "idle-session",
		Status: squadron.StatusRunning, WorkbenchDir: t.TempDir(), JoinedAt: now, HeartbeatAt: now,
	}}
	store := squadron.OpenAt(t.TempDir())
	if err := store.Create(board); err != nil {
		t.Fatal(err)
	}
	idle := []rules.AdmIdleLane{{Key: "codex@idle", Project: "Project", Agent: "codex", IdleSince: now}}
	lostResponse := errors.New("transport response lost after staging")
	var firstKey string
	calls := 0
	stage := func(key string, member squadron.Member, task squadron.PlannedTask) error {
		calls++
		if key == "" || member.SessionID != "idle-session" || task.Ref != "1" || task.Attempts != 1 {
			t.Fatalf("invalid stage invocation: key %q, member %+v, task %+v", key, member, task)
		}
		if calls == 1 {
			firstKey = key
			return lostResponse
		}
		if key != firstKey {
			t.Errorf("retry key = %q, want original %q", key, firstKey)
		}
		return nil
	}
	if err := claimRelaunchWork(store, board.ID, "launch-1", idle, now, stage); !errors.Is(err, lostResponse) {
		t.Fatalf("first staging error = %v, want lost response", err)
	}
	if err := claimRelaunchWork(store, board.ID, "launch-1", nil, now.Add(time.Minute), stage); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("absent idle observation retried staging: %d calls", calls)
	}
	for range 2 {
		if err := claimRelaunchWork(store, board.ID, "launch-1", idle, now.Add(time.Minute), stage); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatalf("staging attempts = %d, want two calls to the same delivery", calls)
	}
}

func TestClaimRelaunchWorkLeavesParkedLaneAndManualClaimAlone(t *testing.T) {
	now := time.Date(2026, 12, 6, 16, 0, 0, 0, time.UTC)
	board := squadron.New("Beta", "Project", now)
	board.Queue = &squadron.TaskQueue{Enabled: true}
	board.PlannedTasks = []squadron.PlannedTask{{Ref: "1", Title: "First"}}
	board.Members = []squadron.Member{{
		ID: "idle", Agent: "codex", ChatAddress: "codex@idle", SessionID: "idle-session",
		Status: squadron.StatusRunning, WorkbenchDir: t.TempDir(), JoinedAt: now, HeartbeatAt: now,
	}}
	store := squadron.OpenAt(t.TempDir())
	if err := store.Create(board); err != nil {
		t.Fatal(err)
	}
	idle := []rules.AdmIdleLane{{Key: "codex@idle", Project: "Project", Agent: "codex", IdleSince: now, ParkCondition: "until cut"}}
	stage := func(_ string, _ squadron.Member, _ squadron.PlannedTask) error {
		t.Fatal("parked lane or manual claim unexpectedly received a relaunch note")
		return nil
	}
	if err := claimRelaunchWork(store, board.ID, "launch-1", idle, now, stage); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(board.ID, func(board *squadron.Squadron) error {
		out, err := board.ClaimNext("idle", now, squadron.ClaimConstraints{})
		if err == nil && out.Next == nil {
			t.Fatalf("expected manual claim after parked lane was skipped: %+v", out)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	idle[0].ParkCondition = ""
	if err := claimRelaunchWork(store, board.ID, "launch-1", idle, now, stage); err != nil {
		t.Fatal(err)
	}
}
