package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/cliupdate"
)

func TestCLIUpdateReceiptsPreserveClosureAndNotificationFacts(t *testing.T) {
	for _, which := range []string{"healthy", "unresolved", "notify_failure", "initial_save_failure", "release_failure", "completion_save_failure"} {
		t.Run(which, func(t *testing.T) {
			plan, deps, calls := updateEngineFake(t)
			var saved cliUpdateReceipt
			saves := 0
			deps.Save = func(r cliUpdateReceipt) error {
				saves++
				if (which == "initial_save_failure" && saves == 1) || (which == "completion_save_failure" && saves == 2) {
					return errors.New("fixture refusal")
				}
				saved = r
				return nil
			}
			var notifiedState string
			deps.Notify = func(r cliUpdateReceipt) error { notifiedState = r.State; return nil }
			if which == "notify_failure" {
				deps.Notify = func(cliUpdateReceipt) error { return errors.New("adapter refused") }
			}
			if which == "unresolved" {
				deps.Run = func(context.Context, cliUpdatePlan) cliUpdateProcessResult {
					*calls++
					return cliUpdateProcessResult{Reason: "update_process_group_unresolved", PGID: 4321}
				}
			}
			if which == "release_failure" {
				deps.Acquire = func(cliUpdatePlan) (func() error, error) {
					return func() error { return errors.New("fixture release refusal") }, nil
				}
				deps.Run = func(context.Context, cliUpdatePlan) cliUpdateProcessResult {
					*calls++
					return cliUpdateProcessResult{ClosureVerified: true}
				}
				deps.Post = func(context.Context, cliUpdatePlan) (string, string, string) { return plan.Target, "fixture", "" }
			}
			got := applyCLIUpdate(context.Background(), plan, true, deps)
			switch which {
			case "healthy":
				if got.State != "updated" || !got.ClosureVerified || saved.State != "updated" {
					t.Fatalf("%+v saved=%+v", got, saved)
				}
			case "unresolved":
				if got.State != "failed" || got.ClosureVerified || saved.ProcessGroup != 4321 || saved.ClosureVerified {
					t.Fatalf("unresolved facts lost: %+v", got)
				}
			case "notify_failure":
				if got.NotificationStatus != "submission_failed" || saved.NotificationStatus != got.NotificationStatus {
					t.Fatalf("notification refusal hidden: %+v", got)
				}
			case "initial_save_failure":
				if *calls != 0 || !got.ClosureVerified || !saved.ClosureVerified || saved.ProcessGroup != 0 {
					t.Fatalf("no-start made unrecoverable hold: %+v", got)
				}
			case "completion_save_failure":
				if got.State != "failed" || notifiedState != "failed" || !got.RollbackRecommended {
					t.Fatalf("unqualified completion success notified: %+v notification=%q", got, notifiedState)
				}
			case "release_failure":
				if got.State != "failed" || got.Reason != "maintenance_release_unknown" {
					t.Fatalf("release refusal hidden: %+v", got)
				}
			}
			data, _ := json.Marshal(got)
			var fields map[string]json.RawMessage
			_ = json.Unmarshal(data, &fields)
			if fields["process_group"] == nil || fields["closure_verified"] == nil {
				t.Fatal("closure facts omitted")
			}
		})
	}
}

func TestCLIWorkflowAutoUnknownHealthNotificationAndRefusal(t *testing.T) {
	for _, failing := range []bool{false, true} {
		cmd, out, _ := cliWorkflowCommand(t, "json", "notify")
		_ = os.Remove(cliHealthStatePath()) // each case starts with no notified set
		tracking := workflowTracking()
		tracking.Latest = func(context.Context, clitracking.Target) (clitracking.Latest, error) {
			return clitracking.Latest{}, errors.New("offline fixture")
		}
		notifications := 0
		code := runCLITrackingAndUpdates(cmd, []string{"codex"}, tracking, func(bool) cliUpdateDependencies {
			_, d, c := updateEngineFake(t)
			d.Run = func(context.Context, cliUpdatePlan) cliUpdateProcessResult {
				*c++
				t.Fatal("unknown target wrote")
				return cliUpdateProcessResult{ClosureVerified: true}
			}
			return d
		}, func() (cliupdate.AutoUpdatePolicy, error) { return cliupdate.AutoUpdatePolicy{Enabled: true}, nil }, func() map[string]cliUpdateHistoryStatus { return nil }, func(string, string) error {
			notifications++
			if failing {
				return errors.New("fixture refusal")
			}
			return nil
		})
		doc := requireOneCLIJSONObject(t, out)
		wantCode := 0
		wantStatus := "adapter_accepted"
		if failing {
			wantCode = 1
			wantStatus = "submission_failed"
		}
		var status string
		_ = json.Unmarshal(doc["notification_status"], &status)
		if notifications != 1 || code != wantCode || status != wantStatus {
			t.Fatalf("notifications=%d exit=%d status=%q", notifications, code, status)
		}
	}
}

func TestCLIUpdateHistoryMissingInvalidAndRecordedRemainDistinct(t *testing.T) {
	base := filepath.Join(t.TempDir(), "support")
	root := filepath.Join(base, "cli-maintenance")
	if got := readCLILastUpdatesAt(root)["codex"]; got.Status != "missing" {
		t.Fatalf("missing: %+v", got)
	}
	var err error
	root, err = cliupdate.PrepareMaintenanceRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := cliupdate.WriteMaintenanceRecord(root, "codex", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if got := readCLILastUpdatesAt(root)["codex"]; got.Status != "unknown" {
		t.Fatalf("invalid: %+v", got)
	}
	now := time.Now().UTC()
	receipt := cliUpdateReceipt{Plan: cliUpdatePlan{Name: "codex", Before: "1.2.3", Target: "1.2.4"}, State: "failed", Reason: "fixture", StartedAt: now, EndedAt: now, ClosureVerified: true}
	data, _ := json.Marshal(receipt)
	if err := cliupdate.WriteMaintenanceRecord(root, "codex", data); err != nil {
		t.Fatal(err)
	}
	got := readCLILastUpdatesAt(root)["codex"]
	if got.Status != "recorded" || got.Receipt == nil || got.Receipt.State != "failed" {
		t.Fatalf("recorded: %+v", got)
	}
	after, _ := os.ReadFile(filepath.Join(root, "agent-codex.json"))
	if string(after) != string(data) {
		t.Fatal("read rewrote history")
	}
}
