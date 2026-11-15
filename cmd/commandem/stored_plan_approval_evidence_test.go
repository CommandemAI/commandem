package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/checks"
)

// Diagnostic controls use only a registered temporary repository, private
// support stores and the existing owned fake provider. No owner plan is read
// or changed by these commands. This does not identify a historical click.
func TestStoredPlanApprovalEvidence(t *testing.T) {
	for _, name := range []string{"failed-checks", "forced-execution", "project-as-run-id"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			_, _, argsLog := approveFixture(t)
			store, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			state := &agents.State{Agent: "claude", Project: "role-fixture", Task: "Read-only question about available choices",
				Plan: "Compare the choices. No implementation is requested.", Phase: agents.Planned,
				Model: "sonnet", Effort: "low", CreatedAt: time.Now().UTC()}
			if err := store.Set(state); err != nil {
				t.Fatal(err)
			}
			checkStore, err := checks.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			if err := checkStore.Set("role-fixture", &checks.Report{ProjectName: "role-fixture",
				Results: []checks.Result{{Name: "git clean", OK: false, Msg: "fixture dirty checkout"}}}); err != nil {
				t.Fatal(err)
			}
			args := []string{"approve", "role-fixture"}
			if name == "forced-execution" {
				args = []string{"approve", "--force", "--in-place", "role-fixture"}
			} else if name == "project-as-run-id" {
				args = []string{"approve", "--run", "role-fixture"}
			}
			code, out, diagnostic := roleVerb(t, args...)
			after, err := agents.LoadStoreReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			got := after.Get("role-fixture")
			if got == nil {
				t.Fatal("fixture state disappeared")
			}
			t.Logf("PLAN_APPROVAL_EVIDENCE case=%s exit=%d phase=%s diagnostic=%q", name, code, got.Phase, diagnostic)
			switch name {
			case "failed-checks":
				if code != 1 || got.Phase != agents.Planned || !strings.Contains(diagnostic, "failing checks: git clean") || !strings.Contains(diagnostic, "--force") {
					t.Fatalf("health refusal not received: exit=%d phase=%s stdout=%q stderr=%q", code, got.Phase, out, diagnostic)
				}
				if _, err := os.Stat(argsLog); !os.IsNotExist(err) {
					t.Fatalf("provider was reached before the health refusal: %v", err)
				}
			case "forced-execution":
				if code != 0 || got.Phase != agents.Executed {
					t.Fatalf("forced fake execution did not complete: exit=%d phase=%s stdout=%q stderr=%q", code, got.Phase, out, diagnostic)
				}
				payload, err := os.ReadFile(argsLog)
				if err != nil || !strings.Contains(string(payload), "APPROVED PLAN") {
					t.Fatalf("reviewed fixture plan never reached the owned fake: %v", err)
				}
			case "project-as-run-id":
				if code == 0 || got.Phase != agents.Planned {
					t.Fatalf("a project string became a real run: exit=%d phase=%s stdout=%q stderr=%q", code, got.Phase, out, diagnostic)
				}
				if _, err := os.Stat(argsLog); !os.IsNotExist(err) {
					t.Fatalf("provider reached on absent-run refusal: %v", err)
				}
			}
		})
	}
}
