package main

import (
	"context"
	"testing"

	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/contract"
)

func compatFixture(t *testing.T, name string, verified ...contract.CLICompatEntry) contract.CLICompat {
	t.Helper()
	return contract.CLICompat{SchemaVersion: 1, CLIs: map[string]contract.CLICompatCLI{name: {Verified: verified}}}
}

func setCompat(t *testing.T, m contract.CLICompat) {
	t.Helper()
	old := cliCompatLoader
	cliCompatLoader = func() (contract.CLICompat, error) { return m, nil }
	t.Cleanup(func() { cliCompatLoader = old })
}

// Older tests use invented versions; they run against a manifest that declares
// every version of every CLI. The compat tests below replace it.
func init() {
	open := contract.CLICompat{SchemaVersion: 1, CLIs: map[string]contract.CLICompatCLI{}}
	for _, t := range clitracking.Registry() {
		open.CLIs[t.ID] = contract.CLICompatCLI{Verified: []contract.CLICompatEntry{{Version: "0.0.0", Through: "999.0.0", Date: "2026-12-12", Evidence: "test"}}}
	}
	cliCompatLoader = func() (contract.CLICompat, error) { return open, nil }
}

func TestCLIUpdateRefusesVersionOutsideManifest(t *testing.T) {
	setCompat(t, compatFixture(t, "codex", contract.CLICompatEntry{Version: "1.2.2", Date: "2026-12-12", Evidence: "fixture"}))
	report := cliReport{Name: "codex", Installed: "1.2.2", Latest: "1.2.4", Behind: true}
	install := cliInstall{Method: "npm", Path: "/owner/lib/node_modules/@openai/codex/bin/codex.js", Command: []string{"/owner/bin/npm", "install", "-g", "@openai/codex@latest"}}
	plan := buildCLIUpdatePlan(report, install)
	if len(plan.Command) != 0 || plan.AutoEligible || plan.Reason == "pinned_same_prefix_npm_update" {
		t.Fatalf("update offered for a version the manifest does not declare: %+v", plan)
	}
	setCompat(t, compatFixture(t, "codex",
		contract.CLICompatEntry{Version: "1.2.2", Date: "2026-12-12", Evidence: "fixture"},
		contract.CLICompatEntry{Version: "1.2.4", Date: "2026-12-12", Evidence: "fixture"}))
	plan = buildCLIUpdatePlan(report, install)
	if len(plan.Command) == 0 || !plan.AutoEligible {
		t.Fatalf("declared version must still be offered: %+v", plan)
	}
}

func TestCLIReportShowsThreeSupportStates(t *testing.T) {
	setCompat(t, contract.CLICompat{SchemaVersion: 1, CLIs: map[string]contract.CLICompatCLI{
		"claude": {Verified: []contract.CLICompatEntry{{Version: "1.2.3", Date: "2026-12-12", Evidence: "fixture"}}},
		"codex":  {Verified: []contract.CLICompatEntry{{Version: "1.0.0", Date: "2026-12-12", Evidence: "fixture"}}},
		"gemini": {Verified: []contract.CLICompatEntry{{Version: "2.0.0", Date: "2026-12-12", Evidence: "fixture"}}},
	}})
	deps := trackingFakeDependencies()
	deps.Latest = func(context.Context, clitracking.Target) (clitracking.Latest, error) {
		return clitracking.Latest{Version: "9.9.9", SourceURL: "https://official.invalid/latest"}, nil
	}
	reports, err := collectCLITrackingReports(context.Background(), []string{"claude", "codex", "gemini"}, deps)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"claude": "supported", "codex": "newer", "gemini": "unverified"}
	for _, r := range reports {
		if r.SupportState != want[r.Name] {
			t.Fatalf("%s: support_state %q, want %q (installed %s)", r.Name, r.SupportState, want[r.Name], r.Installed)
		}
		if r.LatestSupport != "waiting_for_update" {
			t.Fatalf("%s: latest 9.9.9 must wait for a Commandem update, got %q", r.Name, r.LatestSupport)
		}
	}
}

func TestDoctorFlagsUnverifiedCLIAsHint(t *testing.T) {
	setCompat(t, compatFixture(t, "claude", contract.CLICompatEntry{Version: "9.0.0", Date: "2026-12-12", Evidence: "fixture"}))
	deps := trackingFakeDependencies()
	deps.Latest = func(context.Context, clitracking.Target) (clitracking.Latest, error) {
		return clitracking.Latest{}, context.Canceled
	}
	c, ok := cliCompatDependencyFrom(deps)
	if !ok || c.Status != depWarn || c.Required {
		t.Fatalf("want a non-required warning, got %+v ok=%v", c, ok)
	}
	setCompat(t, compatFixture(t, "claude", contract.CLICompatEntry{Version: "1.2.3", Through: "1.2.3", Date: "2026-12-12", Evidence: "fixture"}))
	open := contract.CLICompat{SchemaVersion: 1, CLIs: map[string]contract.CLICompatCLI{}}
	for _, tg := range clitracking.Registry() {
		open.CLIs[tg.ID] = contract.CLICompatCLI{Verified: []contract.CLICompatEntry{{Version: "1.2.3", Date: "d", Evidence: "e"}}}
	}
	setCompat(t, open)
	if _, ok := cliCompatDependencyFrom(deps); ok {
		t.Fatal("all supported must add no row")
	}
}
