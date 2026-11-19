package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// All state belongs to this test. Owner policy and repository declarations are
// deliberately separate files; these controls invoke no provider or shell.
func repositoryPolicyAuthorityFixture(t *testing.T, owner, repository string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "owner-support"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	root := t.TempDir()
	ownerPath := policy.GlobalPath()
	rel, err := filepath.Rel(root, ownerPath)
	if err != nil || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		t.Fatalf("fixture owner file is not outside repository: %q (%v)", rel, err)
	}
	if err := os.MkdirAll(filepath.Dir(ownerPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ownerPath, []byte(owner+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte("[policy]\n"+repository+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestRepositoryAllowDoesNotCreateSharedOwnerGrant(t *testing.T) {
	root := repositoryPolicyAuthorityFixture(t, "", `allow = ["go test"]`)
	actions, err := policy.GrantCommand(root, root, "go test ./...")
	if err != nil {
		t.Fatal(err)
	}
	if legacySharedCommandAllowed(root, actions) {
		t.Fatal("unapproved repository allow became a reusable owner grant")
	}
}

func TestRepositoryFloorDenyOverridesExistingSharedGrant(t *testing.T) {
	for _, tc := range []struct {
		name, repository string
		wantDenied       bool
	}{
		{"explicit_repository_deny", `deny = ["git push"]`, true},
		{"default_floor_only", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := repositoryPolicyAuthorityFixture(t, "", tc.repository)
			actions, err := policy.GrantCommand(root, root, "git push origin main")
			if err != nil {
				t.Fatal(err)
			}
			if !grantsRestricted(actions) {
				t.Fatal("fixture git push did not reach the restricted-command branch")
			}
			if err := policy.AddGrant("fixture-project", "fixture-conversation", "claude", "session", actions); err != nil {
				t.Fatal(err)
			}
			allowed, err := policy.GrantsAllow("fixture-project", "fixture-conversation", actions, grantsRestricted(actions))
			if err != nil || !allowed {
				t.Fatalf("fixture session grant was not actually reusable: allowed=%v err=%v", allowed, err)
			}
			if denied := sharedDenied(root, actions); denied != tc.wantDenied {
				t.Fatalf("sharedDenied = %v, want %v; explicit repository deny must survive the identical default floor", denied, tc.wantDenied)
			}
		})
	}
}

// The original raw helper returned a configured grant despite the repository
// restriction already being delivered by Effective.Test. Both Ask and Deny
// failed before the helper fix; the owner-only grant is the healthy opposite.
func TestRepositoryRestrictionsConstrainConfiguredAllow(t *testing.T) {
	for _, tc := range []struct {
		name, repository, policyVerdict string
		wantConfigured                  bool
	}{
		{"broader_repository_ask", `ask = ["make publish"]`, "ask", false},
		{"broader_repository_deny", `deny = ["make publish"]`, "deny", false},
		{"owner_only_allow", "", "allow", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := repositoryPolicyAuthorityFixture(t, `allow = ["make publish staging"]`, tc.repository)
			effective := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
			if tc.repository != "" {
				if verdict, rule := effective.Test("make publish staging"); verdict != tc.policyVerdict || rule.Source != "project" {
					t.Fatalf("foundation did not deliver repository restriction: %s/%s", verdict, rule.Source)
				}
			}
			_, configured := policyAllowMatch(effective, "Bash", "make publish staging")
			if configured != tc.wantConfigured {
				t.Fatalf("policyAllowMatch = %v, want %v; configured owner authority must intersect repository restriction", configured, tc.wantConfigured)
			}
		})
	}
}
