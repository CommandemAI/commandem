package agents

import (
	"github.com/CommandemAI/commandem/internal/policy"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAntigravityGateControlsAlwaysAskOnce(t *testing.T) {
	for _, mode := range []string{"default", "acceptEdits", "bypassPermissions"} {
		for _, kind := range []string{"file", "alias", "binary", "redirect", "continued_redirect", "tee", "remove_parent", "launch_env", "unknown_file"} {
			t.Run(mode+"/"+kind, func(t *testing.T) {
				g, d, e := targetDraftGate(t, mode)
				dir := filepath.Join(g.workingDir, ".agents")
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				hooks := filepath.Join(dir, "hooks.json")
				if err := os.WriteFile(hooks, []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
				path := ".agents/hooks.json"
				tool := "write_file"
				args := map[string]any{}
				switch kind {
				case "alias":
					alias := filepath.Join(g.workingDir, "prefs.json")
					if err := os.Symlink(hooks, alias); err != nil {
						t.Fatal(err)
					}
					path = alias
				case "binary":
					var err error
					path, err = os.Executable()
					if err != nil {
						t.Fatal(err)
					}
				case "redirect":
					tool = "run_command"
					args["CommandLine"] = "printf '{}' > .agents/hooks.json"
				case "continued_redirect":
					tool = "run_command"
					args["CommandLine"] = "printf '{}' > .agents/hoo\\\nks.json"
				case "tee":
					tool = "run_command"
					args["CommandLine"] = "printf '{}' | tee .agents/hooks.json"
				case "remove_parent":
					tool = "run_command"
					args["CommandLine"] = "rm -rf .agents"
				case "launch_env":
					tool = "run_command"
					args["CommandLine"] = "env -u COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK agy -p hi"
				case "unknown_file":
					tool = "future_writer"
					args["Path"] = hooks
				}
				if tool == "write_file" {
					args["Path"] = path
				}
				f, p := targetDraftForward(t, g, tool, args)
				// Even an exact pre-existing shared grant must not cover gate controls.
				actions, err := policy.GrantFiles(g.workingDir, []string{hooks})
				if err != nil {
					t.Fatal(err)
				}
				if err := policy.AddGrant(g.project, g.conversation, "antigravity", "session", actions); err != nil {
					t.Fatal(err)
				}
				d <- decisionLine{ConfirmID: p.ToolUseID, Decision: "deny", Scope: "project", Reason: "control-file-deny"}
				got := fcCall(t, g, d, e, f, p.ToolUseID, "")
				switch kind {
				case "file", "alias", "redirect", "continued_redirect", "tee", "launch_env":
					// Mission m-50e4a6ae: hook config writes are denied outright. The nested agent floor denies launch_env.
					if got.reply.Decision != "deny" || len(got.confirms) != 0 {
						t.Errorf("%s must be denied without a card: %s cards=%d", kind, got.reply.Decision, len(got.confirms))
					}
					return
				}
				if kind == "remove_parent" && mode == "bypassPermissions" {
					// Owner rule 2026-12-09: Full resolves the real target and
					// denies a protected delete with a reason, never a card.
					if got.reply.Decision != "deny" || len(got.confirms) != 0 || !strings.Contains(got.reply.Reason, "protected path") {
						t.Errorf("Full protected delete must be denied without a card: %s %q cards=%d", got.reply.Decision, got.reply.Reason, len(got.confirms))
					}
					return
				}
				if got.reply.Decision != "deny" || len(got.confirms) != 1 || len(d) != 0 {
					t.Errorf("protected call must consume a decision: %s cards=%d queued=%d", got.reply.Decision, len(got.confirms), len(d))
				}
				if len(got.confirms) > 0 && got.confirms[0].Pattern != "" {
					t.Error("protected control offered a reusable pattern")
				}
				grants, err := policy.ReadGrants()
				if err != nil {
					t.Fatal(err)
				}
				if len(grants.Grants) != 1 {
					t.Error("protected control saved a grant")
				}
			})
		}
	}
}

func TestAntigravityGateControlAllowDoesNotSaveGrant(t *testing.T) {
	for _, mode := range []string{"default", "acceptEdits", "bypassPermissions"} {
		t.Run(mode, func(t *testing.T) {
			g, d, e := targetDraftGate(t, mode)
			f, p := targetDraftForward(t, g, "write_file", map[string]any{"Path": ".agents/hooks.json"})
			d <- decisionLine{ConfirmID: p.ToolUseID, Decision: "allow", Scope: "project"}
			got := fcCall(t, g, d, e, f, p.ToolUseID, "")
			if got.reply.Decision != "deny" || len(got.confirms) != 0 {
				t.Error("hook config write must be denied outright, even if a human Allow is queued")
			}
			grants, err := policy.ReadGrants()
			if err != nil {
				t.Fatal(err)
			}
			if len(grants.Grants) != 0 {
				t.Error("control Allow saved a reusable grant")
			}
		})
	}
}
