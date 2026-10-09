package main

// Detach lets an unattended agent run (autopilot / orchestrate / conduct)
// OUTLIVE whatever launched it: a terminal that closes, or -- the motivating
// case -- the menubar app quitting and relaunching after a rebuild. The app
// launches these runs as child processes tethered by stdio pipes, so an app
// quit can break the pipe and take the run down. `--detach` re-execs the run in
// its own session, decoupled from the launcher, with output going to a log.
//
// Durable state already survives (agents.json, receipts, the kill sentinel);
// this closes the last gap, the live PROCESS.

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

const detachedEnv = "COMMANDEM_DETACHED"

// maybeDetach backgrounds this run when --detach is set. It returns
// handled=true when THIS (parent) process has spawned the detached child and
// should exit with `code`; handled=false when the process should proceed
// normally -- either --detach wasn't set, or we ARE the already-detached child
// (guarded by COMMANDEM_DETACHED=1 so we never re-detach in a loop).
//
// A detached run can't show a confirmation prompt, so --detach requires --yes.
// The kill switch is unaffected: `commandem kill --all` drops a stop sentinel the
// run polls between turns regardless of who its parent is.
func maybeDetach(cmd *cobra.Command, verb string) (handled bool, code int) {
	detach, _ := cmd.Flags().GetBool("detach")
	if !detach || os.Getenv(detachedEnv) == "1" {
		return false, 0
	}
	if yes, _ := cmd.Flags().GetBool("yes"); !yes {
		fmt.Fprintln(os.Stderr, "commandem: --detach needs --yes (a backgrounded run can't show a confirmation prompt).")
		return true, 2
	}
	pid, logPath, err := detachSelf()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: detach failed: %v\n", err)
		return true, 1
	}
	// Keep --json honest: a detached --json run returns a small confirmation
	// object (the app decodes it to switch to a "running in background" state)
	// instead of the final result envelope, which now lands in the log/queue.
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"detached": true, "verb": verb, "pid": pid, "log": logPath,
		})
		return true, 0
	}
	fmt.Printf("commandem: %s detached (pid %d) -- it survives this terminal and the menubar app quitting.\n", verb, pid)
	fmt.Printf("  log:     %s\n", logPath)
	fmt.Printf("  monitor: commandem queue --watch   (or tail the log)\n")
	fmt.Printf("  stop:    commandem kill --all\n")
	return true, 0
}
