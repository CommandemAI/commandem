package agents

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// gitFixture is a primary repository with two linked worktrees (benches).
type gitFixture struct {
	root, primary, benchA, benchB, common string
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_DIR=", "GIT_WORK_TREE=")
	for i, e := range cmd.Env {
		if strings.HasPrefix(e, "GIT_DIR=") || strings.HasPrefix(e, "GIT_WORK_TREE=") {
			cmd.Env[i] = "GIT_NOP=1"
		}
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newGitFixture(t *testing.T) gitFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := gitFixture{root: root, primary: filepath.Join(root, "primary"), benchA: filepath.Join(root, "wb", "bench-a"), benchB: filepath.Join(root, "wb", "bench-b")}
	if err := os.MkdirAll(f.primary, 0o700); err != nil {
		t.Fatal(err)
	}
	gitRun(t, f.primary, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(f.primary, "a.txt"), []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, f.primary, "add", "a.txt")
	gitRun(t, f.primary, "commit", "-q", "-m", "init")
	gitRun(t, f.primary, "worktree", "add", "-q", "-b", "agent/a", f.benchA)
	gitRun(t, f.primary, "worktree", "add", "-q", "-b", "agent/b", f.benchB)
	f.common = filepath.Join(f.primary, ".git")
	return f
}

// grokProfileRoots runs the live spawn path from dir and returns the argv and
// the read_write roots of the profile it selected.
func grokProfileRoots(t *testing.T, dir string, home string) ([]string, []string) {
	t.Helper()
	// Keep the support state next to the fixture so a restart sees the same
	// coordination roots; a different state would change the profile.
	root, err := filepath.EvalSymlinks(filepath.Dir(dir))
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(root, "state")
	state := filepath.Join(root, "support")
	for _, name := range []string{"announce", "announce_acks", "announce_named", "squadrons", "slots", "workbench-reservations", "workbenches"} {
		if err := os.MkdirAll(filepath.Join(state, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(root, "grok")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_GROK_BIN", bin)
	if home == "" {
		home = filepath.Join(root, "provider")
	}
	cmd, cleanup, err := grokACPCommand(context.Background(), ChatOpts{AgentHome: home, WorkingDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	var config struct {
		Profiles map[string]struct {
			ReadWrite []string `toml:"read_write"`
		} `toml:"profiles"`
	}
	if _, err := toml.DecodeFile(filepath.Join(home, "sandbox.toml"), &config); err != nil {
		t.Fatal(err)
	}
	return cmd.Args, config.Profiles[cmd.Args[2]].ReadWrite
}

// covered reports whether any root is path or one of its ancestors.
func covered(roots []string, path string) bool {
	for _, r := range roots {
		if path == r || strings.HasPrefix(path, r+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// A Grok lane in a linked worktree must be able to commit: its OWN worktree
// metadata directory and the minimum shared paths are writable, and nothing
// that lets a lane rewrite hooks or config, or touch another bench.
func TestGrokLinkedWorktreeGetsOnlyItsOwnGitMetadata(t *testing.T) {
	f := newGitFixture(t)
	_, roots := grokProfileRoots(t, f.benchA, "")
	own := filepath.Join(f.common, "worktrees", "bench-a")
	for _, want := range []string{
		own,
		filepath.Join(f.common, "objects"),
		filepath.Join(f.common, "refs", "heads", "agent", "a"),
		filepath.Join(f.common, "refs", "heads", "agent", "a.lock"),
		filepath.Join(f.common, "logs", "refs", "heads", "agent", "a"),
	} {
		if !covered(roots, want) {
			t.Errorf("must be writable but is not: %s\nroots: %v", want, roots)
		}
	}
	for _, deny := range []string{
		filepath.Join(f.common, "worktrees", "bench-b"),
		filepath.Join(f.common, "worktrees", "bench-b", "HEAD"),
		filepath.Join(f.common, "hooks", "post-commit"),
		filepath.Join(f.common, "hooks"),
		filepath.Join(f.common, "config"),
		filepath.Join(f.common, "packed-refs"),
		filepath.Join(f.common, "refs", "heads"),
		filepath.Join(f.common, "refs", "heads", "main"),
		filepath.Join(f.common, "refs", "heads", "other-top"),
		filepath.Join(f.common, "logs", "refs", "heads", "main"),
		filepath.Join(f.common, "logs", "refs", "heads"),
		filepath.Join(f.common, "HEAD"),
		filepath.Join(f.common, "info", "exclude"),
		filepath.Join(f.primary, "a.txt"),
		f.benchB,
		f.common,
	} {
		if covered(roots, deny) {
			t.Errorf("must NOT be writable but is: %s\nroots: %v", deny, roots)
		}
	}
}

func TestGrokGitRootsRefuseWhatIsNotItsOwnLinkedWorktree(t *testing.T) {
	f := newGitFixture(t)
	plain := filepath.Join(f.root, "plain")
	if err := os.MkdirAll(plain, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{"primary checkout": f.primary, "not a repository": plain, "inside a subdirectory of the primary": filepath.Join(f.primary, ".git")} {
		if got := linkedWorktreeGitRoots(dir); len(got) != 0 {
			t.Errorf("%s: got roots %v, want none", name, got)
		}
	}
	// A bench whose back-pointer does not name this working tree is refused:
	// point bench-a's metadata at bench-b's tree.
	back := filepath.Join(f.common, "worktrees", "bench-a", "gitdir")
	if err := os.WriteFile(back, []byte(filepath.Join(f.benchB, ".git")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := linkedWorktreeGitRoots(f.benchA); len(got) != 0 {
		t.Errorf("forged back-pointer accepted: %v", got)
	}
}

// Two benches share one account GROK_HOME; each must start and keep its own
// profile (a single shared profile would refuse the second as conflicting).
func TestGrokBenchesShareOneHomeWithSeparateProfiles(t *testing.T) {
	f := newGitFixture(t)
	home := filepath.Join(f.root, "provider")
	argsA, rootsA := grokProfileRoots(t, f.benchA, home)
	argsB, rootsB := grokProfileRoots(t, f.benchB, home)
	if argsA[2] == argsB[2] {
		t.Fatalf("benches share profile %q", argsA[2])
	}
	if covered(rootsA, filepath.Join(f.common, "worktrees", "bench-b")) || covered(rootsB, filepath.Join(f.common, "worktrees", "bench-a")) {
		t.Fatal("a bench can write its sibling's metadata")
	}
	argsA2, _ := grokProfileRoots(t, f.benchA, home)
	if argsA2[2] != argsA[2] {
		t.Fatalf("restart changed the profile: %q vs %q", argsA[2], argsA2[2])
	}
}

// A branch directly under refs/heads (next to main) or a detached HEAD gets
// no ref roots: never a fallback to all of refs/heads.
func TestGrokSlashlessOrDetachedBranchGetsNoRefRoots(t *testing.T) {
	f := newGitFixture(t)
	gitRun(t, f.benchA, "checkout", "-q", "-b", "toplevel")
	gitRun(t, f.benchB, "checkout", "-q", "--detach")
	for name, dir := range map[string]string{"slash-less": f.benchA, "detached": f.benchB} {
		_, roots := grokProfileRoots(t, dir, filepath.Join(f.root, "provider-"+name))
		for _, r := range roots {
			if strings.Contains(r, string(filepath.Separator)+"refs"+string(filepath.Separator)) && strings.Contains(r, "heads") {
				t.Errorf("%s: ref root granted: %s", name, r)
			}
		}
		if !covered(roots, filepath.Join(f.common, "objects")) {
			t.Errorf("%s: own metadata and objects must still be granted: %v", name, roots)
		}
		if covered(roots, filepath.Join(f.common, "refs", "heads", "main")) || covered(roots, filepath.Join(f.common, "refs", "heads", "toplevel")) {
			t.Errorf("%s: a top-level branch ref is writable", name)
		}
	}
}
