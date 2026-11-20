package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/registry"
)

func cmdRoadmapLayout(cmd *cobra.Command, args []string) int {
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem roadmap migrate|unsplit <project> [--apply]")
		return 2
	}
	p, code := resolveProject(args[1])
	if p == nil {
		return code
	}
	apply, _ := cmd.Flags().GetBool("apply")
	if apply {
		primary, _ := cmd.Flags().GetBool("primary")
		if code := guardWriteTarget(p.WorkingDir, p.Name, primary); code != 0 {
			return code
		}
	}
	result, err := registry.ChangeRoadmapLayout(p.WorkingDir, args[0] == "migrate", apply)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(result)
	}
	switch {
	case result.Applied:
		fmt.Printf("Changed layout for %s (%d Missions, %d Campaigns).\n", p.Name, result.Missions, result.Campaigns)
	case result.Changed:
		fmt.Printf("Dry run for %s (%d Missions, %d Campaigns). Pass --apply to change layout.\n", p.Name, result.Missions, result.Campaigns)
	default:
		fmt.Printf("%s already uses the requested layout.\n", p.Name)
	}
	return 0
}
