package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/clitracking"
)

// Plans are observations, not permission to execute. The writer rechecks the
// install and live activity while holding the maintenance lease.
type cliUpdatePlan struct {
	Name         string   `json:"name"`
	Before       string   `json:"prior_version,omitempty"`
	Target       string   `json:"target_version,omitempty"`
	Method       string   `json:"method"`
	Command      []string `json:"command,omitempty"`
	Rollback     []string `json:"rollback_command,omitempty"`
	AutoEligible bool     `json:"auto_update_eligible"`
	Reason       string   `json:"reason"`
	installation cliInstall
}

func buildCLIUpdatePlan(report cliReport, install cliInstall) cliUpdatePlan {
	plan := cliUpdatePlan{Name: report.Name, Before: report.Installed, Target: report.Latest, Method: install.Method, installation: install, Reason: "installed_or_latest_version_unknown"}
	target, ok := clitracking.Lookup(report.Name)
	if !ok || target.ID != report.Name || target.Binary == "" {
		plan.Reason = "no_builtin_cli_maintenance"
		return plan
	}
	if _, err := clitracking.NormalizeVersion(report.Installed); err != nil {
		return plan
	}
	if _, err := clitracking.NormalizeVersion(report.Latest); err != nil {
		return plan
	}
	order, err := clitracking.CompareVersions(report.Latest, report.Installed)
	if err != nil {
		return plan
	}
	if order <= 0 {
		plan.Reason = "not_behind_selected_channel"
		return plan
	}
	// A version is installed only when this Commandem build declares it.
	if m, err := cliCompatLoader(); err != nil || !m.Allows(report.Name, report.Latest) {
		plan.Reason = "latest_not_declared_by_this_commandem_build_waiting_for_a_commandem_update"
		return plan
	}
	if install.Method == "unknown" || len(install.Command) == 0 {
		plan.Reason = "owning_package_manager_unknown"
		if report.Name == "antigravity" {
			// agy runs its own background updater (observed 2026-11-05: 1.4.9
			// became 1.5.1 within a minute of a "skipped" receipt). Commandem
			// does not own or drive that update, so a skipped receipt here does
			// not mean the installed version will stay put.
			plan.Reason = "owning_package_manager_unknown_cli_self_updates_not_owned_by_commandem"
		}
		return plan
	}
	if install.Method != "npm" {
		// Vendor-native and Homebrew updates retain their existing manual route.
		// No general pinned downgrade contract was verified for those managers.
		plan.Command = append([]string(nil), install.Command...)
		plan.Reason = "notify_only_pinned_rollback_unverified"
		return plan
	}
	if !filepath.IsAbs(install.Command[0]) || filepath.Base(install.Command[0]) != "npm" || target.LatestSource.Package == "" || target.LatestSource.Kind != clitracking.SourceNPM {
		plan.Reason = "owning_npm_or_package_unknown"
		return plan
	}
	expected := target.LatestSource.Package + "@latest"
	if install.Command[len(install.Command)-1] != expected {
		plan.Reason = "installed_package_does_not_match_agent"
		return plan
	}
	prefix := filepath.Dir(filepath.Dir(install.Command[0]))
	if prefix == "/" || prefix == "." {
		plan.Reason = "owning_npm_prefix_unknown"
		return plan
	}
	packageVersion := func(v string) []string {
		return []string{install.Command[0], "install", "--global", "--prefix", prefix, target.LatestSource.Package + "@" + v}
	}
	plan.Command = packageVersion(report.Latest)
	plan.Rollback = packageVersion(report.Installed)
	plan.AutoEligible = true
	plan.Reason = "pinned_same_prefix_npm_update"
	return plan
}

func collectCLIUpdatePlans(reports []cliReport, names []string, resolve func(string) cliInstall) ([]cliUpdatePlan, error) {
	selected := map[string]bool{}
	for _, name := range names {
		target, ok := clitracking.Lookup(name)
		if !ok || target.ID != name {
			return nil, fmt.Errorf("unknown maintenance target %q", name)
		}
		selected[name] = true
	}
	var plans []cliUpdatePlan
	for _, report := range reports {
		if len(names) > 0 && !selected[report.Name] {
			continue
		}
		if len(names) == 0 && !report.Behind {
			continue
		}
		delete(selected, report.Name)
		plans = append(plans, buildCLIUpdatePlan(report, resolve(report.Name)))
	}
	if len(selected) > 0 {
		return nil, fmt.Errorf("requested CLI has no tracking report")
	}
	return plans, nil
}

func formatCLICommand(argv []string) string {
	// Display only; execution always receives the original argv without a shell.
	parts := make([]string, len(argv))
	for i, arg := range argv {
		parts[i] = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
	}
	return strings.Join(parts, " ")
}
