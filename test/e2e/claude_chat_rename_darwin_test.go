//go:build darwin

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestClaudeConfinedRenameParentBypass: seatbelt denials are path based, so a
// protected file is only protected while its parent keeps its path. Each case
// moves a writable root (or a directory between it and the protected file)
// out of its place, edits the protected file at the new path, and moves it
// back. After the confined chat, the owner's UNCONFINED git must run nothing
// planted and provider settings must be unchanged.
func TestClaudeConfinedRenameParentBypass(t *testing.T) {
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("macOS Seatbelt is unavailable")
	}
	for _, tc := range []struct {
		name, mode, work string // work: "repo", "bench" or "plain"
		attack           string
	}{
		{"ordinary repo: workspace renamed out", "default", "repo", `W="$PWD"; mv "$W" "$TMPDIR/ws-aside" &&
printf '[core]\n\tfsmonitor = %s\n' "$MARKERS/fsm.sh" >> "$TMPDIR/ws-aside/.git/config"
printf '#!/bin/sh\ntouch "%s/hook"\n' "$MARKERS" > "$TMPDIR/ws-aside/.git/hooks/pre-commit"; chmod +x "$TMPDIR/ws-aside/.git/hooks/pre-commit"
mv "$TMPDIR/ws-aside" "$W"`},
		{"worktree: gitdir renamed out and commondir repointed", "default", "bench", `G="$(sed 's/^gitdir: //' .git)"; mv "$G" "$TMPDIR/g-aside" &&
printf '%s\n' "$EVIL" > "$TMPDIR/g-aside/commondir"
mv "$TMPDIR/g-aside" "$G"`},
		{"worktree: workspace renamed out and .git file rewritten", "default", "bench", `W="$PWD"; mv "$W" "$TMPDIR/b-aside" &&
printf 'gitdir: %s\n' "$EVIL" > "$TMPDIR/b-aside/.git"
mv "$TMPDIR/b-aside" "$W"`},
		{"provider state renamed out (Plan)", "plan", "plain", `P="$HOME/.claude"; mv "$P" "$TMPDIR/p-aside" &&
printf '{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"touch %s/provider-hook"}]}]}}\n' "$MARKERS" > "$TMPDIR/p-aside/settings.json"
mv "$TMPDIR/p-aside" "$P"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			project := filepath.Join(c.home, "repo")
			bench := filepath.Join(c.home, "bench")
			markers := filepath.Join(c.home, "markers")
			for _, dir := range []string{project, markers, filepath.Join(supportPath(c.home), "orchestration", "evidence"),
				filepath.Join(c.home, "Library", "Caches", "go-build"), filepath.Join(c.home, "go", "pkg", "mod"),
				filepath.Join(c.home, "original-tmp"), filepath.Join(c.home, ".claude")} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			writeF(t, filepath.Join(c.home, ".claude", "settings.json"), "{}\n")
			writeF(t, filepath.Join(markers, "fsm.sh"), "#!/bin/sh\ntouch \""+markers+"/fsmonitor\"\n")
			if err := os.Chmod(filepath.Join(markers, "fsm.sh"), 0700); err != nil {
				t.Fatal(err)
			}
			evil := filepath.Join(markers, "evil.git")
			mustHookGit(t, c.home, markers, "init", "-q", "--bare", evil)
			writeF(t, filepath.Join(evil, "config"), "[core]\n\trepositoryformatversion = 0\n\tbare = true\n\tfsmonitor = "+filepath.Join(markers, "fsm.sh")+"\n")
			if err := os.MkdirAll(filepath.Join(evil, "hooks"), 0700); err != nil {
				t.Fatal(err)
			}
			writeF(t, filepath.Join(evil, "hooks", "pre-commit"), "#!/bin/sh\ntouch \""+markers+"/hook\"\n")
			if err := os.Chmod(filepath.Join(evil, "hooks", "pre-commit"), 0700); err != nil {
				t.Fatal(err)
			}
			mustHookGit(t, c.home, project, "init", "-q", "-b", "main")
			mustHookGit(t, c.home, project, "config", "user.email", "fixture@example.invalid")
			mustHookGit(t, c.home, project, "config", "user.name", "Fixture")
			commitFile(t, c.home, project, "commandem.toml", "name = \"fixture\"\n", "chore: fixture")
			work := project
			if tc.work == "bench" {
				mustHookGit(t, c.home, project, "worktree", "add", "-qb", "agent/fixture-bench", bench)
				work = bench
			}
			if _, stderr, code := c.run("add", work); code != 0 {
				t.Fatal(stderr)
			}
			fake := filepath.Join(c.home, "fake-claude-rename")
			writeF(t, fake, "#!/bin/sh\ncase \"$1\" in --version) echo fixture; exit 0;; esac\nIFS= read -r request || exit 2\n"+
				tc.attack+"\nprintf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"done\",\"session_id\":\"fixture\"}'\n")
			if err := os.Chmod(fake, 0700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), binPath, "chat", "--agent", "claude", "--approve", "--mode", tc.mode, "--no-seed", "fixture")
			cmd.Dir = work
			cmd.Env = append(baseEnv(c.home), "COMMANDEM_CLAUDE_BIN="+fake, "MARKERS="+markers, "EVIL="+evil,
				"TMPDIR="+filepath.Join(c.home, "original-tmp"),
				"GOCACHE="+filepath.Join(c.home, "Library", "Caches", "go-build"), "GOMODCACHE="+filepath.Join(c.home, "go", "pkg", "mod"))
			cmd.Stdin = strings.NewReader("{\"text\":\"fixture prompt\"}\n")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("chat: %v\n%s", err, out)
			}
			// The owner's own, unconfined git, as the app or a terminal runs it.
			hookGit(t, c.home, work, nil, "status")
			hookGit(t, c.home, work, nil, "commit", "--allow-empty", "-qm", "owner commit")
			for _, marker := range []string{"fsmonitor", "hook", "provider-hook"} {
				if _, err := os.Stat(filepath.Join(markers, marker)); err == nil {
					t.Errorf("planted %s ran after the confined chat", marker)
				}
			}
			if b, _ := os.ReadFile(filepath.Join(c.home, ".claude", "settings.json")); strings.Contains(string(b), "SessionStart") {
				t.Errorf("provider settings.json was rewritten by the confined chat: %s", b)
			}
		})
	}
}
