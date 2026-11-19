package agents

import (
	"slices"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

func TestAntigravityUnattendedLaunchKeepsSandbox(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	cmd := (&antigravityAgent{}).Command(t.Context(), t.TempDir(), "", "fixture", "", "bypassPermissions", "")
	if !slices.Contains(cmd.Args, "--sandbox") || slices.Contains(cmd.Args, "--dangerously-skip-permissions") {
		t.Fatal("unattended Antigravity launch must keep the native sandbox")
	}
}

func TestCodexCommandRulesSelectWatchedApproval(t *testing.T) {
	floor := policy.Rule{Entry: "Bash(example:*)", Source: "floor"}
	owner := policy.Rule{Entry: "Bash(example:*)", Source: "global"}
	repo := policy.Rule{Entry: "Bash(example:*)", Source: "project"}
	for _, tc := range []struct {
		name string
		eff  policy.Effective
		want bool
	}{
		{"floor only", policy.Effective{Deny: []policy.Rule{floor}}, false},
		{"owner deny", policy.Effective{Deny: []policy.Rule{floor, owner}}, true},
		{"repository ask", policy.Effective{Ask: []policy.Rule{repo}}, true},
		{"owner allow", policy.Effective{Allow: []policy.Rule{owner}}, true},
		{"unavailable", policy.Effective{ReadErrors: []string{"fixture"}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := codexNeedsCommandApproval(tc.eff); got != tc.want {
				t.Fatalf("watch command approvals = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestCommandWrapperRequiresAllowanceForInvokedAction(t *testing.T) {
	wrapperRule := policy.Rule{Entry: "Bash(command:*)", Source: "global"}
	targetRule := policy.Rule{Entry: "Bash(example show:*)", Source: "global"}
	eff := policy.Effective{Allow: []policy.Rule{wrapperRule}}
	for _, prefix := range []string{"command", "command -p", "command -p --"} {
		invocation := prefix + " example show"
		if !slices.Contains(codexDenyCandidates(invocation), "example show") {
			t.Fatalf("%s did not identify the action", prefix)
		}
		if _, allowed := policyAllowMatch(eff, "Bash", invocation); allowed {
			t.Fatalf("%s earned allowance from the wrapper name", prefix)
		}
		if _, allowed := policyAllowMatch(policy.Effective{Allow: []policy.Rule{targetRule}}, "Bash", invocation); !allowed {
			t.Fatalf("%s lost the explicit allowance for the invoked action", prefix)
		}
	}
	if slices.Contains(codexDenyCandidates("command -v example"), "example") {
		t.Fatal("command query was classified as execution")
	}
}
