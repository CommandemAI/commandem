package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
)

func TestClaudeGrantMatchesCodexRequest(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	root := t.TempDir()
	data, _ := json.Marshal(map[string]string{"command": "go test ./..."})
	claude := sharedActions(root, hookPayload{ToolName: "Bash", ToolInput: data, Cwd: root})
	if err := policy.AddGrant("project", "conversation", "claude", "project", claude); err != nil {
		t.Fatal(err)
	}
	codex, err := policy.GrantCommand(root, root, "go test ./...")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := policy.GrantsAllow("project", "another-conversation", codex, false); err != nil || !ok {
		t.Fatalf("provider switch re-prompts: %v %v", ok, err)
	}
	other, err := policy.GrantCommand(root, root, "go test ./... && git push")
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := policy.GrantsAllow("project", "another-conversation", other, false); ok {
		t.Fatal("unapproved operation inherited grant")
	}
}
func TestClaudeAndCodexFileActionsMatch(t *testing.T) {
	root := t.TempDir()
	data, _ := json.Marshal(map[string]string{"file_path": root + "/file.txt"})
	claude := sharedActions(root, hookPayload{ToolName: "Edit", ToolInput: data})
	codex, err := policy.GrantFiles(root, []string{"file.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(claude) != 1 || claude[0] != codex[0] {
		t.Fatalf("file actions differ: %v %v", claude, codex)
	}
}

func TestSharedGrantActuallyAnswersCodexWithoutPrompt(t *testing.T) {
	codexApprovalFixture(t)
	root := t.TempDir()
	t.Setenv("COMMANDEM_SHARED_FIXTURE_ROOT", root)
	data, _ := json.Marshal(map[string]string{"command": "go test ./..."})
	actions := sharedActions(root, hookPayload{ToolName: "Bash", ToolInput: data, Cwd: root})
	if err := policy.AddGrant("shared-project", "c1", "claude", "project", actions); err != nil {
		t.Fatal(err)
	}
	sawAnswer := false
	opts := ChatOpts{Project: "shared-project", WorkingDir: root, Mode: "default", InteractiveApproval: true, approvalConversation: "c2"}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err := runCodexApprovalTurn(ctx, opts, "", "allow", func(ev ChatEvent) {
		if ev.Event == "confirm" {
			t.Error("Codex re-prompted a Claude project grant")
		}
		if ev.Text == "decision=accept" {
			sawAnswer = true
		}
	})
	if err != nil || !sawAnswer {
		t.Fatalf("shared native approval failed: %v, answer=%v", err, sawAnswer)
	}
}

func TestCodexRememberedApprovalSurvivesNativeProcessRestart(t *testing.T) {
	codexApprovalFixture(t)
	root := t.TempDir()
	t.Setenv("COMMANDEM_SHARED_FIXTURE_ROOT", root)
	decisions := make(chan decisionLine, 1)
	opts := ChatOpts{Project: "p", WorkingDir: root, Mode: "default", InteractiveApproval: true, approvalConversation: "first", approvalDecisions: decisions}
	count := 0
	for turn := 0; turn < 2; turn++ {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		_, err := runCodexApprovalTurn(ctx, opts, "", "allow", func(ev ChatEvent) {
			if ev.Event == "confirm" {
				count++
				decisions <- decisionLine{ConfirmID: ev.ConfirmID, Decision: "allow", Scope: "project", Pattern: ev.Pattern}
			}
		})
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		opts.approvalConversation = "another"
	}
	if count != 1 {
		t.Fatalf("wanted one project approval across native process restart, got %d", count)
	}
}
func TestExplicitProjectDenyBeatsSharedGrant(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte("[policy]\ndeny = [\"go test\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	actions, err := policy.GrantCommand(root, root, "go test ./...")
	if err != nil {
		t.Fatal(err)
	}
	if err := policy.AddGrant("p", "c", "claude", "global", actions); err != nil {
		t.Fatal(err)
	}
	if !sharedDenied(root, actions) {
		t.Fatal("shared grant must not override explicit project deny")
	}
}

// Configured authority outside the repository remains useful across providers;
// a repository declaration alone is not evidence of that owner decision.
func TestExistingOwnerRuleSharedWithoutCompoundExpansion(t *testing.T) {
	root := repositoryPolicyAuthorityFixture(t, `allow = ["go test"]`, "")
	a, err := policy.GrantCommand(root, root, "go test ./...")
	if err != nil {
		t.Fatal(err)
	}
	if !legacySharedCommandAllowed(root, a) {
		t.Fatal("outside-repository owner allow was lost")
	}
	a, err = policy.GrantCommand(root, root, "go test ./...; git push")
	if err != nil {
		t.Fatal(err)
	}
	if legacySharedCommandAllowed(root, a) {
		t.Fatal("owner prefix rule swallowed a compound command")
	}
}

// The routing table that keeps the disclosure invariant alive inside the
// grant store (see scopedAllowRoute's doc): standing scopes of liftable and
// hard-floor commands must go through alwaysAllow (disclosed unsafe_allow /
// floor mode), never become silent grants. The donor implementation routed
// everything into grants; this pins the corrected table.
func TestScopedAllowRouteKeepsFloorLiftsDisclosed(t *testing.T) {
	for _, tc := range []struct {
		pattern, scope, want string
	}{
		// Ordinary commands: exact grants at every scope.
		{"go test ./...", "session", "grant"},
		{"go test ./...", "project", "grant"},
		{"go test ./...", "global", "grant"},
		// Liftable floor (git push / gh / curl / wget): conversation scope
		// may be a grant (dies with the conversation, no standing lift);
		// standing scopes stay on the disclosed unsafe_allow path.
		{"git push origin main", "session", "grant"},
		{"git push origin main", "project", "alwaysAllow"},
		{"curl https://example.com", "global", "alwaysAllow"},
		// Hard floor (ssh/scp/publishers/cloud CLIs): alwaysAllow at EVERY
		// scope -- its session path is the gate's floor-allows list, and its
		// standing path enables disclosed floor mode.
		{"ssh host uptime", "session", "alwaysAllow"},
		{"ssh host uptime", "project", "alwaysAllow"},
		{"npm publish", "global", "alwaysAllow"},
	} {
		if got := scopedAllowRoute(tc.pattern, tc.scope); got != tc.want {
			t.Errorf("scopedAllowRoute(%q, %q) = %q, want %q", tc.pattern, tc.scope, got, tc.want)
		}
	}
}

// The read-side twin: an elevated command's actions are grant-restricted, so
// the gate consults conversation grants only for them.
func TestGrantsRestrictedFlagsElevatedAndFloorCommands(t *testing.T) {
	root := t.TempDir()
	ordinary, _ := policy.GrantCommand(root, root, "go test ./...")
	if grantsRestricted(ordinary) {
		t.Fatal("ordinary command flagged restricted")
	}
	elevated, _ := policy.GrantCommand(root, root, "git push origin main")
	if !grantsRestricted(elevated) {
		t.Fatal("liftable command not flagged restricted")
	}
	floor, _ := policy.GrantCommand(root, root, "scp file host:")
	if !grantsRestricted(floor) {
		t.Fatal("hard-floor command not flagged restricted")
	}
	files, _ := policy.GrantFiles(root, []string{"a.txt"})
	if grantsRestricted(files) {
		t.Fatal("file write flagged restricted")
	}
}

// An Allow saves the confirm card's PATTERN when it is a safe shortening of
// the raw command (what the user read is what is saved); a compound command
// is never generalized because suggestAllowPattern never shortens one.
func TestGeneralizeCommandActionsSavesTheCardPattern(t *testing.T) {
	acts := []policy.GrantAction{{Kind: "command", Resource: "git push origin main", Directory: "/r"}}
	got := generalizeCommandActions(acts, "git push")
	if got[0].Resource != "git push" {
		t.Fatalf("want pattern saved, got %q", got[0].Resource)
	}
	// Pattern not a token-boundary prefix: raw command kept.
	acts = []policy.GrantAction{{Kind: "command", Resource: "git push 2>&1 | tail -3", Directory: "/r"}}
	full := "git push 2>&1 | tail -3"
	if got := generalizeCommandActions(acts, full); got[0].Resource != full {
		t.Fatalf("compound must stay full, got %q", got[0].Resource)
	}
	if got := generalizeCommandActions(acts, "git pu"); got[0].Resource != full {
		t.Fatalf("non-token prefix must not generalize, got %q", got[0].Resource)
	}
	// File actions are untouched.
	facts := []policy.GrantAction{{Kind: "file.write", Resource: "/r/README.md"}}
	if got := generalizeCommandActions(facts, "git push"); got[0].Resource != "/r/README.md" {
		t.Fatalf("file action must be untouched, got %q", got[0].Resource)
	}
}
