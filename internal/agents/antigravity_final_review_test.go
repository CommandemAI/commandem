package agents

import (
	"github.com/CommandemAI/commandem/internal/policy"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAntigravityLiteralSymlinkParentDoesNotGrantInside(t *testing.T) {
	for _, mode := range []string{"acceptEdits", "default"} {
		t.Run(mode, func(t *testing.T) {
			g, d, e := targetDraftGate(t, mode)
			outside := t.TempDir()
			if err := os.Mkdir(filepath.Join(outside, "subdir"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(outside, "new.txt"), []byte("outside"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(outside, "subdir"), filepath.Join(g.workingDir, "link")); err != nil {
				t.Fatal(err)
			}
			literal := "link/../new.txt" // filepath.Join would destroy the treatment.
			if b, err := os.ReadFile(g.workingDir + "/" + literal); err != nil || string(b) != "outside" {
				t.Fatal("literal OS traversal not delivered")
			}
			actions, err := policy.GrantFiles(g.workingDir, []string{"new.txt"})
			if err != nil {
				t.Fatal(err)
			}
			if err := policy.AddGrant(g.project, g.conversation, "antigravity", "session", actions); err != nil {
				t.Fatal(err)
			}
			f, p := targetDraftForward(t, g, "write_file", map[string]any{"Path": literal})
			d <- decisionLine{ConfirmID: p.ToolUseID, Decision: "deny", Scope: "project"}
			got := fcCall(t, g, d, e, f, p.ToolUseID, "")
			if got.reply.Decision != "deny" || len(got.confirms) != 1 || len(d) != 0 {
				t.Errorf("literal outside target: %s cards=%d pending=%d", got.reply.Decision, len(got.confirms), len(d))
			}
			if len(got.confirms) > 0 && got.confirms[0].Pattern != "" {
				t.Error("outside target offered grant")
			}
		})
	}
}

func TestAntigravityProtectedIdentityAndLiteralAliases(t *testing.T) {
	for _, kind := range []string{"literal-parent", "hardlink", "case", "executable-hardlink", "executable-case"} {
		t.Run(kind, func(t *testing.T) {
			g, d, e := targetDraftGate(t, "bypassPermissions")
			hooksDir := filepath.Join(g.workingDir, ".agents")
			if err := os.MkdirAll(filepath.Join(hooksDir, "subdir"), 0700); err != nil {
				t.Fatal(err)
			}
			hooks := filepath.Join(hooksDir, "hooks.json")
			if err := os.WriteFile(hooks, []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			target := hooks
			switch kind {
			case "literal-parent":
				if err := os.Symlink(filepath.Join(hooksDir, "subdir"), filepath.Join(g.workingDir, "link")); err != nil {
					t.Fatal(err)
				}
				target = "link/../hooks.json"
			case "hardlink":
				target = filepath.Join(g.workingDir, "alias.json")
				if err := os.Link(hooks, target); err != nil {
					t.Fatal(err)
				}
			case "case":
				if runtime.GOOS != "darwin" {
					t.Skip("macOS case fallback")
				}
				target = ".AGENTS/HOOKS.JSON"
			case "executable-hardlink", "executable-case":
				exe, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				target = filepath.Join(g.workingDir, "binary-alias")
				if kind == "executable-hardlink" {
					if err := os.Link(exe, target); err != nil {
						t.Fatal(err)
					}
				} else {
					if runtime.GOOS != "darwin" {
						t.Skip("macOS case fallback")
					}
					target = filepath.Dir(exe) + "/" + strings.ToUpper(filepath.Base(exe))
				}
			}
			f, p := targetDraftForward(t, g, "write_file", map[string]any{"Path": target})
			d <- decisionLine{ConfirmID: p.ToolUseID, Decision: "deny", Scope: "project"}
			got := fcCall(t, g, d, e, f, p.ToolUseID, "")
			wantCards := 1
			if !strings.HasPrefix(kind, "executable") {
				wantCards = 0 // hook config aliases are denied outright
			}
			if got.reply.Decision != "deny" || len(got.confirms) != wantCards {
				t.Errorf("control alias: %s cards=%d want %d", got.reply.Decision, len(got.confirms), wantCards)
			}
		})
	}
}
