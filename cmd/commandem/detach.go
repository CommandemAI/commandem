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
	"strings"

	"github.com/CommandemAI/commandem/internal/swarm"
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
	// A detached fan-out is a swarm: mint its id HERE, in the parent, so the
	// caller (the app's live page, a script) learns it immediately instead of
	// fishing it out of the child's log. The child receives it as an argument
	// (never an env var -- see detachChildArgs) and creates the record with it.
	swarmID := ""
	if detachIsSwarmVerb(verb) {
		if f := cmd.Flags().Lookup("swarm-id"); f != nil {
			swarmID = f.Value.String()
		}
		if swarmID == "" {
			swarmID = swarm.NewID()
		}
	}
	pid, logPath, err := detachSelf(detachChildArgs(os.Args[1:], swarmID))
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: detach failed: %v\n", err)
		return true, 1
	}
	// Keep --json honest: a detached --json run returns a small confirmation
	// object (the app decodes it to switch to a "running in background" state)
	// instead of the final result envelope, which now lands in the log/queue.
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		_ = json.NewEncoder(os.Stdout).Encode(detachReply(verb, pid, logPath, swarmID))
		return true, 0
	}
	fmt.Printf("commandem: %s detached (pid %d) -- it survives this terminal and the menubar app quitting.\n", verb, pid)
	fmt.Printf("  log:     %s\n", logPath)
	fmt.Printf("  watch:   commandem queue --watch   (or tail the log)\n")
	if swarmID != "" {
		fmt.Printf("  squadron: %s\n", swarmID)
		fmt.Printf("  stop:    commandem kill --swarm %s\n", swarmID)
	} else {
		fmt.Printf("  stop:    commandem kill --all\n")
	}
	return true, 0
}

// detachIsSwarmVerb reports whether a detached verb launches a swarm (a
// bounded fan-out with a record), as opposed to a single run or the runner.
func detachIsSwarmVerb(verb string) bool { return verb == "conduct" || verb == "orchestrate" }

// detachChildArgs is the child's argv: the parent's, plus --swarm-id when the
// parent minted one. The id travels as an ARGUMENT on purpose: environment
// variables are inherited by every worker agent the child spawns, so an
// env-borne id would stamp any nested commandem invocation into the swarm.
// Idempotent (an argv already carrying the flag is returned unchanged).
func detachChildArgs(args []string, swarmID string) []string {
	out := append([]string(nil), args...)
	if swarmID == "" {
		return out
	}
	for _, a := range out {
		if a == "--swarm-id" || strings.HasPrefix(a, "--swarm-id=") {
			return out
		}
	}
	return append(out, "--swarm-id", swarmID)
}

// detachChildEnv is the child's environment: the parent's plus the re-detach
// guard, and nothing swarm-specific.
func detachChildEnv(environ []string) []string {
	return append(append([]string(nil), environ...), detachedEnv+"=1")
}

// detachReply is the --json confirmation a detached launch prints.
func detachReply(verb string, pid int, logPath, swarmID string) map[string]any {
	m := map[string]any{"detached": true, "verb": verb, "pid": pid, "log": logPath}
	if swarmID != "" {
		m["swarm_id"] = swarmID
	}
	return m
}
