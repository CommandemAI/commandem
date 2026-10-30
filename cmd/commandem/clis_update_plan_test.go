package main

import (
	"reflect"
	"testing"
)

func TestCLIUpdatePlanPinnedSamePrefixAndRollback(t *testing.T) {
	report := cliReport{Name: "codex", Installed: "1.2.3", Latest: "1.2.4", Behind: true}
	install := cliInstall{Method: "npm", Path: "/owner/lib/node_modules/@openai/codex/bin/codex.js", Command: []string{"/owner/bin/npm", "install", "-g", "@openai/codex@latest"}}
	got := buildCLIUpdatePlan(report, install)
	if !got.AutoEligible || !reflect.DeepEqual(got.Command, []string{"/owner/bin/npm", "install", "--global", "--prefix", "/owner", "@openai/codex@1.2.4"}) || !reflect.DeepEqual(got.Rollback, []string{"/owner/bin/npm", "install", "--global", "--prefix", "/owner", "@openai/codex@1.2.3"}) {
		t.Fatalf("plan=%+v", got)
	}
}

func TestCLIUpdatePlanRefusalOpposites(t *testing.T) {
	base := cliReport{Name: "codex", Installed: "1.2.3", Latest: "1.2.4", Behind: true}
	npm := cliInstall{Method: "npm", Command: []string{"/owner/bin/npm", "install", "-g", "@openai/codex@latest"}}
	for _, tc := range []struct {
		name    string
		report  cliReport
		install cliInstall
	}{
		{"unknown prior", cliReport{Name: "codex", Latest: "1.2.4"}, npm},
		{"unknown latest", cliReport{Name: "codex", Installed: "1.2.3"}, npm},
		{"wrong package", base, cliInstall{Method: "npm", Command: []string{"/owner/bin/npm", "install", "-g", "other@latest"}}},
		{"unowned npm", base, cliInstall{Method: "npm", Command: []string{"npm", "install", "-g", "@openai/codex@latest"}}},
		{"unknown manager", base, cliInstall{Method: "unknown"}},
		{"cask rollback unknown", base, cliInstall{Method: "brew", Command: []string{"/owner/bin/brew", "upgrade", "--cask", "codex"}}},
		{"native rollback unknown", base, cliInstall{Method: "native", Command: []string{"/owner/bin/codex", "update"}}},
		{"same version", cliReport{Name: "codex", Installed: "1.2.4", Latest: "1.2.4"}, npm},
		{"newer installed", cliReport{Name: "codex", Installed: "1.2.5", Latest: "1.2.4"}, npm},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := buildCLIUpdatePlan(tc.report, tc.install)
			if got.AutoEligible || len(got.Rollback) > 0 {
				t.Fatalf("unsupported plan armed: %+v", got)
			}
		})
	}
}
