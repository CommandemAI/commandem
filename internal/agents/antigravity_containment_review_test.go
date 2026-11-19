package agents

import (
	"github.com/CommandemAI/commandem/internal/policy"
	"os"
	"path/filepath"
	"testing"
)

// The independent review reached the real mapper/socket with a prequeued
// refusal. No provider or native file write runs in these controls.
func TestAntigravityAcceptEditsOutsideTargetsAskOnce(t *testing.T) {
	for _, kind := range []string{"absolute", "symlink", "traversal", "unresolvable"} {
		for _, answer := range []string{"allow", "deny"} {
			t.Run(kind+"_"+answer, func(t *testing.T) {
				g, d, e := targetDraftGate(t, "acceptEdits")
				outside := t.TempDir()
				target := filepath.Join(outside, "new.txt")
				switch kind {
				case "symlink":
					link := filepath.Join(g.workingDir, "escape")
					if err := os.Symlink(outside, link); err != nil {
						t.Fatal(err)
					}
					target = filepath.Join(link, "new.txt")
				case "traversal":
					var err error
					target, err = filepath.Rel(g.workingDir, target)
					if err != nil {
						t.Fatal(err)
					}
				case "unresolvable":
					link := filepath.Join(g.workingDir, "loop")
					if err := os.Symlink("loop", link); err != nil {
						t.Fatal(err)
					}
					target = filepath.Join(link, "new.txt")
				}
				if _, err := policy.LocalResource(g.workingDir, target); err == nil {
					t.Fatal("invalid fixture: target was inside")
				}
				f, p := targetDraftForward(t, g, "write_file", map[string]any{"Path": target})
				d <- decisionLine{ConfirmID: p.ToolUseID, Decision: answer, Scope: "project", Reason: "containment-control"}
				got := fcCall(t, g, d, e, f, p.ToolUseID, "")
				if got.reply.Decision != answer || len(got.confirms) != 1 || len(d) != 0 {
					t.Errorf("target must consume explicit %s, got %s cards=%d queued=%d", answer, got.reply.Decision, len(got.confirms), len(d))
				}
				if len(got.confirms) > 0 && got.confirms[0].Pattern != "" {
					t.Error("outside target offered a reusable pattern")
				}
				grants, err := policy.ReadGrants()
				if err != nil {
					t.Fatal(err)
				}
				if len(grants.Grants) != 0 {
					t.Error("outside target saved a grant")
				}
			})
		}
	}
}

func TestAntigravityAcceptEditsInsideTargetRemainsAutomatic(t *testing.T) {
	targetDraftRequireAutomatic(t, "write_file", map[string]any{"Path": "new-dir/new.txt"})
	targetDraftRequireAnswer(t, "write_file", map[string]any{}, "deny", false)
}
