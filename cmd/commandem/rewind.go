package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// cmdRewind branches a claude chat session, rewound to just before its
// Nth user message, into a NEW session id -- the engine behind "edit a
// message in the history": rewind to before the message, then resume the
// new session and re-send the edited text. The original session is left
// untouched (non-destructive). It manipulates claude's undocumented
// session-file format, so it is guarded + best-effort (see
// claude.RewindSession); validate against claude on an upgrade.
func cmdRewind(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	session, _ := cmd.Flags().GetString("session")
	before, _ := cmd.Flags().GetInt("before")
	fromEnd, _ := cmd.Flags().GetBool("from-end")
	expect, _ := cmd.Flags().GetString("expect")

	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem rewind --session <id> --before <N> <pattern>")
		return 2
	}
	if session == "" {
		fmt.Fprintln(os.Stderr, "commandem: --session <id> is required (see `commandem sessions <pattern>`).")
		return 2
	}
	if before < 1 {
		fmt.Fprintln(os.Stderr, "commandem: --before <N> must be >= 1 (the user-message index to rewind before).")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}

	var newID string
	var err error
	if fromEnd {
		newID, err = claude.RewindSessionFromEnd(cfg.WorkingDir, session, before, expect)
	} else {
		newID, err = claude.RewindSession(cfg.WorkingDir, session, before)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Persist the branch lineage so the conversation graph (a "Loom") can be
	// reconstructed: this new session branched from `session` at message
	// `before`. Best-effort -- a lineage-write error never fails the rewind.
	_ = sessiongraph.Record(sessiongraph.Branch{
		Project: cfg.Name, Parent: session, Child: newID, BranchPoint: before,
	})
	if jsonOut {
		return emitJSON(map[string]string{"session": newID, "from": session})
	}
	fmt.Printf("commandem: rewound %s to before message %d -> new session %s\n",
		session, before, newID)
	fmt.Printf("commandem: resume it with `commandem chat %s --resume %s` (the original is kept).\n",
		cfg.Name, newID)
	return 0
}
