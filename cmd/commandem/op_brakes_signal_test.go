//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
)

type opBrakeNativeReceipt struct {
	PID                 int    `json:"pid"`
	ParentPID           int    `json:"parent_pid"`
	Signal              string `json:"signal"`
	NativeSent          bool   `json:"native_sent"`
	ContextAcknowledged bool   `json:"context_acknowledged"`
	ParentIntegrated    bool   `json:"parent_integrated"`
	ChildPlanned        bool   `json:"child_planned"`
	ProviderCalls       int    `json:"provider_calls"`
	SchedulerCode       int    `json:"scheduler_code"`
	NoDurableBrake      bool   `json:"no_durable_brake"`
}

// Only this parent test launches signal recipients. The recipient PID is the
// exact process returned by Start/Run, and its receipt must identify that same
// child and this test's parent PID. Nothing signals the root test process.
func TestOpSchedulerNativeSignalsBetweenStages(t *testing.T) {
	skipUnlessDarwin(t, "the seatbelt sandbox-exec confinement (the product refuses unconfined agent runs and unconfined capture without it)")
	for _, name := range []string{"SIGINT", "SIGTERM"} {
		t.Run(name, func(t *testing.T) {
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			receiptPath := filepath.Join(t.TempDir(), "native-signal-receipt.json")
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, executable, "-test.run=^TestOpSchedulerNativeSignalHelperProcess$", "-test.v", "-test.timeout=35s")
			// A minimal environment carries no provider credentials. Child
			// TestMain resets HOME/support; the helper creates its own fixture.
			child.Env = []string{
				"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH"),
				"GOMAXPROCS=2", "COMMANDEM_NO_DOTENV=1",
				"CM_OP_BRAKE_NATIVE_SIGNAL=" + name,
				"CM_OP_BRAKE_NATIVE_PARENT=" + strconv.Itoa(os.Getpid()),
				"CM_OP_BRAKE_NATIVE_RECEIPT=" + receiptPath,
			}
			output, err := child.CombinedOutput()
			if err != nil {
				t.Fatalf("owned %s helper did not exit naturally: %v\n%s", name, err, output)
			}
			data, err := os.ReadFile(receiptPath)
			if err != nil {
				t.Fatalf("owned helper produced no qualification receipt: %v\n%s", err, output)
			}
			var receipt opBrakeNativeReceipt
			if err := json.Unmarshal(data, &receipt); err != nil {
				t.Fatal(err)
			}
			if child.Process == nil || receipt.PID != child.Process.Pid || receipt.ParentPID != os.Getpid() || receipt.Signal != name {
				t.Fatalf("signal receipt did not identify this exact owned child: %+v", receipt)
			}
			if !receipt.NativeSent || !receipt.ContextAcknowledged || !receipt.ParentIntegrated || !receipt.ChildPlanned || receipt.ProviderCalls != 1 || receipt.SchedulerCode != 0 || !receipt.NoDurableBrake {
				t.Fatalf("native signal did not qualify between-stage behavior: %+v\n%s", receipt, output)
			}
			t.Logf("qualified owned signal receipt: %+v", receipt)
		})
	}
}

// This helper is re-executed in an exact owned .test subprocess. The ordinary
// test-suite invocation returns before installing or sending any signal.
func TestOpSchedulerNativeSignalHelperProcess(t *testing.T) {
	name := os.Getenv("CM_OP_BRAKE_NATIVE_SIGNAL")
	if name == "" {
		return
	}
	parentPID, err := strconv.Atoi(os.Getenv("CM_OP_BRAKE_NATIVE_PARENT"))
	if err != nil || parentPID != os.Getppid() || parentPID == os.Getpid() {
		t.Fatal("native signal fixture must be the exact child of its owning test")
	}
	var nativeSignal os.Signal
	switch name {
	case "SIGINT":
		nativeSignal = os.Interrupt
	case "SIGTERM":
		nativeSignal = syscall.SIGTERM
	default:
		t.Fatalf("unsupported owned fixture signal %q", name)
	}
	receiptPath := os.Getenv("CM_OP_BRAKE_NATIVE_RECEIPT")
	if !filepath.IsAbs(receiptPath) {
		t.Fatal("native helper needs its parent's absolute private receipt path")
	}
	fixture := opBrakeFixtureSetup(t)
	if code, out := execVerb(t, "op", "start", fixture.id, "--yes", "--json"); code != 0 {
		t.Fatalf("authorize native fixture: exit %d: %s", code, out)
	}
	op, err := operation.Open().Load(fixture.id)
	if err != nil {
		t.Fatal(err)
	}
	receipt := opBrakeNativeReceipt{PID: os.Getpid(), ParentPID: os.Getppid(), Signal: name}
	var activeSignalContext context.Context
	var registeredSignals []os.Signal
	contextFactory := func(parent context.Context, signals ...os.Signal) (context.Context, context.CancelFunc) {
		// Real native registration, unchanged. Capture the same context the
		// scheduler receives so its cancellation can be acknowledged exactly.
		ctx, cancel := signal.NotifyContext(parent, signals...)
		activeSignalContext = ctx
		registeredSignals = append([]os.Signal(nil), signals...)
		return ctx, cancel
	}
	writer := &opBrakeBoundaryWriter{trigger: fmt.Sprintf("commandem: op %s stage 0: integration passed", fixture.id)}
	writer.onBoundary = func() error {
		if err := opBrakeReadyWitness(fixture); err != nil {
			return err
		}
		if activeSignalContext == nil || len(registeredSignals) != 2 || registeredSignals[0] != os.Interrupt || registeredSignals[1] != syscall.SIGTERM {
			return fmt.Errorf("scheduler did not use the existing real native signal registration")
		}
		receipt.ParentIntegrated = true
		self, err := os.FindProcess(os.Getpid())
		if err != nil {
			return err
		}
		if err := self.Signal(nativeSignal); err != nil {
			return fmt.Errorf("deliver %s to exact owned helper PID %d: %w", name, os.Getpid(), err)
		}
		receipt.NativeSent = true
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-activeSignalContext.Done():
			receipt.ContextAcknowledged = true
		case <-timer.C:
			return fmt.Errorf("real scheduler context did not acknowledge native %s", name)
		}
		return nil
	}
	root := newRootCmd()
	command, _, err := root.Find([]string{"op"})
	if err != nil || command == root {
		t.Fatalf("resolve actual op command: %v", err)
	}
	if err := command.Flags().Set("json", "true"); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	command.SetOut(&stdout)
	command.SetErr(writer)
	receipt.SchedulerCode = opDispatchExecuteWithSignalContext(command, op, nil, contextFactory)
	if receipt.SchedulerCode != 0 || !writer.fired || writer.boundaryErr != nil {
		t.Fatalf("native scheduler did not return naturally after acknowledged signal: code=%d fired=%t err=%v\nstdout:%s\nstderr:%s", receipt.SchedulerCode, writer.fired, writer.boundaryErr, stdout.String(), writer.String())
	}
	if !strings.Contains(writer.String(), "interrupted; dispatching nothing new") {
		t.Fatalf("scheduler did not attribute its boundary brake to native cancellation: %s", writer.String())
	}
	final := opDecodeOperation(t, stdout.String())
	if len(final.Stages) != 2 || final.Stages[0].Integration == nil || final.Stages[0].Integration.Status != "passed" || final.Stages[0].Lanes[0].State != operation.LaneIntegrated {
		t.Fatalf("native signal lost landed parent proof: %+v", final)
	}
	child := final.Stages[1]
	if child.Lanes[0].State != operation.LanePlanned || child.Lanes[0].RunID != "" || child.Lanes[0].Branch != "" || child.DispatchedAt != nil || child.Integration != nil {
		t.Fatalf("acknowledged signal admitted child dispatch: %+v", child)
	}
	for _, event := range final.Events {
		if event.Kind == operation.EventStageDispatched && event.StageIndex != nil && *event.StageIndex == 1 {
			t.Fatal("child dispatch event appeared after acknowledged native signal")
		}
	}
	if final.StopRequested != nil || final.KillRequested != nil || final.PausedAt != nil || agents.StopRequested() || final.Status != operation.StatusScheduled {
		t.Fatalf("native fixture invented or changed durable brake policy: %+v", final)
	}
	if opGateGit(t, fixture.child, "rev-parse", "HEAD") != fixture.childHead {
		t.Fatal("native-braked child changed its primary HEAD")
	}
	if _, err := os.Stat(filepath.Join(fixture.child, "file-b.txt")); !os.IsNotExist(err) {
		t.Fatalf("native-braked child deliverable reached primary: %v", err)
	}
	receipt.ProviderCalls = opCallCount(t, fixture.calls)
	if receipt.ProviderCalls != 1 {
		t.Fatalf("native fixture dispatched %d provider calls, want completed parent only", receipt.ProviderCalls)
	}
	receipt.ChildPlanned, receipt.NoDurableBrake = true, true
	data, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(receiptPath, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}
