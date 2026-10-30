package main

import (
	"context"
	"errors"
	"time"

	"github.com/CommandemAI/commandem/internal/cliupdate"
)

// Receipts contain authored state/reason codes and exact package-manager argv,
// never the package manager's output, process argv, task text or credentials.
var errCLIUpdatePriorReview = errors.New("previous update requires owner review")
var errCLIUpdatePriorUnknown = errors.New("previous update history unknown")

type cliUpdateReceipt struct {
	Plan                cliUpdatePlan `json:"plan"`
	State               string        `json:"state"`
	Reason              string        `json:"reason"`
	StartedAt           time.Time     `json:"started_at"`
	EndedAt             time.Time     `json:"ended_at,omitempty"`
	After               string        `json:"after_version,omitempty"`
	AccountStatus       string        `json:"account_status,omitempty"`
	ProcessGroup        int           `json:"process_group"`
	ClosureVerified     bool          `json:"closure_verified"`
	NotificationStatus  string        `json:"notification_status"`
	JournalError        bool          `json:"journal_error,omitempty"`
	RollbackRecommended bool          `json:"rollback_recommended"`
}

type cliUpdateDependencies struct {
	Before   func(context.Context, cliUpdatePlan) (string, error)
	Acquire  func(cliUpdatePlan) (func() error, error)
	Identity func(cliUpdatePlan) (string, error)
	Activity func(context.Context, cliUpdatePlan) cliupdate.ActivityEvidence
	Run      func(context.Context, cliUpdatePlan) cliUpdateProcessResult
	Post     func(context.Context, cliUpdatePlan) (version, account, reason string)
	Save     func(cliUpdateReceipt) error
	Notify   func(cliUpdateReceipt) error
	Now      func() time.Time
}

// applyCLIUpdate is shared by confirmed manual updates and explicitly enabled
// daily maintenance. A lease fences participating registered Commandem launches;
// the census remains an observation, not exclusion of external launches.
func applyCLIUpdate(ctx context.Context, plan cliUpdatePlan, automatic bool, deps cliUpdateDependencies) (result cliUpdateReceipt) {
	receipt := cliUpdateReceipt{Plan: plan, State: "refused", StartedAt: deps.Now().UTC(), ClosureVerified: true}
	leaseAcquired := false
	finish := func(state, reason string) cliUpdateReceipt {
		receipt.State, receipt.Reason, receipt.EndedAt = state, reason, deps.Now().UTC()
		receipt.NotificationStatus = "not_attempted"
		saved := false
		if leaseAcquired {
			if err := deps.Save(receipt); err != nil {
				receipt.JournalError = true
				if state == "updated" {
					receipt.State, receipt.Reason = "failed", "completion_receipt_unwritable"
					receipt.RollbackRecommended = true
				}
			} else {
				saved = true
			}
		}
		receipt.NotificationStatus = "adapter_accepted"
		if err := deps.Notify(receipt); err != nil {
			receipt.NotificationStatus = "submission_failed"
		}
		if saved {
			if err := deps.Save(receipt); err != nil {
				receipt.JournalError = true
			}
		}
		return receipt
	}
	if ctx.Err() != nil {
		return finish("cancelled", "request_cancelled")
	}
	if len(plan.Command) == 0 {
		return finish("skipped", plan.Reason)
	}
	if automatic && !plan.AutoEligible {
		return finish("skipped", "notify_only_pinned_rollback_unverified")
	}
	release, err := deps.Acquire(plan)
	if err != nil {
		if errors.Is(err, errCLIUpdatePriorReview) {
			return finish("deferred", "previous_update_requires_manual_review")
		}
		if errors.Is(err, errCLIUpdatePriorUnknown) {
			return finish("deferred", "previous_update_receipt_unknown")
		}
		if errors.Is(err, cliupdate.ErrMaintenanceBusy) {
			return finish("deferred", "maintenance_lock_busy")
		}
		return finish("deferred", "maintenance_lock_unknown")
	}
	leaseAcquired = true
	// The package-manager attempt and all postchecks stay inside the lease.
	defer func() {
		if err := release(); err != nil {
			result.State, result.Reason, result.EndedAt = "failed", "maintenance_release_unknown", deps.Now().UTC()
			result.RollbackRecommended = receipt.State == "updating" || receipt.State == "updated" || receipt.RollbackRecommended
			result.JournalError = true
			if deps.Notify(result) != nil {
				result.NotificationStatus = "submission_failed"
			}
		}
	}()
	identity, err := deps.Identity(plan)
	if err != nil || identity == "" || identity != plan.installation.Fingerprint {
		return finish("refused", "install_identity_unknown")
	}
	checkActivity := func() string {
		activity := deps.Activity(ctx, plan)
		if activity.State == cliupdate.ObservedIdle && activity.Coverage.AgentsStore && activity.Coverage.Processes {
			return ""
		}
		if activity.Reason != "" {
			return activity.Reason
		}
		return "activity_coverage_unknown"
	}
	if reason := checkActivity(); reason != "" {
		return finish("deferred", reason)
	}
	if deps.Before == nil {
		return finish("refused", "prior_version_probe_unavailable")
	}
	beforeVersion, beforeErr := deps.Before(ctx, plan)
	if beforeErr != nil || beforeVersion != plan.Before {
		return finish("refused", "installed_version_changed_since_plan")
	}
	// Refresh activity after the potentially slow version observation.
	if reason := checkActivity(); reason != "" {
		return finish("deferred", reason)
	}
	current, err := deps.Identity(plan)
	if err != nil || current != identity {
		return finish("refused", "install_identity_changed")
	}
	if ctx.Err() != nil {
		return finish("cancelled", "request_cancelled")
	}
	// Preserve prior version and exact rollback before the software writer.
	receipt.State, receipt.Reason = "updating", "confirmed_observed_idle"
	receipt.ClosureVerified = false
	if err := deps.Save(receipt); err != nil {
		receipt.ClosureVerified = true // Run has not started any writer.
		return finish("failed", "prior_version_receipt_unwritable")
	}
	process := deps.Run(ctx, plan)
	receipt.ProcessGroup, receipt.ClosureVerified = process.PGID, process.ClosureVerified
	if process.Reason != "" || !process.ClosureVerified {
		receipt.RollbackRecommended = true
		reason := process.Reason
		if reason == "" {
			reason = "update_process_group_unresolved"
		}
		return finish("failed", reason)
	}
	after, account, reason := deps.Post(ctx, plan)
	receipt.After, receipt.AccountStatus = after, account
	if reason != "" {
		receipt.RollbackRecommended = true
		return finish("post_check_failed", reason)
	}
	if after != plan.Target {
		receipt.RollbackRecommended = true
		return finish("post_check_failed", "updated_version_does_not_match_plan")
	}
	return finish("updated", "version_and_free_contract_checked")
}
