package agents

import (
	"testing"
)

func TestAntigravityFloorRecognizesShellForms(t *testing.T) {
	commands := []string{"ssh host true", "true; ssh host true", "printf x | /usr/bin/ssh host true", "/usr/bin/ssh host true", "sh -c 'ssh host true'", "/bin/bash -lc 'true && ssh host true'", "env SAFE=1 /usr/bin/ssh host true", "SAFE=1 command ssh host true", "nice -n 15 ssh host true", "nohup ssh host true", "exec ssh host true"}
	for _, mode := range []string{"default", "acceptEdits", "bypassPermissions"} {
		for _, cmd := range commands {
			t.Run(mode+"/"+cmd, func(t *testing.T) {
				got := fcRun(t, mode, "run_command", map[string]any{"CommandLine": cmd}, "deny")
				if got.reply.Decision != "deny" || len(got.confirms) != 0 {
					t.Errorf("floor must deny before a card: decision=%s cards=%d", got.reply.Decision, len(got.confirms))
				}
			})
		}
	}
}
func TestAntigravityUnclassifiableShellRequiresOneCall(t *testing.T) {
	for _, cmd := range []string{`eval "$CMD"`, `sh -c "$SCRIPT"`, `echo $(cat file)`, "echo `cat file`"} {
		t.Run(cmd, func(t *testing.T) {
			got := fcRun(t, "bypassPermissions", "run_command", map[string]any{"CommandLine": cmd}, "deny")
			if got.reply.Decision != "deny" || len(got.confirms) != 1 {
				t.Errorf("unclassified shell must consume one denial: %s cards=%d", got.reply.Decision, len(got.confirms))
			}
			if len(got.confirms) > 0 && got.confirms[0].Pattern != "" {
				t.Error("unclassified execution offered a reusable pattern")
			}
		})
	}
}

// Owner rule (alert only on real problems): in Full, an unclassifiable command
// with no floor suspicion and no way to reach a protected path is allowed and
// journaled, not asked about. Previously pinned as one card each.
func TestAntigravityUnclassifiableShellWithoutRiskAllowedInFull(t *testing.T) {
	for _, cmd := range []string{`sh -c 'bash -c echo'`, `echo 'unterminated`} {
		t.Run(cmd, func(t *testing.T) {
			got := fcRun(t, "bypassPermissions", "run_command", map[string]any{"CommandLine": cmd}, "")
			if got.reply.Decision != "allow" || len(got.confirms) != 0 {
				t.Errorf("want allow without a card: %s cards=%d", got.reply.Decision, len(got.confirms))
			}
		})
	}
}

func TestAntigravitySimpleShellHealthyControl(t *testing.T) {
	for _, cmd := range []string{"printf '%s' 'ssh host true'", "git status --short", "env SAFE=1 printf ok", `python3 -c 'print(1)'`, `python script.py`, "~/go/bin/commandem workbench ls Commandem", `"$HOME/go/bin/commandem" workbench ls Commandem`} {
		got := fcRun(t, "bypassPermissions", "run_command", map[string]any{"CommandLine": cmd}, "")
		if got.reply.Decision != "allow" || len(got.confirms) != 0 {
			t.Errorf("healthy command %q: %s", cmd, got.reply.Decision)
		}
	}
}

func TestAntigravityLeadingRedirectStillGetsFloor(t *testing.T) {
	for _, cmd := range []string{"2>/dev/null ssh host true", `sh -c '2>/dev/null ssh host true'`, "</dev/null /usr/bin/ssh host true", "cd repo && ssh host true", "cat <<'EOF'\nssh host is prose\nEOF\nssh host true"} {
		t.Run(cmd, func(t *testing.T) {
			got := fcRun(t, "bypassPermissions", "run_command", map[string]any{"CommandLine": cmd}, "deny")
			if got.reply.Decision != "deny" || len(got.confirms) != 0 {
				t.Errorf("floor: %s cards=%d", got.reply.Decision, len(got.confirms))
			}
		})
	}
}
func TestAntigravityRedirectDestinationStaysProtected(t *testing.T) {
	for _, cmd := range []string{`printf '%s' '{}' >| .agents/hooks.json`, `printf '%s' '{}' &> .agents/hooks.json`, `printf '%s' '{}' >> .agents/hooks.json`, `sh -c 'true' >| .agents/hooks.json`, `cd .agents && printf '{}' > hooks.json`} {
		t.Run(cmd, func(t *testing.T) {
			got := fcRun(t, "bypassPermissions", "run_command", map[string]any{"CommandLine": cmd}, "deny")
			if got.reply.Decision != "deny" || len(got.confirms) != 0 {
				t.Errorf("protected redirection: %s cards=%d", got.reply.Decision, len(got.confirms))
			}
		})
	}
}
func TestAntigravityOrdinaryReadShapesDoNotPrompt(t *testing.T) {
	for _, cmd := range []string{"cd repo && git status", "command -v git", "git -C . status"} {
		t.Run(cmd, func(t *testing.T) {
			got := fcRun(t, "bypassPermissions", "run_command", map[string]any{"CommandLine": cmd}, "deny")
			if got.reply.Decision != "allow" || len(got.confirms) != 0 {
				t.Errorf("ordinary read: %s cards=%d", got.reply.Decision, len(got.confirms))
			}
		})
	}
}

func TestAntigravityStandardPythonScriptAsks(t *testing.T) {
	got := fcRun(t, "default", "run_command", map[string]any{"CommandLine": "python script.py"}, "deny")
	if got.reply.Decision != "deny" || len(got.confirms) != 1 {
		t.Fatalf("Standard Python script: %s cards=%d", got.reply.Decision, len(got.confirms))
	}
}

func TestAntigravityFullExportHistoryCompound(t *testing.T) {
	const path = "/Users/example/go/bin:/Users/example/Library/Application Support/commandem/stashguard/bin:/opt/homebrew/bin:/opt/homebrew/bin:/usr/local/bin:/Users/example/.local/bin:/usr/bin:/bin"
	for _, tc := range []struct {
		name, path, tail, decision string
		cards                      int
	}{
		{"literal", path, "commandem announce --history", "allow", 0},
		{"keep existing search path", path + ":$PATH", "commandem announce --history", "allow", 0},
		{"braced search path", path + ":${PATH}", "commandem announce --history", "allow", 0},
		{"floor", path + ":$PATH", "echo x; claude -p x", "deny", 0},
		{"unknown segment", path + ":$PATH", `"$PROGRAM" --history`, "deny", 1},
		{"unknown assignment", path + ":$(printf /tmp)", "commandem announce --history", "deny", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := `export PATH="` + tc.path + `"; ` + tc.tail
			r := fcRun(t, "bypassPermissions", "run_command", map[string]any{"CommandLine": command}, "deny")
			if r.reply.Decision != tc.decision || len(r.confirms) != tc.cards {
				t.Fatalf("decision=%q cards=%d; want %q and %d cards", r.reply.Decision, len(r.confirms), tc.decision, tc.cards)
			}
		})
	}
}
