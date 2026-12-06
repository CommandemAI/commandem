package agents

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// A sandboxed Antigravity lane in a linked worktree must be able to commit
// (own gitdir, objects, own branch namespace) under the REAL seatbelt
// profile, and must not be able to write another bench's metadata, hooks,
// config, refs/heads/main or an unrelated top-level ref.
func TestAntigravitySeatbeltLinkedWorktreeCommit(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("sandbox-exec unavailable on this platform")
	}
	f := newGitFixture(t)
	home := filepath.Join(f.root, "home")
	support := filepath.Join(f.root, "support")
	for _, d := range []string{home, support} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("COMMANDEM_SLOT_SUPPORT_DIR", support)
	ctx, cleanup, err := prepareAntigravitySeatbelt(context.Background(), home, f.benchA, "bypassPermissions")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	run := func(script string) error {
		raw := exec.CommandContext(ctx, "/bin/sh", "-c", script)
		raw.Dir = f.benchA
		raw.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		confined := confineAntigravityCommand(ctx, raw)
		if confined.Err != nil {
			t.Fatal(confined.Err)
		}
		out, err := confined.CombinedOutput()
		if err != nil {
			t.Logf("%s: %v: %s", script, err, strings.TrimSpace(string(out)))
		}
		return err
	}
	mainRef := filepath.Join(f.common, "refs", "heads", "main")
	mainBefore, _ := os.ReadFile(mainRef)
	before := gitRun(t, f.benchA, "rev-parse", "HEAD")
	if err := run("git -c user.name=t -c user.email=t@example.invalid -c commit.gpgsign=false commit -q --allow-empty -m probe"); err != nil {
		t.Errorf("a sandboxed lane must be able to commit in its own worktree: %v", err)
	}
	if gitRun(t, f.benchA, "rev-parse", "HEAD") == before {
		t.Error("the commit did not advance HEAD")
	}
	for name, target := range map[string]string{
		"sibling bench metadata": filepath.Join(f.common, "worktrees", "bench-b", "probe"),
		"hooks":                  filepath.Join(f.common, "hooks", "probe"),
		"common dir top level":   filepath.Join(f.common, "probe-top"),
		"top-level ref":          filepath.Join(f.common, "refs", "heads", "probe-top"),
		"primary checkout":       filepath.Join(f.primary, "probe-checkout"),
	} {
		_ = run("echo x > " + target)
		if _, err := os.Stat(target); err == nil {
			t.Errorf("%s: write to %s succeeded", name, target)
			os.Remove(target)
		}
	}
	for _, name := range []string{"config", filepath.Join("refs", "heads", "main")} {
		path := filepath.Join(f.common, name)
		was, _ := os.ReadFile(path)
		_ = run("echo x >> " + path)
		if now, _ := os.ReadFile(path); string(now) != string(was) {
			t.Errorf("append to %s succeeded", path)
			os.WriteFile(path, was, 0o644)
		}
	}
	if now, _ := os.ReadFile(mainRef); string(now) != string(mainBefore) {
		t.Error("refs/heads/main changed")
	}
}

// A slash-less branch or a detached HEAD gets no ref roots in the seatbelt.
func TestAntigravitySeatbeltSlashlessBranchCannotCommit(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("sandbox-exec unavailable on this platform")
	}
	f := newGitFixture(t)
	gitRun(t, f.benchA, "checkout", "-q", "-b", "toplevel")
	home := filepath.Join(f.root, "home")
	support := filepath.Join(f.root, "support")
	for _, d := range []string{home, support} {
		os.MkdirAll(d, 0o700)
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("COMMANDEM_SLOT_SUPPORT_DIR", support)
	ctx, cleanup, err := prepareAntigravitySeatbelt(context.Background(), home, f.benchA, "bypassPermissions")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	raw := exec.CommandContext(ctx, "/bin/sh", "-c", "git -c user.name=t -c user.email=t@example.invalid -c commit.gpgsign=false commit -q --allow-empty -m probe")
	raw.Dir = f.benchA
	raw.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	confined := confineAntigravityCommand(ctx, raw)
	before := gitRun(t, f.benchA, "rev-parse", "HEAD")
	_ = confined.Run()
	if gitRun(t, f.benchA, "rev-parse", "HEAD") != before {
		t.Fatal("a slash-less branch must not be able to commit (no ref roots, no fallback)")
	}
}
