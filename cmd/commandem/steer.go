package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/steer"
	"github.com/spf13/cobra"
)

// cmdSteer stages an operator note for a project's RUNNING autopilot: the
// note rides the run's next turn with the [operator] marker (phase 381 --
// the mid-run steering rung `announce` provides for live CHATS, extended to
// unattended runs; the phase-388 A2A bus rides the same delivery seam).
//
// It stages and spends NOTHING: the note is consumed by an already-happening
// continuation, so unlike announce there is no per-delivery quota cost and no
// confirm. Two addressing modes (phase 381.5): a PROJECT pattern (delivered
// to whichever of the project's runs drains first -- fine for one run, first-
// consumer-wins under a fan-out) or `--run <id>` (delivered ONLY to that run;
// every run registers a queue-visible id now, bare autopilot included). A
// note with no live consumer expires undelivered after steer.TTL rather than
// surprise-delivering days later.
func cmdSteer(cmd *cobra.Command, args []string) int {
	runID, _ := cmd.Flags().GetString("run")

	// --run <id>: the project is derived from the run record, so the note is
	// `steer --run <id> "<note>"` with the message as the only positional.
	if runID != "" {
		msg := strings.TrimSpace(strings.Join(args, " "))
		if msg == "" {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem steer --run <run-id> \"<note>\"")
			return 2
		}
		st, err := agents.LoadStore()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		var target *agents.AgentRun
		for _, r := range st.ListRuns() {
			if r != nil && r.RunID == runID {
				target = r
				break
			}
		}
		if target == nil {
			fmt.Fprintf(os.Stderr, "commandem: no run %q in the queue (see `commandem queue`).\n", runID)
			return 1
		}
		if target.Phase != agents.Planning && target.Phase != agents.Executing {
			fmt.Fprintf(os.Stderr, "commandem: run %s is %s -- steering needs an IN-FLIGHT run "+
				"(a finished run has no next turn to ride).\n", runID, target.Phase)
			return 1
		}
		id := fmt.Sprintf("%d-%d", time.Now().UnixNano(), os.Getpid())
		if err := steer.Write(steer.Record{ID: id, Project: target.Project, RunID: runID, Message: msg}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Printf("commandem: staged for run %s (%s) -- delivers on ITS next turn only "+
			"(marked [operator]; expires undelivered in %s).\n", runID, target.Project, steer.TTL)
		return 0
	}

	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem steer <project> \"<note>\"  (or steer --run <run-id> \"<note>\")")
		return 2
	}
	msg := strings.TrimSpace(strings.Join(args[1:], " "))
	if msg == "" {
		fmt.Fprintln(os.Stderr, "commandem: steer needs a note, e.g. `commandem steer beacon \"focus on the parser first\"`.")
		return 2
	}
	proj, code := resolveProject(args[0])
	if code != 0 {
		return code
	}
	id := fmt.Sprintf("%d-%d", time.Now().UnixNano(), os.Getpid())
	if err := steer.Write(steer.Record{ID: id, Project: proj.Name, Message: msg}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: staged for %s -- delivers on its running autopilot's next turn "+
		"(marked [operator]; expires undelivered in %s if no run picks it up).\n",
		proj.Name, steer.TTL)
	return 0
}
