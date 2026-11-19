package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/ownereye"
)

// This exercises the actual notification gatherer, not the full doctor CLI.
// Every input is synthetic and every filesystem path belongs to this test.
func TestOwnerEyeNotificationGatherLeavesMissingBoardAbsent(t *testing.T) {
	ownerEyeEligibilityFixture(t)
	supportRoot := os.Getenv("COMMANDEM_HOME")
	if st, err := os.Stat(supportRoot); err != nil || !st.IsDir() {
		t.Fatalf("INVALID support fixture: private root is not a directory: %v", err)
	}
	boardDir := filepath.Join(supportRoot, "board")
	if _, err := os.Lstat(boardDir); !os.IsNotExist(err) {
		t.Fatalf("INVALID fresh-root fixture: board already exists or cannot be checked: %v", err)
	}

	events := gatherOwnerEyeNotificationEvents(nil)
	if len(events) != 0 {
		t.Errorf("empty private input produced %d events, want 0", len(events))
	}
	if got := ownerEyeNotificationBudget(events, nil, time.Now()); got.Status != ownereye.StatusPass {
		t.Errorf("empty private input budget=%s, want pass", got.Status)
	}
	if _, err := os.Lstat(boardDir); err == nil {
		t.Error("READ_ONLY_BOARD_CREATED: notification gathering created an absent board directory although board messages cannot notify")
	} else if !os.IsNotExist(err) {
		t.Fatalf("INVALID board postcondition: %v", err)
	}
}

func TestOwnerEyeNotificationGatherIgnoresSeededBoard(t *testing.T) {
	ownerEyeEligibilityFixture(t)
	ownerEyeEligibilityBoard(t) // Creates and verifies exactly 100 synthetic rows.
	logPath := filepath.Join(os.Getenv("COMMANDEM_HOME"), "board", "board.jsonl")
	before, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("INVALID seeded-board fixture: %v", err)
	}

	events := gatherOwnerEyeNotificationEvents(nil)
	if len(events) != 0 {
		t.Errorf("100 ineligible board rows produced %d events, want 0", len(events))
	}
	if got := ownerEyeNotificationBudget(events, nil, time.Now()); got.Status != ownereye.StatusPass {
		t.Errorf("ineligible board budget=%s, want pass", got.Status)
	}
	after, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("seeded-board postcondition: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Error("notification gathering changed the synthetic board log")
	}
}

func TestOwnerEyeNotificationGatherPreservesInputs(t *testing.T) {
	now := time.Date(2026, time.October, 23, 12, 0, 0, 0, time.UTC)
	at := now.Add(-time.Minute)
	for _, tc := range []struct {
		name         string
		inboxCount   int
		inboxNotify  bool
		activityFail int
		activityOK   int
		neutral      bool
		wantStatus   ownereye.Status
		wantFindings int
	}{
		{name: "empty", wantStatus: ownereye.StatusPass},
		{name: "eligible_approvals_at_budget", inboxCount: 10, inboxNotify: true, wantStatus: ownereye.StatusPass, wantFindings: 1},
		{name: "eligible_approvals_over_budget", inboxCount: 11, inboxNotify: true, wantStatus: ownereye.StatusFail, wantFindings: 1},
		{name: "ineligible_approvals", inboxCount: 11, wantStatus: ownereye.StatusPass},
		{name: "failing_checks_at_budget", activityFail: 5, wantStatus: ownereye.StatusPass, wantFindings: 1},
		{name: "failing_checks_over_budget", activityFail: 6, wantStatus: ownereye.StatusFail, wantFindings: 1},
		{name: "successful_and_neutral_activity", activityOK: 6, neutral: true, wantStatus: ownereye.StatusPass},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ownerEyeEligibilityFixture(t)
			var surfaces []ownerEyeSurface
			var want []ownereye.NotificationEvent
			appendSurface := func(name string, payload any) {
				t.Helper()
				raw, err := json.Marshal(payload)
				if err != nil {
					t.Fatalf("INVALID synthetic %s wire: %v", name, err)
				}
				surfaces = append(surfaces, ownerEyeSurface{name: name, raw: raw})
			}
			if tc.inboxCount > 0 {
				var rows []map[string]any
				for i := 0; i < tc.inboxCount; i++ {
					title := fmt.Sprintf("approval %03d", i)
					rows = append(rows, map[string]any{"kind": "approval", "project": "fixture-project", "title": title, "created": at, "notify": tc.inboxNotify})
					if tc.inboxNotify {
						want = append(want, ownereye.NotificationEvent{Source: "inbox", Kind: "approval", Project: "fixture-project", Title: title, At: at})
					}
				}
				appendSurface("inbox", map[string]any{"total": len(rows), "items": rows})
			}
			if tc.activityFail+tc.activityOK > 0 || tc.neutral {
				var rows []map[string]any
				for i := 0; i < tc.activityFail+tc.activityOK; i++ {
					ok := i >= tc.activityFail
					title := fmt.Sprintf("check %03d", i)
					rows = append(rows, map[string]any{"kind": "check", "project": "fixture-project", "title": title, "ts": at, "ok": ok})
					if !ok {
						want = append(want, ownereye.NotificationEvent{Source: "activity", Kind: "check_fail", Project: "fixture-project", Title: title, At: at})
					}
				}
				if tc.neutral {
					rows = append(rows, map[string]any{"kind": "check", "project": "fixture-project", "title": "neutral check", "ts": at})
				}
				appendSurface("activity", map[string]any{"count": len(rows), "events": rows})
			}

			gotEvents := gatherOwnerEyeNotificationEvents(surfaces)
			if !reflect.DeepEqual(gotEvents, want) {
				t.Fatalf("gathered input tuples differ: got %+v, want %+v", gotEvents, want)
			}
			gotBudget := ownerEyeNotificationBudget(gotEvents, surfaces, now)
			if gotBudget.Status != tc.wantStatus || len(gotBudget.Findings) != tc.wantFindings {
				t.Errorf("budget status=%s findings=%d, want %s/%d: %+v", gotBudget.Status, len(gotBudget.Findings), tc.wantStatus, tc.wantFindings, gotBudget)
			}
		})
	}
}
