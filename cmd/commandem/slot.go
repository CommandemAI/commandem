package main

// `commandem slot` holds one of this machine's build slots while a heavy
// command runs. See internal/buildslot for the trigger and mechanism.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/refusals"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// slotActiveJob is the job of the run in progress (nil for a nested run), so
// the finish below can record its result.
var slotActiveJob *slotJob

// slotTailLines is `slot run --tail N`: when positive, the child's combined
// output is trimmed to its last N lines and printed when it ends.
var slotTailLines int

// slotHeldEnv marks a process tree that already holds a slot, so a nested
// `slot run` (hook -> build.sh) runs directly instead of deadlocking on itself.
const slotHeldEnv = "COMMANDEM_SLOT_HELD"

// resolveBuildSlots is the effective slot count for a NEW acquisition: the
// env or pref value as set, or the hardware-derived default. The admission
// gate checks machine headroom independently of the number of slots.
func resolveBuildSlots() (int, string) {
	n, source, _ := resolveBuildSlotsScale()
	return n, source
}

func resolveBuildSlotsScale() (int, string, *buildslot.ScaleState) {
	pref := 0
	if p, err := support.LoadPreferences(); err == nil {
		pref = p.BuildSlots
	}
	if runtime.GOOS != "darwin" {
		return buildslot.ResolveEffective(pref, buildslot.Detect(), buildslot.Scaler{})
	}
	n, source := buildslot.Resolve(pref, buildslot.Detect())
	return n, source, nil
}

func slotResourcePolicy() buildslot.ResourcePolicy {
	minIdle := 0
	if p, err := support.LoadPreferences(); err == nil {
		minIdle = p.BuildSlotMinCPUIdlePercent
	}
	return buildslot.ResourcePolicyFor(runtime.NumCPU(), minIdle)
}

var sampleSlotMachine = buildslot.SampleMachine

// parseSince reads a window such as 90m, 36h or 7d.
func parseSlotSince(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "d") {
		var d float64
		if _, err := fmt.Sscanf(strings.TrimSuffix(s, "d"), "%g", &d); err == nil && d > 0 {
			return time.Duration(d * 24 * float64(time.Hour)), nil
		}
		return 0, fmt.Errorf("invalid --since %q", s)
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid --since %q (e.g. 90m, 36h, 7d)", s)
	}
	return d, nil
}

func cmdSlot(cmd *cobra.Command, args []string) int {
	action := "status"
	if len(args) > 0 {
		action = args[0]
	}
	switch action {
	case "status", "ls":
		jsonOut, _ := cmd.Flags().GetBool("json")
		if len(args) > 1 {
			return slotShowJob(args[1], jsonOut)
		}
		return slotStatus(jsonOut)
	case "stats":
		jsonOut, _ := cmd.Flags().GetBool("json")
		since, _ := cmd.Flags().GetString("since")
		return slotStats(jsonOut, since)
	case "run":
		label, _ := cmd.Flags().GetString("label")
		prio, _ := cmd.Flags().GetString("priority")
		tail, _ := cmd.Flags().GetInt("tail")
		dash := cmd.ArgsLenAtDash()
		if dash < 0 || len(args) <= dash {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem slot run [--label X] [--priority fast|normal|background|release] [--tail N] -- <command> [args...]")
			return 2
		}
		if tail < 0 {
			fmt.Fprintln(os.Stderr, "commandem: slot run: --tail must be zero or more lines.")
			return 2
		}
		slotTailLines = tail
		return slotRun(label, prio, args[dash:])
	case "cancel":
		jsonOut, _ := cmd.Flags().GetBool("json")
		label, _ := cmd.Flags().GetString("label")
		yes, _ := cmd.Flags().GetBool("yes")
		return slotCancel(args[1:], label, yes, jsonOut)
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown slot action %q (run|status|stats|cancel).\n", action)
		return 2
	}
}

func slotStatus(jsonOut bool) int {
	n, source, scale := resolveBuildSlotsScale()
	states, err := buildslot.Status(n)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	now := time.Now()
	jobs := buildslot.ObserveJobs(now, nil)
	for i, job := range jobs {
		jobs[i] = slotProgressAt(job, now)
	}
	if jsonOut {
		out := map[string]any{"slots": n, "source": source, "state": states,
			"fast": buildslot.FastStatus(), "wait": buildslot.Summarize(buildslot.ReadRecords(time.Now().Add(-24 * time.Hour))).Overall}
		if scale != nil {
			out["scale"] = scale
		}
		if len(jobs) > 0 {
			out["jobs"] = jobs // additive: queued, running, gone and recent jobs
		}
		if off := buildslot.OffSlotJobs(states, buildslot.FastStatus(), jobs); len(off) > 0 {
			out["off_slot"] = off // additive: running jobs that hold no slot
		}
		if head, ok := buildslot.HeadTicket(); ok {
			out["queue_head"] = head // additive: the first ticket of the general queue
		}
		return emitJSON(out)
	}
	fmt.Printf("build slots: %d (%s)\n", n, source)
	if scale != nil {
		fmt.Printf("  load %.2f per core, base %d\n", scale.LoadPerCore, scale.Base)
	}
	reason := ""
	for _, state := range states {
		if runtime.GOOS == "darwin" && !state.Busy && state.Slot < n {
			reason = slotResourcePolicy().HoldReason(sampleSlotMachine(context.Background()))
			break
		}
	}
	for _, s := range states {
		if !s.Busy {
			if reason != "" && s.Slot < n {
				fmt.Printf("  slot %d  free, held: %s\n", s.Slot, reason)
				continue
			}
			fmt.Printf("  slot %d  free\n", s.Slot)
			continue
		}
		if s.Holder == nil {
			fmt.Printf("  slot %d  busy (holder unknown)\n", s.Slot)
			continue
		}
		label := s.Holder.Label
		if label == "" {
			label = "-"
		}
		fmt.Printf("  slot %d  busy  %s  pid %d  %s  for %s\n    %s\n", s.Slot, label, s.Holder.PID,
			s.Holder.CWD, time.Since(s.Holder.Since).Round(time.Second), s.Holder.Command)
	}
	if f := buildslot.FastStatus(); !f.Busy {
		fmt.Println("  fast lane  free")
	} else if f.Holder != nil {
		fmt.Printf("  fast lane  busy  %s  pid %d  for %s\n", f.Holder.Label, f.Holder.PID, time.Since(f.Holder.Since).Round(time.Second))
	} else {
		fmt.Println("  fast lane  busy (holder unknown)")
	}
	if w := buildslot.Summarize(buildslot.ReadRecords(time.Now().Add(-24 * time.Hour))).Overall; w.Count > 0 {
		fmt.Printf("  last 24h: %d runs, wait p50 %.0fs p95 %.0fs\n", w.Count, w.WaitP50, w.WaitP95)
	}
	slotPrintHolders(buildslot.OffSlotJobs(states, buildslot.FastStatus(), jobs), time.Now())
	slotPrintJobs(jobs, now)
	return 0
}

func slotStats(jsonOut bool, sinceStr string) int {
	var since time.Time
	if sinceStr != "" {
		d, err := parseSlotSince(sinceStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		since = time.Now().Add(-d)
	}
	st := buildslot.Summarize(buildslot.ReadRecords(since))
	if jsonOut {
		return emitJSON(map[string]any{"stats": st})
	}
	if st.Count == 0 {
		fmt.Println("no slot runs recorded in that window.")
		return 0
	}
	row := func(g buildslot.Group) {
		fmt.Printf("  %-22s %5d  wait p50 %6.1fs p95 %6.1fs  run p50 %7.1fs p95 %7.1fs\n", g.Name, g.Count, g.WaitP50, g.WaitP95, g.RunP50, g.RunP95)
	}
	fmt.Printf("slot runs: %d\nby priority\n", st.Count)
	for _, g := range st.ByPriority {
		row(g)
	}
	fmt.Println("by label")
	for _, g := range st.ByLabel {
		row(g)
	}
	return 0
}

func slotRun(label, prioFlag string, argv []string) (exitCode int) {
	launchdLabel, adoptErr := slotAdoptLaunchdEnv()
	defer slotLaunchdForget(launchdLabel)
	if adoptErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: slot: refused detached startup: %v\n", adoptErr)
		return 1
	}
	// A closed stderr pipe (the caller's session ended) must not kill the waiter
	// with SIGPIPE on its next progress line: the write just fails, and the
	// waiter keeps its place, runs, and records its result. Notify (not Ignore):
	// a handled signal is reset to default in the child, an ignored one is not.
	epipe := make(chan os.Signal, 8)
	signal.Notify(epipe, syscall.SIGPIPE)
	go func() {
		for range epipe {
		}
	}()
	if slotUnguardedPipe(argv) {
		fmt.Fprintln(os.Stderr, slotPipeRefusal())
		return 2
	}
	if err := checkStaffBuildAdmission(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: slot run: %v\n", err)
		return 1
	}
	prio := buildslot.DefaultPriority(label)
	if prioFlag != "" {
		p, err := buildslot.ParsePriority(prioFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		prio = p
	}
	if prio == buildslot.PriorityRelease && (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
		// Dispatch-shaped choice: jumping the queue is the owner's, never an unattended run's.
		_ = refusals.Record(refusals.SourceBuildSlot, "release_priority", argv[0])
		fmt.Fprintln(os.Stderr, "commandem: slot run --priority release is refused inside an unattended agent run or a plugin; it is the owner's choice (start it from your own terminal).")
		return 1
	}
	if err := buildslot.CheckDir(); err != nil {
		_ = refusals.Record(refusals.SourceBuildSlot, "slot_dir", argv[0]) // best-effort; never changes the outcome
		fmt.Fprintf(os.Stderr, "commandem: slot run: %v\n", err)
		return 1
	}
	dirFallback := buildslot.SlotDirFallback()
	if dirFallback != "" {
		fmt.Fprintf(os.Stderr, "commandem: slot: using the account default support dir: %s.\n", dirFallback)
	}
	wrapped, mech, qosOK := buildslot.WrapArgv(runtime.GOOS, prio, argv, nil)
	if !qosOK {
		fmt.Fprintln(os.Stderr, "commandem: nice not found for background priority; running at normal priority.")
	}
	if os.Getenv(slotHeldEnv) == "" && os.Getenv(slotDetachEnv) == "1" && os.Getenv(slotDetachedEnv) != "1" {
		return slotDetach(label, prioFlag, argv)
	}
	child := exec.Command(wrapped[0], wrapped[1:]...)
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	var tail *tailWriter
	if slotTailLines > 0 && os.Getenv(slotDetachedEnv) != "1" {
		tail = newTailWriter(slotTailLines)
		child.Stdout, child.Stderr = tail, tail
	}
	child.Env = append(os.Environ(), "COMMANDEM_SLOT_PRIORITY="+string(prio))
	// Inside a workbench slot that has a port block, export it.
	if cwd, err := os.Getwd(); err == nil {
		if e, ok := workbenchEnvStore().LookupDir(cwd); ok {
			child.Env = append(child.Env, e.Environ()...)
		}
	}

	var control *slotVMControl
	var (
		rec    buildslot.Record
		logged bool
	)
	if os.Getenv(slotHeldEnv) == "" {
		n, _ := resolveBuildSlots()
		rec = buildslot.Record{Label: label, Lane: "general", Priority: prio, Mechanism: mech, QueuedAt: time.Now(), LoadQueue: buildslot.LoadAvg()}
		if prio == buildslot.PriorityFast {
			rec.Lane = "fast"
		}
		var resourcePolicy *buildslot.ResourcePolicy
		var loadPolicy buildslot.LoadPolicy
		if runtime.GOOS == "darwin" {
			policy := slotResourcePolicy()
			resourcePolicy = &policy
		} else {
			loadPolicy = buildslot.PolicyFromEnv(runtime.NumCPU())
		}
		job := newSlotJob(label, argv)
		defer func() { job.announceExit(exitCode) }()
		if launchdLabel != "" {
			job.update(func(j *buildslot.Job) { j.LaunchdLabel = launchdLabel })
		}
		job.update(func(j *buildslot.Job) { j.Priority = string(prio) })
		ctx, cancel := context.WithCancel(context.Background())
		sigc := make(chan os.Signal, 1)
		if os.Getenv(slotDetachedEnv) == "1" {
			// A detached job outlives its terminal and session: a hangup is not an order to stop.
			signal.Ignore(syscall.SIGHUP)
			signal.Notify(sigc, os.Interrupt, syscall.SIGTERM)
		} else {
			signal.Notify(sigc, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		}
		var gotSig os.Signal
		sigDone := make(chan struct{})
		go func() {
			defer close(sigDone)
			select {
			case s := <-sigc:
				gotSig = s
				cancel()
			case <-ctx.Done():
			}
		}()
		request := buildslot.Request{
			N:              func() int { n, _ := resolveBuildSlots(); return n },
			Label:          label,
			Command:        strings.Join(argv, " "),
			Fast:           prio == buildslot.PriorityFast,
			Release:        prio == buildslot.PriorityRelease,
			Session:        writeWindowCallerSession(),
			Policy:         loadPolicy,
			ResourcePolicy: resourcePolicy,
			SampleMachine:  sampleSlotMachine,
			OnHold: func(load float64, p buildslot.LoadPolicy, waited time.Duration) {
				job.update(func(j *buildslot.Job) { j.Load, j.Threshold, j.Gate = load, p.Threshold, "load hold" })
				fmt.Fprintf(os.Stderr, "commandem: slot: waiting: load %.0f > %.0f (%s); waited %s.\n",
					load, p.Threshold, p.Source, waited.Round(time.Second))
			},
			OnResourceHold: func(sample buildslot.MachineSample, reason string) {
				job.update(func(j *buildslot.Job) {
					j.Load, j.ResourceHold = sample.Load, reason
					if reason != "" {
						j.Gate = "resource hold"
					} else {
						j.Gate = ""
					}
				})
				if reason != "" {
					fmt.Fprintf(os.Stderr, "commandem: slot: held: %s\n", reason)
				}
			},
			OnWait: func(st []buildslot.SlotState, position int) {
				job.update(func(j *buildslot.Job) { j.Position = position })
				fmt.Fprintf(os.Stderr, "commandem: waiting for a build slot; queue position %d", position)
				for _, s := range st {
					if s.Holder != nil {
						l := s.Holder.Label
						if l == "" {
							l = s.Holder.Command
						}
						fmt.Fprintf(os.Stderr, " [slot %d: %s pid %d]", s.Slot, l, s.Holder.PID)
					}
				}
				fmt.Fprintln(os.Stderr, " ...")
			}}
		held, err := buildslot.AcquireWith(ctx, request)
		signal.Stop(sigc)
		cancel()
		<-sigDone
		if err != nil {
			if gotSig == nil { // a signal while queued is the caller leaving, not a refusal
				_ = refusals.Record(refusals.SourceBuildSlot, "slot_acquire", argv[0])
			}
			return slotWaitFailed(job, label, err, gotSig, time.Now())
		}
		job.update(func(j *buildslot.Job) {
			j.State, j.StartedAt, j.Position = buildslot.JobRunning, time.Now(), 0
			j.Gate, j.ResourceHold = "", ""
		})
		slotActiveJob = job
		defer held.Release()
		child.Env = append(child.Env, slotHeldEnv+"=1")
		if held.Fast {
			// The fast lane and general slot 0 are both "slot 0"; exporting 0 for
			// both made two runs share one fixed test HOME. No index = random home.
			child.Env = append(child.Env, "COMMANDEM_SLOT_INDEX=")
		} else {
			child.Env = append(child.Env, "COMMANDEM_SLOT_INDEX="+strconv.Itoa(held.Slot))
		}
		// The child inherits the lock's open file description, so the slot
		// stays held until it exits even if this process is killed outright.
		child.ExtraFiles = []*os.File{held.File()}
		control, err = newSlotVMControl(held, request, job)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: slot control: %v\n", err)
			return 1
		}
		defer control.close()
		child.ExtraFiles = append(child.ExtraFiles, control.requestsW, control.repliesR)
		child.Env = append(child.Env, "COMMANDEM_SLOT_CONTROL=1")
		rec.Slot, rec.Slots = held.Slot+1, n
		rec.Command = slotReceiptCommand(argv)
		rec.CWD, _ = os.Getwd()
		rec.StartedAt = time.Now()
		rec.LoadStart = buildslot.LoadAvg()
		if h := held.Hold; h != nil {
			rec.HoldReason, rec.HoldOutcome, rec.HoldLoad, rec.HoldThreshold, rec.HoldRunning = h.Reason, h.Outcome, h.Load, h.Threshold, h.Running
			fmt.Fprintf(os.Stderr, "commandem: slot: %s.\n", h.Disclosure(held.HoldWaited))
		}
		logged = true
		if held.Fast {
			fmt.Fprintln(os.Stderr, "commandem: fast-lane build slot acquired.")
		} else {
			fmt.Fprintf(os.Stderr, "commandem: build slot %d of %d acquired (%s).\n", held.Slot+1, n, prio)
		}
	}

	if control == nil && os.Getenv("COMMANDEM_SLOT_CONTROL") == "1" {
		// Git and other intermediaries may keep the env but close the descriptors.
		// Forward only a live channel and keep the nested build in its held slot.
		child.ExtraFiles = inheritedSlotVMFiles()
		if child.ExtraFiles == nil {
			child.Env = append(child.Env, "COMMANDEM_SLOT_CONTROL=")
		}
	}
	if !logged {
		// Already inside a held slot (a hook, a shim): no second slot is taken,
		// but the run still leaves a receipt so a done claim can see it.
		now := time.Now()
		rec = buildslot.Record{Label: label, Lane: "nested", Priority: prio, Mechanism: mech,
			QueuedAt: now, StartedAt: now, LoadQueue: buildslot.LoadAvg(), LoadStart: buildslot.LoadAvg(),
			Command: slotReceiptCommand(argv)}
		rec.CWD, _ = os.Getwd()
		logged = true
	}
	rec.SlotDirFallback = dirFallback
	progress := observeSlotOutput(slotActiveJob, child, argv, tail)
	sigs := make(chan os.Signal, 4)
	if os.Getenv(slotDetachedEnv) == "1" {
		// A detached job ignores hangups for its whole life; Notify on SIGHUP
		// would turn the ignore off and forward a stray hangup to the command.
		signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	} else {
		signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	}
	defer signal.Stop(sigs)
	if err := child.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: slot run: %v\n", err)
		if job := slotActiveJob; job != nil {
			slotActiveJob = nil
			job.update(func(j *buildslot.Job) {
				j.State, j.EndedAt, j.Reason = buildslot.JobGone, time.Now(), "the command could not be started: "+err.Error()
				code := 127
				j.ExitCode = &code
			})
		}
		return 127
	}
	if control != nil {
		control.started()
	}
	var runnerSignal string
	signalsDone := make(chan struct{})
	go func() {
		defer close(signalsDone)
		for s := range sigs {
			if runnerSignal == "" {
				runnerSignal = s.String()
				if n, ok := s.(syscall.Signal); ok {
					runnerSignal = signalName(n)
				}
			}
			if control != nil {
				control.cancel()
			}
			_ = child.Process.Signal(s)
		}
	}()
	err := child.Wait()
	progress.finish(err == nil)
	signal.Stop(sigs)
	close(sigs)
	<-signalsDone
	if control != nil {
		// Join admission callbacks before writing the final job state.
		control.close()
	}
	if tail != nil {
		tail.flush(os.Stdout)
	}
	code := slotExitCode(err)
	if job := slotActiveJob; job != nil {
		slotActiveJob = nil
		job.update(func(j *buildslot.Job) {
			j.State, j.EndedAt = buildslot.JobDone, time.Now()
			j.RunnerSignal = runnerSignal
			if sig := slotCommandExitSignal(err); sig != 0 {
				j.Signal = signalName(sig)
			}
			c := code
			j.ExitCode = &c
		})
	}
	if logged {
		switch label {
		case "go-test-capped:parallel", "go-test-capped:serial-packages", "go-test-capped:serial-tests":
			rec.Argv = argv
		}
		rec.FinishedAt = time.Now()
		rec.WaitSeconds = rec.StartedAt.Sub(rec.QueuedAt).Seconds()
		rec.RunSeconds = rec.FinishedAt.Sub(rec.StartedAt).Seconds()
		rec.ExitCode = code
		if lerr := buildslot.AppendRecord(rec); lerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: slot: wait log: %v\n", lerr)
		}
	}
	return code
}

// The wait status preserves the evidence that a signal terminated the
// command even when an ordinary exit can produce the same numeric code.
func slotCommandExitSignal(err error) syscall.Signal {
	if ee, ok := err.(*exec.ExitError); ok {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return ws.Signal()
		}
	}
	return 0
}

func slotExitCode(err error) int {
	if err == nil {
		return 0
	}
	if sig := slotCommandExitSignal(err); sig != 0 {
		return 128 + int(sig)
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	fmt.Fprintf(os.Stderr, "commandem: slot run: %v\n", err)
	return 1
}

// slotReceiptCommand is the joined argv kept on the wait-log record so a done
// claim can be matched to the test runs of its worktree. Capped; the command
// line only, never its output.
func slotReceiptCommand(argv []string) string {
	c := strings.Join(argv, " ")
	if len(c) > 300 {
		c = c[:300]
	}
	return c
}
