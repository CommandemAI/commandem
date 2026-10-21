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

// TestNodeExitsOnBinarySwap drives the real, compiled `commandem node`
// subprocess end to end (roadmap Mission m-95821360's node inventory): an
// Outpost node is as long-lived as daemon/web, and an operator who rebuilds
// it without restarting would otherwise keep serving the phone and
// supervising the runner on stale code. Run with no --repos (an
// intentionally empty node, per node.go's own "continuing to serve an
// empty node" fallback) so the test needs no network/git access to stay
// hermetic. Confirmed live via /healthz on a random loopback port, then
// atomically replaced on disk; the process must exit cleanly (status 0,
// naming the reason), which also tears down its supervised runner child
// via the shared context (exec.CommandContext).
func TestNodeExitsOnBinarySwap(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	dir := t.TempDir()
	exePath := filepath.Join(dir, filepath.Base(binPath))
	copyExecutable(t, exePath)

	tokenPath := filepath.Join(dir, "node.tok")
	// node always requires dispatch-strength tokens (>= 32 chars).
	if err := os.WriteFile(tokenPath, []byte(strings.Repeat("n", 40)), 0o600); err != nil {
		t.Fatalf("write token file: %v", err)
	}
	addr := freeLoopbackAddr(t)
	workspace := filepath.Join(dir, "workspace")

	cmd := exec.Command(exePath, "node",
		"--listen", addr,
		"--token-file", tokenPath,
		"--workspace", workspace,
	)
	cmd.Env = append(baseEnv(c.home),
		"COMMANDEM_BINARY_WATCH_INTERVAL=200ms",
	)
	var stderr lockedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start node: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	reaped := false
	defer func() {
		if !reaped {
			if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("kill leftover node process: %v", err)
			}
			<-done
		}
	}()

	waitForWebReady(t, addr, 5*time.Second)

	atomicReplaceExecutable(t, exePath)

	select {
	case err := <-done:
		reaped = true
		if err != nil {
			t.Errorf("node exited non-zero after a binary swap: %v\nstderr:\n%s", err, stderr.String())
		}
	case <-time.After(8 * time.Second):
		t.Fatalf("node did not exit within 8s of its binary being replaced (interval=200ms); stderr so far:\n%s", stderr.String())
	}

	if !strings.Contains(stderr.String(), "installed binary was replaced") {
		t.Errorf("node exit did not name the binary-swap reason on stderr:\n%s", stderr.String())
	}
}
