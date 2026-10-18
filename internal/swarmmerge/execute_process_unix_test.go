//go:build darwin || linux

package swarmmerge

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestExecuteOwnedProcessAndCaptureControls(t *testing.T) {
	for _, tc := range []struct {
		name, body, kind, want string
		limit                  int64
		truncated              bool
	}{
		{"metadata_exact", "printf 1234", "meta", "", 4, false},
		{"metadata_overflow", "printf 12345", "meta", "metadata_limit", 4, false},
		{"stderr_overflow", "/usr/bin/head -c 8193 /dev/zero >&2", "meta", "metadata_limit", 100, false},
		{"human_truncation", "printf 123456789", "merge", "", 4, true},
		{"human_nonzero", "printf own-hook-error >&2; exit 7", "merge", "", 100, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := realExecuteRunner{binary: guardScriptBinary(t, tc.body), environment: executeEnvironment(), identity: RebaseIdentity{"Fixture", "fixture@users.noreply.github.com"}}
			args := []string{"rev-parse", "--show-toplevel"}
			if tc.kind == "merge" {
				args = []string{"merge", "--ff-only", "--no-autostash", "--no-edit", strings.Repeat("a", 40)}
			}
			r := runner.run(context.Background(), executeCommand{tc.kind, t.TempDir(), args, tc.limit})
			if r.reason != tc.want || !r.started || !r.waited || r.truncated != tc.truncated {
				t.Fatalf("capture outcome: %+v", r)
			}
			if int64(len(r.data)) > tc.limit || int64(len(r.output)) > tc.limit {
				t.Fatal("retained capture over cap")
			}
			if tc.want != "" && len(r.data) != 0 {
				t.Fatal("invalid metadata exposed as complete")
			}
			if tc.name == "human_nonzero" && (!r.exitKnown || r.exit != 7 || !strings.Contains(string(r.output), "own-hook-error")) {
				t.Fatal("actual hook nonzero lost", r)
			}
			if !awaitGuardGroupAbsent(r.pid, time.Second) {
				t.Fatal("owned group retained", r.pid)
			}
		})
	}
	for _, mode := range []string{"timeout_before_body", "parent_cancel", "pipe_holder"} {
		t.Run(mode, func(t *testing.T) {
			original := swarmExecuteLimits
			defer func() { swarmExecuteLimits = original }()
			root := t.TempDir()
			receipt := filepath.Join(root, "pid")
			var fifo *os.File
			ready := ""
			body := ""
			if mode == "timeout_before_body" {
				swarmExecuteLimits.command = 100 * time.Millisecond
				body = "/bin/sleep 1\nprintf not-required > '" + receipt + "'\nexec /bin/sleep 30"
			} else {
				ready, fifo = guardReadyFIFO(t)
				body = fmt.Sprintf("printf '%%s\\n' \"$$\" > '%s'\nprintf R > '%s'\n", receipt, ready)
				if mode == "pipe_holder" {
					body += "/bin/sleep 30 &\nexit 0"
				} else {
					body += "exec /bin/sleep 30"
				}
			}
			runner := realExecuteRunner{binary: guardScriptBinary(t, body), environment: executeEnvironment()}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan executeReply, 1)
			go func() {
				done <- runner.run(ctx, executeCommand{"meta", root, []string{"rev-parse", "--show-toplevel"}, 100})
			}()
			var readyErr error
			if fifo != nil {
				var b [1]byte
				n, err := fifo.Read(b[:])
				readyErr = err
				if err == nil && (n != 1 || b[0] != 'R') {
					readyErr = fmt.Errorf("unexpected readiness")
				}
				if mode == "parent_cancel" || readyErr != nil {
					cancel()
				}
			}
			r := <-done
			if fifo != nil {
				_ = fifo.Close()
			}
			if readyErr != nil {
				t.Fatalf("instrument_invalid: %v; joined=%v", readyErr, r.waited)
			}
			if !r.started || !r.waited || r.pid <= 0 || r.reason == "" || len(r.data) != 0 || !awaitGuardGroupAbsent(r.pid, time.Second) {
				t.Fatalf("incomplete command admitted or owned group retained: %+v", r)
			}
			if mode != "timeout_before_body" {
				data, err := os.ReadFile(receipt)
				if err != nil || strings.TrimSpace(string(data)) != fmt.Sprint(r.pid) {
					t.Fatal("instrument_invalid: body PID not bound", err)
				}
			}
			if mode == "pipe_holder" && r.reason != "pipe_drain_failed" {
				t.Fatal(r)
			}
			if mode != "pipe_holder" && r.reason != "command_canceled" {
				t.Fatal(r)
			}
			t.Logf("started=true waited=true exact_owned_group_absent=true mode=%s reason=%s; before-body timeout does not require body execution", mode, r.reason)
		})
	}
}

func TestExecutePublicGateCancellationWaitsItsOwnedGroup(t *testing.T) {
	f := newEngineFixture(t)
	ready, fifo := guardReadyFIFO(t)
	if err := fifo.SetReadDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(f.control, "gate-pid")
	gate := fmt.Sprintf("printf '%%s\\n' \"$$\" > '%s'\nprintf R > '%s'\nexec /bin/sleep 30", pidFile, ready)
	source := f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"worker.txt": "worker"}, gate)
	before := sourceEngineSnapshot(t, source)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type reply struct {
		result ExecuteResult
		err    error
	}
	done := make(chan reply, 1)
	go func() { r, err := Execute(ctx, f.request); done <- reply{r, err} }()
	var b [1]byte
	n, readyErr := fifo.Read(b[:])
	cancel()
	out := <-done
	_ = fifo.Close()
	if readyErr != nil || n != 1 || b[0] != 'R' {
		t.Fatalf("instrument_invalid: gate readiness not delivered: %v; result=%+v", readyErr, out)
	}
	if out.err == nil || len(out.result.Outcomes) != 1 || !out.result.Outcomes[0].Gate.Started || !out.result.Outcomes[0].Gate.Waited || out.result.Outcomes[0].MergeStarted || out.result.Outcomes[0].Cleanup != "retained_context_expired" {
		t.Fatal(out)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	if _, err := fmt.Sscanf(string(data), "%d", &pid); err != nil || !awaitGuardGroupAbsent(pid, time.Second) {
		t.Fatal("actual owned gate group retained", pid, err)
	}
	if !reflect.DeepEqual(before, sourceEngineSnapshot(t, source)) || f.repo.command("rev-parse", "HEAD") != f.request.Repository.TrunkOID {
		t.Fatal("cancellation changed originals")
	}
	if out.result.Reservation != "released" {
		t.Fatal("owned reservation not released", out.result)
	}
}
