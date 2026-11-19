package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/cliupdate"
)

func updateEngineFake(t *testing.T) (cliUpdatePlan, cliUpdateDependencies, *int) {
	t.Helper()
	calls := new(int)
	plan := cliUpdatePlan{Name: "codex", Before: "1.2.3", Target: "1.2.4", Command: []string{"/fake/npm", "install", "@openai/codex@1.2.4"}, Rollback: []string{"/fake/npm", "install", "@openai/codex@1.2.3"}, AutoEligible: true, installation: cliInstall{Fingerprint: "same-install"}}
	held := false
	deps := cliUpdateDependencies{
		Before: func(context.Context, cliUpdatePlan) (string, error) { return "1.2.3", nil },
		Acquire: func(cliUpdatePlan) (func() error, error) {
			held = true
			return func() error { held = false; return nil }, nil
		},
		Identity: func(cliUpdatePlan) (string, error) { return "same-install", nil },
		Activity: func(context.Context, cliUpdatePlan) cliupdate.ActivityEvidence {
			return cliupdate.ActivityEvidence{State: cliupdate.ObservedIdle, Coverage: cliupdate.ActivityCoverage{AgentsStore: true, Processes: true}}
		},
		Run: func(context.Context, cliUpdatePlan) cliUpdateProcessResult {
			if !held {
				t.Fatal("writer outside maintenance lease")
			}
			*calls++
			return cliUpdateProcessResult{ClosureVerified: true}
		},
		Post: func(context.Context, cliUpdatePlan) (string, string, string) {
			if !held {
				t.Fatal("postcheck outside maintenance lease")
			}
			return "1.2.4", "not_checked", ""
		},
		Save: func(cliUpdateReceipt) error { return nil }, Notify: func(cliUpdateReceipt) error { return nil }, Now: time.Now,
	}
	return plan, deps, calls
}

func TestCLIUpdateEngineHealthyAndPriorReceipt(t *testing.T) {
	plan, deps, calls := updateEngineFake(t)
	durablePrior := false
	oldRun := deps.Run
	deps.Save = func(r cliUpdateReceipt) error {
		if r.State == "updating" {
			durablePrior = r.Plan.Before == "1.2.3" && len(r.Plan.Rollback) > 0
		}
		return nil
	}
	deps.Run = func(ctx context.Context, p cliUpdatePlan) cliUpdateProcessResult {
		if !durablePrior {
			t.Fatal("manager before prior/rollback receipt")
		}
		return oldRun(ctx, p)
	}
	got := applyCLIUpdate(context.Background(), plan, true, deps)
	if got.State != "updated" || *calls != 1 || got.After != "1.2.4" {
		t.Fatalf("receipt=%+v writes=%d", got, *calls)
	}
}

func TestCLIUpdateEngineRefusesBeforeWriter(t *testing.T) {
	for _, which := range []string{"busy_lock", "unknown_lock", "busy_activity", "unknown_activity", "incomplete_coverage", "late_busy", "identity_changed", "plan_identity_changed", "identity_unknown", "prior_unwritable", "no_rollback", "cancelled"} {
		t.Run(which, func(t *testing.T) {
			plan, deps, calls := updateEngineFake(t)
			ctx := context.Background()
			switch which {
			case "busy_lock":
				deps.Acquire = func(cliUpdatePlan) (func() error, error) { return nil, cliupdate.ErrMaintenanceBusy }
			case "unknown_lock":
				deps.Acquire = func(cliUpdatePlan) (func() error, error) { return nil, cliupdate.ErrMaintenanceUnknown }
			case "busy_activity":
				deps.Activity = func(context.Context, cliUpdatePlan) cliupdate.ActivityEvidence {
					return cliupdate.ActivityEvidence{State: cliupdate.Busy, Reason: "selected_agent_process_observed"}
				}
			case "unknown_activity":
				deps.Activity = func(context.Context, cliUpdatePlan) cliupdate.ActivityEvidence {
					return cliupdate.ActivityEvidence{Reason: "process_census_incomplete"}
				}
			case "incomplete_coverage":
				deps.Activity = func(context.Context, cliUpdatePlan) cliupdate.ActivityEvidence {
					return cliupdate.ActivityEvidence{State: cliupdate.ObservedIdle}
				}
			case "late_busy":
				n := 0
				orig := deps.Activity
				deps.Activity = func(ctx context.Context, p cliUpdatePlan) cliupdate.ActivityEvidence {
					n++
					if n == 2 {
						return cliupdate.ActivityEvidence{State: cliupdate.Busy, Reason: "selected_agent_process_observed"}
					}
					return orig(ctx, p)
				}
			case "identity_changed":
				n := 0
				deps.Identity = func(cliUpdatePlan) (string, error) {
					n++
					if n == 1 {
						return "first", nil
					}
					return "replacement", nil
				}
			case "plan_identity_changed":
				plan.installation.Fingerprint = "original-tracked-install"
			case "identity_unknown":
				deps.Identity = func(cliUpdatePlan) (string, error) { return "", errors.New("unknown") }
			case "prior_unwritable":
				deps.Save = func(cliUpdateReceipt) error { return errors.New("private test refusal") }
			case "no_rollback":
				plan.AutoEligible = false
			case "cancelled":
				c, cancel := context.WithCancel(ctx)
				cancel()
				ctx = c
			}
			got := applyCLIUpdate(ctx, plan, true, deps)
			if *calls != 0 || got.State == "updated" {
				t.Fatalf("refusal wrote: %+v writes=%d", got, *calls)
			}
		})
	}
}

func TestCLIUpdateEnginePostFailureNeverSuccess(t *testing.T) {
	for _, which := range []string{"manager_failed", "manager_timed_out", "help_contract_failed", "version_mismatch", "account_check_failed"} {
		t.Run(which, func(t *testing.T) {
			plan, deps, calls := updateEngineFake(t)
			if which == "manager_failed" || which == "manager_timed_out" {
				deps.Run = func(context.Context, cliUpdatePlan) cliUpdateProcessResult {
					*calls++
					return cliUpdateProcessResult{Reason: which, ClosureVerified: true}
				}
			} else {
				deps.Post = func(context.Context, cliUpdatePlan) (string, string, string) {
					if which == "version_mismatch" {
						return "1.2.3", "not_checked", ""
					}
					return "1.2.4", "unknown", which
				}
			}
			notified := false
			deps.Notify = func(r cliUpdateReceipt) error { notified = r.State != "updated" && r.RollbackRecommended; return nil }
			got := applyCLIUpdate(context.Background(), plan, true, deps)
			if got.State == "updated" || !got.RollbackRecommended || !notified || *calls != 1 {
				t.Fatalf("failure hidden: %+v writes=%d notify=%t", got, *calls, notified)
			}
		})
	}
}
