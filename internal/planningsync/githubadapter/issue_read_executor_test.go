package githubadapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The process boundary resolves gh to this exact local test binary. There is
// no shell, real gh, provider, auth state or network involved.
func pinCLIReadTestBinary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Symlink(os.Args[0], filepath.Join(dir, "gh")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	witness := filepath.Join(dir, "treatment")
	t.Setenv("COMMANDEM_TEST_CLI_READ_WITNESS", witness)
	return witness
}

func cliReadHelperCommand(mode string) CLICommand {
	return CLICommand{Args: []string{"-test.run=^TestCLIReadProcessHelper$", "--", "cli-read-helper", mode}}
}

func requireCLIReadTreatment(t *testing.T, witness, mode string) {
	t.Helper()
	got, err := os.ReadFile(witness)
	if err != nil || string(got) != mode+"\n" {
		t.Fatalf("child treatment missing: got=%q err=%v", got, err)
	}
	t.Logf("actual local child delivered mode=%s", mode)
}

func TestCLIReadProcessHelper(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "cli-read-helper" {
		return
	}
	mode := os.Args[len(os.Args)-1]
	if mode == "pipe-child" {
		// This short-lived descendant intentionally inherits the pipe. It
		// exits naturally; the control does not imply descendant cancellation.
		time.Sleep(750 * time.Millisecond)
		if err := os.WriteFile(os.Getenv("COMMANDEM_TEST_CLI_READ_WITNESS")+".done", []byte("pipe-child-completed\n"), 0o600); err != nil {
			os.Exit(93)
		}
		os.Exit(0)
	}
	if err := os.WriteFile(os.Getenv("COMMANDEM_TEST_CLI_READ_WITNESS"), []byte(mode+"\n"), 0o600); err != nil {
		os.Exit(91)
	}
	switch mode {
	case "healthy":
		_, _ = os.Stdout.Write([]byte("stdout-canary"))
		_, _ = os.Stderr.Write([]byte("stderr-canary"))
	case "stdout-limit":
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("x"), cliReadOutputLimit))
	case "stderr-limit":
		_, _ = os.Stderr.Write(bytes.Repeat([]byte("y"), cliReadOutputLimit))
	case "stdout-overflow", "overflow-wait":
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("x"), cliReadOutputLimit+1))
		if mode == "overflow-wait" {
			time.Sleep(time.Minute)
		}
	case "stderr-overflow":
		_, _ = os.Stderr.Write(bytes.Repeat([]byte("y"), cliReadOutputLimit+1))
	case "wait":
		time.Sleep(time.Minute)
	case "pipe-parent", "pipe-parent-nonzero":
		child := exec.Command(os.Args[0], cliReadHelperCommand("pipe-child").Args...)
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			os.Exit(94)
		}
		_, _ = os.Stdout.Write([]byte("partial-pipe-canary"))
		if mode == "pipe-parent-nonzero" {
			os.Exit(7)
		}
	case "exit":
		_, _ = os.Stdout.Write([]byte("stdout-canary"))
		_, _ = os.Stderr.Write([]byte("stderr-canary"))
		os.Exit(7)
	default:
		os.Exit(92)
	}
	os.Exit(0)
}

func TestCLIReadExecutorHealthyAndExactLimits(t *testing.T) {
	for _, mode := range []string{"healthy", "stdout-limit", "stderr-limit", "exit"} {
		t.Run(mode, func(t *testing.T) {
			witness := pinCLIReadTestBinary(t)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			got, err := (ExecCLIReadCommandExecutor{}).Run(ctx, cliReadHelperCommand(mode))
			requireCLIReadTreatment(t, witness, mode)
			if err != nil {
				t.Fatal(err)
			}
			wantOut, wantErr, code := []byte("stdout-canary"), []byte("stderr-canary"), 0
			switch mode {
			case "stdout-limit":
				wantOut, wantErr = bytes.Repeat([]byte("x"), cliReadOutputLimit), nil
			case "stderr-limit":
				wantOut, wantErr = nil, bytes.Repeat([]byte("y"), cliReadOutputLimit)
			case "exit":
				code = 7
			}
			if !bytes.Equal(got.Stdout, wantOut) || !bytes.Equal(got.Stderr, wantErr) || got.ExitCode != code {
				t.Fatalf("healthy capture changed: stdout=%d stderr=%d exit=%d", len(got.Stdout), len(got.Stderr), got.ExitCode)
			}
		})
	}
}

func TestCLIReadExecutorRejectsOutputAtCaptureBoundary(t *testing.T) {
	for _, mode := range []string{"stdout-overflow", "stderr-overflow"} {
		t.Run(mode, func(t *testing.T) {
			witness := pinCLIReadTestBinary(t)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			got, err := (ExecCLIReadCommandExecutor{}).Run(ctx, cliReadHelperCommand(mode))
			requireCLIReadTreatment(t, witness, mode)
			if !errors.Is(err, ErrCLIReadOutputTooLarge) || !reflect.DeepEqual(got, CLICommandResult{}) {
				t.Fatalf("output cap not delivered: stdout=%d stderr=%d exit=%d err=%v", len(got.Stdout), len(got.Stderr), got.ExitCode, err)
			}
		})
	}
}

func TestCLIReadExecutorStopsOverflowBeforeCallerDeadline(t *testing.T) {
	witness := pinCLIReadTestBinary(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	got, err := (ExecCLIReadCommandExecutor{}).Run(ctx, cliReadHelperCommand("overflow-wait"))
	requireCLIReadTreatment(t, witness, "overflow-wait")
	if ctx.Err() != nil || !errors.Is(err, ErrCLIReadOutputTooLarge) || !reflect.DeepEqual(got, CLICommandResult{}) {
		t.Fatalf("capture overflow waited for caller expiry or leaked bytes: ctx=%v err=%v stdout=%d", ctx.Err(), err, len(got.Stdout))
	}
}

func TestCLIReadExecutorTimeoutAndParentCancellation(t *testing.T) {
	for _, mode := range []string{"child-budget", "parent-deadline", "parent-cancel"} {
		t.Run(mode, func(t *testing.T) {
			witness := pinCLIReadTestBinary(t)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			timeout := 500 * time.Millisecond
			if mode == "parent-deadline" {
				ctx, cancel = context.WithTimeout(context.Background(), 500*time.Millisecond)
				defer cancel()
				timeout = 5 * time.Second
			}
			if mode == "parent-cancel" {
				timeout = 5 * time.Second
				go cancelCLIReadAfterWitness(ctx, cancel, witness)
			}
			got, err := runCLIReadCommand(ctx, cliReadHelperCommand("wait"), timeout, 100*time.Millisecond)
			requireCLIReadTreatment(t, witness, "wait")
			want := context.DeadlineExceeded
			if mode == "parent-cancel" {
				want = context.Canceled
			}
			if !errors.Is(err, want) || !reflect.DeepEqual(got, CLICommandResult{}) {
				t.Fatalf("missing time/cancel refusal: err=%v result=%+v", err, got)
			}
		})
	}
}

func cancelCLIReadAfterWitness(ctx context.Context, cancel context.CancelFunc, witness string) {
	for ctx.Err() == nil {
		// os.WriteFile creates its destination before writing contents. A
		// complete marker proves delivery; existence can cancel the writer.
		if body, err := os.ReadFile(witness); err == nil && string(body) == "wait\n" {
			cancel()
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestCLIReadCancellationRequiresCompleteWitness(t *testing.T) {
	witness := filepath.Join(t.TempDir(), "treatment")
	if err := os.WriteFile(witness, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { cancelCLIReadAfterWitness(ctx, cancel, witness); close(done) }()
	select {
	case <-ctx.Done():
		t.Fatalf("cancelled before child delivery contents: %v", ctx.Err())
	case <-time.After(30 * time.Millisecond):
	}
	if err := os.WriteFile(witness, []byte("other\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
		t.Fatalf("cancelled on a foreign delivery marker: %v", ctx.Err())
	case <-time.After(30 * time.Millisecond):
	}
	if err := os.WriteFile(witness, []byte("wait\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		if ctx.Err() != context.Canceled {
			t.Fatalf("delivery did not trigger cancellation: %v", ctx.Err())
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("complete witness never caused cancellation")
	}
}

func TestCLIReadExecutorBoundsInheritedPipeDrain(t *testing.T) {
	for _, mode := range []string{"pipe-parent", "pipe-parent-nonzero"} {
		t.Run(mode, func(t *testing.T) {
			witness := pinCLIReadTestBinary(t)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			got, err := runCLIReadCommand(ctx, cliReadHelperCommand(mode), 3*time.Second, 100*time.Millisecond)
			requireCLIReadTreatment(t, witness, mode)
			if ctx.Err() != nil || !errors.Is(err, context.DeadlineExceeded) || !reflect.DeepEqual(got, CLICommandResult{}) {
				t.Errorf("inherited pipe was not bounded: caller=%v err=%v stdout=%d exit=%d", ctx.Err(), err, len(got.Stdout), got.ExitCode)
			}
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				if done, readErr := os.ReadFile(witness + ".done"); readErr == nil && string(done) == "pipe-child-completed\n" {
					t.Log("actual local pipe descendant reached its completion witness")
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
			t.Fatal("local pipe descendant completion witness was not observed")
		})
	}
}

type outputLimitIssueExecutor struct {
	base      *missionReadExecutor
	issuePath string
	failure   error
}

func (e outputLimitIssueExecutor) Run(ctx context.Context, command CLICommand) (CLICommandResult, error) {
	result, err := e.base.Run(ctx, command)
	if command.Args[5] == e.issuePath {
		return CLICommandResult{}, e.failure
	}
	return result, err
}

func TestMissionPollOutputLimitDoesNotBecomeUnavailable(t *testing.T) {
	testMissionPollCaptureRefusal(t, ErrCLIReadOutputTooLarge)
}

func TestMissionPollIncompleteCaptureDoesNotBecomeUnavailable(t *testing.T) {
	testMissionPollCaptureRefusal(t, ErrCLIReadCaptureIncomplete)
}

func testMissionPollCaptureRefusal(t *testing.T, refusal error) {
	t.Helper()
	for _, wrapped := range []bool{false, true} {
		t.Run(fmt.Sprintf("wrapped=%t", wrapped), func(t *testing.T) {
			target, remote, _ := pollingFixture(t)
			before := mustJSON(t, target)
			failure := refusal
			if wrapped {
				failure = fmt.Errorf("private-capture-canary: %w", failure)
			}
			base := &missionReadExecutor{t: t, request: remote.IssueReadRequest, title: remote.Title, login: target.Binding.Account}
			executor := outputLimitIssueExecutor{base: base, issuePath: "repos/" + remote.Repository + "/issues/" + remote.Object.RemoteID, failure: failure}
			reader, err := NewCLIIssueReader(executor, CLIIdentity{Account: target.Binding.Account, Profile: target.Binding.Profile, Login: target.Binding.Account})
			if err != nil {
				t.Fatal(err)
			}
			got, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
			if err == nil || errors.Is(err, ErrMissionIssueReadUnavailable) || strings.Contains(err.Error(), "read_unavailable") || strings.Contains(err.Error(), "canary") || !reflect.DeepEqual(got, MissionPollPreview{}) {
				t.Fatalf("capture uncertainty became unavailable or partial evidence: preview=%+v err=%v", got, err)
			}
			if len(base.seen) != 3 || !bytes.Equal(before, mustJSON(t, target)) {
				t.Fatal("exact final GET treatment missing or source changed")
			}
			t.Log("delivered exact final GET capture refusal; source/baseline unchanged")
		})
	}
}
