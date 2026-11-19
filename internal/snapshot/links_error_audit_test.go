package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/links"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
)

func TestAuditLinkHookFailureRetainsKnownFinding(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		wantFinding   bool
	}{
		{"counted broken", "printf 'one\\ntwo\\n'; exit 1", true},
		{"uncounted broken", "exit 1", true},
		{"healthy", "exit 0", false},
		{"never measured", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			dir := t.TempDir()
			state := links.State{Projects: map[string]links.ProjectState{}}
			if tc.command != "" {
				result := links.Run(context.Background(), links.ProjectLinks{Name: "fixture", WorkingDir: dir, Command: tc.command})
				if result.Error != "" {
					t.Fatal("owned first check did not run")
				}
				links.UpdateState(&state, []links.Result{result})
			}
			failed := links.Run(context.Background(), links.ProjectLinks{Name: "fixture", WorkingDir: filepath.Join(dir, "missing"), Command: "exit 0"})
			if failed.Error == "" {
				t.Fatal("hook failure treatment not delivered")
			}
			links.UpdateState(&state, []links.Result{failed})
			if err := links.SaveState(state); err != nil {
				t.Fatal(err)
			}
			projects := []project.Project{{Name: "fixture"}}
			mergeLinksState(projects, []registry.ProjectConfig{{Name: "fixture", LinksCheckCommand: "owned fixture"}})
			p := projects[0]
			if p.Links == nil || !p.Links.Errored {
				t.Fatal("latest hook error missing")
			}
			if tc.wantFinding {
				if !strings.Contains(strings.ToLower(p.Error), "last known") {
					t.Error("known failed result hidden by later hook error")
				}
				if rules.Bucket(p) != "attention" {
					t.Error("known link finding disappeared from attention")
				}
			} else if p.Error != "" || rules.Bucket(p) == "attention" {
				t.Error("healthy/unmeasured hook hiccup became a false finding")
			}
			if _, err := os.Stat(dir); err != nil {
				t.Fatal("owned fixture disappeared")
			}
		})
	}
}
