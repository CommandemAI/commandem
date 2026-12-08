package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// `commandem policy test` for a base project counts that project's own
// registered workbenches as its workspace for personalWrite (2026-12-08: a
// lane's heredoc into its own workbench was asked as approval:wipe and timed
// out). Controls: another project's tree, another project's workbench, and a
// symlink or .. escaping the workbench still ask.
func TestPolicyTestOwnWorkbenchWrites(t *testing.T) {
	c := newCLI(t)
	base := c.gitRepo("ownwb-base")
	other := c.gitRepo("ownwb-other")
	own := filepath.Join(c.home, "Code", "worktrees", "ownwb-base-claude-1")
	otherBench := filepath.Join(c.home, "Code", "worktrees", "ownwb-other-claude-1")
	for _, wt := range []struct{ repo, dir, branch string }{
		{base, own, "agent/claude-1"}, {other, otherBench, "agent/claude-1"},
	} {
		if out, err := exec.Command("git", "-C", wt.repo, "worktree", "add", "-q", "-b", wt.branch, wt.dir).CombinedOutput(); err != nil {
			t.Fatalf("worktree add: %v\n%s", err, out)
		}
	}
	// Register both workbenches the way `workbench new` does (agent-worktree tag).
	// Register beside the base project's own entry (wherever this platform's
	// support directory is).
	var projects string
	_ = filepath.WalkDir(c.home, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == "ownwb-base.toml" && filepath.Base(filepath.Dir(path)) == "projects" {
			projects = filepath.Dir(path)
			return filepath.SkipAll
		}
		return nil
	})
	if projects == "" {
		t.Fatal("INVALID_INSTRUMENT: cannot find the registry directory")
	}
	for name, dir := range map[string]string{"ownwb-base-claude-1": own, "ownwb-other-claude-1": otherBench} {
		toml := fmt.Sprintf("name = %q\nworking_dir = %q\ntags = [\"agent-worktree\"]\n", name, dir)
		if err := os.MkdirAll(projects, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(projects, name+".toml"), []byte(toml), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(other, filepath.Join(own, "escape")); err != nil {
		t.Fatal(err)
	}

	verdict := func(project, command string) (string, string) {
		t.Helper()
		out, stderr, code := c.run("policy", "test", command, project, "--json")
		if code != 0 && code != 1 {
			t.Fatalf("policy test exit %d: %s", code, stderr)
		}
		var v struct {
			Verdict string `json:"verdict"`
			Rule    struct {
				Entry string `json:"entry"`
			} `json:"rule"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatalf("bad --json %q: %v", out, err)
		}
		return v.Verdict, v.Rule.Entry
	}
	heredoc := "cd " + own + " && cat > Tests.swift <<'EOF'\n@testable import X\nEOF"
	if v, e := verdict("ownwb-base", heredoc); v != "allow" {
		out, _, _ := c.run("policy", "test", heredoc, "ownwb-base", "--json")
		dotGit, _ := os.ReadFile(filepath.Join(own, ".git"))
		t.Errorf("(a) own workbench heredoc: verdict %s (%s), want allow\n%s\n.git=%s", v, e, out, dotGit)
	}
	for name, cmd := range map[string]string{
		"(b) another project's tree":      "echo x > " + filepath.Join(other, "notes.txt"),
		"(c) another project's workbench": "cd " + otherBench + " && cat > x.swift <<'EOF'\nx\nEOF",
		"(d) a symlink out of the bench":  "cd " + own + " && echo x > escape/notes.txt",
		"(d) a .. out of the bench":       "cd " + own + " && echo x > ../ownwb-other-claude-1/notes.txt",
	} {
		if v, e := verdict("ownwb-base", cmd); v != "ask" || e != "approval:wipe" {
			t.Errorf("%s: verdict %s (%s), want ask (approval:wipe)", name, v, e)
		}
	}
}
