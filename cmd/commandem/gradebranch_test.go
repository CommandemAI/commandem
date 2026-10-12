package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gradeBranch (phase 383) runs a project's check_command against a populated
// worktree and reports whether the DELIVERABLE builds/tests -- so a receipt's
// review starts from the branch's real state, not the run's stop reason (the
// 2026-09-05 fan-out lesson: a "failed" receipt over a clean branch).
func TestGradeBranch(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "marker"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// No check_command -> skipped (empty verdict), never a false pass/fail.
	if g, _ := gradeBranch(dir, ""); g != "" {
		t.Errorf("empty check_command graded %q, want skip", g)
	}
	if g, _ := gradeBranch(dir, "   "); g != "" {
		t.Errorf("blank check_command graded %q, want skip", g)
	}

	// A passing check runs IN the worktree dir and grades pass.
	if g, _ := gradeBranch(dir, "test -f marker"); g != "pass" {
		t.Errorf("passing check graded %q, want pass", g)
	}

	// A failing check grades fail and carries an output tail.
	g, detail := gradeBranch(dir, "echo boom-detail; exit 1")
	if g != "fail" {
		t.Errorf("failing check graded %q, want fail", g)
	}
	if !strings.Contains(detail, "boom-detail") {
		t.Errorf("fail detail missing output: %q", detail)
	}
}

// A gradeBranch pass must reflect the worktree's ACTUAL content (a real git
// worktree with a build), not just any shell truth -- the property the fan-out
// relies on. Uses `go build` in a tiny module so the grade means "it compiles".
func TestGradeBranchGradesRealBuild(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH")
	}
	// Under go.mod toolchain switching the test binary inherits the switched
	// toolchain's GOROOT, while gateEnv's PATH resolves a different `go`; that
	// pairing fails to compile ("version ... does not match go tool version").
	t.Setenv("GOROOT", "")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module g\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main(){}\n"), 0o644)
	if g, d := gradeBranch(dir, "go build ./..."); g != "pass" {
		t.Fatalf("buildable tree graded %q (%s), want pass", g, d)
	}
	// Break it: now the same check must fail.
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main(){ undefined_symbol() }\n"), 0o644)
	if g, _ := gradeBranch(dir, "go build ./..."); g != "fail" {
		t.Errorf("broken tree graded %q, want fail", g)
	}
}
