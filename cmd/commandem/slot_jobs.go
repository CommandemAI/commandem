package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/laneid"
)

// A queued `slot run` must never vanish silently (Mission m-a7a462a7).
// Trigger: 2026-12-03 15:46 a Pathem codex lane queued a job at position 7 and
// ended its turn; Codex failed the background command (exit -1) 57 ms after the
// turn completed and the waiter died with it. Nothing said so, and the lane
// kept believing it was queued. These helpers give every queued job a durable
// record, say why a job did not run, and offer a detached mode that outlives
// the session that started it.
const (
	// slotDetachEnv=1 starts the job in its own session so the end of the turn
	// or session that started it cannot kill the waiter.
	slotDetachEnv = "COMMANDEM_SLOT_DETACH"
	// slotJobEnv names the job record a detached child adopts.
	slotJobEnv = "COMMANDEM_SLOT_JOB_ID"
	// slotDetachedEnv marks the detached child itself.
	slotDetachedEnv = "COMMANDEM_SLOT_DETACHED"
)

// slotJob is the live record of this process's job. Updates are best effort:
// a record that cannot be written must never stop the build.
type slotJob struct {
	mu  sync.Mutex
	job buildslot.Job
	ok  bool
}

func newSlotJob(label string, argv []string) *slotJob {
	id := os.Getenv(slotJobEnv)
	if !buildslot.ValidJobID(id) {
		id = buildslot.NewJobID()
	}
	cwd, _ := os.Getwd()
	j := buildslot.NewJob(id, label, slotReceiptCommand(argv), cwd, time.Now())
	if os.Getenv(slotDetachedEnv) == "1" {
		j.Detached = true
		j.Log = filepath.Join(buildslot.JobsDir(), id+".log")
		if queued, err := buildslot.ReadJob(id); err == nil && queued.ID == id &&
			queued.Detached && queued.State == buildslot.JobQueued && queued.PID == 0 {
			j.NotifyAddress, j.NotifyProject = queued.NotifyAddress, queued.NotifyProject
		}
	}
	s := &slotJob{job: j}
	s.ok = buildslot.WriteJob(j) == nil
	if !s.ok {
		fmt.Fprintln(os.Stderr, "commandem: slot: could not record this job; it will still run, but `slot status` will not show it.")
	}
	return s
}

func (s *slotJob) update(f func(*buildslot.Job)) {
	if s == nil || !s.ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.job)
	_ = buildslot.WriteJob(s.job)
}

// slotWaitFailed records and prints why a queued job did not run and returns
// the exit code: 128+signal for a catchable signal, else 1.
func slotWaitFailed(s *slotJob, label string, err error, sig os.Signal, now time.Time) int {
	code := 1
	reason := err.Error()
	name := ""
	if sig != nil {
		name = sig.String()
		if n, ok := sig.(syscall.Signal); ok {
			code = 128 + int(n)
			name = signalName(n)
		}
		reason = fmt.Sprintf("this process received %s while the job was queued (the session or turn that started it ended, or it was stopped); %s", name, err.Error())
	}
	id := ""
	if s != nil {
		id = s.job.ID
		s.update(func(j *buildslot.Job) {
			j.State, j.EndedAt, j.Reason, j.Signal = buildslot.JobGone, now, reason, name
			j.ExitCode = &code
			var wf *buildslot.WaitFailure
			if errors.As(err, &wf) {
				j.Position, j.Gate = wf.Position, wf.Gate
				if wf.Threshold > 0 {
					j.Load, j.Threshold = wf.Load, wf.Threshold
				}
			}
		})
	}
	fmt.Fprintf(os.Stderr, "commandem: slot: job %s (%s) did not run: %s\n", id, label, reason)
	if id != "" {
		fmt.Fprintf(os.Stderr, "commandem: slot: `commandem slot status %s` shows it as gone with this reason.\n", id)
	}
	return code
}

func signalName(s syscall.Signal) string {
	switch s {
	case syscall.SIGHUP:
		return "SIGHUP"
	case syscall.SIGINT:
		return "SIGINT"
	case syscall.SIGTERM:
		return "SIGTERM"
	}
	return s.String()
}

// slotDetach starts the same `slot run` in its own session and returns at
// once. The child keeps waiting after this process, its turn or its session
// ends, and records its result on the job.
func slotDetach(label, prioFlag string, argv []string) int {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: slot: cannot detach: %v\n", err)
		return 1
	}
	if err := buildslot.CheckDir(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: slot run: %v\n", err)
		return 1
	}
	id := buildslot.NewJobID()
	if err := os.MkdirAll(buildslot.JobsDir(), 0o700); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: slot: cannot detach: %v\n", err)
		return 1
	}
	logPath := filepath.Join(buildslot.JobsDir(), id+".log")
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: slot: cannot detach: %v\n", err)
		return 1
	}
	defer lf.Close()
	args := []string{"slot", "run", "--label", label}
	if prioFlag != "" {
		args = append(args, "--priority", prioFlag)
	}
	args = append(args, "--")
	args = append(args, argv...)
	// First choice: a launchd job, which no reaper of the lane's process tree
	// can reach. The placeholder record is written first so the job is visible
	// at once; the job overwrites it with its own pid.
	{
		cwd, _ := os.Getwd()
		ph := buildslot.Job{ID: id, Label: label, Command: slotReceiptCommand(argv), CWD: cwd, State: buildslot.JobQueued,
			Detached: true, QueuedAt: time.Now(), Log: logPath}
		if caller, ok := laneid.AuthenticatedCaller(); ok && announce.ValidLaneAddress(caller.Address) {
			ph.NotifyAddress, ph.NotifyProject = caller.Address, caller.Project
		}
		_ = buildslot.WriteJob(ph)
		// COMMANDEM_SLOT_NO_LAUNCHD=1 is a test knob that exercises the setsid fallback.
		if os.Getenv("COMMANDEM_SLOT_NO_LAUNCHD") == "1" {
			// fall through to the setsid child
		} else if jl, err := slotLaunchdSubmit(id, exe, args, append(os.Environ(), slotJobEnv+"="+id, slotDetachedEnv+"=1"), cwd, logPath, slotEnvFilePath(buildslot.JobsDir(), id)); err == nil {
			fmt.Fprintf(os.Stderr, "commandem: slot: job %s (%s) is queued in the background (launchd job %s) and will outlive this session or turn.\n", id, label, jl)
			fmt.Fprintf(os.Stderr, "commandem: slot: result: `commandem slot status %s`; its output: %s\n", id, logPath)
			return 0
		} else if runtime.GOOS == "darwin" {
			// No silent fallback: the caller asked to detach, and the setsid child
			// is exactly what a tree-reaping harness can still kill.
			ph.State, ph.Reason = buildslot.JobGone, "launchd hand-off refused"
			_ = buildslot.WriteJob(ph)
			fmt.Fprintf(os.Stderr, "commandem: slot: %v\n", err)
			return 1
		}
	}
	child := exec.Command(exe, args...)
	env := make([]string, 0, len(os.Environ())+3)
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, slotDetachEnv+"=") {
			env = append(env, e)
		}
	}
	child.Env = append(env, slotJobEnv+"="+id, slotDetachedEnv+"=1")
	child.Stdin, child.Stdout, child.Stderr = nil, lf, lf
	slotDetachAttrs(child)
	if err := child.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: slot: cannot detach: %v\n", err)
		return 1
	}
	_ = child.Process.Release()
	// The placeholder written above already shows the job; the child writes its
	// own record with its pid. Writing a queued record here, after the child has
	// started, could overwrite a fast child's done record (a finished job then
	// read gone).
	fmt.Fprintf(os.Stderr, "commandem: slot: job %s (%s) is queued in the background and will outlive this session or turn.\n", id, label)
	fmt.Fprintf(os.Stderr, "commandem: slot: result: `commandem slot status %s`; its output: %s\n", id, logPath)
	return 0
}

// announceExit stages only a persisted terminal result, never a status
// inferred by a poller or a guessed destination in the detached process.
func (s *slotJob) announceExit(code int) {
	if !s.ok || !s.job.Detached || !announce.ValidLaneAddress(s.job.NotifyAddress) ||
		s.job.NotifyProject == "" {
		return
	}
	done, err := buildslot.ReadJob(s.job.ID)
	if err != nil || !done.Detached || done.ID != s.job.ID || done.EndedAt.IsZero() || done.Log == "" ||
		(done.State != buildslot.JobDone && done.State != buildslot.JobGone) ||
		done.ExitCode == nil || *done.ExitCode != code ||
		done.NotifyAddress != s.job.NotifyAddress || done.NotifyProject != s.job.NotifyProject {
		return
	}
	id := "slot-exit-" + done.ID
	if announce.ReceiptExists(id) {
		return
	}
	kind := announce.KindStatus
	if code != 0 {
		kind = announce.KindFailure
	}
	label := []rune(labelOrDash(done.Label))
	if len(label) > 160 {
		label = label[:160]
	}
	msg := fmt.Sprintf("Detached slot job %q finished with exit code %d. Log: %q", string(label), code, done.Log)
	if err := announce.Write(announce.Record{
		ID: id, Project: done.NotifyProject, To: done.NotifyAddress, Kind: kind, Message: msg,
	}); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: slot: could not stage the completion note. The job result is still recorded.")
	}
}

// announceSlotCancel tells the lane that started a detached job that the job
// was canceled. A canceled queued launchd job has no waiter process left to
// stage an exit note, so the canceling verb stages it from the persisted
// record. The receipt id is shared with announceExit, so a waiter that also
// reported before it died leaves exactly one note.
func announceSlotCancel(j buildslot.Job) {
	if !j.Detached || !announce.ValidLaneAddress(j.NotifyAddress) || j.NotifyProject == "" {
		return
	}
	id := "slot-exit-" + j.ID
	if announce.ReceiptExists(id) {
		return
	}
	label := []rune(labelOrDash(j.Label))
	if len(label) > 160 {
		label = label[:160]
	}
	msg := fmt.Sprintf("Detached slot job %q was canceled and did not run to completion. Log: %q", string(label), j.Log)
	if err := announce.Write(announce.Record{
		ID: id, Project: j.NotifyProject, To: j.NotifyAddress, Kind: announce.KindFailure, Message: msg,
	}); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: slot: could not stage the cancel note. The job is still recorded canceled.")
	}
}

func slotJobLine(j buildslot.Job, now time.Time) string {
	return slotJobStateLine(j, now) + slotProgressLine(j)
}

func slotJobStateLine(j buildslot.Job, now time.Time) string {
	age := now.Sub(j.QueuedAt).Round(time.Second)
	switch j.State {
	case buildslot.JobQueued:
		pos := ""
		if j.Position > 0 {
			pos = fmt.Sprintf(" at position %d", j.Position)
		}
		hold := ""
		if j.ResourceHold != "" {
			hold = ", held: " + j.ResourceHold
		}
		requester := j.NotifyAddress
		if requester == "" {
			requester = "unknown"
		}
		return fmt.Sprintf("  job %s  queued%s  %s  waiting %s%s  requester: %q%s", j.ID, pos, labelOrDash(j.Label), age, hold, requester, launchdSuffix(j))
	case buildslot.JobRunning:
		return fmt.Sprintf("  job %s  running  %s  for %s%s", j.ID, labelOrDash(j.Label), now.Sub(j.StartedAt).Round(time.Second), launchdSuffix(j))
	case buildslot.JobDone:
		code := -1
		if j.ExitCode != nil {
			code = *j.ExitCode
		}
		return fmt.Sprintf("  job %s  done  %s  exit %d", j.ID, labelOrDash(j.Label), code)
	}
	if j.State == buildslot.JobCanceled {
		return fmt.Sprintf("  job %s  CANCELED  %s  %s", j.ID, labelOrDash(j.Label), j.Reason)
	}
	return fmt.Sprintf("  job %s  GONE  %s  did not run: %s", j.ID, labelOrDash(j.Label), j.Reason)
}

// launchdSuffix names the launchd job behind a detached job, so a stale one
// can be matched without guessing (`slot cancel` does the removal).
func launchdSuffix(j buildslot.Job) string {
	if j.LaunchdLabel == "" {
		return ""
	}
	return "  launchd: " + j.LaunchdLabel
}

func labelOrDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// slotPrintJobs lists the jobs that matter on the status screen: anything
// queued or running, anything gone, and the few most recent finished.
func slotPrintJobs(jobs []buildslot.Job, now time.Time) {
	if len(jobs) == 0 {
		return
	}
	fmt.Println("  jobs (last 24h):")
	shownDone := 0
	for _, j := range jobs {
		if j.State == buildslot.JobDone {
			if shownDone >= 3 {
				continue
			}
			shownDone++
		}
		fmt.Println(slotJobLine(j, now))
	}
}

// slotPrintHolders lists running jobs that hold no slot (suspended at a VM gate
// or resuming) and the first queue ticket, so a stalled queue names its cause.
func slotPrintHolders(off []buildslot.OffSlot, now time.Time) {
	if len(off) > 0 {
		fmt.Println("  running without a slot:")
		for _, o := range off {
			head := ""
			if o.Head {
				head = "  (queue head: jobs behind it wait for it)"
			}
			fmt.Printf("    job %s  %s  pid %d  for %s  %s%s\n", o.Job.ID, labelOrDash(o.Job.Label), o.Job.PID,
				now.Sub(o.Job.StartedAt).Round(time.Second), o.Why, head)
		}
	}
	if h, ok := buildslot.HeadTicket(); ok {
		state := "live"
		if !h.Live {
			state = "dead waiter, reaped on the next admission"
		}
		extra := ""
		if h.ResumeSlot != nil {
			extra = fmt.Sprintf(", resume waiter blocked on slot %d (skipped by the rest)", *h.ResumeSlot)
		}
		fmt.Printf("  queue head: %s  %s  session %s  %d waiting%s\n", h.Ticket, state, labelOrDash(h.Session), h.Waiters, extra)
	}
}

// slotShowJob prints one job in full: `commandem slot status <job id>`.
func slotShowJob(id string, jsonOut bool) int {
	if !buildslot.ValidJobID(id) {
		fmt.Fprintf(os.Stderr, "commandem: %q is not a slot job id (16 hex digits, printed when the job was queued).\n", id)
		return 2
	}
	now := time.Now()
	var found *buildslot.Job
	for _, j := range buildslot.ObserveJobs(now, nil) {
		j := j
		if j.ID == id {
			j = slotProgressAt(j, now)
			found = &j
		}
	}
	if found == nil {
		fmt.Fprintf(os.Stderr, "commandem: no slot job %s (records are kept for 24 hours).\n", id)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"job": found})
	}
	fmt.Println(strings.TrimPrefix(slotJobLine(*found, now), "  "))
	if found.Command != "" {
		fmt.Printf("  command: %s\n  cwd: %s\n", found.Command, found.CWD)
	}
	if found.Log != "" {
		fmt.Printf("  output: %s\n", found.Log)
	}
	if found.State == buildslot.JobGone && found.Signal != "" {
		fmt.Printf("  ended by: %s\n", found.Signal)
	}
	if found.State == buildslot.JobDone && (found.Signal != "" || found.RunnerSignal != "") {
		if found.RunnerSignal != "" {
			fmt.Printf("  slot runner received: %s\n", found.RunnerSignal)
		}
		if found.Signal != "" {
			fmt.Printf("  command ended by: %s\n", found.Signal)
		}
		if found.PPID > 0 {
			fmt.Printf("  started by pid %d, process group %d, session %d\n", found.PPID, found.PGID, found.SID)
		}
	}
	if found.State == buildslot.JobDone && found.ExitCode != nil && *found.ExitCode != 0 {
		return *found.ExitCode & 0xff
	}
	if found.State == buildslot.JobGone || found.State == buildslot.JobCanceled {
		return 1
	}
	return 0
}
