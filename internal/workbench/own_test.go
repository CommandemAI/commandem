package workbench

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func ownGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func ownRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ownGit(t, dir, "init", "-q", "-b", "main")
	ownGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "init")
}

// Only real, registered, back-linked worktrees of THIS base repository count
// as its own workbenches (personalWrite workspace, 2026-12-08).
func TestOwnRegisteredDirs(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(root, "Code", "Commandem")
	other := filepath.Join(root, "Code", "Pathem")
	ownRepo(t, base)
	ownRepo(t, other)
	own := filepath.Join(root, "Code", "worktrees", "commandem-claude-4")
	untagged := filepath.Join(root, "Code", "worktrees", "commandem-claude-3")
	foreign := filepath.Join(root, "Code", "worktrees", "pathem-claude-1")
	ownGit(t, base, "worktree", "add", "-q", "-b", "agent/claude-4", own)
	ownGit(t, base, "worktree", "add", "-q", "-b", "agent/claude-3", untagged)
	ownGit(t, other, "worktree", "add", "-q", "-b", "agent/claude-1", foreign)

	// A forged workbench: its .git claims the base's worktree entry, but that
	// entry's back-pointer names the real workbench, not this one.
	forged := filepath.Join(root, "Code", "worktrees", "forged")
	if err := os.MkdirAll(forged, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(forged, ".git"), []byte("gitdir: "+filepath.Join(base, ".git", "worktrees", "commandem-claude-4")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A symlinked .git pointing at the real workbench's .git file.
	linked := filepath.Join(root, "Code", "worktrees", "linked")
	if err := os.MkdirAll(linked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(own, ".git"), filepath.Join(linked, ".git")); err != nil {
		t.Fatal(err)
	}

	tag := []string{Tag}
	cfgs := []registry.ProjectConfig{
		{Name: "Commandem", WorkingDir: base},
		{Name: "Commandem-claude-4", WorkingDir: own, Tags: tag},
		{Name: "Commandem-claude-3", WorkingDir: untagged},
		{Name: "Pathem-claude-1", WorkingDir: foreign, Tags: tag},
		{Name: "forged", WorkingDir: forged, Tags: tag},
		{Name: "linked", WorkingDir: linked, Tags: tag},
		{Name: "missing", WorkingDir: filepath.Join(root, "nope"), Tags: tag},
	}
	if got, want := OwnRegisteredDirs(base, cfgs), []string{own}; !reflect.DeepEqual(got, want) {
		t.Fatalf("own workbenches of the base: got %v, want %v", got, want)
	}
	if got := OwnRegisteredDirs(other, cfgs); !reflect.DeepEqual(got, []string{foreign}) {
		t.Fatalf("another base's workbenches: got %v", got)
	}
	// The registry stores working directories with "~"; both sides expand it.
	t.Setenv("HOME", root)
	tilde := []registry.ProjectConfig{{Name: "Commandem-claude-4", WorkingDir: "~/Code/worktrees/commandem-claude-4", Tags: tag}}
	if got := OwnRegisteredDirs("~/Code/Commandem", tilde); !reflect.DeepEqual(got, []string{own}) {
		t.Fatalf("a ~ working dir: got %v", got)
	}
	// A linked worktree is not a base: it owns no workbenches.
	if got := OwnRegisteredDirs(own, cfgs); len(got) != 0 {
		t.Fatalf("a workbench must not own workbenches: %v", got)
	}
}
