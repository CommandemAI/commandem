package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agentsignin"
	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/support"
)

func cliUpdateCallerAllowed() bool {
	return os.Getenv("COMMANDEM_AGENT_RUN") != "1" && os.Getenv("COMMANDEM_PLUGIN") != "1"
}

func autoUpdateSelected(policy cliupdate.AutoUpdatePolicy, name string) bool {
	if !policy.Enabled {
		return false
	}
	if len(policy.Agents) == 0 {
		return true
	}
	for _, id := range policy.Agents {
		if id == name {
			return true
		}
	}
	return false
}

func defaultCLIUpdateDependencies(automatic bool) cliUpdateDependencies {
	var root string
	return cliUpdateDependencies{
		Before: func(ctx context.Context, p cliUpdatePlan) (string, error) {
			target, _ := clitracking.Lookup(p.Name)
			probe := probeCLIInstalledVersion(ctx, p.Name, resolveCLITrackingBinary(target), nil)
			if probe.State != "ok" {
				return "", errors.New("prior version unavailable")
			}
			return probe.Version, nil
		},
		Acquire: func(p cliUpdatePlan) (func() error, error) {
			if !cliUpdateCallerAllowed() {
				return nil, cliupdate.ErrMaintenanceUnknown
			}
			var err error
			root, err = cliupdate.PrepareMaintenanceRoot(support.Dir())
			if err != nil {
				return nil, err
			}
			lease, err := cliupdate.AcquireUpdate(root, p.Name)
			if err != nil {
				return nil, err
			}
			needsReview, _, historyErr := cliupdate.ReviewMaintenanceHistory(root, p.Name)
			if historyErr != nil {
				_ = lease.Close()
				return nil, errCLIUpdatePriorUnknown
			}
			if automatic && needsReview {
				_ = lease.Close()
				return nil, errCLIUpdatePriorReview
			}
			// A prior unclosed writer may belong to another agent. Releasing
			// global flock does not certify that writer's process group ended.
			for _, target := range clitracking.Registry() {
				if target.Binary == "" {
					continue
				}
				if err := cliupdate.CheckMaintenanceLaunchHistory(root, target.ID); err != nil {
					_ = lease.Close()
					return nil, errCLIUpdatePriorUnknown
				}
			}
			return lease.Close, nil
		},
		Identity: func(p cliUpdatePlan) (string, error) {
			current := resolveCLIInstall(p.Name)
			if current.Entry != p.installation.Entry || current.Path != p.installation.Path || !reflect.DeepEqual(current.Command, p.installation.Command) {
				return "", errors.New("install route changed")
			}
			return fingerprintCLIInstall(p.installation)
		},
		Activity: func(ctx context.Context, p cliUpdatePlan) cliupdate.ActivityEvidence {
			if !cliUpdateCallerAllowed() {
				return cliupdate.ActivityEvidence{Reason: "unattended_or_plugin_caller"}
			}
			if automatic {
				policy, err := cliupdate.ReadAutoUpdatePolicy(support.InspectionPath("settings.toml"))
				if err != nil || !autoUpdateSelected(policy, p.Name) {
					return cliupdate.ActivityEvidence{Reason: "auto_update_consent_missing_or_changed"}
				}
			}
			if automatic {
				needsReview, _, err := cliupdate.ReviewMaintenanceHistory(root, p.Name)
				if err != nil {
					return cliupdate.ActivityEvidence{Reason: "previous_update_receipt_unknown"}
				}
				if needsReview {
					return cliupdate.ActivityEvidence{Reason: "previous_update_requires_manual_review"}
				}
			}

			managed := cliupdate.ReadAgentsActivity(support.InspectionPath("agents.json"), p.Name)
			if managed.State != cliupdate.ObservedIdle {
				return managed
			}
			processes := collectCLIUpdateProcessCensus(ctx, p.Name, p.installation.Path)
			processes.Coverage.AgentsStore = managed.Coverage.AgentsStore
			return processes
		},
		Run: func(ctx context.Context, p cliUpdatePlan) cliUpdateProcessResult {
			if !cliUpdateCallerAllowed() {
				return cliUpdateProcessResult{Reason: "unattended_or_plugin_caller", ClosureVerified: true}
			}
			return runCLIUpdateProcessResult(ctx, p.Name, p.Command)
		},
		Post: postCLIUpdateChecks,
		Save: func(r cliUpdateReceipt) error {
			if r.Reason == "previous_update_requires_manual_review" || r.Reason == "previous_update_receipt_unknown" {
				return nil
			} // preserve the unresolved attempt
			data, err := json.Marshal(r)
			if err != nil {
				return err
			}
			return cliupdate.WriteMaintenanceRecord(root, r.Plan.Name, data)
		},
		Notify: func(r cliUpdateReceipt) error {
			title := "Agent CLI update"
			body := r.Plan.Name + ": " + r.State + " (" + r.Reason + ")"
			if r.RollbackRecommended {
				body += ". Review the recorded rollback command before using it."
			}
			return notifyCLIHealth(title, body)
		},
		Now: time.Now,
	}
}

// Keep process argv out of logs and receipts. A conservative interpreter or
// incomplete census causes deferral; this never manufactures global idle.
type cliCensusBuffer struct {
	bytes.Buffer
	cancel   context.CancelFunc
	overflow bool
}

func (b *cliCensusBuffer) Write(p []byte) (int, error) {
	if len(p) > 4<<20-b.Len() {
		b.overflow = true
		b.cancel()
		return 0, io.ErrShortBuffer
	}
	return b.Buffer.Write(p)
}

func parseCLIUpdateProcessCensus(data []byte, selfPID, probePID int) ([]cliupdate.ProcessRow, bool) {
	var rows []cliupdate.ProcessRow
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		line = strings.TrimSpace(line)
		cut := strings.IndexFunc(line, unicode.IsSpace)
		if cut <= 0 {
			return nil, false
		}
		pid, err := strconv.Atoi(line[:cut])
		if err != nil || pid <= 0 {
			return nil, false
		}
		if pid == selfPID || pid == probePID {
			continue
		}
		executable := strings.TrimSpace(line[cut:])
		if executable == "" {
			return nil, false
		}
		rows = append(rows, cliupdate.ProcessRow{PID: pid, Executable: executable})
	}
	return rows, len(rows) > 0
}

func collectCLIUpdateProcessCensus(parent context.Context, agent, binary string) cliupdate.ActivityEvidence {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	output := &cliCensusBuffer{cancel: cancel}
	cmd := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,comm=")
	cmd.Stdout, cmd.Stderr = output, io.Discard
	cmd.WaitDelay = 100 * time.Millisecond
	if cmd.Run() != nil || output.overflow || ctx.Err() != nil {
		return cliupdate.ActivityEvidence{Reason: "process_census_unavailable"}
	}
	rows, complete := parseCLIUpdateProcessCensus(output.Bytes(), os.Getpid(), cmd.Process.Pid)
	return cliupdate.AssessProcessRows(agent, binary, rows, complete)
}

func postCLIUpdateChecks(ctx context.Context, p cliUpdatePlan) (string, string, string) {
	target, ok := clitracking.Lookup(p.Name)
	if !ok {
		return "", "unknown", "unknown_agent"
	}
	current := resolveCLIInstall(p.Name)
	if !sameCLIInstallRoute(p.installation, current) {
		return "", "unknown", "updated_install_route_changed"
	}
	binary := resolveCLITrackingBinary(target)
	version := probeCLIInstalledVersion(ctx, p.Name, binary, nil)
	if version.State != "ok" {
		return "", "unknown", "updated_version_unconfirmed"
	}
	if version.Version != p.Target {
		return version.Version, "not_checked", "updated_version_does_not_match_plan"
	}
	if help := probeCLIHelpSmoke(ctx, p.Name, binary, nil); help.State != "ok" {
		return version.Version, "not_checked", "help_contract_unconfirmed"
	}
	// Native checks reuse the existing profile-aware setup collector. No login,
	// account switch, model catalog fetch, prompt or paid canary is attempted.
	if p.Name == "claude" || p.Name == "codex" {
		report, err := collectSetupAgentInventory(ctx, p.Name)
		if err != nil || !setupAgentReportCurrent(report) {
			return version.Version, "unknown", "account_check_unconfirmed"
		}
		found := false
		for _, item := range report.Items {
			if item.Kind != "agent" || item.Vendor != p.Name {
				continue
			}
			found = true
			if item.State != "ok" && item.State != "not_used" {
				return version.Version, "unknown_or_not_ready", "account_check_not_ready"
			}
		}
		if !found {
			return version.Version, "unknown", "account_check_unconfirmed"
		}
		return version.Version, "profile_status_observed", ""
	}
	if p.Name == "grok" {
		status := agentaccount.GrokStatus("")
		if status.LoggedIn != nil && *status.LoggedIn {
			return version.Version, "credential_cache_present_only", ""
		}
		return version.Version, "credential_cache_absent_or_unknown", ""
	}
	if claim, ok := agentsignin.For(p.Name); ok {
		return version.Version, "no_free_native_status_" + string(claim.AccountCheck), ""
	}
	return version.Version, "no_free_native_status", ""
}

type cliUpdateHistoryStatus struct {
	Status  string            `json:"status"`
	Reason  string            `json:"reason,omitempty"`
	Receipt *cliUpdateReceipt `json:"receipt,omitempty"`
}

func readCLILastUpdates() map[string]cliUpdateHistoryStatus {
	base := support.InspectionPath()
	if base == "" {
		return readCLILastUpdatesAt("")
	}
	return readCLILastUpdatesAt(filepath.Join(base, "cli-maintenance"))
}

func readCLILastUpdatesAt(root string) map[string]cliUpdateHistoryStatus {
	out := map[string]cliUpdateHistoryStatus{}
	for _, target := range clitracking.Registry() {
		if target.Binary == "" {
			continue
		}
		status := cliUpdateHistoryStatus{Status: "missing", Reason: "no_recorded_update"}
		if !filepath.IsAbs(root) {
			out[target.ID] = cliUpdateHistoryStatus{Status: "unknown", Reason: "maintenance_history_unreadable_or_invalid"}
			continue
		}
		if _, _, err := cliupdate.ReviewMaintenanceHistory(root, target.ID); err != nil {
			if _, statErr := os.Lstat(root); os.IsNotExist(statErr) {
			} else {
				status.Status, status.Reason = "unknown", "maintenance_history_unreadable_or_invalid"
			}
		} else if data, err := cliupdate.ReadMaintenanceRecord(root, target.ID); err == nil {
			var receipt cliUpdateReceipt
			if json.Unmarshal(data, &receipt) != nil {
				status.Status, status.Reason = "unknown", "maintenance_history_unreadable_or_invalid"
			} else {
				status.Status, status.Reason, status.Receipt = "recorded", "", &receipt
			}
		} else if !errors.Is(err, cliupdate.ErrMaintenanceRecordMissing) {
			status.Status, status.Reason = "unknown", "maintenance_history_unreadable_or_invalid"
		}
		out[target.ID] = status
	}
	return out
}

// Submission is bounded and audited; adapter acceptance is not proof of display.
func notifyCLIHealth(title, body string) error {
	err := sendOwnedNotification(context.Background(), title, body)
	interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), "cli-health", notificationSurface(), err)
	return err
}
