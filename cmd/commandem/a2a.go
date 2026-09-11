package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/a2a"
	"github.com/spf13/cobra"
)

// cmdA2A is the governed agent-to-agent bus surface (phase 388). Subcommands:
//
//	a2a send <to-project> "<msg>"   stage a Tier-1 advisory peer message
//	a2a log [-n N]                  read the append-only audit ledger
//
// The bus is CLOSED BY DEFAULT: a staged message is only DELIVERED (enveloped,
// onto the recipient run's next turn via the steering seam) when COMMANDEM_A2A
// is armed AND the recipient is a running claude autopilot. Staging is always
// audited so even a disabled bus leaves a trail. Tier-1 carries ADVISORY
// context only; tasking/authorizing a peer (Tier-3) is permanently refused.
func cmdA2ASend(cmd *cobra.Command, args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem a2a send <to-project> \"<message>\"")
		return 2
	}
	msg := strings.TrimSpace(strings.Join(args[1:], " "))
	if msg == "" {
		fmt.Fprintln(os.Stderr, "commandem: a2a send needs a message.")
		return 2
	}
	to, code := resolveProject(args[0])
	if code != 0 {
		return code
	}
	// v1: the staging party is always a human/orchestration (run-to-run is
	// gated off until the release battery), so `from` defaults to "operator".
	// --from/--from-run let the stager label the message's ORIGIN (the release
	// battery uses them to reproduce the validated attribution byte-for-byte;
	// when the bus opens to runs post-battery, the sending run sets these).
	from, _ := cmd.Flags().GetString("from")
	fromRun, _ := cmd.Flags().GetString("from-run")
	if strings.TrimSpace(from) == "" {
		from = "operator"
	}
	if strings.TrimSpace(fromRun) == "" {
		fromRun = from
	}
	id := fmt.Sprintf("%d-%d", time.Now().UnixNano(), os.Getpid())
	if err := a2a.Stage(a2a.Record{ID: id, ToProject: to.Name, FromProject: from,
		FromRun: fromRun, Message: msg, Tier: 1}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	armed := ""
	if !a2a.Enabled() {
		armed = " (bus DISABLED -- staged + audited, but not delivered until COMMANDEM_A2A=1)"
	}
	fmt.Printf("commandem: staged Tier-1 advisory for %s -- enveloped delivery on its running autopilot's next turn%s.\n", to.Name, armed)
	return 0
}

func cmdA2ALog(cmd *cobra.Command, args []string) int {
	n, _ := cmd.Flags().GetInt("lines")
	entries := a2a.Ledger(n)
	if len(entries) == 0 {
		fmt.Println("commandem: a2a ledger is empty.")
		return 0
	}
	for _, e := range entries {
		fmt.Printf("%s  %-9s %s -> %s  %s\n",
			e.TS.Local().Format("01-02 15:04:05"), e.Event, e.FromProject, e.ToProject, e.Detail)
	}
	return 0
}

// cmdA2A dispatches the a2a subcommands (send|log), mirroring fleet's
// internal-subcommand style.
func cmdA2A(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem a2a <send|log> ...")
		return 2
	}
	switch args[0] {
	case "send":
		return cmdA2ASend(cmd, args[1:])
	case "log":
		return cmdA2ALog(cmd, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown a2a subcommand %q (want send|log).\n", args[0])
		return 2
	}
}
