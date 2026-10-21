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

// TestNotifyExitsOnBinarySwap drives the real, compiled `commandem notify`
// subprocess end to end (roadmap Mission m-95821360's notify/node
// inventory): a dedicated binary copy, confirmed live via its own
// "notify watcher started" stderr line, then atomically replaced on disk.
// The process must notice and exit cleanly (status 0, naming the reason).
func TestNotifyExitsOnBinarySwap(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha") // notify's snapshot.Fetch needs at least one source

	dir := t.TempDir()
	exePath := filepath.Join(dir, filepath.Base(binPath))
	copyExecutable(t, exePath)

	cmd := exec.Command(exePath, "notify", "--interval", "5s")
	cmd.Env = append(baseEnv(c.home),
		"COMMANDEM_BINARY_WATCH_INTERVAL=200ms",
	)
	var stderr lockedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start notify: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	reaped := false
	defer func() {
		if !reaped {
			if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("kill leftover notify process: %v", err)
			}
			<-done
		}
	}()

	if !waitForSubstring(&stderr, "notify watcher started", 5*time.Second) {
		t.Fatalf("notify never logged readiness within 5s; stderr so far:\n%s", stderr.String())
	}

	atomicReplaceExecutable(t, exePath)

	select {
	case err := <-done:
		reaped = true
		if err != nil {
			t.Errorf("notify exited non-zero after a binary swap: %v\nstderr:\n%s", err, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("notify did not exit within 5s of its binary being replaced (interval=200ms); stderr so far:\n%s", stderr.String())
	}

	if !strings.Contains(stderr.String(), "installed binary was replaced") {
		t.Errorf("notify exit did not name the binary-swap reason on stderr:\n%s", stderr.String())
	}
}

// TestNotifyBinaryWatchOptOut confirms the generic COMMANDEM_NO_BINARY_WATCH=1
// disables the detector for `commandem notify` too.
func TestNotifyBinaryWatchOptOut(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	dir := t.TempDir()
	exePath := filepath.Join(dir, filepath.Base(binPath))
	copyExecutable(t, exePath)

	cmd := exec.Command(exePath, "notify", "--interval", "5s")
	cmd.Env = append(baseEnv(c.home),
		"COMMANDEM_BINARY_WATCH_INTERVAL=200ms",
		"COMMANDEM_NO_BINARY_WATCH=1",
	)
	var stderr lockedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start notify: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() {
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("kill notify process: %v", err)
		}
		<-done
	}()

	if !waitForSubstring(&stderr, "notify watcher started", 5*time.Second) {
		t.Fatalf("notify never logged readiness within 5s; stderr so far:\n%s", stderr.String())
	}

	atomicReplaceExecutable(t, exePath)

	select {
	case err := <-done:
		t.Fatalf("notify exited even with COMMANDEM_NO_BINARY_WATCH=1 set: %v\nstderr:\n%s", err, stderr.String())
	case <-time.After(2 * time.Second):
		// Expected: opted out, it keeps running past the point
		// TestNotifyExitsOnBinarySwap proves it would otherwise have exited by.
	}
}
