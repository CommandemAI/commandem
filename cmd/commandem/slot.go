package main

// `commandem slot` holds one of this machine's build slots while a heavy
// command runs. See internal/buildslot for the trigger and mechanism.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// slotHeldEnv marks a process tree that already holds a slot, so a nested
// `slot run` (hook -> build.sh) runs directly instead of deadlocking on itself.
const slotHeldEnv = "COMMANDEM_SLOT_HELD"

func resolveBuildSlots() (int, string) {
	pref := 0
	if p, err := support.LoadPreferences(); err == nil {
		pref = p.BuildSlots
	}
	return buildslot.Resolve(pref, buildslot.Detect())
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
	case "run":
		label, _ := cmd.Flags().GetString("label")
		dash := cmd.ArgsLenAtDash()
		if dash < 0 || len(args) <= dash {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem slot run [--label X] -- <command> [args...]")
			return 2
		}
		return slotRun(label, args[dash:])
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown slot action %q (run|status).\n", action)
		return 2
	}
}

func slotStatus(jsonOut bool) int {
	n, source := resolveBuildSlots()
	states, err := buildslot.Status(n)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"slots": n, "source": source, "state": states})
	}
	fmt.Printf("build slots: %d (%s)\n", n, source)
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
	return 0
}

func slotRun(label string, argv []string) int {
	child := exec.Command(argv[0], argv[1:]...)
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	child.Env = os.Environ()
	// Inside a workbench slot that has a port block, export it.
	if cwd, err := os.Getwd(); err == nil {
		if e, ok := workbenchEnvStore().LookupDir(cwd); ok {
			child.Env = append(child.Env, e.Environ()...)
		}
	}

	if os.Getenv(slotHeldEnv) == "" {
		n, _ := resolveBuildSlots()
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		held, err := buildslot.AcquireQueued(ctx, n, label, strings.Join(argv, " "), func(st []buildslot.SlotState, position int) {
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
		})
		stop()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: slot: %v\n", err)
			return 1
		}
		defer held.Release()
		child.Env = append(child.Env, slotHeldEnv+"=1")
		// The child inherits the lock's open file description, so the slot
		// stays held until it exits even if this process is killed outright.
		child.ExtraFiles = []*os.File{held.File()}
		fmt.Fprintf(os.Stderr, "commandem: build slot %d of %d acquired.\n", held.Slot+1, n)
	}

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
