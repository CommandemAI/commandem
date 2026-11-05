package main

import "testing"

func TestAntigravitySkippedUpdateDisclosesSelfUpdate(t *testing.T) {
	report := cliReport{Name: "antigravity", Installed: "1.4.9", Latest: "1.5.1"}
	plan := buildCLIUpdatePlan(report, cliInstall{Method: "unknown"})
	want := "owning_package_manager_unknown_cli_self_updates_not_owned_by_commandem"
	if plan.Reason != want || plan.AutoEligible || len(plan.Command) != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	other := buildCLIUpdatePlan(cliReport{Name: "gemini", Installed: "0.66.0", Latest: "0.67.0"}, cliInstall{Method: "unknown"})
	if other.Reason != "owning_package_manager_unknown" {
		t.Fatalf("non-self-updating CLI reason changed: %q", other.Reason)
	}
}
