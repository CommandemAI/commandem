//go:build darwin || linux

package main

// These tests exercise the real Cobra scheduler and real temporary Git
// integration. The existing stderr writer is the only boundary instrument;
// no new production seam or scheduler policy is needed for these controls.
import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/operation"
)

type opBrakeFixture struct {
	id, parent, child, parentHead, childHead, calls, mergeMarker string
}

func opBrakeShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func opBrakeFixtureSetup(t *testing.T) opBrakeFixture {
	t.Helper()
	opGateFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	parent := opGateFixtureProject(t, "brakeparent", "m-0000000a", "file-a.txt", "")
	child := opGateFixtureProject(t, "brakechild", "m-0000000b", "file-b.txt", "brakeparent@m-0000000a")
	opGateFixtureContract(t, parent, "brakeparent", "m-0000000a", "outcome.json", "test -f file-a.txt")
	opGateFixtureContract(t, child, "brakechild", "m-0000000b", "outcome.json", "test -f file-b.txt")
	fake, calls := opGateFakeProvider(t, true)
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	id, _ := opGateStage(t)
	fixture := opBrakeFixture{
		id: id, parent: parent, child: child,
		parentHead: opGateGit(t, parent, "rev-parse", "HEAD"),
		childHead:  opGateGit(t, child, "rev-parse", "HEAD"),
		calls:      calls, mergeMarker: filepath.Join(t.TempDir(), "primary-post-merge-head"),
	}
	// Git hooks are shared with scratch worktrees. Record only the primary
	// checkout's actual merge, not a scratch stacking merge.
	physicalParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		t.Fatal(err)
	}
	// A subprocess may use /tmp while Git resolves the same checkout as
	// /private/tmp. Compare physical paths without admitting scratch merges.
	hook := "#!/bin/sh\nset -eu\n[ \"$(pwd -P)\" = " + opBrakeShellQuote(physicalParent) + " ] || exit 0\ngit rev-parse HEAD > " + opBrakeShellQuote(fixture.mergeMarker) + "\n"
	if err := os.WriteFile(filepath.Join(parent, ".git", "hooks", "post-merge"), []byte(hook), 0o700); err != nil {
		t.Fatal(err)
	}
	if agents.StopRequested() {
		t.Fatal("fixture started with a global stop sentinel")
	}
	staged, err := operation.Open().Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(staged.Stages) != 2 || staged.StopRequested != nil || staged.KillRequested != nil || staged.PausedAt != nil {
		t.Fatalf("fixture needs two unbraked stages: %+v", staged)
	}
	return fixture
}

type opBrakeBoundaryWriter struct {
	bytes.Buffer
	trigger     string
	fired       bool
	boundaryErr error
	onBoundary  func() error
}

func (writer *opBrakeBoundaryWriter) Write(p []byte) (int, error) {
	n, err := writer.Buffer.Write(p)
	if !writer.fired && strings.Contains(string(p), writer.trigger) {
		writer.fired = true
		writer.boundaryErr = writer.onBoundary()
	}
	return n, err
}

// opBrakeReadyWitness is called synchronously from the integration-passed
// diagnostic. At this exact point opPersistIntegration has returned; the
// stage0 result is durable and stage1 is structurally ready but unlaunched.
// This prevents an initial stop, failed gate, or manual preference from
// accidentally making a broken scheduler look safe.
func opBrakeReadyWitness(fixture opBrakeFixture) error {
	op, err := operation.Open().Load(fixture.id)
	if err != nil {
		return err
	}
	if len(op.Stages) != 2 || len(op.Stages[0].Lanes) != 1 || len(op.Stages[1].Lanes) != 1 {
		return fmt.Errorf("boundary lost the two-stage fixture")
	}
	parent, child := op.Stages[0], op.Stages[1]
	if parent.Integration == nil || parent.Integration.Status != "passed" || parent.Lanes[0].State != operation.LaneIntegrated || len(parent.Integration.Landed) != 1 {
		return fmt.Errorf("stage0 was not durably integrated before brake delivery: %+v", parent)
	}
	if len(parent.Integration.LaneVerdicts) != 1 || len(parent.Integration.SuiteRuns) != 1 || !parent.Integration.SuiteRuns[0].Passed || parent.Integration.SuiteRuns[0].Command != "true" {
		return fmt.Errorf("boundary lacks independent honest gate and healthy suite evidence")
	}
	verdict := parent.Integration.LaneVerdicts[0]
	if !verdict.Eligible || verdict.BaseGate == nil || verdict.BaseGate.Status != gatecontract.ResultRejected || verdict.BranchGate == nil || verdict.BranchGate.Status != gatecontract.ResultPassed {
		return fmt.Errorf("stage0 did not demonstrate actual Mission RED/GREEN: %+v", verdict)
	}
	ready := operation.ReadyStages(op)
	if len(ready) != 1 || ready[0] != 1 || child.Lanes[0].State != operation.LanePlanned || child.DispatchedAt != nil || child.Integration != nil {
		return fmt.Errorf("child was not truly ready and unlaunched at brake delivery: ready=%v child=%+v", ready, child)
	}
	if op.StopRequested != nil || op.KillRequested != nil || op.PausedAt != nil || agents.StopRequested() {
		return fmt.Errorf("brake existed before the between-stage delivery point")
	}
	marker, err := os.ReadFile(fixture.mergeMarker)
	if err != nil {
		return fmt.Errorf("primary post-merge hook did not witness actual landing: %w", err)
	}
	head, err := exec.Command("git", "-C", fixture.parent, "rev-parse", "HEAD").Output()
	if err != nil {
		return fmt.Errorf("read landed parent HEAD: %w", err)
	}
	if strings.TrimSpace(string(marker)) != strings.TrimSpace(string(head)) || strings.TrimSpace(string(head)) == fixture.parentHead {
		return fmt.Errorf("primary merge marker does not name a newly advanced parent HEAD")
	}
	if _, err := os.Stat(filepath.Join(fixture.parent, "file-a.txt")); err != nil {
		return fmt.Errorf("parent deliverable did not actually land: %w", err)
	}
	calls, err := os.ReadDir(fixture.calls)
	if err != nil || len(calls) != 1 {
		return fmt.Errorf("boundary needs exactly the completed parent's fake-provider call: calls=%d err=%v", len(calls), err)
	}
	return nil
}

func opBrakeDeliver(action, id string) error {
	switch action {
	case "healthy_opposite":
		return nil
	case "pause", "stop":
		root := newRootCmd()
		var stdout, stderr bytes.Buffer
		root.SetOut(&stdout)
		root.SetErr(&stderr)
		root.SetArgs([]string{"op", action, id, "--json"})
		if err := root.Execute(); err != nil {
			return fmt.Errorf("deliver op %s: %w: %s", action, err, stderr.String())
		}
		return nil
	case "operation_kill":
		// There is no op-kill verb. The durable Store field is the existing
		// scheduler input, so exercise it directly through its locked API.
		return operation.Open().Update(id, func(op *operation.Operation) error {
			now := time.Now()
			op.KillRequested = &now
			op.AppendEvent(operation.Event{At: now, Kind: operation.EventStopped, Actor: "owner", Detail: "fixture kill request delivered after parent integration"})
			return nil
		})
	case "machine_kill":
		return agents.RequestStop()
	default:
		return fmt.Errorf("unknown fixture brake %q", action)
	}
}

func TestOpSchedulerBrakesBetweenIntegratedStages(t *testing.T) {
	for _, action := range []string{"healthy_opposite", "pause", "stop", "operation_kill", "machine_kill"} {
		t.Run(action, func(t *testing.T) {
			fixture := opBrakeFixtureSetup(t)
			writer := &opBrakeBoundaryWriter{trigger: fmt.Sprintf("commandem: op %s stage 0: integration passed", fixture.id)}
			writer.onBoundary = func() error {
				if err := opBrakeReadyWitness(fixture); err != nil {
					return err
				}
				if err := opBrakeDeliver(action, fixture.id); err != nil {
					return err
				}
				// Check actual delivery from freshly reloaded canonical state,
				// not from the shape of the action's command output.
				op, err := operation.Open().Load(fixture.id)
				if err != nil {
					return err
				}
				switch action {
				case "pause":
					if op.PausedAt == nil {
						return fmt.Errorf("pause was not delivered")
					}
				case "stop":
					if op.StopRequested == nil {
						return fmt.Errorf("stop was not delivered")
					}
				case "operation_kill":
					if op.KillRequested == nil {
						return fmt.Errorf("operation kill was not delivered")
					}
				case "machine_kill":
					if !agents.StopRequested() {
						return fmt.Errorf("machine kill was not delivered")
					}
				}
				return nil
			}
			root := newRootCmd()
			var stdout bytes.Buffer
			root.SetOut(&stdout)
			root.SetErr(writer)
			root.SetArgs([]string{"op", "start", fixture.id, "--execute", "--yes", "--json"})
			if err := root.Execute(); err != nil {
				t.Fatalf("execute fixture: %v\nstdout:%s\nstderr:%s", err, stdout.String(), writer.String())
			}
			if !writer.fired || writer.boundaryErr != nil {
				t.Fatalf("between-stage control was not validly delivered: fired=%t err=%v\n%s", writer.fired, writer.boundaryErr, writer.String())
			}
			final := opDecodeOperation(t, stdout.String())
			if len(final.Stages) != 2 || final.Stages[0].Integration == nil || final.Stages[0].Integration.Status != "passed" || final.Stages[0].Lanes[0].State != operation.LaneIntegrated {
				t.Fatalf("brake lost already-integrated parent evidence: %+v", final)
			}
			completionCache, completionCacheErr := operation.Open().Load(fixture.id)
			if completionCacheErr != nil || len(completionCache.Stages) != 2 {
				t.Fatal("INVALID_BRAKE_COMPLETION_CACHE_READ")
			}
			wantCacheStatus := map[string]operation.Status{
				"healthy_opposite": operation.StatusFinished,
				"pause":            operation.StatusPaused,
				"stop":             operation.StatusStopped,
				"operation_kill":   operation.StatusStopped,
				"machine_kill":     operation.StatusScheduled,
			}[action]
			wantChildCache := operation.StagePending
			if action == "healthy_opposite" {
				wantChildCache = operation.StageDone
			}
			if completionCache.Status != wantCacheStatus || completionCache.Stages[0].Status != operation.StageDone || completionCache.Stages[1].Status != wantChildCache {
				t.Errorf("BRAKE_COMPLETION_CACHE_DISAGREES_WITH_DELIVERED_CONTROL: action=%s operation=%s parent=%s child=%s", action, completionCache.Status, completionCache.Stages[0].Status, completionCache.Stages[1].Status)
			}
			if action == "healthy_opposite" {
				if final.Status != operation.StatusFinished || final.Stages[1].Lanes[0].State != operation.LaneIntegrated || opCallCount(t, fixture.calls) != 2 {
					t.Fatalf("unbraked opposite did not run and integrate both stages: %+v", final)
				}
				if opGateGit(t, fixture.child, "rev-parse", "HEAD") == fixture.childHead {
					t.Error("healthy child did not actually advance trunk")
				}
				return
			}
			child := final.Stages[1]
			if child.Lanes[0].State != operation.LanePlanned || child.Lanes[0].RunID != "" || child.Lanes[0].Branch != "" || child.DispatchedAt != nil || child.Integration != nil {
				t.Errorf("brake allowed child dispatch or evidence mutation: %+v", child)
			}
			for _, event := range final.Events {
				if event.Kind == operation.EventStageDispatched && event.StageIndex != nil && *event.StageIndex == 1 {
					t.Error("child dispatch event appeared after delivered brake")
				}
			}
			if n := opCallCount(t, fixture.calls); n != 1 {
				t.Errorf("brake allowed %d fake-provider calls, want completed parent only", n)
			}
			if opGateGit(t, fixture.child, "rev-parse", "HEAD") != fixture.childHead {
				t.Error("braked child changed its primary HEAD")
			}
			if _, err := os.Stat(filepath.Join(fixture.child, "file-b.txt")); !os.IsNotExist(err) {
				t.Errorf("braked child deliverable reached primary: %v", err)
			}
			switch action {
			case "pause":
				if final.PausedAt == nil || final.Status != operation.StatusPaused {
					t.Errorf("pause intent/result lost: %+v", final)
				}
			case "stop":
				if final.StopRequested == nil || final.Status != operation.StatusStopped {
					t.Errorf("stop intent/result lost: %+v", final)
				}
			case "operation_kill":
				if final.KillRequested == nil || final.Status != operation.StatusStopped {
					t.Errorf("kill intent/result lost: %+v", final)
				}
			case "machine_kill":
				if !agents.StopRequested() || final.Status != operation.StatusScheduled {
					t.Errorf("global brake was cleared or given invented durable state: %+v", final)
				}
			}
		})
	}
}
