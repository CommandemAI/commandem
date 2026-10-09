package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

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
	if len(args) < 3 || args[0] != "sync" || args[1] != "collaboration" {
		return false
	}
	for _, arg := range args[2:] {
		if arg == "--inspect-recovery-inbox" || strings.HasPrefix(arg, "--inspect-recovery-inbox=") {
			return true
		}
	}
	return false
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
