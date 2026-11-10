//go:build darwin || linux

// Opt-in research: fresh-process recovery with real process identities.
// Uses the adjacent lifecycle fixture's exclusive private evidence helpers.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

type recoveryProposalProbe struct {
	Phase         agents.Phase `json:"phase"`
	PID           int          `json:"pid"`
	Alive         bool         `json:"alive"`
	RecordedStart string       `json:"recorded_start"`
	ObservedStart string       `json:"observed_start"`
}

type recoveryProposalCall struct {
	ReaderPID int                              `json:"reader_pid"`
	Called    bool                             `json:"reconcile_called"`
	Error     string                           `json:"error"`
	BeforeSHA string                           `json:"before_sha256"`
	AfterSHA  string                           `json:"after_sha256"`
	Before    map[string]recoveryProposalProbe `json:"before"`
	After     map[string]recoveryProposalProbe `json:"after"`
}

func recoveryProposalHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Package TestMain deliberately re-isolates HOME/support roots. This selected
// helper applies its explicitly admitted scratch state AFTER TestMain, without
// changing TestMain or its general helper allowlist.
func TestReceiptLifecycleRecoveryProposalChild(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RECOVERY_CHILD") != "1" {
		t.Skip("owned recovery helper only")
	}
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Fatal("study opt-in required")
	}
	root, err := filepath.EvalSymlinks(os.Getenv("COMMANDEM_RECEIPT_RECOVERY_ROOT"))
	if err != nil {
		t.Fatal(err)
	}
	// The study root and TMPDIR are intentionally separate owned siblings.
	// Admit the exact persistent fixture below the explicitly passed study root,
	// rather than incorrectly requiring it below the process temporary directory.
	study, err := filepath.EvalSymlinks(os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT"))
	if err != nil {
		t.Fatal(err)
	}
	admitted := filepath.Join(study, "lifecycle-expanded-TestReceiptLifecycleRecoveryProposal", "fixture")
	if root != admitted {
		t.Fatal("helper root does not match explicit study fixture")
	}
	for _, p := range []string{study, filepath.Dir(root), root} {
		info, e := os.Stat(p)
		if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
			t.Fatal("owned0700 root required")
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(stat.Uid) != os.Geteuid() {
			t.Fatal("foreign root refused")
		}
	}
	if string(lifecycleProposalRead(t, filepath.Join(root, "recovery-owner-marker"))) != "receipt-recovery-owned-v1\n" {
		t.Fatal("owned marker missing")
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "state"))
	t.Setenv("POLARIS_HOME", filepath.Join(root, "state"))
	t.Setenv("PATH", "/usr/bin:/bin") // ProcLstart must probe the actual system ps.
	path := filepath.Join(root, "state", "agents.json")
	input := lifecycleProposalRead(t, path)
	store, err := agents.LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	probe := func(s *agents.Store) map[string]recoveryProposalProbe {
		out := map[string]recoveryProposalProbe{}
		for _, r := range s.ListRuns() {
			observed := ""
			if r.PID > 0 {
				observed = agents.ProcLstart(r.PID)
			}
			out[r.RunID] = recoveryProposalProbe{Phase: r.Phase, PID: r.PID, Alive: r.PID > 0 && agents.PIDAlive(r.PID), RecordedStart: r.ProcStarted, ObservedStart: observed}
		}
		return out
	}
	result := recoveryProposalCall{ReaderPID: os.Getpid(), BeforeSHA: recoveryProposalHash(input), Before: probe(store)}
	result.Called = true
	err = agents.ReconcileStaleRuns(store) // real clock, liveness and start identity
	if err != nil {
		result.Error = err.Error()
	}
	output := lifecycleProposalRead(t, path)
	result.AfterSHA = recoveryProposalHash(output)
	reloaded, loadErr := agents.LoadStoreAt(path)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	result.After = probe(reloaded)
	raw, marshalErr := json.Marshal(result)
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	fmt.Println("RECEIPT_RECOVERY_CALL=" + string(raw))
	if err != nil {
		t.Fatal("actual reconcile failed")
	}
}

type recoveryProposalWorker struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	cancel context.CancelFunc
	waited bool
	start  string
	ready  string
}

func recoveryProposalStart(t *testing.T) *recoveryProposalWorker {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	// No provider and no descendant process: printf/read/exit are shell builtins.
	// Closing the owned stdin is the ONLY successful-path termination stimulus.
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "printf 'RECOVERY_READY\\n'; IFS= read -r line; exit 0")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	w := &recoveryProposalWorker{cmd: cmd, stdin: stdin, cancel: cancel}
	t.Cleanup(func() {
		if !w.waited {
			_ = w.stdin.Close()
			_ = w.cmd.Wait()
			w.waited = true
		}
		w.cancel()
	})
	ready, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || ready != "RECOVERY_READY\n" {
		t.Fatal("real worker readiness not delivered")
	}
	w.ready = ready
	probeCtx, probeCancel := context.WithTimeout(context.Background(), 3*time.Second)
	probe := exec.CommandContext(probeCtx, "/bin/ps", "-p", fmt.Sprint(cmd.Process.Pid), "-o", "lstart=")
	observed, probeErr := probe.Output()
	probeDeadline := probeCtx.Err()
	probeCancel()
	if probeErr != nil || probeDeadline != nil {
		t.Fatal("bounded parent start calibration invalid")
	}
	w.start = strings.TrimSpace(string(observed))
	if !agents.PIDAlive(cmd.Process.Pid) || w.start == "" {
		t.Fatal("real worker PID/start calibration failed")
	}
	return w
}

func recoveryProposalClose(t *testing.T, w *recoveryProposalWorker) map[string]any {
	t.Helper()
	if err := w.stdin.Close(); err != nil {
		t.Fatal(err)
	}
	err := w.cmd.Wait()
	w.waited = true
	if err != nil || w.cmd.ProcessState == nil || !w.cmd.ProcessState.Success() || w.cmd.ProcessState.ExitCode() != 0 {
		t.Fatal("stdin EOF did not produce literal natural exit 0")
	}
	w.cancel()
	if agents.PIDAlive(w.cmd.Process.Pid) {
		t.Fatal("exited worker PID reused/still live; sample invalid")
	}
	return map[string]any{"pid": w.cmd.Process.Pid, "recorded_start": w.start, "ready_stdout": w.ready, "stdin_closed": true, "joined": true, "exit_code": w.cmd.ProcessState.ExitCode(), "success": w.cmd.ProcessState.Success(), "alive_after_wait": false, "termination": "natural shell exit 0 following owned stdin EOF"}
}

func TestReceiptLifecycleRecoveryProposal(t *testing.T) {
	root, out := lifecycleProposalRoot(t)
	t.Setenv("PATH", "/usr/bin:/bin")
	lifecycleProposalWrite(t, filepath.Join(root, "recovery-owner-marker"), []byte("receipt-recovery-owned-v1\n"))
	workers := map[string]*recoveryProposalWorker{}
	for _, id := range []string{"live", "executing-exit", "quota-exit"} {
		workers[id] = recoveryProposalStart(t)
	}
	statePath := filepath.Join(root, "state", "agents.json")
	store, err := agents.LoadStoreAt(statePath)
	if err != nil {
		t.Fatal(err)
	}
	waiting := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	for _, id := range []string{"live", "executing-exit", "quota-exit"} {
		w := workers[id]
		phase := agents.Executing
		if id == "quota-exit" {
			phase = agents.WaitingQuota
		}
		r := &agents.AgentRun{RunID: id, Project: "RecoveryFixture", Task: "Synthetic local liveness record", Phase: phase, PID: w.cmd.Process.Pid, ProcStarted: w.start, EnqueuedAt: time.Now().UTC(), SessionID: "synthetic-local-session-" + id}
		if id == "quota-exit" {
			r.WaitingUntil = waiting
			r.QuotaResetAt = waiting
			r.QuotaWindow = "synthetic-window"
		}
		if err := store.PutRun(r); err != nil {
			t.Fatal(err)
		}
	}
	// Independent already-finished evidence must survive lifecycle housekeeping.
	if err := agents.AppendReceipt(agents.Receipt{RunID: "finished-control", Project: "RecoveryFixture", Kind: "research_fixture", Reason: "error"}); err != nil {
		t.Fatal(err)
	}
	receiptPath := filepath.Join(root, "state", "receipts.jsonl")
	receiptBefore := lifecycleProposalRead(t, receiptPath)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	executableFile, err := os.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	executableHash := sha256.New()
	_, hashErr := io.Copy(executableHash, executableFile)
	closeErr := executableFile.Close()
	if hashErr != nil || closeErr != nil {
		t.Fatal("test executable digest unavailable")
	}
	lifecycleProposalEvidence(t, out, "RECOVERY_EXECUTABLE.json", map[string]any{"test_executable_sha256": hex.EncodeToString(executableHash.Sum(nil)), "parent_pid": os.Getpid(), "system_probe_path": "/usr/bin:/bin", "scope": "actual parent/helper test executable identity; source manifest and toolchain log still required"})
	fresh := func(arm string) recoveryProposalCall {
		t.Helper()
		before := lifecycleProposalRead(t, statePath)
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestReceiptLifecycleRecoveryProposalChild$", "-test.v")
		// Actual ReconcileStaleRuns still calls the system's ProcLstart. Keep its
		// helper and any ps child in one owned group for invalid-timeout cleanup.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error {
			if cmd.Process == nil {
				return os.ErrProcessDone
			}
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		cmd.WaitDelay = time.Second
		cmd.Env = append(os.Environ(), "COMMANDEM_RECEIPT_RECOVERY_CHILD=1", "COMMANDEM_RECEIPT_RECOVERY_ROOT="+root)
		log, callErr := cmd.CombinedOutput()
		deadlineErr := ctx.Err()
		cancel()
		// A natural successful helper must leave no group. Do not convert a timeout
		// or unknown group into a pass, or signal after a successful helper.
		if callErr == nil && syscall.Kill(-cmd.Process.Pid, 0) != syscall.ESRCH {
			t.Fatal("fresh helper group closure unknown")
		}

		lifecycleProposalWrite(t, filepath.Join(out, "recovery-"+arm+".log"), log)
		lifecycleProposalWrite(t, filepath.Join(out, "recovery-"+arm+"-before.json"), before)
		after := lifecycleProposalRead(t, statePath)
		lifecycleProposalWrite(t, filepath.Join(out, "recovery-"+arm+"-after.json"), after)
		if callErr != nil || deadlineErr != nil {
			t.Fatal("fresh recovery process failed; see retained log")
		}
		var result recoveryProposalCall
		found := 0
		for _, line := range strings.Split(string(log), "\n") {
			if strings.HasPrefix(line, "RECEIPT_RECOVERY_CALL=") {
				found++
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "RECEIPT_RECOVERY_CALL=")), &result); err != nil {
					t.Fatal(err)
				}
			}
		}
		if found != 1 || !result.Called || result.Error != "" || result.ReaderPID == os.Getpid() || result.BeforeSHA != recoveryProposalHash(before) || result.AfterSHA != recoveryProposalHash(after) || len(result.Before) != 3 || len(result.After) != 3 {
			t.Fatal("fresh-process delivery/digest witness invalid")
		}
		for _, w := range workers {
			if result.ReaderPID == w.cmd.Process.Pid {
				t.Fatal("reconciler is not a distinct fresh process")
			}
		}
		return result
	}
	// Healthy fresh-process calibration runs BEFORE any worker is terminated.
	calibration := fresh("all-live-calibration")
	for id, w := range workers {
		want := agents.Executing
		if id == "quota-exit" {
			want = agents.WaitingQuota
		}
		for _, p := range []recoveryProposalProbe{calibration.Before[id], calibration.After[id]} {
			if !p.Alive || p.PID != w.cmd.Process.Pid || p.RecordedStart != w.start || p.ObservedStart != w.start || p.Phase != want {
				t.Fatal("all-live calibration failed; stop before fault delivery")
			}
		}
	}
	exits := map[string]any{}
	for _, id := range []string{"executing-exit", "quota-exit"} {
		exits[id] = recoveryProposalClose(t, workers[id])
	}
	lifecycleProposalEvidence(t, out, "RECOVERY_NATURAL_EXITS.json", exits)
	measured := fresh("natural-exits")
	for _, id := range []string{"executing-exit", "quota-exit"} {
		p := measured.Before[id]
		if p.Alive || p.PID != workers[id].cmd.Process.Pid || p.RecordedStart != workers[id].start {
			t.Fatal("dead-worker treatment or recorded identity not delivered")
		}
	}
	live := measured.After["live"]
	if !live.Alive || live.PID != workers["live"].cmd.Process.Pid || live.RecordedStart != workers["live"].start || live.ObservedStart != workers["live"].start || live.Phase != agents.Executing {
		t.Fatal("live matching worker was altered")
	}
	reloaded, err := agents.LoadStoreAt(statePath)
	if err != nil {
		t.Fatal(err)
	}
	executing := reloaded.GetRun("executing-exit")
	if executing == nil || executing.Phase != agents.Failed || !strings.Contains(executing.Err, "abandoned: worker pid") || executing.EndedAt.IsZero() {
		t.Fatal("natural executing exit not recovered as failed")
	}
	quota := reloaded.GetRun("quota-exit")
	if quota == nil || quota.Phase != agents.Queued || quota.PID != 0 || quota.ProcStarted != "" || quota.WaitingUntil != waiting || quota.QuotaResetAt != waiting || quota.QuotaWindow != "synthetic-window" || quota.SessionID != "synthetic-local-session-quota-exit" || quota.Err != "" || quota.Requeued == "" {
		t.Fatal("quota wait not requeued with exact retained identity/reset")
	}
	if !bytes.Equal(receiptBefore, lifecycleProposalRead(t, receiptPath)) {
		t.Fatal("recovery changed independent receipt bytes")
	}
	lifecycleProposalWrite(t, filepath.Join(out, "recovery-receipts-before.jsonl"), receiptBefore)
	lifecycleProposalWrite(t, filepath.Join(out, "recovery-receipts-after.jsonl"), lifecycleProposalRead(t, receiptPath))
	exits["live-final-cleanup"] = recoveryProposalClose(t, workers["live"])
	lifecycleProposalEvidence(t, out, "RECOVERY_NATURAL_EXITS.json", exits)
	lifecycleProposalEvidence(t, out, "RECOVERY_VERDICT.json", map[string]any{"healthy_calibration": calibration, "natural_exit_reconcile": measured, "receipt_bytes_preserved": true, "executing_failed": true, "quota_requeued": true, "live_matching_worker_unchanged": true, "scope": "fresh-process ReconcileStaleRuns libraries with real PID/start and natural EOF child exits; no provider, runner dispatch, App quit/relaunch, native session resume, power loss, or universal receipt guarantee"})
}
