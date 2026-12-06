package agents

import (
	"os/exec"
	"testing"
)

// Coordinator item: `git checkout -b <new>` and `git switch -c <new>` only
// create a branch at HEAD and do not write the tree, so they are not
// gate_control. A start point, a path, or a hook override still is.
func TestAntigravityBranchCreateIsNotGateControl(t *testing.T) {
	root := t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"checkout", "-b", "feature"}, false},
		{[]string{"checkout", "-q", "-b", "feature"}, false},
		{[]string{"checkout", "-B", "feature"}, false},
		{[]string{"switch", "-c", "feature"}, false},
		{[]string{"switch", "--create", "feature"}, false},
		// Controls: these still write the tree or override hooks.
		{[]string{"checkout", "main"}, true},
		{[]string{"checkout", "-b", "feature", "origin/main"}, true},
		{[]string{"switch", "-c", "feature", "origin/main"}, true},
		{[]string{"switch", "main"}, true},
		{[]string{"-c", "core.hooksPath=/tmp/x", "checkout", "-b", "feature"}, true},
	} {
		if got := antigravityGitProtectedControl(root, tc.args); got != tc.want {
			t.Errorf("git %q: gate_control=%v, want %v", tc.args, got, tc.want)
		}
	}
}
