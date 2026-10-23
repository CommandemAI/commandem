//go:build darwin || linux

package swarmmerge

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type gateLifecycleDiagnosticObservation struct {
	Sequence      int                              `json:"sequence"`
	Kind          string                           `json:"kind"`
	Operation     string                           `json:"operation"`
	DirectoryRole string                           `json:"directory_role"`
	AfterGate     bool                             `json:"after_gate"`
	ProcessSample string                           `json:"process_sample"`
	PostProcesses []gateLifecycleDiagnosticProcess `json:"post_processes"`
	Reason        string                           `json:"reason"`
	ElapsedMS     float64                          `json:"elapsed_ms"`
	ParentErr     string                           `json:"parent_err"`
	PostGroup     string                           `json:"post_group"`
	Started       bool                             `json:"started"`
	Waited        bool                             `json:"waited"`
	ExitKnown     bool                             `json:"exit_known"`
	ExitCode      int                              `json:"exit_code"`
	PID           int                              `json:"pid"`
}

// Records the private reply without altering it. Public Execute does not retain
// this reason, and a post-return group sample is not the sample inside run.
type gateLifecycleDiagnosticRunner struct {
	request      ExecuteRequest
	sequence     int
	gateSeen     bool
	t            *testing.T
	delegate     executeRunner
	mu           sync.Mutex
	observations []gateLifecycleDiagnosticObservation
}

func (r *gateLifecycleDiagnosticRunner) run(ctx context.Context, c executeCommand) executeReply {
	r.mu.Lock()
	r.sequence++
	sequence, afterGate := r.sequence, r.gateSeen
	r.mu.Unlock()
	began := time.Now()
	reply := r.delegate.run(ctx, c)
	if c.kind == "gate" || reply.reason != "" {
		parentErr := "none"
		if ctx.Err() == context.Canceled {
			parentErr = "canceled"
		} else if ctx.Err() == context.DeadlineExceeded {
			parentErr = "deadline_exceeded"
		}
		operation := "none"
		if len(c.args) > 0 {
			operation = c.args[0]
		}
		if c.kind == "gate" {
			operation = "shell_gate"
		}
		role := "scratch_or_control"
		if c.dir == r.request.Repository.Primary {
			role = "primary"
		}
		for _, source := range r.request.Sources {
			if c.dir == source.Directory {
				role = "source"
			}
		}
		o := gateLifecycleDiagnosticObservation{Sequence: sequence, Kind: c.kind, Operation: operation, DirectoryRole: role, AfterGate: afterGate, Reason: reply.reason, ElapsedMS: float64(time.Since(began)) / float64(time.Millisecond), ParentErr: parentErr, PostGroup: guardGroupState(reply.pid), Started: reply.started, Waited: reply.waited, ExitKnown: reply.exitKnown, ExitCode: reply.exit, PID: reply.pid}
		if reply.reason != "" {
			o.PostProcesses, o.ProcessSample = gateLifecycleDiagnosticProcesses(reply.pid)
		}
		r.mu.Lock()
		r.observations = append(r.observations, o)
		r.mu.Unlock()
		encoded, err := json.Marshal(o)
		if err != nil {
			r.t.Error("instrument_invalid: observation encoding failed")
		} else {
			r.t.Logf("GATE_LIFECYCLE_OBSERVATION %s", encoded)
		}
	}
	if c.kind == "gate" {
		r.mu.Lock()
		r.gateSeen = true
		r.mu.Unlock()
	}
	return reply
}

type gateLifecycleDiagnosticProcess struct {
	PID     int    `json:"pid"`
	PPID    int    `json:"ppid"`
	PGID    int    `json:"pgid"`
	State   string `json:"state"`
	Command string `json:"command"`
}

// Later, bounded observation only. It cannot reconstruct the initial group
// sample inside the real runner. No arguments, environment or raw paths are
// retained; ps selects only this established owned PGID on the admitted host.
func gateLifecycleDiagnosticProcesses(pgid int) ([]gateLifecycleDiagnosticProcess, string) {
	out := []gateLifecycleDiagnosticProcess{}
	if pgid <= 0 {
		return out, "invalid_owned_group"
	}
	if runtime.GOOS != "darwin" {
		return out, "platform_not_sampled"
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/ps", "-g", strconv.Itoa(pgid), "-c", "-o", "pid=,ppid=,pgid=,stat=,comm=")
	capture := &executeHumanCapture{limit: 8 << 10}
	cmd.Stdout = capture
	cmd.Stderr = capture
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if ctx.Err() != nil || capture.truncated {
		return out, "sample_incomplete"
	}
	for _, line := range strings.Split(string(capture.data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		pid, e1 := strconv.Atoi(fields[0])
		parent, e2 := strconv.Atoi(fields[1])
		group, e3 := strconv.Atoi(fields[2])
		if e1 != nil || e2 != nil || e3 != nil || group != pgid {
			continue
		}
		out = append(out, gateLifecycleDiagnosticProcess{pid, parent, group, fields[3], filepath.Base(strings.Join(fields[4:], " "))})
	}
	if len(out) > 0 {
		return out, "observed_members"
	}
	if err != nil {
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
			return out, "sample_unavailable"
		}
	}
	return out, "observed_empty"
}

func gateLifecycleDiagnosticRecorder(t *testing.T, request ExecuteRequest) *gateLifecycleDiagnosticRunner {
	t.Helper()
	adapter, reason := newExecuteAdapter(request, nil)
	if reason != "" {
		t.Fatal("instrument_invalid: real runner unavailable", reason)
	}
	real, ok := adapter.runner.(*realExecuteRunner)
	if !ok {
		t.Fatal("instrument_invalid: delegate is not the unchanged real runner")
	}
	var delegate executeRunner = real
	return &gateLifecycleDiagnosticRunner{t: t, delegate: delegate, request: request}
}

func gateLifecycleDiagnosticQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func gateLifecycleDiagnosticPID(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("invalid synthetic process receipt")
	}
	return pid, nil
}

func TestExecuteGateLifecycleDiagnosticControlledOpposites(t *testing.T) {
	for _, mode := range []string{"foreground", "joined_child", "owned_child_stdio_closed"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			readyPath, ready := guardReadyFIFO(t)
			releasePath, release := guardReadyFIFO(t)
			parentReleasePath, parentRelease := guardReadyFIFO(t)
			defer ready.Close()
			defer release.Close()
			defer parentRelease.Close()
			if err := ready.SetReadDeadline(time.Now().Add(30 * time.Second)); err != nil {
				t.Fatal("instrument_invalid: readiness deadline unavailable")
			}
			parentReceipt, childReceipt, spawnReceipt := filepath.Join(root, "parent-pid"), filepath.Join(root, "child-pid"), filepath.Join(root, "spawn-pid")
			completion := filepath.Join(root, "joined-completion")
			body := "printf '%s\\n' \"$$\" > " + gateLifecycleDiagnosticQuote(parentReceipt) + "\n"
			if mode == "foreground" {
				body += "printf F > " + gateLifecycleDiagnosticQuote(readyPath) + "\nIFS= read -r permit < " + gateLifecycleDiagnosticQuote(parentReleasePath) + "\nexit 0"
			} else {
				child := "printf '%s\\n' \"$$\" > " + gateLifecycleDiagnosticQuote(childReceipt) + "\nprintf R > " + gateLifecycleDiagnosticQuote(readyPath) + "\nIFS= read -r permit < " + gateLifecycleDiagnosticQuote(releasePath) + "\n"
				if mode == "joined_child" {
					child += "/bin/sleep 0.05\nprintf joined > " + gateLifecycleDiagnosticQuote(completion) + "\n"
				}
				body += "/bin/sh -c " + gateLifecycleDiagnosticQuote(child) + " </dev/null >/dev/null 2>&1 &\nchild=$!\nprintf '%s\\n' \"$child\" > " + gateLifecycleDiagnosticQuote(spawnReceipt) + "\nprintf P > " + gateLifecycleDiagnosticQuote(readyPath) + "\n"
				if mode == "joined_child" {
					body += "wait \"$child\"\nexit 0"
				} else {
					body += "IFS= read -r permit < " + gateLifecycleDiagnosticQuote(parentReleasePath) + "\nexit 0"
				}
			}
			recorder := gateLifecycleDiagnosticRecorder(t, ExecuteRequest{Identity: RebaseIdentity{Name: "Fixture", Email: "fixture@users.noreply.github.com"}})
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			done := make(chan executeReply, 1)
			go func() {
				done <- recorder.run(ctx, executeCommand{kind: "gate", dir: root, args: []string{body}, limit: 1024})
			}()
			wanted := 1
			if mode != "foreground" {
				wanted = 2
			}
			markers := map[byte]bool{}
			var instrumentErr error
			for i := 0; i < wanted; i++ {
				var b [1]byte
				n, err := ready.Read(b[:])
				if err != nil || n != 1 || markers[b[0]] {
					instrumentErr = fmt.Errorf("readiness markers not delivered exactly once")
					break
				}
				markers[b[0]] = true
			}
			parentPID, pidErr := gateLifecycleDiagnosticPID(parentReceipt)
			if pidErr != nil {
				instrumentErr = fmt.Errorf("parent receipt missing")
			}
			if mode == "foreground" {
				if !markers['F'] {
					instrumentErr = fmt.Errorf("foreground readiness missing")
				}
			} else {
				childPID, childErr := gateLifecycleDiagnosticPID(childReceipt)
				spawnPID, spawnErr := gateLifecycleDiagnosticPID(spawnReceipt)
				pgid := 0
				var groupErr error
				if childErr == nil && childPID > 0 {
					pgid, groupErr = syscall.Getpgid(childPID)
				}
				if !markers['P'] || !markers['R'] || childErr != nil || spawnErr != nil || childPID != spawnPID || groupErr != nil || pgid != parentPID {
					instrumentErr = fmt.Errorf("child receipt or exact owned process-group binding not delivered")
				}
			}
			if instrumentErr != nil {
				cancel()
			} else {
				var err error
				if mode == "joined_child" {
					_, err = release.Write([]byte("R\n"))
				} else {
					_, err = parentRelease.Write([]byte("R\n"))
				}
				if err != nil {
					instrumentErr = fmt.Errorf("release not delivered")
					cancel()
				}
			}
			reply := <-done
			// A failed control cleanup invalidates the instrument. It is not a
			// claim that this deliberate retained child caused the original flake.
			if reply.pid <= 0 || !awaitGuardGroupAbsent(reply.pid, 5*time.Second) {
				t.Fatal("instrument_invalid: controlled owned group cleanup not established")
			}
			if instrumentErr != nil {
				t.Fatal("instrument_invalid:", instrumentErr)
			}
			if reply.pid != parentPID || !reply.started || !reply.waited || !reply.exitKnown || reply.exit != 0 {
				t.Fatalf("instrument_invalid: controlled parent binding/exit not established: %+v", reply)
			}
			wantReason := ""
			if mode == "owned_child_stdio_closed" {
				wantReason = "owned_group_not_absent"
			}
			if reply.reason != wantReason {
				t.Fatalf("controlled lifetime discriminator: want=%s got=%+v", wantReason, reply)
			}
			if mode == "joined_child" {
				data, err := os.ReadFile(completion)
				if err != nil || string(data) != "joined" {
					t.Fatal("instrument_invalid: joined child completion not delivered")
				}
			}
			t.Logf("CONTROL_DELIVERED mode=%s readiness=true exact_parent=true child_group_checked=%v cleanup=true; deliberate retained-child control is not original-flake reproduction", mode, mode != "foreground")
		})
	}
}

func TestExecuteGateLifecycleDiagnosticOriginalGuardPairs(t *testing.T) {
	if os.Getenv("COMMANDEM_SWARMMERGE_DIAGNOSTIC") != "1" {
		t.Skip("opt-in repeated real-engine diagnostic; original guard-base test remains unconditional")
	}
	for rep := 0; rep < 3; rep++ {
		for _, weaken := range []bool{true, false} {
			capturedRefusal := false
			if !t.Run(fmt.Sprintf("rep_%d_weaken_%v", rep, weaken), func(t *testing.T) {
				f := newEngineFixture(t)
				one := f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"new_test.go": guardWeakTest}, f.gate("one", "test -f new_test.go || exit 8"))
				next := map[string]string{"implementation.txt": "healthy"}
				if weaken {
					next = map[string]string{"new_test.go": guardOldTest}
				}
				two := f.addWorker("two", one.command("rev-parse", "HEAD"), next, f.gate("two", "test -f new_test.go || exit 8"))
				beforeOne, beforeTwo := sourceEngineSnapshot(t, one), sourceEngineSnapshot(t, two)
				recorder := gateLifecycleDiagnosticRecorder(t, f.request)
				result, err := executeUsing(context.Background(), f.request, recorder)
				for _, observed := range recorder.observations {
					if observed.Kind != "gate" && observed.Reason != "" {
						capturedRefusal = true
					}
				}
				if !reflect.DeepEqual(beforeOne, sourceEngineSnapshot(t, one)) || !reflect.DeepEqual(beforeTwo, sourceEngineSnapshot(t, two)) {
					t.Fatal("original source changed")
				}
				if !weaken {
					requireEngineCompleted(t, result, err, 2)
					return
				}
				if err == nil || len(result.Outcomes) != 2 || result.Outcomes[0].State != "landed" || result.Outcomes[1].State != "blocked" || result.Outcomes[1].Gate.Started {
					t.Fatalf("original guard-base discriminator failed; inspect retained gate observations: %+v err=%v", result, err)
				}
				second := result.Outcomes[1]
				if second.Guard == nil || !guardHas(*second.Guard, "test-modified") || second.Guard.BaseOID != result.Outcomes[0].TestedOID {
					t.Fatalf("guard did not bind new actual trunk: %+v", second)
				}
				if f.repo.command("rev-parse", "HEAD") != result.Outcomes[0].TestedOID {
					t.Fatal("first actual land was lost")
				}
				if _, err := os.Stat(filepath.Join(f.control, "two-cwd")); !os.IsNotExist(err) {
					t.Fatal("guard-refused second gate executed")
				}
			}) || capturedRefusal {
				return
			}
		}
	}
	t.Log("Original-pair passes mean NOT_REPRODUCED; healthy-only observations do not establish the original failure mechanism.")
}
