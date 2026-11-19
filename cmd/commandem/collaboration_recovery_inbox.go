package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type collaborationRecoveryInboxResponse struct {
	SchemaVersion int                      `json:"schema_version"`
	RecoveryInbox collabsync.RecoveryInbox `json:"recovery_inbox"`
}

// Detect the exact flag before startup or Cobra parsing. Even an invalid
// invocation must not purge sessions, migrate support state or dispatch a
// plugin. Validation remains with Cobra and the standalone flag boundary.
// recoveryInboxRequested matches ONLY `sync collaboration ... --inspect-recovery-inbox`
// (the verb and subtarget as the first two positionals). A bare scan of argv
// hijacked any verb whose argument text equalled the flag -- e.g.
// `commandem tell X "--inspect-recovery-inbox"` never ran tell (2026-10-09
// audit). Other spellings fall through to normal dispatch, which still serves
// the inbox through dispatchCollaborationRecoveryInbox.
func recoveryInboxRequested(args []string) bool {
	// args[0] == "sync" is the hijack guard: it is what keeps a message
	// carrying this flag's TEXT (e.g. `tell X "--inspect-recovery-inbox"`)
	// from ever reaching this check. Beyond that, cobra accepts flags before
	// positionals ("both orderings now work for every verb", CLAUDE.md), so
	// `sync --json collaboration --inspect-recovery-inbox` is a real,
	// supported invocation -- requiring "collaboration" and the flag to sit
	// at fixed positions missed it and fell through to normal startup,
	// which runs the legacy support-dir migration this diagnostic promises
	// never to trigger (reproduced hermetically: a seeded ~/Library/.../
	// polaris dir was renamed to commandem under the flag-first ordering).
	if len(args) < 3 || args[0] != "sync" {
		return false
	}
	sawCollaboration := false
	sawFlag := false
	for _, arg := range args[1:] {
		switch {
		case arg == "collaboration":
			sawCollaboration = true
		// Only an enabled flag selects the mode: an explicit =false is
		// "off", and whichever handler owns the invocation refuses it as an
		// irrelevant flag in its own words (the e2e all-flags contract).
		case arg == "--inspect-recovery-inbox" || arg == "--inspect-recovery-inbox=true":
			sawFlag = true
		}
	}
	return sawCollaboration && sawFlag
}

func executeRecoveryInbox(args []string) int {
	root := newRootCmd()
	syncCmd, _, err := root.Find([]string{"sync"})
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: recovery inbox command is unavailable")
		return 2
	}
	// Keep only the existing sync command. A marker supplied as another verb's
	// positional value must never activate that verb through this read path.
	for _, command := range root.Commands() {
		if command != syncCmd {
			root.RemoveCommand(command)
		}
	}
	syncCmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		if !cmd.Flags().Changed("inspect-recovery-inbox") {
			fmt.Fprintln(os.Stderr, "commandem: recovery inbox inspection requires its mode flag")
			return &exitErr{code: 2}
		}
		return nil
	}
	root.SetArgs(args)
	err = root.Execute()
	if err == nil {
		return 0
	}
	if exit, ok := err.(*exitErr); ok {
		return exit.code
	}
	fmt.Fprintln(os.Stderr, "commandem: invalid recovery inbox invocation; use sync collaboration --inspect-recovery-inbox --json")
	return 2
}

// Dispatch first so no combination of inspection and mutation flags can reach
// another handler. Visit observes explicitly empty strings and false booleans.
func dispatchCollaborationRecoveryInbox(cmd *cobra.Command) (bool, int) {
	if !cmd.Flags().Changed("inspect-recovery-inbox") {
		return false, 0
	}
	invalid := false
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if flag.Name != "inspect-recovery-inbox" && flag.Name != "json" && flag.Name != "dry-run" {
			invalid = true
		}
	})
	inspect, _ := cmd.Flags().GetBool("inspect-recovery-inbox")
	// An explicit =false beside another mode is that mode's irrelevant flag:
	// let its handler refuse it in its own words (the e2e all-flags contract).
	// Alone, it still refuses here before any state is read.
	if !inspect && invalid {
		return false, 0
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	if invalid || !inspect || !jsonOutput {
		fmt.Fprintln(os.Stderr, "commandem: --inspect-recovery-inbox requires --json and accepts only --dry-run; other sync flags are refused")
		return true, 2
	}
	// DefaultOperationsStore uses support.Path, whose legacy directory migration
	// writes on macOS. Resolve through the explicitly no-write locator instead.
	store := collabsync.NewOperationsStore(support.InspectionPath("collaboration-operations.json"), nil)
	inbox, err := collabsync.InspectRecoveryInbox(store)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return true, 1
	}
	if err := json.NewEncoder(os.Stdout).Encode(collaborationRecoveryInboxResponse{SchemaVersion: 1, RecoveryInbox: inbox}); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: cannot encode recovery inbox")
		return true, 1
	}
	return true, 0
}
