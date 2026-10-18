//go:build darwin || linux

package swarmmerge

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func guardScriptBinary(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-git")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}
func TestCommittedGuardOwnedProcessControls(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		limit            int64
	}{
		{"exact_stdout", "printf 1234", "", 4},
		{"overflow_stdout", "printf 12345", "output_limit", 4},
		{"nonzero_stderr", "printf secret-canary >&2; exit 7", "command_failed", 100},
		{"stderr_cap", "/usr/bin/head -c 8193 /dev/zero >&2", "output_limit", 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := committedGuardLimits
			l.command = 2 * time.Second
			g := guardGit{t.TempDir(), guardScriptBinary(t, tc.body), l}
			r := g.run(context.Background(), tc.limit, "cat-file", "-t", strings.Repeat("a", 40))
			if r.reason != tc.want {
				t.Fatalf("want %s got %+v", tc.want, r)
			}
			if int64(len(r.data)) > tc.limit {
				t.Fatal("capture exceeded bound")
			}
			if tc.want == "" && string(r.data) != "1234" {
				t.Fatal("exact bytes changed")
			}
			if tc.want != "" && len(r.data) != 0 {
				t.Fatal("failed command exposed partial output")
			}
		})
	}
	t.Run("missing_binary", func(t *testing.T) {
		g := guardGit{t.TempDir(), filepath.Join(t.TempDir(), "absent"), committedGuardLimits}
		r := g.run(context.Background(), 100, "cat-file", "-t", strings.Repeat("a", 40))
		if r.reason != "command_start_failed" {
			t.Fatal(r)
		}
	})
	t.Run("closed_command_grammar", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "started")
		g := guardGit{t.TempDir(), guardScriptBinary(t, "touch "+marker), committedGuardLimits}
		for _, args := range [][]string{{"fetch"}, {"cat-file", "blob", "HEAD"}, {"diff", "--raw"}, {"cat-file", "-t", strings.Repeat("a", 40), "extra"}} {
			if r := g.run(context.Background(), 100, args...); r.reason != "command_invalid" {
				t.Fatal(r)
			}
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatal("invalid command started")
		}
	})

	for _, mode := range []string{"timeout_before_body", "parent_cancel", "pipe_holder"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			receipt := filepath.Join(root, "pid")
			l := committedGuardLimits
			var fifo *os.File
			readyPath := ""
			if mode != "timeout_before_body" {
				readyPath, fifo = guardReadyFIFO(t)
			}
			body := fmt.Sprintf("printf '%%s\\n' \"$$\" > '%s'\nexec /bin/sleep 30", receipt)
			if mode == "timeout_before_body" {
				// A started process need not have reached its body before the deadline.
				// This deliberately reproduces the original missing-receipt setup failure.
				body = "/bin/sleep 1\n" + body
				l.command = 100 * time.Millisecond
			} else {
				body = fmt.Sprintf("printf '%%s\\n' \"$$\" > '%s'\nprintf R > '%s'\n", receipt, readyPath)
				if mode == "pipe_holder" {
					body += "/bin/sleep 30 &\nexit 0"
				} else {
					body += "exec /bin/sleep 30"
				}
			}
			g := guardGit{root, guardScriptBinary(t, body), l}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			completed := make(chan guardReply, 1)
			began := time.Now()
			go func() { completed <- g.run(ctx, 100, "cat-file", "-t", strings.Repeat("a", 40)) }()
			readyErr := error(nil)
			if fifo != nil {
				var ready [1]byte
				n, err := fifo.Read(ready[:])
				readyErr = err
				if err == nil && (n != 1 || ready[0] != 'R') {
					readyErr = fmt.Errorf("unexpected readiness byte")
				}
				// Cancellation begins only after the actual helper reached its handshake.
				// A failed handshake is instrument-invalid, and still cancels/joins first.
				if mode == "parent_cancel" || readyErr != nil {
					cancel()
				}
			}
			r := <-completed // production context + drain bounds this joined run
			if fifo != nil {
				_ = fifo.Close()
			}
			if readyErr != nil {
				t.Fatalf("instrument_invalid: helper readiness not delivered: %v", readyErr)
			}
			if r.startedPID <= 0 || !r.waited {
				t.Fatalf("direct child not actually started/waited: %+v", r)
			}
			if r.reason == "" || len(r.data) != 0 {
				t.Fatalf("incomplete admitted: %+v", r)
			}
			if !awaitGuardGroupAbsent(r.startedPID, time.Second) {
				t.Fatalf("exact owned group %d retained (%s)", r.startedPID, guardGroupState(r.startedPID))
			}
			delivery := "observed_ready"
			if mode == "timeout_before_body" {
				if _, err := os.Stat(receipt); os.IsNotExist(err) {
					delivery = "unknown_body_not_observed"
				} else if err != nil {
					t.Fatal(err)
				} else {
					delivery = "body_observed_before_timeout"
				}
				if r.reason != "command_canceled" {
					t.Fatalf("deadline did not cancel actual started child: %+v", r)
				}
			} else {
				data, err := os.ReadFile(receipt)
				if err != nil {
					t.Fatal("instrument_invalid: ready without receipt")
				}
				if strings.TrimSpace(string(data)) != fmt.Sprint(r.startedPID) {
					t.Fatal("helper binding did not match actual started PID")
				}
				if mode == "parent_cancel" && r.reason != "command_canceled" {
					t.Fatal(r)
				}
				if mode == "pipe_holder" && r.reason != "pipe_drain_failed" {
					t.Fatal(r)
				}
			}
			t.Logf("reason=%s started=true waited=true exact_owned_group_absent=true pid=%d helper_delivery=%s elapsed=%v", r.reason, r.startedPID, delivery, time.Since(began))
		})
	}
}

// A private named pipe has no TCP/OS-app dependency. O_NONBLOCK prevents open
// from hanging; Go's pollable descriptor plus a checked read deadline bounds the
// readiness read. Close and the run channel join every fixture fd/goroutine.
func guardReadyFIFO(t *testing.T) (string, *os.File) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ready")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	f := os.NewFile(uintptr(fd), path)
	if f == nil {
		_ = syscall.Close(fd)
		t.Fatal("FIFO descriptor unavailable")
	}
	t.Cleanup(func() { _ = f.Close() })
	if err := f.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		_ = f.Close()
		t.Fatalf("FIFO readiness deadline unavailable: %v", err)
	}
	return path, f
}
