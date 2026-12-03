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
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/refusals"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// slotHeldEnv marks a process tree that already holds a slot, so a nested
// `slot run` (hook -> build.sh) runs directly instead of deadlocking on itself.
const slotHeldEnv = "COMMANDEM_SLOT_HELD"

// resolveBuildSlots is the effective slot count for a NEW acquisition: the
// env or pref value as set, or the derived default moved between 2 and 4 by
// measured load (internal/buildslot Scaler). A held slot is never revoked.
func resolveBuildSlots() (int, string) {
	n, source, _ := resolveBuildSlotsScale()
	return n, source
}

func resolveBuildSlotsScale() (int, string, *buildslot.ScaleState) {
	pref := 0
	if p, err := support.LoadPreferences(); err == nil {
		pref = p.BuildSlots
	}
	return buildslot.ResolveEffective(pref, buildslot.Detect(), buildslot.Scaler{})
}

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
		return slotStatus(jsonOut)
	case "stats":
		jsonOut, _ := cmd.Flags().GetBool("json")
		since, _ := cmd.Flags().GetString("since")
		return slotStats(jsonOut, since)
	case "run":
		label, _ := cmd.Flags().GetString("label")
		prio, _ := cmd.Flags().GetString("priority")
		dash := cmd.ArgsLenAtDash()
		if dash < 0 || len(args) <= dash {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem slot run [--label X] [--priority fast|normal|background] -- <command> [args...]")
			return 2
		}
		return slotRun(label, prio, args[dash:])
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown slot action %q (run|status|stats).\n", action)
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
	if jsonOut {
		out := map[string]any{"slots": n, "source": source, "state": states,
			"fast": buildslot.FastStatus(), "wait": buildslot.Summarize(buildslot.ReadRecords(time.Now().Add(-24 * time.Hour))).Overall}
		if scale != nil {
			out["scale"] = scale
		}
		return emitJSON(out)
	}
	fmt.Printf("build slots: %d (%s)\n", n, source)
	if scale != nil {
		fmt.Printf("  load %.2f per core, base %d\n", scale.LoadPerCore, scale.Base)
	}
	for _, s := range states {
		if !s.Busy {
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

func slotRun(label, prioFlag string, argv []string) int {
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
	child := exec.Command(wrapped[0], wrapped[1:]...)
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	child.Env = append(os.Environ(), "COMMANDEM_SLOT_PRIORITY="+string(prio))
	// Inside a workbench slot that has a port block, export it.
	if cwd, err := os.Getwd(); err == nil {
		if e, ok := workbenchEnvStore().LookupDir(cwd); ok {
			child.Env = append(child.Env, e.Environ()...)
		}
	}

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
		policy := buildslot.PolicyFromEnv(runtime.NumCPU())
		if policy.Threshold <= 0 {
			fmt.Fprintf(os.Stderr, "commandem: slot: load hold disabled (%s).\n", policy.Source)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		held, err := buildslot.AcquireWith(ctx, buildslot.Request{
			N:       func() int { n, _ := resolveBuildSlots(); return n },
			Label:   label,
			Command: strings.Join(argv, " "),
			Fast:    prio == buildslot.PriorityFast,
			Session: writeWindowCallerSession(),
			Policy:  policy,
			OnHold: func(load float64, p buildslot.LoadPolicy, waited time.Duration) {
				fmt.Fprintf(os.Stderr, "commandem: slot: waiting: load %.0f > %.0f (owner rule, %s); waited %s, starvation guard at %s.\n",
					load, p.Threshold, p.Source, waited.Round(time.Second), p.MaxWait)
			},
			OnWait: func(st []buildslot.SlotState, position int) {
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
			}})
		stop()
		if err != nil {
			if ctx.Err() == nil { // a Ctrl-C while queued is the caller leaving, not a refusal
				_ = refusals.Record(refusals.SourceBuildSlot, "slot_acquire", argv[0])
			}
			fmt.Fprintf(os.Stderr, "commandem: slot: %v\n", err)
			return 1
		}
		defer held.Release()
		child.Env = append(child.Env, slotHeldEnv+"=1")
		// The child inherits the lock's open file description, so the slot
		// stays held until it exits even if this process is killed outright.
		child.ExtraFiles = []*os.File{held.File()}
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
	if err := child.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: slot run: %v\n", err)
		return 127
	}
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for s := range sigs {
			_ = child.Process.Signal(s)
		}
	}()
	err := child.Wait()
	signal.Stop(sigs)
	close(sigs)
	code := slotExitCode(err)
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

func slotExitCode(err error) int {
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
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
