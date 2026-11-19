package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// The same visible, optional attachment flag must exist on every dispatch
// entry point. These are production constructors, not a test-only flag set.
func TestDispatchMissionFlagParity(t *testing.T) {
	root := newRootCmd()
	for _, verb := range []string{"enqueue", "autopilot", "orchestrate", "conduct"} {
		t.Run(verb, func(t *testing.T) {
			cmd, _, err := root.Find([]string{verb})
			if err != nil || cmd == nil {
				t.Fatalf("find %s: %v", verb, err)
			}
			flag := cmd.Flags().Lookup("mission")
			if flag == nil || flag.Value.Type() != "string" || flag.DefValue != "" || flag.Hidden {
				t.Fatalf("%s --mission must be a visible optional string: %#v", verb, flag)
			}
			if !strings.Contains(flag.Usage, "m-xxxxxxxx") || !strings.Contains(strings.ToLower(flag.Usage), "roadmap") {
				t.Fatalf("%s --mission usage must describe the durable roadmap reference: %q", verb, flag.Usage)
			}
		})
	}
}

func dispatchMissionPlanArgs(mode, projects string) []string {
	var args []string
	switch mode {
	case "task":
		args = []string{"orchestrate", "role-fixture", "--task", "inspect one label", "--task", "inspect another label"}
	case "goal":
		args = []string{"orchestrate", "--goal", "add a label", "--projects", projects}
	case "conduct":
		args = []string{"conduct", "add a label", "--projects", projects, "--assign", "role-fixture=add a label"}
	default:
		panic("unknown dispatch fixture mode")
	}
	return append(args, "--agent", "claude", "--model", "sonnet", "--force", "--json", "--read-only")
}

func dispatchMissionPlanFixture(t *testing.T) {
	t.Helper()
	roleFixture(t, "[[mission]]\nid = \"m-1234abcd\"\ntitle = \"Inspect labels\"\nstatus = \"now\"\n")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	fake := filepath.Join(t.TempDir(), "claude-fixture")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 97\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, registry.ManifestName), []byte("name = \"other-fixture\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "other-fixture", WorkingDir: other}); err != nil {
		t.Fatal(err)
	}
	old := routeRoleProvider
	t.Cleanup(func() { routeRoleProvider = old })
	routeRoleProvider = func(roleRow) (llm.Provider, error) {
		t.Fatal("Mission validation or the supplied simple plan reached a provider")
		return nil, nil
	}
}

func requireNoDispatchMissionEffects(t *testing.T) {
	t.Helper()
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if runs := store.ListRuns(); len(runs) != 0 {
		t.Fatalf("plan or refusal dispatched runs: %+v", runs)
	}
	receipts, err := agents.RecentReceipts(0)
	if err != nil || len(receipts) != 0 {
		t.Fatalf("plan or refusal wrote receipts: %+v, %v", receipts, err)
	}
}

// A valid attachment must survive admission on all three public paths;
// invalid references must fail in plan mode too, before any provider call.
func TestDispatchMissionRefPlans(t *testing.T) {
	for _, mode := range []string{"task", "goal", "conduct"} {
		t.Run(mode, func(t *testing.T) {
			cases := []struct {
				name, raw, diagnostic string
			}{
				{"canonical", "role-fixture@m-1234abcd", ""},
				{"legacy", "role-fixture#1", ""},
				{"without_flag", "", ""},
				{"dangling", "role-fixture@m-ffffffff", "does not resolve"},
				{"wrong_project", "other-fixture@m-1234abcd", "target project"},
				{"bare_id", "m-1234abcd", "BARE"},
				{"malformed", "not-a-ref", "--mission"},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					dispatchMissionPlanFixture(t)
					args := dispatchMissionPlanArgs(mode, "role-fixture")
					if tc.raw != "" {
						args = append(args, "--mission", tc.raw)
					}
					diagnostic := tc.diagnostic
					if diagnostic == "BARE" {
						// A bare id names the target project's own Mission: accepted on the
						// single-project --task path (resolveMissionChoice), still refused on
						// the multi-project paths that need the full reference.
						diagnostic = "--mission"
						if mode == "task" {
							diagnostic = ""
						}
					}
					code, out, diag := roleVerb(t, args...)
					if diagnostic == "" {
						if code != 0 || !json.Valid([]byte(out)) || !strings.Contains(out, `"dry_run": true`) {
							t.Fatalf("dry plan: exit=%d stdout=%q stderr=%q", code, out, diag)
						}
						var plan struct {
							MissionRef string `json:"mission_ref"`
						}
						if err := json.Unmarshal([]byte(out), &plan); err != nil {
							t.Fatal(err)
						}
						wantRef := ""
						if tc.raw != "" {
							wantRef = "role-fixture@m-1234abcd"
						}
						if plan.MissionRef != wantRef {
							t.Fatalf("dry plan mission_ref=%q, want canonical %q; stdout=%q", plan.MissionRef, wantRef, out)
						}
					} else if code != 2 || out != "" || !strings.Contains(diag, diagnostic) {
						t.Fatalf("expected Mission usage refusal %q: exit=%d stdout=%q stderr=%q", diagnostic, code, out, diag)
					}
					requireNoDispatchMissionEffects(t)
				})
			}
		})
	}
}

func TestDispatchMissionRefHumanPlan(t *testing.T) {
	for _, mode := range []string{"task", "goal", "conduct"} {
		t.Run(mode, func(t *testing.T) {
			dispatchMissionPlanFixture(t)
			var args []string
			for _, arg := range dispatchMissionPlanArgs(mode, "role-fixture") {
				if arg != "--json" {
					args = append(args, arg)
				}
			}
			args = append(args, "--mission", "role-fixture#1")
			code, out, diag := roleVerb(t, args...)
			if code != 0 || !strings.Contains(out, "role-fixture@m-1234abcd") {
				t.Fatalf("human plan must show the canonical Mission attachment: exit=%d stdout=%q stderr=%q", code, out, diag)
			}
			requireNoDispatchMissionEffects(t)
		})
	}
}

func TestDispatchMissionRefRefusesMultipleProjects(t *testing.T) {
	for _, mode := range []string{"goal", "conduct"} {
		t.Run(mode, func(t *testing.T) {
			dispatchMissionPlanFixture(t)
			args := append(dispatchMissionPlanArgs(mode, "role-fixture,other-fixture"), "--mission", "role-fixture@m-1234abcd")
			code, out, diag := roleVerb(t, args...)
			if code != 2 || out != "" || !strings.Contains(diag, "--mission") {
				t.Fatalf("multi-project Mission scope must be refused before planning: exit=%d stdout=%q stderr=%q", code, out, diag)
			}
			requireNoDispatchMissionEffects(t)
		})
	}
}

func TestDispatchMissionRefRefusesBeforeDetach(t *testing.T) {
	for _, mode := range []string{"task", "goal", "conduct"} {
		t.Run(mode, func(t *testing.T) {
			dispatchMissionPlanFixture(t)
			t.Setenv(detachedEnv, "")
			args := append(dispatchMissionPlanArgs(mode, "role-fixture"),
				"--mission", "role-fixture@m-ffffffff", "--execute", "--detach", "--yes")
			code, out, diag := roleVerb(t, args...)
			if code != 2 || out != "" || !strings.Contains(diag, "does not resolve") {
				t.Fatalf("dangling Mission must fail in the parent before detaching: exit=%d stdout=%q stderr=%q", code, out, diag)
			}
			logs, err := filepath.Glob(filepath.Join(support.LogDir(), "polaris-detached-*.log"))
			if err != nil || len(logs) != 0 {
				t.Fatalf("refusal reached detach log creation: logs=%v error=%v", logs, err)
			}
			requireNoDispatchMissionEffects(t)
		})
	}
}

// Public callers canonicalize at admission, but the shared core must preserve
// its own resolver's canonical result when a caller supplies a legacy default.
func TestDispatchMissionRefCoreCanonicalizesLegacy(t *testing.T) {
	f := newInitialRouteFixture(t)
	manifest := "name = \"SharedFixture\"\n[[mission]]\nid = \"m-1234abcd\"\ntitle = \"Inspect labels\"\nstatus = \"now\"\n"
	if err := os.WriteFile(filepath.Join(f.project.WorkingDir, registry.ManifestName), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	f.options.missionRef = "SharedFixture#1"
	results, _, runs := f.run(t, []projectAssignment{{proj: f.project, task: "initial-plain"}})
	witness := initialReadWitness(t, f, "initial-plain")
	const wantRef = "SharedFixture@m-1234abcd"
	if len(runs) != 1 || runs[0].MissionRef != wantRef || runs[0].RunID != witness.RunID || results[0].RunID != witness.RunID {
		t.Fatalf("shared default must register the canonical Mission before fake execution: runs=%+v witness=%+v", runs, witness)
	}
	receipts, err := agents.RecentReceipts(0)
	if err != nil || len(receipts) != 1 || receipts[0].MissionRef != wantRef || receipts[0].RunID != witness.RunID {
		t.Fatalf("canonical shared default must reach the matching receipt: receipts=%+v error=%v", receipts, err)
	}
}
