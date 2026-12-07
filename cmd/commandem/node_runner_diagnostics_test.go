//go:build !windows

package main

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Mission 1293: exercise the real subprocess boundary. The old supervisor
// throws away Run's error, so the launch and exit cause assertions must fail.
func TestNodeRunnerDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, script, want string
		mode               os.FileMode
	}{
		{"missing", "", "no such file or directory", 0},
		{"permission", "#!/bin/sh\nexit 0\n", "permission denied", 0600},
		{"crash", "#!/bin/sh\necho fixture-stderr >&2\nexit 23\n", "exit status 23", 0700},
		{"clean", "#!/bin/sh\nexit 0\n", "runner exited cleanly", 0700},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "runner-fixture")
			if tc.script != "" {
				if err := os.WriteFile(bin, []byte(tc.script), tc.mode); err != nil {
					t.Fatal(err)
				}
			}
			lines, cancel, done := startDiagnosticRunner(t, bin)
			first := runnerDiagnosticLine(t, lines, "restarting in")
			for _, want := range []string{tc.want, "attempt 1", bin, "restarting in 2s"} {
				if !strings.Contains(first, want) {
					t.Errorf("diagnostic %q lacks %q", first, want)
				}
			}
			if tc.name == "missing" || tc.name == "permission" {
				if !strings.Contains(first, "runner launch failed") {
					t.Errorf("launch misclassified: %s", first)
				}
			}
			if tc.name == "crash" {
				if !strings.Contains(first, "runner exited") || strings.Contains(first, "launch failed") {
					t.Errorf("exit misclassified: %s", first)
				}
				// A second real child proves retry and preserves the growing backoff.
				second := runnerDiagnosticLine(t, lines, "restarting in")
				for _, want := range []string{"attempt 2", "exit status 23", "restarting in 4s"} {
					if !strings.Contains(second, want) {
						t.Errorf("retry %q lacks %q", second, want)
					}
				}
			}
			cancel() // cancellation during backoff must not launch another child
			awaitDiagnosticRunner(t, done)
			for line := range lines {
				t.Errorf("unexpected output after cancellation: %s", line)
			}
		})
	}
}

func TestNodeRunnerDiagnosticsRequestedStop(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "runner-fixture")
	// exec leaves no shell descendant behind when CommandContext kills the child.
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho fixture-running >&2\nexec sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	lines, cancel, done := startDiagnosticRunner(t, bin)
	runnerDiagnosticLine(t, lines, "fixture-running")
	cancel()
	awaitDiagnosticRunner(t, done)
	for line := range lines {
		t.Errorf("requested stop emitted a failure/retry: %s", line)
	}
}

// No parallel tests: os.Stderr belongs to the process. Close the writer only
// after the supervisor returns, so EOF also proves no later retry was emitted.
func startDiagnosticRunner(t *testing.T, bin string) (<-chan string, context.CancelFunc, <-chan error) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stderr
	os.Stderr = writer
	ctx, cancel := context.WithCancel(context.Background())
	lines := make(chan string, 32)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(reader)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()
	done := make(chan error, 1)
	stopped := make(chan struct{})
	go func() {
		err := superviseRunner(ctx, bin)
		writer.Close()
		done <- err
		close(stopped)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
			t.Error("runner cleanup timed out")
		}
		os.Stderr = previous
		reader.Close()
	})
	return lines, cancel, done
}

func runnerDiagnosticLine(t *testing.T, lines <-chan string, marker string) string {
	t.Helper()
	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatal("runner output closed before " + marker)
			}
			if strings.Contains(line, marker) {
				return line
			}
			if line != "fixture-stderr" {
				t.Errorf("unexpected child output: %s", line)
			}
		case <-timer.C:
			t.Fatal("timed out waiting for " + marker)
		}
	}
}

func awaitDiagnosticRunner(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("requested stop: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("requested stop did not interrupt runner/backoff")
	}
}
