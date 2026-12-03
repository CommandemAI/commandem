package e2e

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestDaemonExitsOnBinarySwap drives the real, compiled `commandem daemon`
// subprocess end to end (roadmap Mission m-95821360's daemon follow-up,
// the other process the coordinator found six days stale): a dedicated
// binary copy, started with --notify (so a deterministic "notification
// watcher started" log line proves the daemon's subsystems are actually
// running before the swap, mirroring how the stream/web checks wait for
// their own readiness signal), then atomically replaced on disk the way
// `make install-native` replaces ~/go/bin/commandem under the
// launchd-installed (KeepAlive=true) daemon. The process must notice and
// exit cleanly (status 0, naming the reason on stderr).
const daemonLoadCeiling = 60 * time.Second

// daemonExitLatencyBound is how long after the swap the daemon may take to
// exit. It is separate from daemonLoadCeiling, which only bounds a hang: a
// daemon that exits after 50 s is not hung but is not noticing the swap at
// its 200ms watch interval either. Measured 2026-12-03 over 15 runs at host
// load about 30: 25ms to 279ms. The bound leaves about 18x headroom over the
// worst run.
const daemonExitLatencyBound = 5 * time.Second

func TestDaemonExitsOnBinarySwap(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha") // the notify subsystem's snapshot.Fetch needs a source

	dir := t.TempDir()
	exePath := filepath.Join(dir, filepath.Base(binPath))
	copyExecutable(t, exePath)

	cmd := exec.Command(exePath, "daemon", "--tick", "500ms", "--notify", "--notify-interval", "5s")
	cmd.Env = append(baseEnv(c.home),
		"COMMANDEM_BINARY_WATCH_INTERVAL=200ms",
		"POLARIS_LOG_LEVEL=info",
	)
	var stderr lockedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	reaped := false
	defer func() {
		if !reaped {
			if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("kill leftover daemon process: %v", err)
			}
			<-done
		}
	}()

	// Both waits below return the moment their condition holds; the ceiling
	// only bounds a genuine hang, so it is sized for a saturated host
	// (the whole test took ~7s at load 300) rather than an idle one.
	if !waitForSubstring(&stderr, "notification watcher started", daemonLoadCeiling) {
		t.Fatalf("daemon never logged readiness within %s; stderr so far:\n%s", daemonLoadCeiling, stderr.String())
	}

	atomicReplaceExecutable(t, exePath)
	swapped := time.Now()

	select {
	case err := <-done:
		reaped = true
		latency := time.Since(swapped)
		t.Logf("swap-to-exit latency %s (bound %s)", latency, daemonExitLatencyBound)
		if latency > daemonExitLatencyBound {
			t.Errorf("daemon exited %s after its binary was replaced, over the %s latency bound (watch interval 200ms; the %s ceiling is only for hangs)", latency, daemonExitLatencyBound, daemonLoadCeiling)
		}
		if err != nil {
			t.Errorf("daemon exited non-zero after a binary swap: %v\nstderr:\n%s", err, stderr.String())
		}
	case <-time.After(daemonLoadCeiling):
		t.Fatalf("daemon did not exit within %s of its binary being replaced (interval=200ms); stderr so far:\n%s", daemonLoadCeiling, stderr.String())
	}

	if !strings.Contains(stderr.String(), "installed binary was replaced") {
		t.Errorf("daemon exit did not name the binary-swap reason on stderr:\n%s", stderr.String())
	}
}

// lockedBuffer is a bytes.Buffer safe for one writer goroutine (the
// subprocess's stderr pump, which `exec` manages internally) and one
// reader goroutine (the polling test assertion below) -- a plain
// bytes.Buffer would race between cmd.Stderr's writes and String().
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// waitForSubstring polls buf.String() for want, or times out after deadline.
func waitForSubstring(buf *lockedBuffer, want string, deadline time.Duration) bool {
	cutoff := time.Now().Add(deadline)
	for time.Now().Before(cutoff) {
		if strings.Contains(buf.String(), want) {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return false
}
