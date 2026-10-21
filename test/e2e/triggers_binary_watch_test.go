package e2e

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTriggersExitsOnBinarySwap drives the real, compiled `commandem
// triggers --watch` subprocess end to end (roadmap Mission m-95821360's
// follow-up inventory): `triggers --install` arms launchd.AutomationsInstall
// with KeepAlive=true (internal/launchd's automationsSpec), the exact same
// long-lived-loop shape as daemon/notify/slack -- so it carries the same
// stale-binary exposure those three were fixed for, and the original task
// explicitly left it unwired ("Honest scope note" in the commit that added
// daemon/web/node/notify's watchdog). This proves runTriggerWatcher now
// notices its own executable being replaced on disk (the atomic swap
// `make install-native` performs) and exits cleanly so launchd's
// KeepAlive=true restarts it onto the new binary.
func TestTriggersExitsOnBinarySwap(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha") // the watcher's initial snapshot.Fetch needs a source

	// Seed one rule with no DependsOn/Fallback (so DependencyWarnings is
	// empty and --watch is allowed to arm) that will never actually FIRE in
	// this test: its event only matches a run flagged VerifyFailed, and no
	// such run is ever written here. The watcher still starts its full
	// loop (initial snapshot fetch, pre-arm dedup, run-store poll) exactly
	// as `commandem triggers --install` would leave running across login.
	triggersPath := filepath.Join(c.home, "Library", "Application Support", "commandem", "triggers.toml")
	if err := os.MkdirAll(filepath.Dir(triggersPath), 0o755); err != nil {
		t.Fatal(err)
	}
	rule := "[[rule]]\nname    = \"verify-gate-failed\"\nproject = \"alpha\"\nevent   = \"verify_failed\"\ndo      = \"notify\"\n"
	if err := os.WriteFile(triggersPath, []byte(rule), 0o644); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	exePath := filepath.Join(dir, filepath.Base(binPath))
	copyExecutable(t, exePath)

	cmd := exec.Command(exePath, "triggers", "--watch", "--interval", "5s")
	cmd.Env = append(baseEnv(c.home),
		"COMMANDEM_BINARY_WATCH_INTERVAL=200ms",
	)
	var stderr lockedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start triggers --watch: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	reaped := false
	defer func() {
		if !reaped {
			if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("kill leftover triggers process: %v", err)
			}
			<-done
		}
	}()

	if !waitForSubstring(&stderr, "triggers armed", 5*time.Second) {
		t.Fatalf("triggers --watch never logged readiness within 5s; stderr so far:\n%s", stderr.String())
	}

	atomicReplaceExecutable(t, exePath)

	select {
	case err := <-done:
		reaped = true
		if err != nil {
			t.Errorf("triggers --watch exited non-zero after a binary swap: %v\nstderr:\n%s", err, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("triggers --watch did not exit within 5s of its binary being replaced (interval=200ms); stderr so far:\n%s", stderr.String())
	}

	if !strings.Contains(stderr.String(), "installed binary was replaced") {
		t.Errorf("triggers --watch exit did not name the binary-swap reason on stderr:\n%s", stderr.String())
	}
}

// TestTriggersBinaryWatchOptOut confirms the generic COMMANDEM_NO_BINARY_WATCH=1
// disables the detector for `commandem triggers --watch` too.
func TestTriggersBinaryWatchOptOut(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	triggersPath := filepath.Join(c.home, "Library", "Application Support", "commandem", "triggers.toml")
	if err := os.MkdirAll(filepath.Dir(triggersPath), 0o755); err != nil {
		t.Fatal(err)
	}
	rule := "[[rule]]\nname    = \"verify-gate-failed\"\nproject = \"alpha\"\nevent   = \"verify_failed\"\ndo      = \"notify\"\n"
	if err := os.WriteFile(triggersPath, []byte(rule), 0o644); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	exePath := filepath.Join(dir, filepath.Base(binPath))
	copyExecutable(t, exePath)

	cmd := exec.Command(exePath, "triggers", "--watch", "--interval", "5s")
	cmd.Env = append(baseEnv(c.home),
		"COMMANDEM_BINARY_WATCH_INTERVAL=200ms",
		"COMMANDEM_NO_BINARY_WATCH=1",
	)
	var stderr lockedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start triggers --watch: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() {
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("kill triggers process: %v", err)
		}
		<-done
	}()

	if !waitForSubstring(&stderr, "triggers armed", 5*time.Second) {
		t.Fatalf("triggers --watch never logged readiness within 5s; stderr so far:\n%s", stderr.String())
	}

	atomicReplaceExecutable(t, exePath)

	select {
	case err := <-done:
		t.Fatalf("triggers --watch exited even with COMMANDEM_NO_BINARY_WATCH=1 set: %v\nstderr:\n%s", err, stderr.String())
	case <-time.After(2 * time.Second):
		// Expected: opted out, it keeps running past the point
		// TestTriggersExitsOnBinarySwap proves it would otherwise have exited by.
	}
}
