//go:build !windows

package testleak

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func startMarked(t *testing.T, script, marker string, extra ...string) {
	t.Helper()
	cmd := exec.Command("/bin/sh", append([]string{"-c", script, marker}, extra...)...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
}

func TestWaitGoneReturnsOnlyAfterMarkedChildExits(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "waitgone-exits")
	startMarked(t, `sleep 0.6; :`, marker)
	start := time.Now()
	if left := waitGone(5*time.Second, marker); len(left) != 0 {
		t.Fatalf("child still listed after it should have exited: %v", left)
	}
	if time.Since(start) < 400*time.Millisecond {
		t.Fatalf("returned after %s, before the child could have exited", time.Since(start))
	}
}

func TestWaitGoneReportsASurvivorAtTheBound(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "waitgone-survivor")
	startMarked(t, `sleep 30; :`, marker)
	left := waitGone(300*time.Millisecond, marker)
	if len(left) != 1 {
		t.Fatalf("want the survivor reported, got %v", left)
	}
}

// The ordering control: a child keeps writing into the test's temp directory
// after the body returns, and records whether the directory was still there on
// every step. Without WaitForGroupExit the directory is removed under it
// ("gone"); with it every write lands and the child finishes.
func TestWaitForGroupExitRunsBeforeTempDirRemoval(t *testing.T) {
	done := t.TempDir()
	parent := t
	t.Run("child-writes-after-body", func(t *testing.T) {
		dir := t.TempDir()
		// Killed by the parent at its end, never by this subtest, so only the
		// helper can hold the removal back.
		startMarked(parent, `i=0; while [ $i -lt 16 ]; do if [ -d "$0" ]; then : > "$0/f$i"; else : > "$1/gone"; fi; i=$((i+1)); sleep 0.05; done; : > "$1/finished"`, dir, done)
		WaitForGroupExit(t, dir)
	})
	if _, err := os.Stat(filepath.Join(done, "gone")); err == nil {
		t.Fatal("the temp directory was removed while a child was still writing into it")
	}
	if _, err := os.Stat(filepath.Join(done, "finished")); err != nil {
		t.Fatal("the child did not finish its writes before cleanup")
	}
}
