//go:build unix

package e2e

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// ownProcessGroup puts the stream in its own process group. The stream fans
// out git/gh children under the test's temp HOME; SIGKILL of the parent alone
// leaves them running, so they can still be writing while TempDir cleanup runs
// ("directory not empty"). Whether they are the writer is not convicted; the
// group kill is correct hygiene either way.
func ownProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killProcessGroup SIGKILLs the stream's whole group (parent and descendants).
func killProcessGroup(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		t.Errorf("kill stream process group: %v", err)
	}
}

// TestStreamExitsOnBinarySwap drives the real, compiled `commandem stream`
// subprocess end to end: launch it from a dedicated copy of the test
// binary, confirm it is actually streaming (a real `hello`+`snapshot`
// pair), atomically replace that copy's file on disk exactly the way
// `make install-native` replaces ~/go/bin/commandem under the menubar's
// long-lived stream child, and assert the process notices and exits
// cleanly (status 0, with a named stderr reason) well inside the fast
// --interval override -- instead of silently continuing to serve the OLD
// binary's logic, which was the real 2026-10-20 incident this guards.
func TestStreamExitsOnBinarySwap(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha") // streamConnOptionsFull needs at least one project source

	dir := t.TempDir()
	exePath := filepath.Join(dir, filepath.Base(binPath))
	copyExecutable(t, exePath)

	cmd := exec.Command(exePath, "stream", "--interval", "200ms")
	ownProcessGroup(cmd)
	removeHomeNamingLeftovers(t, c.home)
	cmd.Env = append(baseEnv(c.home),
		"COMMANDEM_STREAM_BINARY_WATCH_INTERVAL=200ms",
	)
	var stdout, stderr bytes.Buffer
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start stream: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	reaped := false
	defer func() {
		killProcessGroup(t, cmd)
		if !reaped {
			<-done
		}
	}()

	scanner := bufio.NewScanner(io.TeeReader(stdoutPipe, &stdout))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	if _, ok := waitForLine(scanner, `"event":"hello"`, 5*time.Second); !ok {
		t.Fatalf("stream never emitted hello within 5s; stdout so far:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	}
	if _, ok := waitForLine(scanner, `"event":"snapshot"`, 5*time.Second); !ok {
		t.Fatalf("stream never emitted a snapshot within 5s; stdout so far:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	}

	// Drain stdout in the background from here on so the child never
	// blocks on a full pipe while we wait for it to exit.
	go func() {
		for scanner.Scan() {
		}
	}()

	atomicReplaceExecutable(t, exePath)

	select {
	case err := <-done:
		reaped = true
		if err != nil {
			t.Errorf("stream exited non-zero after a binary swap: %v\nstderr:\n%s", err, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("stream did not exit within 5s of its binary being replaced (minGap=200ms); stderr so far:\n%s", stderr.String())
	}

	if !strings.Contains(stderr.String(), "installed binary was replaced") {
		t.Errorf("stream exit did not name the binary-swap reason on stderr:\n%s", stderr.String())
	}
}

// TestStreamBinaryWatchOptOut confirms COMMANDEM_STREAM_NO_BINARY_WATCH=1
// disables the detector: a stream process must keep running across a
// binary swap rather than exiting, so the opt-out is provably not a no-op
// no-op (a detector that always exits anyway would make the opt-out a lie).
func TestStreamBinaryWatchOptOut(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	dir := t.TempDir()
	exePath := filepath.Join(dir, filepath.Base(binPath))
	copyExecutable(t, exePath)

	cmd := exec.Command(exePath, "stream", "--interval", "200ms")
	ownProcessGroup(cmd)
	removeHomeNamingLeftovers(t, c.home)
	cmd.Env = append(baseEnv(c.home),
		"COMMANDEM_STREAM_BINARY_WATCH_INTERVAL=200ms",
		"COMMANDEM_STREAM_NO_BINARY_WATCH=1",
	)
	var stdout, stderr bytes.Buffer
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start stream: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() {
		killProcessGroup(t, cmd)
		<-done
	}()

	scanner := bufio.NewScanner(io.TeeReader(stdoutPipe, &stdout))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	if _, ok := waitForLine(scanner, `"event":"hello"`, 5*time.Second); !ok {
		t.Fatalf("stream never emitted hello within 5s; stdout so far:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	}
	go func() {
		for scanner.Scan() {
		}
	}()

	atomicReplaceExecutable(t, exePath)

	select {
	case err := <-done:
		t.Fatalf("stream exited even with COMMANDEM_STREAM_NO_BINARY_WATCH=1 set: %v\nstderr:\n%s", err, stderr.String())
	case <-time.After(2 * time.Second):
		// Expected: with the watcher opted out, the process keeps running
		// well past the point TestStreamExitsOnBinarySwap proves it would
		// otherwise have exited by.
	}
}
