package e2e

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// freeLoopbackAddr asks the OS for an unused loopback TCP port, closes the
// probing listener immediately, and returns the address string to pass as
// `commandem web --listen`. Small TOCTOU window (the port could theoretically
// be grabbed by something else before the subprocess binds it), the same
// tradeoff every "find a free port for a subprocess" helper makes; acceptable
// here since nothing else on a CI/dev box is racing for test-local ports.
func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("freeLoopbackAddr: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("freeLoopbackAddr: close probe listener: %v", err)
	}
	return addr
}

// waitForWebReady polls GET /healthz until it answers 204 or the deadline
// elapses, so the test only swaps the binary once the server is actually
// accepting connections (avoiding a flaky race against process startup).
func waitForWebReady(t *testing.T, addr string, deadline time.Duration) {
	t.Helper()
	url := "http://" + addr + "/healthz"
	cutoff := time.Now().Add(deadline)
	for time.Now().Before(cutoff) {
		resp, err := http.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusNoContent {
				return
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("commandem web never became ready on %s within %s", addr, deadline)
}

// TestWebExitsOnBinarySwap drives the real, compiled `commandem web`
// subprocess end to end, mirroring TestStreamExitsOnBinarySwap for the
// HTTP-serving verb (roadmap Mission m-95821360's daemon/web follow-up): a
// dedicated binary copy, bound to a random loopback port with a temp
// token-file, confirmed live via /healthz, then atomically replaced on disk
// exactly the way `make install-native` replaces ~/go/bin/commandem under a
// long-lived `commandem web --allow-dispatch` (the phone surface the
// coordinator found six days stale). The process must notice and exit
// cleanly (status 0, naming the reason on stderr) well inside the fast
// --interval override, via a graceful http.Server.Shutdown rather than
// being killed.
func TestWebExitsOnBinarySwap(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha") // handleStatus needs at least one registered project

	dir := t.TempDir()
	exePath := filepath.Join(dir, filepath.Base(binPath))
	copyExecutable(t, exePath)

	tokenPath := filepath.Join(dir, "web.tok")
	if err := os.WriteFile(tokenPath, []byte("a-sixteen-char-plus-test-token"), 0o600); err != nil {
		t.Fatalf("write token file: %v", err)
	}
	addr := freeLoopbackAddr(t)

	cmd := exec.Command(exePath, "web", "--listen", addr, "--token-file", tokenPath)
	cmd.Env = append(baseEnv(c.home),
		"COMMANDEM_BINARY_WATCH_INTERVAL=200ms",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start web: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	reaped := false
	defer func() {
		if !reaped {
			if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("kill leftover web process: %v", err)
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
			t.Errorf("web exited non-zero after a binary swap: %v\nstderr:\n%s", err, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("web did not exit within 5s of its binary being replaced (interval=200ms); stderr so far:\n%s", stderr.String())
	}

	if !strings.Contains(stderr.String(), "installed binary was replaced") {
		t.Errorf("web exit did not name the binary-swap reason on stderr:\n%s", stderr.String())
	}
}

// TestWebBinaryWatchOptOut confirms the generic COMMANDEM_NO_BINARY_WATCH=1
// disables the detector for `commandem web` too: the process must keep
// running across a binary swap instead of exiting, proving the opt-out is
// not a no-op (a detector that always exits anyway would make it a lie).
func TestWebBinaryWatchOptOut(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	dir := t.TempDir()
	exePath := filepath.Join(dir, filepath.Base(binPath))
	copyExecutable(t, exePath)

	tokenPath := filepath.Join(dir, "web.tok")
	if err := os.WriteFile(tokenPath, []byte("a-sixteen-char-plus-test-token"), 0o600); err != nil {
		t.Fatalf("write token file: %v", err)
	}
	addr := freeLoopbackAddr(t)

	cmd := exec.Command(exePath, "web", "--listen", addr, "--token-file", tokenPath)
	cmd.Env = append(baseEnv(c.home),
		"COMMANDEM_BINARY_WATCH_INTERVAL=200ms",
		"COMMANDEM_NO_BINARY_WATCH=1",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start web: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() {
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("kill web process: %v", err)
		}
		<-done
	}()

	waitForWebReady(t, addr, 5*time.Second)

	atomicReplaceExecutable(t, exePath)

	select {
	case err := <-done:
		t.Fatalf("web exited even with COMMANDEM_NO_BINARY_WATCH=1 set: %v\nstderr:\n%s", err, stderr.String())
	case <-time.After(2 * time.Second):
		// Expected: with the watcher opted out, the process keeps serving
		// well past the point TestWebExitsOnBinarySwap proves it would
		// otherwise have exited by.
	}
	waitForWebReady(t, addr, 2*time.Second) // still actually serving, not just alive
}
