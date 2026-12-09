package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/CommandemAI/commandem/internal/buildslot"
)

// `slot cancel` drops a stale queued or running slot job (Mission m-8440db10).
// Trigger: 2026-12-05 five stale claude15-loadhold jobs (release priority)
// held the queue ahead of beta work, and killing the client or its pid did not
// help: a detached job runs as a launchd job (com.commandem.slotjob.<label>)
// that respawns its process. The coordinator had to match each pid to a
// launchd label by hand and run `launchctl remove`. This verb does that
// mapping: remove the launchd job, stop the waiter if it is still the recorded
// process, and mark the record canceled so `slot status` says why it ended.

// slotLaunchdPrefix is shared with cancellation so non-Darwin builds can
// read the same detached-job label format.
const slotLaunchdPrefix = "com.commandem.slotjob."

// slotCancelWait is how long a stopped waiter gets to exit before SIGKILL.
const slotCancelWait = 3 * time.Second

// slotCancelTargets picks the live jobs a selector names: one job id, or every
// job with the exact label.
func slotCancelTargets(jobs []buildslot.Job, id, label string) []buildslot.Job {
	var out []buildslot.Job
	for _, j := range jobs {
		if j.State != buildslot.JobQueued && j.State != buildslot.JobRunning {
			continue
		}
		if (id != "" && j.ID == id) || (label != "" && j.Label == label) {
			out = append(out, j)
		}
	}
	return out
}

func slotCancel(args []string, label string, yes, jsonOut bool) int {
	id := ""
	if len(args) > 1 || (len(args) == 1 && label != "") || (len(args) == 0 && label == "") {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem slot cancel <job-id> | --label L [--yes] [--json]")
		return 2
	}
	if len(args) == 1 {
		id = args[0]
		if !buildslot.ValidJobID(id) {
			fmt.Fprintf(os.Stderr, "commandem: %q is not a slot job id (16 hex digits, shown by `commandem slot status`).\n", id)
			return 2
		}
	}
	targets := slotCancelTargets(buildslot.ObserveJobs(time.Now(), nil), id, label)
	if len(targets) == 0 {
		fmt.Fprintf(os.Stderr, "commandem: no queued or running slot job matches %s.\n", firstNonEmpty(id, "label "+label))
		return 1
	}
	if !yes {
		if jsonOut || !term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Fprintln(os.Stderr, "commandem: slot cancel is destructive: pass --yes (required with --json or without a terminal).")
			return 2
		}
		fmt.Fprintf(os.Stderr, "Cancel %d slot job(s)?\n", len(targets))
		for _, j := range targets {
			fmt.Fprintf(os.Stderr, "  %s  %s  %s\n", j.ID, j.State, labelOrDash(j.Label))
		}
		fmt.Fprint(os.Stderr, "Type y to cancel: ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Fprintln(os.Stderr, "commandem: slot cancel: not confirmed; nothing canceled.")
			return 1
		}
	}
	code := 0
	var done []map[string]any
	for _, j := range targets {
		how, err := slotCancelJob(j)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: slot cancel %s: %v\n", j.ID, err)
			code = 1
			continue
		}
		done = append(done, map[string]any{"id": j.ID, "label": j.Label, "how": how})
		if !jsonOut {
			fmt.Printf("canceled job %s (%s): %s\n", j.ID, labelOrDash(j.Label), how)
		}
	}
	if jsonOut {
		if rc := emitJSON(map[string]any{"canceled": done}); rc != 0 {
			return rc
		}
	}
	return code
}

// slotCancelJob stops one job and records it canceled. It returns what it did.
func slotCancelJob(j buildslot.Job) (string, error) {
	var did []string
	lbl := j.LaunchdLabel
	if lbl == "" && j.Detached {
		lbl = slotLaunchdPrefix + j.ID
	}
	if lbl != "" {
		if err := slotLaunchdRemove(lbl); err != nil {
			return "", err
		}
		did = append(did, "removed launchd job "+lbl)
	}
	if j.PID > 0 && j.PID != os.Getpid() && buildslot.ProcessAlive(j.PID, j.PIDStart) {
		// Name the stopper before signaling, so a waiter that dies without
		// writing its own record still reads "stopped by slot cancel"
		// (roadmap 1305.14).
		if cur, err := buildslot.ReadJob(j.ID); err == nil && cur.StoppedBy == "" {
			cur.StoppedBy = buildslot.StoppedBySlotCancel
			_ = buildslot.WriteJob(cur)
		}
		_ = syscall.Kill(j.PID, syscall.SIGTERM)
		deadline := time.Now().Add(slotCancelWait)
		for time.Now().Before(deadline) && buildslot.ProcessAlive(j.PID, j.PIDStart) {
			time.Sleep(50 * time.Millisecond)
		}
		if buildslot.ProcessAlive(j.PID, j.PIDStart) {
			_ = syscall.Kill(j.PID, syscall.SIGKILL)
			did = append(did, fmt.Sprintf("killed pid %d", j.PID))
		} else {
			did = append(did, fmt.Sprintf("stopped pid %d", j.PID))
		}
	}
	// Re-read: the stopped waiter may have written its own final record.
	cur, err := buildslot.ReadJob(j.ID)
	if err != nil {
		cur = j
	}
	if cur.State == buildslot.JobDone {
		return "already finished; left as recorded", nil
	}
	now := time.Now()
	cur.State, cur.EndedAt = buildslot.JobCanceled, now
	cur.Reason = "canceled with `commandem slot cancel`; it did NOT run to completion"
	if len(did) == 0 {
		did = append(did, "no live process or launchd job found")
	}
	if err := buildslot.WriteJob(cur); err != nil {
		return "", err
	}
	announceSlotCancel(cur)
	return strings.Join(did, ", "), nil
}
