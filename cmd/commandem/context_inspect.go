package main

import (
	"fmt"
	"os"
	"strconv"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/spf13/cobra"
)

func cmdContextInspect(cmd *cobra.Command, args []string) int {
	if len(args) < 1 || len(args) > 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem context-inspect <run-or-session-id> [turn]")
		return 2
	}
	owner := args[0]
	forkEntry, _ := cmd.Flags().GetString("fork-experiment")
	turn := 0
	if len(args) == 2 {
		var err error
		turn, err = strconv.Atoi(args[1])
		if err != nil || turn < 1 {
			fmt.Fprintln(os.Stderr, "commandem: turn must be a positive integer")
			return 2
		}
	}
	if turn == 0 && forkEntry == "" {
		all, err := contextmanifest.List(owner)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: context inspector:", err)
			return 1
		}
		if len(all) == 0 {
			fmt.Fprintf(os.Stderr, "commandem: no context manifest for %s\n", owner)
			return 1
		}
		return emitJSON(all[len(all)-1])
	}
	if turn == 0 {
		fmt.Fprintln(os.Stderr, "commandem: --fork-experiment requires an explicit turn")
		return 2
	}
	m, _, err := contextmanifest.Read(owner, turn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: context inspector:", err)
		return 1
	}
	if forkEntry != "" {
		contrast, forkErr := contextmanifest.ForkContrast(m, forkEntry)
		if forkErr != nil {
			fmt.Fprintln(os.Stderr, "commandem: context experiment:", forkErr)
			return 1
		}
		return emitJSON(contrast)
	}
	return emitJSON(m)
}
