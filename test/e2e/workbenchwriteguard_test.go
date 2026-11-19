package e2e

// The workbench write-footgun guard (internal/workbench.DetectCrossWorktreeWrite
// + cmd/commandem's guardWriteTarget) catches a cwd/target worktree mismatch
// that ONLY the real binary, invoked from a REAL cwd inside a REAL linked git
// worktree, can exercise end to end -- a unit test on the pure detection logic
// (internal/workbench/guard_test.go) proves the mechanism, but not that
// `commandem roadmap` actually calls it, reads the right flag, or leaves the
// primary checkout's file untouched on disk. This is exactly the gap the e2e
// harness exists to close (see the package doc in e2e_test.go).
//
// Trigger: three coordinator-dispatched lanes on 2026-10-20, each working in
// its own `commandem workbench`, ran `commandem roadmap Commandem --add ...`
// and silently wrote the PRIMARY checkout's commandem.toml because
// resolveProject resolves "Commandem" by NAME regardless of cwd.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/workbench"
)

// runInDirStdin is runInDir's stdin-feeding sibling (needed for `manifest
// --write`, which reads a JSON patch from stdin); the shared harness has
// runInDir (no stdin) and runStdin (no dir) but not both together.
func runInDirStdin(c *cli, dir, stdin string, args ...string) (string, string, int) {
	c.t.Helper()
	cmd := exec.Command(binPath, args...)
	cmd.Dir = dir
	cmd.Env = baseEnv(c.home)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		c.t.Fatalf("run %v: %v", args, err)
	}
	return out.String(), errb.String(), code
}

// TestWorkbenchWriteGuardRefusesCrossWorktreeRoadmapWrite reproduces the
// exact footgun: cwd is a workbench worktree of "Primary", but the roadmap
// pattern names "Primary" itself (the primary checkout's own registered
// name) -- a write that would otherwise land in a completely different
// worktree than the one the agent is sitting in.
func TestWorkbenchWriteGuardRefusesCrossWorktreeRoadmapWrite(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("Primary")

	if out, stderr, code := c.run("workbench", "new", "claude-x", "Primary"); code != 0 {
		t.Fatalf("workbench new exited %d: %s%s", code, out, stderr)
	}
	wt := workbench.DirFor(repo, "Primary", "claude-x")
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("worktree not created at %s: %v", wt, err)
	}

	before, err := os.ReadFile(filepath.Join(repo, "commandem.toml"))
	if err != nil {
		t.Fatal(err)
	}

	// From INSIDE the workbench, target the PRIMARY project's own name --
	// the exact command the three lanes ran on 2026-10-20.
	out, stderr, code := c.runInDir(wt, "roadmap", "Primary", "--add", "Should never land in primary")
	if code == 0 {
		t.Fatalf("expected refusal, got exit 0: %s%s", out, stderr)
	}
	if !strings.Contains(stderr, "Primary-claude-x") {
		t.Fatalf("refusal didn't name the caller's own workbench project:\n%s", stderr)
	}
	if !strings.Contains(stderr, "--primary") {
		t.Fatalf("refusal didn't name the override flag:\n%s", stderr)
	}

	after, err := os.ReadFile(filepath.Join(repo, "commandem.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("primary checkout's commandem.toml was modified despite the refusal\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if strings.Contains(string(after), "Should never land in primary") {
		t.Fatalf("mission text leaked into the primary checkout:\n%s", after)
	}

	// The CORRECT command, targeting the workbench's own registered
	// project, must succeed and land in the WORKBENCH's commandem.toml,
	// never the primary's.
	out, stderr, code = c.run("roadmap", "Primary-claude-x", "--add", "Correctly scoped mission")
	if code != 0 {
		t.Fatalf("targeting the workbench's own project failed: %d\n%s%s", code, out, stderr)
	}
	wtManifest, err := os.ReadFile(filepath.Join(wt, "commandem.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wtManifest), "Correctly scoped mission") {
		t.Fatalf("mission did not land in the workbench's own manifest:\n%s", wtManifest)
	}
	after, err = os.ReadFile(filepath.Join(repo, "commandem.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("primary checkout's commandem.toml changed after a correctly-scoped workbench write\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// TestWorkbenchWriteGuardPrimaryOverride proves the named escape hatch: an
// operator who explicitly passes --primary from inside the workbench gets
// the write they asked for, disclosed on stderr rather than silent.
func TestWorkbenchWriteGuardPrimaryOverride(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("Primary")
	if out, stderr, code := c.run("workbench", "new", "claude-x", "Primary"); code != 0 {
		t.Fatalf("workbench new exited %d: %s%s", code, out, stderr)
	}
	wt := workbench.DirFor(repo, "Primary", "claude-x")

	out, stderr, code := c.runInDir(wt, "roadmap", "Primary", "--add", "Deliberate override", "--primary")
	if code != 0 {
		t.Fatalf("--primary override was refused: %d\n%s%s", code, out, stderr)
	}
	if !strings.Contains(stderr, "--primary given") {
		t.Fatalf("override wasn't disclosed on stderr:\n%s", stderr)
	}
	after, err := os.ReadFile(filepath.Join(repo, "commandem.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(after), "Deliberate override") {
		t.Fatalf("--primary override did not actually write the primary checkout:\n%s", after)
	}
}

// TestWorkbenchWriteGuardManifestWrite covers a SECOND write verb
// (`manifest --write`) through the same guard, proving it is the shared
// choke point and not a roadmap-only special case.
func TestWorkbenchWriteGuardManifestWrite(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("Primary")
	if out, stderr, code := c.run("workbench", "new", "claude-x", "Primary"); code != 0 {
		t.Fatalf("workbench new exited %d: %s%s", code, out, stderr)
	}
	wt := workbench.DirFor(repo, "Primary", "claude-x")

	patch := `{"icon_emoji":"😀"}`
	cmd := []string{"manifest", "Primary", "--write"}
	outCh, errCh, code := runInDirStdin(c, wt, patch, cmd...)
	if code == 0 {
		t.Fatalf("manifest --write from the workbench against the primary project should be refused, got 0: %s%s", outCh, errCh)
	}
	if !strings.Contains(errCh, "Primary-claude-x") {
		t.Fatalf("refusal didn't name the caller's own workbench project:\n%s", errCh)
	}

	// Read-only (no --write) must NOT be guarded at all.
	if out, stderr, code := c.runInDir(wt, "manifest", "Primary"); code != 0 {
		t.Fatalf("read-only manifest from a different worktree was refused: %d\n%s%s", code, out, stderr)
	}
}
