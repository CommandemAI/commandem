package agents

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// Mission m-f3cedb8a: a Claude chat in a registered project's PRIMARY
// checkout lands its lanes' work, so its floor must reach that repository's
// own linked worktrees and git common dir whatever its lane role (an empty
// role used to get EPERM). A workbench chat keeps the narrow floor: its own
// slot only. Neither reaches another repository's worktree or ~/.ssh, and a
// zsh here-document works in both.
func TestClaudeChatFloorPrimaryCheckoutRoots(t *testing.T) {
	skipUnlessDarwin(t, "the macOS sandbox-exec chat floor (PrepareClaudeChatSandbox builds no sandbox context off darwin)")
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("the Claude chat floor is macOS Seatbelt only")
	}
	if _, err := exec.LookPath("zsh"); err != nil {
		t.Skip("zsh not installed")
	}
	resolve := func(p string) string {
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	home, support, tmpBase := resolve(t.TempDir()), resolve(t.TempDir()), resolve(t.TempDir())
	t.Setenv("TMPDIR", resolve(t.TempDir()))
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("GOCACHE", "")
	t.Setenv("GOMODCACHE", "")
	old := claudeScratchTmp
	claudeScratchTmp = tmpBase
	t.Cleanup(func() { claudeScratchTmp = old })

	primary := filepath.Join(home, "Code", "proj")
	slotA := filepath.Join(home, "Code", "worktrees", "proj-a")
	slotB := filepath.Join(home, "Code", "worktrees", "proj-b")
	foreign := filepath.Join(home, "Code", "worktrees", "other-repo-1")
	ssh := filepath.Join(home, ".ssh")
	for _, d := range []string{primary, foreign, ssh} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	git := func(dir string, args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git(primary, "init", "-q", "-b", "main")
	git(primary, "commit", "-q", "--allow-empty", "-m", "init")
	git(primary, "worktree", "add", "-q", "-b", "agent/a", slotA)
	git(primary, "worktree", "add", "-q", "-b", "agent/b", slotB)
	if _, err := registry.Register(registry.ProjectConfig{Name: "proj", WorkingDir: primary}); err != nil {
		t.Fatal(err)
	}

	prepare := func(work string) claudeChatSandbox {
		ctx, cleanup, err := PrepareClaudeChatSandbox(t.Context(), ChatOpts{WorkingDir: work, Mode: "default"})
		if err != nil {
			t.Fatalf("prepare floor for %s: %v", work, err)
		}
		t.Cleanup(cleanup)
		return ctx.Value(claudeChatSandboxKey{}).(claudeChatSandbox)
	}
	run := func(p claudeChatSandbox, env []string, shell string, args ...string) error {
		name, argv, err := sandbox.WrapWithApprovedSockets(shell, args,
			nil, p.roots, p.files, p.protected, p.entries, p.patterns, nil, p.allows, false, p.readDenials...)
		if err != nil {
			t.Fatalf("wrap: %v", err)
		}
		cmd := exec.Command(name, argv...)
		cmd.Env = append(os.Environ(), append([]string{"TMPDIR=" + p.temp}, env...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%v: %s", err, out)
		}
		return nil
	}
	// Seatbelt cannot nest: inside an already confined session (a Commandem
	// chat running this test) sandbox_apply fails. There the checks fall back
	// to the floor's own root and protected lists, a weaker structural check
	// that is logged so the result is not mistaken for a Seatbelt run.
	nested := exec.Command("/usr/bin/sandbox-exec", "-p", "(version 1)(allow default)", "/usr/bin/true").Run() != nil
	if nested {
		t.Log("Seatbelt cannot nest here; checking root lists structurally, not under a real profile")
	}
	under := func(root, path string) bool {
		return path == root || len(path) > len(root) && path[:len(root)+1] == root+"/"
	}
	covered := func(p claudeChatSandbox, path string) error {
		for _, deny := range p.protected {
			if under(deny, path) {
				return fmt.Errorf("protected by %s", deny)
			}
		}
		for _, pattern := range p.patterns {
			if regexp.MustCompile(pattern).MatchString(path) {
				return fmt.Errorf("protected by pattern %s", pattern)
			}
		}
		// entries guard the directory entry itself (rename, delete), not
		// the files inside it.
		for _, entry := range p.entries {
			if entry == path {
				return fmt.Errorf("immutable entry %s", entry)
			}
		}
		for _, root := range p.roots {
			if under(root, path) {
				return nil
			}
		}
		return fmt.Errorf("no writable root covers %s", path)
	}
	write := func(p claudeChatSandbox, path string) error {
		if nested {
			return covered(p, path)
		}
		return run(p, nil, "/bin/sh", "-c", floorWriteProbe, "sh", path)
	}
	heredoc := func(p claudeChatSandbox, prefix string) error {
		if nested {
			return covered(p, filepath.Join(prefix+"XXXX"))
		}
		return run(p, []string{"TMPPREFIX=" + prefix}, "/bin/zsh", "-f", "-c", "cat <<'EOF' >/dev/null\nx\nEOF")
	}

	t.Run("primary checkout", func(t *testing.T) {
		p := prepare(primary)
		for _, path := range []string{
			filepath.Join(slotA, "landed.txt"),
			filepath.Join(slotB, "landed.txt"),
			filepath.Join(primary, ".git", "probe"),
			filepath.Join(primary, ".git", "packed-refs.lock"),
			filepath.Join(primary, ".git", "packed-refs"),
			filepath.Join(primary, ".git", "ORIG_HEAD.lock"),
			filepath.Join(primary, ".git", "CHERRY_PICK_HEAD"),
		} {
			if err := write(p, path); err != nil {
				t.Errorf("primary-checkout floor refused a landing write %s: %v", path, err)
			}
		}
		for _, path := range []string{
			filepath.Join(foreign, "x.txt"),
			filepath.Join(ssh, "key"),
			filepath.Join(primary, ".git", "hooks", "pre-commit"),
			filepath.Join(primary, ".git", "config"),
			filepath.Join(primary, ".git", "config.lock"),
			// The pointer rule applies to future slots as well as existing slots.
			filepath.Join(primary, ".git", "worktrees", "proj-new", "gitdir"),
			filepath.Join(primary, ".git", "worktrees", "proj-new", "commondir"),
			filepath.Join(primary, ".git", "worktrees", "proj-new", "config.worktree"),
			// Existing slots' pointers stay protected: no repointing.
			filepath.Join(primary, ".git", "worktrees", "proj-a", "gitdir"),
			filepath.Join(primary, ".git", "worktrees", "proj-a", "commondir"),
			filepath.Join(primary, ".git", "worktrees", "proj-b", "config.worktree"),
			filepath.Join(primary, ".git", "worktrees", "proj-b", "gitdir.lock"),
		} {
			if err := write(p, path); err == nil {
				t.Errorf("primary-checkout floor allowed %s", path)
			}
		}
		if p.widened == "" {
			t.Error("widened roots were not disclosed")
		}
		if err := heredoc(p, claudeChatTmpPrefix(p.temp)); err != nil {
			t.Errorf("heredoc under the chat TMPPREFIX failed: %v", err)
		}
		// Control: zsh's default /tmp/zsh prefix is outside the floor.
		if err := heredoc(p, "/tmp/zsh"); err == nil {
			t.Error("heredoc control: /tmp/zsh was writable, so the check cannot discriminate")
		}
	})

	t.Run("workbench", func(t *testing.T) {
		p := prepare(slotA)
		if err := write(p, filepath.Join(slotA, "own.txt")); err != nil {
			t.Errorf("workbench floor refused its own slot: %v", err)
		}
		for _, path := range []string{
			filepath.Join(slotB, "sibling.txt"),
			filepath.Join(foreign, "x.txt"),
			filepath.Join(ssh, "key"),
		} {
			if err := write(p, path); err == nil {
				t.Errorf("workbench floor allowed %s", path)
			}
		}
		if p.widened != "" {
			t.Errorf("workbench chat got primary landing roots: %s", p.widened)
		}
		if err := heredoc(p, claudeChatTmpPrefix(p.temp)); err != nil {
			t.Errorf("workbench heredoc under the chat TMPPREFIX failed: %v", err)
		}
	})
}
