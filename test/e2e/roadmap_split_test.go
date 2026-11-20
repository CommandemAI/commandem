package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRoadmapSplitRoundTrip(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	run := func(args ...string) string {
		t.Helper()
		out, stderr, code := c.run(append([]string{"roadmap"}, args...)...)
		if code != 0 {
			t.Fatalf("%v exited %d: %s", args, code, stderr)
		}
		return out
	}
	run("alpha", "--add", "Split fixture", "--status", "now")
	run("alpha", "--set", "1", "--add-comment", "The comment survives.")
	run("alpha", "--set", "1", "--add-task", "The task survives.")
	before := run("alpha", "--json")
	run("migrate", "alpha")
	if got := run("alpha", "--json"); got != before {
		t.Fatal("dry run changed the roadmap")
	}
	run("migrate", "alpha", "--apply")
	run("migrate", "alpha", "--apply")
	if got := run("alpha", "--json"); got != before {
		t.Fatalf("split roadmap JSON changed: %s", got)
	}
	run("unsplit", "alpha", "--apply")
	if got := run("alpha", "--json"); got != before {
		t.Fatalf("restored roadmap JSON changed: %s", got)
	}
}

func TestRoadmapResolveSplitComments(t *testing.T) {
	c := newCLI(t)
	root := c.gitRepo("alpha")
	run := func(ok bool, args ...string) string {
		t.Helper()
		out, stderr, code := c.run(append([]string{"roadmap"}, args...)...)
		if (code == 0) != ok {
			t.Fatalf("%v exited %d: %s", args, code, stderr)
		}
		return out
	}
	run(true, "alpha", "--add", "Split fixture", "--status", "now")
	run(true, "migrate", "alpha", "--apply")
	mustHookGit(t, c.home, root, "add", "-A")
	mustHookGit(t, c.home, root, "commit", "-qm", "chore: split")
	trunk, _, _ := hookGit(t, c.home, root, nil, "branch", "--show-current")
	trunk = strings.TrimSpace(trunk)
	mustHookGit(t, c.home, root, "switch", "-c", "comments")
	run(true, "alpha", "--set", "1", "--add-comment", "One lane")
	mustHookGit(t, c.home, root, "commit", "-qam", "docs: comment one")
	mustHookGit(t, c.home, root, "switch", trunk)
	run(true, "alpha", "--set", "1", "--add-comment", "Other lane")
	mustHookGit(t, c.home, root, "commit", "-qam", "docs: comment two")
	if _, _, code := hookGit(t, c.home, root, nil, "merge", "comments"); code == 0 {
		t.Fatal("expected a competing comment conflict")
	}
	run(true, "resolve", "alpha")
	out := run(true, "alpha", "--json")
	if !strings.Contains(out, "One lane") || !strings.Contains(out, "Other lane") {
		t.Fatalf("resolved roadmap dropped a comment: %s", out)
	}
	out, _, _ = hookGit(t, c.home, root, nil, "diff", "--name-only", "--diff-filter=U")
	if strings.TrimSpace(out) != "" {
		t.Fatalf("unmerged index entries: %s", out)
	}
}

func TestRoadmapPortInlineBranch(t *testing.T) {
	c := newCLI(t)
	root := c.gitRepo("alpha")
	run := func(args ...string) string {
		t.Helper()
		out, stderr, code := c.run(append([]string{"roadmap"}, args...)...)
		if code != 0 {
			t.Fatalf("%v exited %d: %s", args, code, stderr)
		}
		return out
	}
	run("alpha", "--add", "Split fixture", "--status", "now")
	mustHookGit(t, c.home, root, "commit", "-qam", "chore: seed roadmap")
	trunk, _, _ := hookGit(t, c.home, root, nil, "branch", "--show-current")
	trunk = strings.TrimSpace(trunk)
	if _, stderr, code := c.run("workbench", "new", "codex", "alpha"); code != 0 {
		t.Fatalf("create workbench: %s", stderr)
	}
	lane := filepath.Join(filepath.Dir(root), "worktrees", "alpha-codex")
	run("alpha-codex", "--set", "1", "--title", "Lane title", "--add-comment", "Lane comment")
	mustHookGit(t, c.home, lane, "commit", "-qam", "docs: old roadmap")
	run("migrate", "alpha", "--apply")
	run("alpha", "--set", "1", "--title", "Trunk title")
	mustHookGit(t, c.home, root, "add", "-A")
	mustHookGit(t, c.home, root, "commit", "-qm", "chore: split and update")
	if _, stderr, code := c.run("workbench", "land", "codex", "alpha"); code == 0 || !strings.Contains(stderr, "roadmap port") {
		t.Fatalf("unported workbench was not refused with the port command: %d %s", code, stderr)
	}
	run("port", "alpha-codex", "--onto", trunk)
	out := run("alpha-codex", "--json")
	for _, want := range []string{"Trunk title", "Lane title", "Lane comment"} {
		if !strings.Contains(out, want) {
			t.Fatalf("port omitted %s: %s", want, out)
		}
	}
	out, _, _ = hookGit(t, c.home, lane, nil, "diff", "--name-only", "--diff-filter=U")
	if strings.TrimSpace(out) != "" {
		t.Fatalf("port left unmerged index entries: %s", out)
	}
}
