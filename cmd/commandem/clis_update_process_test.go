//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Each peer is this owned test executable, never a package manager/vendor.
func TestCLIUpdateProcessPeer(t *testing.T) {
	index := -1
	for i, arg := range os.Args {
		if arg == "--" {
			index = i
			break
		}
	}
	if index < 0 || len(os.Args) <= index+1 {
		return
	}
	mode := os.Args[index+1]
	marker := ""
	if len(os.Args) > index+2 {
		marker = os.Args[index+2]
	}
	switch mode {
	case "healthy":
		fmt.Fprint(os.Stdout, "fixture completed")
		fmt.Fprint(os.Stderr, "bounded fixture diagnostic")
		os.Exit(0)
	case "no-output":
		os.Exit(0)
	case "nonzero":
		os.Exit(9)
	case "equal-cap":
		_, _ = os.Stdout.Write([]byte(strings.Repeat("x", cliUpdateProcessOutputLimit)))
		os.Exit(0)
	case "overflow":
		_, _ = os.Stdout.Write([]byte(strings.Repeat("x", cliUpdateProcessOutputLimit+1)))
		os.Exit(0)
	case "wait":
		if marker != "" {
			if err := os.WriteFile(marker, []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
				os.Exit(11)
			}
		}
		<-time.NewTimer(time.Hour).C
		os.Exit(0)
	case "retained":
		exe, err := os.Executable()
		if err != nil {
			os.Exit(12)
		}
		child := exec.Command(exe, "-test.run=^TestCLIUpdateProcessPeer$", "--", "wait", marker)
		if err := child.Start(); err != nil {
			os.Exit(13)
		}
		// Child inherits only this peer's owned process group, with no
		// inherited output pipe. Exit leaves a real live group member.
		os.Exit(0)
	default:
		os.Exit(14)
	}
}

func cliUpdatePeerArgs(t *testing.T, mode string, extra ...string) []string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return append([]string{exe, "-test.run=^TestCLIUpdateProcessPeer$", "--", mode}, extra...)
}

func TestCLIUpdateProcessActualHealthyNoOutputNonzeroAndCaps(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, test := range []struct{ mode, want string }{{"healthy", ""}, {"no-output", ""}, {"nonzero", "update_process_failed"}, {"equal-cap", ""}, {"overflow", "update_output_limit"}} {
		t.Run(test.mode, func(t *testing.T) {
			if got := runCLIUpdateProcess(t.Context(), "codex", cliUpdatePeerArgs(t, test.mode)); got != test.want {
				t.Fatalf("mode %s reason=%q want=%q", test.mode, got, test.want)
			}
		})
	}
}

func TestCLIUpdateProcessActualDeadlineAndCancellation(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, kind := range []string{"deadline", "cancel"} {
		t.Run(kind, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "actual-peer-started")
			ctx, cancel := context.WithCancel(t.Context())
			var deadlineCancel context.CancelFunc
			want := "update_cancelled"
			if kind == "deadline" {
				// The helper is a cold-started test binary; under machine load
				// (observed load average 55) it can need more than the old 300ms to
				// reach wait, which made the deadline fire before the precondition.
				ctx, deadlineCancel = context.WithTimeout(ctx, 3*time.Second)
				defer deadlineCancel()
				want = "update_timed_out"
			} else {
				// Cancel only once the helper has proven it reached wait (marker
				// written), so a slow cold start cannot cancel it before the
				// treatment is delivered. The 30s bound only prevents a hang when the
				// helper never starts; the marker assertion below then fails.
				stop := make(chan struct{})
				defer close(stop)
				go func() {
					limit := time.After(30 * time.Second)
					for {
						if data, err := os.ReadFile(marker); err == nil && len(data) > 0 {
							time.Sleep(100 * time.Millisecond)
							cancel()
							return
						}
						select {
						case <-stop:
							return
						case <-limit:
							cancel()
							return
						case <-time.After(5 * time.Millisecond):
						}
					}
				}()
			}
			defer cancel()
			got := runCLIUpdateProcess(ctx, "codex", cliUpdatePeerArgs(t, "wait", marker))
			if got != want {
				t.Fatalf("reason=%q want=%q", got, want)
			}
			if data, err := os.ReadFile(marker); err != nil || len(data) == 0 {
				t.Fatalf("INVALID timeout/cancel treatment: actual helper never reached wait: %v", err)
			}
		})
	}
}

func TestCLIUpdateProcessRefusesRetainedOriginalGroup(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	marker := filepath.Join(t.TempDir(), "retained-child")
	got := runCLIUpdateProcessResult(t.Context(), "codex", cliUpdatePeerArgs(t, "retained", marker))
	if got.PGID <= 1 || (got.Reason != "update_process_group_present" && got.Reason != "update_process_group_unresolved") || (got.Reason == "update_process_group_present") != got.ClosureVerified {
		t.Fatalf("retained group incorrectly qualified: %+v", got)
	}
}

func TestCLIUpdateProcessUnknownGroupOpposites(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	calls := 0
	transient := func(int) error {
		calls++
		if calls == 1 {
			return syscall.EPERM
		}
		return syscall.ESRCH
	}
	if got := runCLIUpdateProcessWithProbe(t.Context(), "codex", cliUpdatePeerArgs(t, "no-output"), transient); got != "" || calls != 2 {
		t.Fatalf("transient unknown refused/overretried: %q/%d", got, calls)
	}
	var started time.Time
	if got := runCLIUpdateProcessWithProbe(t.Context(), "codex", cliUpdatePeerArgs(t, "no-output"), func(int) error {
		if started.IsZero() {
			started = time.Now()
		}
		return syscall.EPERM
	}); got != "update_process_group_unresolved" {
		t.Fatalf("persistent unknown accepted: %q", got)
	}
	if started.IsZero() || time.Since(started) > time.Second {
		t.Fatal("group observation not bounded")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := observeCLIUpdateGroup(ctx, 1, func(int) error { return syscall.EPERM }); got != "unknown" {
		t.Fatal("cancelled unknown accepted")
	}
	if got := observeCLIUpdateGroup(t.Context(), 1, func(int) error { return errors.New("unknown") }); got != "unknown" {
		t.Fatal("unexpected group error accepted")
	}
}

func TestCLIUpdateProcessInvalidAndPrecancelledRefuseBeforeExec(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, test := range []struct {
		agent string
		argv  []string
	}{{"local", cliUpdatePeerArgs(t, "no-output")}, {"Codex", cliUpdatePeerArgs(t, "no-output")}, {"unknown", cliUpdatePeerArgs(t, "no-output")}, {"codex", nil}, {"codex", []string{"relative-manager"}}} {
		if got := runCLIUpdateProcess(t.Context(), test.agent, test.argv); got != "update_invalid_command" {
			t.Fatalf("invalid request accepted %q", got)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := runCLIUpdateProcess(ctx, "codex", cliUpdatePeerArgs(t, "no-output")); got != "update_cancelled" {
		t.Fatal(got)
	}
	if got := runCLIUpdateProcess(t.Context(), "codex", []string{filepath.Join(t.TempDir(), "absent-manager")}); got != "update_start_failed" {
		t.Fatal(got)
	}
}

func TestCLIUpdateProcessTypedClosureAndCleanupOpposites(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	calls := 0
	result := runCLIUpdateProcessResultWithProbe(t.Context(), "codex", cliUpdatePeerArgs(t, "no-output"), func(int) error {
		calls++
		if calls == 1 {
			return nil
		}
		return syscall.ESRCH
	})
	if result.Reason != "update_process_group_present" || !result.ClosureVerified || result.PGID <= 1 || calls != 2 {
		t.Fatalf("cleaned original negative became success/unclosed: %+v probes=%d", result, calls)
	}
	result = runCLIUpdateProcessResultWithProbe(t.Context(), "codex", cliUpdatePeerArgs(t, "no-output"), func(int) error { return syscall.EPERM })
	if result.Reason != "update_process_group_unresolved" || result.ClosureVerified || result.PGID <= 1 {
		t.Fatalf("unresolved closure became known: %+v", result)
	}
	result = runCLIUpdateProcessResult(t.Context(), "codex", nil)
	if result.Reason != "update_invalid_command" || !result.ClosureVerified || result.PGID != 0 {
		t.Fatalf("no-start closure unknown: %+v", result)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	calls = 0
	if waitCLIUpdateGroupAbsent(ctx, 42, func(int) error { calls++; return nil }) || calls != 1 {
		t.Fatal("present group or expired cleanup became absent")
	}
	if !waitCLIUpdateGroupAbsent(t.Context(), 42, func(int) error { return syscall.ESRCH }) {
		t.Fatal("actual absence signal refused")
	}
	cleanupCtx, cleanupCancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cleanupCancel()
	if waitCLIUpdateGroupAbsent(cleanupCtx, 42, func(int) error { return syscall.EPERM }) {
		t.Fatal("unknown cleanup became absent")
	}
}
