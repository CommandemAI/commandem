package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/spf13/cobra"
)

func executeCLIUpdatePlans(ctx context.Context, plans []cliUpdatePlan, automatic, yes, dryRun bool, input io.Reader, out io.Writer, deps cliUpdateDependencies) ([]cliUpdateReceipt, int) {
	if len(plans) == 0 {
		return nil, 0
	}
	if !dryRun && !cliUpdateCallerAllowed() {
		return []cliUpdateReceipt{{State: "refused", Reason: "unattended_or_plugin_caller"}}, 1
	}
	if !dryRun && !automatic && !yes {
		fmt.Fprint(out, "Run the listed software updates? [y/N] ")
		line, _ := bufio.NewReader(input).ReadString('\n')
		if answer := strings.ToLower(strings.TrimSpace(line)); answer != "y" && answer != "yes" {
			return []cliUpdateReceipt{{State: "cancelled", Reason: "confirmation_not_given"}}, 0
		}
	}
	var results []cliUpdateReceipt
	code := 0
	for _, plan := range plans {
		if dryRun {
			results = append(results, cliUpdateReceipt{Plan: plan, State: "planned", Reason: plan.Reason})
			continue
		}
		result := applyCLIUpdate(ctx, plan, automatic, deps)
		results = append(results, result)
		if result.State == "failed" || result.State == "post_check_failed" || result.State == "refused" || (!automatic && result.State == "deferred") {
			code = 1
		}
	}
	return results, code
}

func runCLITrackingAndUpdates(cmd *cobra.Command, args []string, tracking cliTrackingDependencies, updateDeps func(bool) cliUpdateDependencies, readPolicy func() (cliupdate.AutoUpdatePolicy, error), readLast func() map[string]cliUpdateHistoryStatus, notifyFn func(string, string) error) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	notify, _ := cmd.Flags().GetBool("notify")
	update, _ := cmd.Flags().GetBool("update")
	yes, _ := cmd.Flags().GetBool("yes")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	out := cmd.OutOrStdout()
	diagnostics := cmd.ErrOrStderr()
	reports, err := collectCLITrackingReports(cmd.Context(), args, tracking)
	if err != nil {
		if jsonOut {
			_ = json.NewEncoder(out).Encode(map[string]any{"error": err.Error()})
		} else {
			fmt.Fprintln(diagnostics, "commandem:", err)
		}
		return 2
	}
	policy, policyErr := readPolicy()
	autoState := "off"
	if policyErr != nil {
		autoState = "policy_unknown_no_updates"
	} else if policy.Enabled {
		autoState = "enabled_for_daily_notify"
	}
	automatic := notify && policyErr == nil && policy.Enabled && !update && !dryRun
	var plans []cliUpdatePlan
	var attempts []cliUpdateReceipt
	code := 0
	if update || dryRun || automatic {
		selected := reports
		if automatic {
			selected = nil
			for _, report := range reports {
				if autoUpdateSelected(policy, report.Name) {
					selected = append(selected, report)
				}
			}
		}
		planNames := args
		if automatic {
			planNames = nil
		}
		plans, err = collectCLIUpdatePlans(selected, planNames, tracking.Install)
		if err != nil {
			fmt.Fprintln(diagnostics, "commandem:", err)
			return 2
		}
		deps := updateDeps(automatic)
		if jsonOut {
			if update && !yes && !dryRun && len(plans) > 0 {
				for _, plan := range plans {
					fmt.Fprintln(diagnostics, plan.Name+": "+plan.Reason)
					if len(plan.Command) > 0 {
						fmt.Fprintln(diagnostics, "  "+formatCLICommand(plan.Command))
					}
					if len(plan.Rollback) > 0 {
						fmt.Fprintln(diagnostics, "  Rollback: "+formatCLICommand(plan.Rollback))
					}
				}
			}
			attempts, code = executeCLIUpdatePlans(cmd.Context(), plans, automatic, yes, dryRun, cmd.InOrStdin(), diagnostics, deps)
		} else {
			printCLITrackingReports(out, reports)
			for _, plan := range plans {
				fmt.Fprintf(out, "  %s: %s -> %s (%s)\n", plan.Name, plan.Before, plan.Target, plan.Reason)
				if len(plan.Command) > 0 {
					fmt.Fprintln(out, "    "+formatCLICommand(plan.Command))
				}
				if len(plan.Rollback) > 0 {
					fmt.Fprintln(out, "    Rollback: "+formatCLICommand(plan.Rollback))
				}
			}
			attempts, code = executeCLIUpdatePlans(cmd.Context(), plans, automatic, yes, dryRun, cmd.InOrStdin(), out, deps)
		}
	}
	notificationStatus := "not_requested"
	if notify && !dryRun {
		covered := map[string]bool{}
		for _, attempt := range attempts {
			covered[attempt.Plan.Name] = true
		}
		// Like the lag record, state is written only by the daily --notify job;
		// a plain `clis` stays read-only.
		if tracking.RecordInstalled != nil {
			tracking.RecordInstalled(reports)
		}
		var drift []string
		if tracking.RecordLag != nil {
			if err := tracking.RecordLag(reports, covered); err != nil {
				fmt.Fprintln(diagnostics, "commandem: could not record CLI lag for Lookout:", err)
			}
		}

		for _, report := range reports {
			if covered[report.Name] {
				continue
			}
			if report.Behind {
				drift = append(drift, report.Name+" "+report.Installed+" -> "+report.Latest)
			} else if report.Status == "degraded" || report.Status == "unknown" {
				drift = append(drift, report.Name+": "+report.Status)
			}
		}
		statePath := cliHealthStatePath()
		last := readCLIHealthNotified(statePath)
		switch {
		case len(drift) == 0:
			notificationStatus = "no_unreported_health_issue"
			// Resolved: stay quiet, but forget the set so a recurrence notifies.
			if len(last) > 0 {
				writeCLIHealthNotified(statePath, nil)
			}
		case !cliHealthHasNewItem(last, drift):
			// Same state, or only resolutions since the last notification.
			notificationStatus = "unchanged_since_last_notification"
			if len(drift) != len(last) {
				writeCLIHealthNotified(statePath, drift)
			}
		default:
			notificationStatus = "adapter_accepted"
			if notifyFn("CLI health", strings.Join(drift, "; ")) != nil {
				notificationStatus = "submission_failed"
				code = 1
			} else {
				writeCLIHealthNotified(statePath, drift)
			}
		}
	}
	if jsonOut {
		_ = json.NewEncoder(out).Encode(map[string]any{"clis": reports, "auto_update_state": autoState, "update_plan": plans, "updates": attempts, "last_updates": readLast(), "notification_status": notificationStatus})
	} else {
		if !(update || dryRun || automatic) {
			printCLITrackingReports(out, reports)
		}
		fmt.Fprintln(out, "Auto-update: "+autoState+".")
		if notify && !dryRun {
			fmt.Fprintln(out, "Health notification: "+notificationStatus+".")
		}
		for _, attempt := range attempts {
			fmt.Fprintf(out, "  %s: %s (%s)\n", attempt.Plan.Name, attempt.State, attempt.Reason)
			fmt.Fprintln(out, "    Notification: "+attempt.NotificationStatus)
			if attempt.RollbackRecommended && len(attempt.Plan.Rollback) > 0 {
				fmt.Fprintln(out, "    Recommended rollback: "+formatCLICommand(attempt.Plan.Rollback))
			}
		}
	}

	return code
}

func printCLITrackingReports(out io.Writer, reports []cliReport) {
	fmt.Fprintln(out, "Agent CLI versions (official channels; no model canaries):")
	for _, r := range reports {
		line := "  " + r.Name + ": " + orDash(r.Installed) + " (" + r.Status + ")"
		if r.SupportState != "" {
			line = "  " + r.Name + ": " + orDash(r.Installed) + " (" + r.Status + ", " + r.SupportState + ")"
		}
		if r.Latest != "" {
			line += "; " + r.LatestChannel + " " + r.Latest
		}
		fmt.Fprintln(out, line)
		if r.SupportState != "" && r.SupportState != "supported" {
			fmt.Fprintln(out, "    support: "+r.SupportState+"; "+r.SupportReason)
		}
		if r.LatestSupport == "waiting_for_update" {
			fmt.Fprintln(out, "    latest "+r.Latest+" is available, waiting for a Commandem update (not installed by --update)")
		}
		if r.Note != "" {
			fmt.Fprintln(out, "    "+r.Note)
		}
		if r.LatestReason != "" {
			fmt.Fprintln(out, "    "+r.LatestReason)
		}
	}
}
