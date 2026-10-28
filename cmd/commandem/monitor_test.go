package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestProjectHasMonitoring(t *testing.T) {
	cases := []struct {
		name string
		cfg  registry.ProjectConfig
		want bool
	}{
		{"none", registry.ProjectConfig{Name: "p"}, false},
		{"legacy health_url", registry.ProjectConfig{Name: "p", HealthURL: "https://x"}, true},
		{"legacy check", registry.ProjectConfig{Name: "p", Checks: []registry.CheckSpec{{URL: "https://x"}}}, true},
		{"env with health_url", registry.ProjectConfig{Name: "p", Environments: []registry.Environment{
			{Name: "staging", HealthURL: "https://staging"},
		}}, true},
		{"env with no checks at all", registry.ProjectConfig{Name: "p", Environments: []registry.Environment{
			{Name: "staging", DeployCommand: "echo x"},
		}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := projectHasMonitoring(tc.cfg); got != tc.want {
				t.Errorf("projectHasMonitoring = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestProjectMonitorsFor_Legacy pins the back-compat invariant: a project
// with no declared [[environment]] blocks gets exactly one ProjectMonitor
// entry keyed by its PLAIN name -- byte-identical to before environments
// existed.
func TestProjectMonitorsFor_Legacy(t *testing.T) {
	cfg := registry.ProjectConfig{Name: "legacy", HealthURL: "https://x"}
	pms := projectMonitorsFor([]registry.ProjectConfig{cfg}, "")
	if len(pms) != 1 || pms[0].Name != "legacy" {
		t.Fatalf("projectMonitorsFor = %#v, want one entry keyed \"legacy\"", pms)
	}

	// An --env filter on a legacy (no-environments) project matches nothing.
	if pms := projectMonitorsFor([]registry.ProjectConfig{cfg}, "staging"); len(pms) != 0 {
		t.Errorf("--env staging on a legacy project should match nothing, got %#v", pms)
	}
}

// TestProjectMonitorsFor_Environments pins the namespacing + --env scoping
// contract for a project that HAS declared [[environment]] blocks.
func TestProjectMonitorsFor_Environments(t *testing.T) {
	cfg := registry.ProjectConfig{Name: "multi", Environments: []registry.Environment{
		{Name: "staging", HealthURL: "https://staging"},
		{Name: "production", HealthURL: "https://prod"},
		{Name: "qa", DeployCommand: "echo x"}, // no checks declared -- excluded
	}}

	all := projectMonitorsFor([]registry.ProjectConfig{cfg}, "")
	if len(all) != 2 {
		t.Fatalf("projectMonitorsFor (no filter) = %#v, want 2 (qa has no checks)", all)
	}
	wantKeys := map[string]bool{"multi:staging": true, "multi:production": true}
	for _, pm := range all {
		if !wantKeys[pm.Name] {
			t.Errorf("unexpected key %q", pm.Name)
		}
	}

	staging := projectMonitorsFor([]registry.ProjectConfig{cfg}, "staging")
	if len(staging) != 1 || staging[0].Name != "multi:staging" {
		t.Errorf("--env staging = %#v, want exactly multi:staging", staging)
	}

	// Case-insensitive.
	if got := projectMonitorsFor([]registry.ProjectConfig{cfg}, "STAGING"); len(got) != 1 {
		t.Errorf("--env STAGING should case-insensitively match, got %#v", got)
	}

	if got := projectMonitorsFor([]registry.ProjectConfig{cfg}, "nonexistent"); len(got) != 0 {
		t.Errorf("--env nonexistent should match nothing, got %#v", got)
	}
}
