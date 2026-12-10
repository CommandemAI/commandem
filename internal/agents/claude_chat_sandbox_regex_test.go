package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// Every regex the Claude chat floor emits must load in Seatbelt. f742f6902
// emitted [A-Za-z0-9_.-]; Seatbelt rejects a trailing hyphen inside a bracket
// ("unterminated bracket expression", exit 65), which made the whole profile
// invalid and stopped every confined Claude chat in a workbench slot from
// starting. Each pattern is loaded in the same SBPL form approvedwrap uses.
func TestClaudeChatFloorRegexesLoadInSeatbelt(t *testing.T) {
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("the Claude chat floor is macOS Seatbelt only")
	}
	home, _ := floorTestEnv(t)
	primary := filepath.Join(home, "Code", "proj")
	slot := filepath.Join(home, "Code", "worktrees", "proj-w")
	if err := os.MkdirAll(primary, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"commit", "-q", "--allow-empty", "-m", "init"},
		{"worktree", "add", "-q", "-b", "agent/w", slot},
	} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = primary
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	p := prepareFloor(t, ChatOpts{WorkingDir: slot, Mode: "default"})
	if len(p.allows) == 0 {
		t.Fatal("an agent slot must emit at least one regex allow (the branch family); nothing to check")
	}
	check := func(kind, rule string) {
		profile := `(version 1)(allow default)(` + kind + ` file-write* (regex #"` + rule + `"))`
		if out, err := exec.Command("sandbox-exec", "-p", profile, "/usr/bin/true").CombinedOutput(); err != nil {
			t.Errorf("Seatbelt refused the %s regex %q: %v: %s", kind, rule, err, out)
		}
	}
	for _, rule := range p.allows {
		check("allow", rule)
	}
	for _, rule := range p.patterns {
		check("deny", rule)
	}
}
