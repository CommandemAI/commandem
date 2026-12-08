package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/worktree"
)

func TestOwnerlessHookChildRefusesMismatchedInheritedProjectPin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	primary, _, _ := approveFixture(t)
	manifest := filepath.Join(primary, registry.ManifestName)
	original, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	const fixtureCommand = "git status"
	rules := append(slices.Clone(original), []byte("\n[policy]\ndeny = ['"+fixtureCommand+"']\n")...)
	if err := os.WriteFile(manifest, rules, 0o600); err != nil {
		t.Fatal(err)
	}

	policy.PinGlobal()
	t.Cleanup(policy.UnpinGlobal)
	policy.PinProject(primary)
	wt, err := worktree.CreateForRun(primary, "ownerless-pin-fixture", "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := wt.Discard(); err != nil {
			t.Error(err)
		}
	})
	policy.PinProjectFrom(wt.Dir, primary)
	parentDecision, _ := policy.EffectiveFor(wt.Dir).Test(fixtureCommand)
	if parentDecision != "deny" || slices.Contains(policy.LoadProject(wt.Dir).Deny, fixtureCommand) {
		t.Fatal("fixture must provide a parent-only deny from the uncommitted primary manifest")
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runHook := func() (string, string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "__chat-permission-hook", "--sock", ownerlessMissingSocket(t),
			"--posture", "default", "--dir", wt.Dir, "--private")
		cmd.Env = append(os.Environ(), "COMMANDEM_AGENT_RUN=1", policy.PinnedEnvironment(), policy.PinnedProjectEnvironment())
		payload, err := json.Marshal(map[string]any{
			"cwd": wt.Dir, "tool_name": "Bash", "tool_input": map[string]string{"command": fixtureCommand},
		})
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stdin = strings.NewReader(string(payload))
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("ownerless hook subprocess: %v", err)
		}

		var response struct {
			Hook struct {
				Decision string `json:"permissionDecision"`
				Reason   string `json:"permissionDecisionReason"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal(out, &response); err != nil {
			t.Fatalf("decode hook JSON: %v", err)
		}
		return response.Hook.Decision, response.Hook.Reason
	}
	decision, reason := runHook()
	if decision != "deny" || !strings.Contains(reason, "could not be verified") {
		t.Fatalf("hook decision %q with reason %q; want verification refusal", decision, reason)
	}

	// Materialize the same deny in the worktree so the child's digest matches
	// the inherited union. The hook must now report the actual policy denial.
	if err := os.WriteFile(filepath.Join(wt.Dir, registry.ManifestName), rules, 0o600); err != nil {
		t.Fatal(err)
	}
	decision, reason = runHook()
	if decision != "deny" || reason == "" || strings.Contains(reason, "could not be verified") {
		t.Fatalf("hook decision %q with reason %q; want matched-policy refusal", decision, reason)
	}
}
