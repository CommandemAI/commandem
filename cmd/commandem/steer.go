package main

import (
	"fmt"
	"os"
	"strings"
	"time"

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
// confirm. Project-keyed v1 (only orchestrate/conduct workers register run
// ids today); a note staged with no run live expires undelivered after
// steer.TTL rather than surprise-delivering days later.
func cmdSteer(cmd *cobra.Command, args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem steer <project> \"<note>\"")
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
