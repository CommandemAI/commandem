package policy_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Both public resolution paths must treat repository declarations as input,
// not as evidence of an owner decision. No admission record is created here.
func TestRepositoryPolicyCannotCreateOwnerAuthority(t *testing.T) {
	tests := []struct {
		name, owner, repository, command, verdict, source string
	}{
		{
			name:  "equal_repository_allow_cannot_replace_owner_ask",
			owner: `ask = ["make publish"]`, repository: `allow = ["make publish"]`,
			command: "make publish staging", verdict: "ask", source: "global",
		},
		{
			name:  "specific_repository_allow_cannot_replace_owner_ask",
			owner: `ask = ["make publish"]`, repository: `allow = ["make publish staging"]`,
			command: "make publish staging", verdict: "ask", source: "global",
		},
		{
			name:       "repository_unsafe_allow_cannot_lift_floor",
			repository: `unsafe_allow = ["git push"]`,
			command:    "git push origin main", verdict: "deny", source: "floor",
		},
		{
			name:  "equal_repository_ask_narrows_owner_allow",
			owner: `allow = ["make publish"]`, repository: `ask = ["make publish"]`,
			command: "make publish staging", verdict: "ask", source: "project",
		},
		{
			name:  "repository_deny_narrows_owner_allow",
			owner: `allow = ["make publish"]`, repository: `deny = ["make publish"]`,
			command: "make publish staging", verdict: "deny", source: "project",
		},
		{
			name:  "specific_repository_ask_narrows_owner_allow",
			owner: `allow = ["make"]`, repository: `ask = ["make publish"]`,
			command: "make publish staging", verdict: "ask", source: "project",
		},
		{
			name:    "outside_repository_owner_file_allow_remains_effective",
			owner:   `allow = ["make publish"]`,
			command: "make publish staging", verdict: "allow", source: "global",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			owner := filepath.Join(root, "owner")
			repository := filepath.Join(root, "repository")
			for _, dir := range []string{owner, repository} {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("COMMANDEM_HOME", owner)
			t.Setenv("COMMANDEM_AGENT_RUN", "") // Explicitly attended.
			ownerPath := policy.GlobalPath()
			rel, err := filepath.Rel(repository, ownerPath)
			if err != nil || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
				t.Fatalf("fixture owner file is not outside repository: %q (%v)", rel, err)
			}
			if err := os.WriteFile(ownerPath, []byte(tt.owner+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(repository, "commandem.toml"), []byte("[policy]\n"+tt.repository+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			for _, resolution := range []struct {
				name      string
				effective policy.Effective
			}{
				{"EffectiveFor", policy.EffectiveFor(repository)},
				{"EffectiveMerge", policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(repository))},
			} {
				eff := resolution.effective
				if err := eff.ReadError(); err != nil {
					t.Fatalf("%s fixture unavailable: %v", resolution.name, err)
				}
				got, rule := eff.Test(tt.command)
				if got != tt.verdict || rule.Source != tt.source {
					t.Errorf("%s Test(%q) = %s/%s (%s), want %s/%s", resolution.name, tt.command, got, rule.Source, rule.Entry, tt.verdict, tt.source)
				}
				for _, lift := range eff.Lifts {
					if lift.Source == "project" {
						t.Errorf("%s admitted a repository floor lift without an owner decision: %+v", resolution.name, lift)
					}
				}
			}
		})
	}
}
