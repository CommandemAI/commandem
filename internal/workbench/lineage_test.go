package workbench

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func lgit(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestResolveBaseWorkbenchResolvesToPrimaryProject(t *testing.T) {
	primary := t.TempDir()
	lgit(t, primary, "init", "-q")
	lgit(t, primary, "commit", "-q", "--allow-empty", "-m", "base")
	lane := filepath.Join(t.TempDir(), "lane")
	lgit(t, primary, "worktree", "add", "-q", "-b", "agent/x", lane)
	// An unrelated name: only git can connect these two.
	cfgs := []registry.ProjectConfig{
		{Name: "Alpha", WorkingDir: primary},
		{Name: "Totally-different", WorkingDir: lane, Tags: []string{"agent-worktree"}},
	}
	b := resolveBaseIn("Totally-different", cfgs)
	if b.Project != "Alpha" || b.Worktree != "Totally-different" || b.Basis != "git" || b.HeadCommit == "" {
		t.Fatalf("lane must resolve to its primary project through git: %+v", b)
	}
	if self := resolveBaseIn("Alpha", cfgs); self.Project != "Alpha" || self.Worktree != "" || self.Basis != "git" {
		t.Fatalf("the base resolves to itself: %+v", self)
	}
}

func TestResolveBaseFallsBackToNameRuleWithoutGit(t *testing.T) {
	cfgs := []registry.ProjectConfig{
		{Name: "Base", WorkingDir: t.TempDir()},
		{Name: "Base-codex", WorkingDir: t.TempDir(), Tags: []string{"agent-worktree"}},
	}
	b := resolveBaseIn("Base-codex", cfgs)
	if b.Project != "Base" || b.Worktree != "Base-codex" || b.Basis != "name" {
		t.Fatalf("name rule fallback: %+v", b)
	}
}

func TestResolveBaseUnregisteredIsSelf(t *testing.T) {
	b := resolveBaseIn("ghost", nil)
	if b.Project != "ghost" || b.Basis != "unregistered" {
		t.Fatalf("%+v", b)
	}
	o := resolveBaseIn("Orphan-codex", []registry.ProjectConfig{{Name: "Orphan-codex", WorkingDir: t.TempDir(), Tags: []string{"agent-worktree"}}})
	if o.Project != "Orphan-codex" || o.Worktree != "Orphan-codex" || o.Basis != "self" {
		t.Fatalf("an orphan lane is visible as a lane with no base: %+v", o)
	}
}
