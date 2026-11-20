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

func cmdRoadmapResolve(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem roadmap resolve <project>")
		return 2
	}
	p, code := resolveProject(args[0])
	if p == nil {
		return code
	}
	primary, _ := cmd.Flags().GetBool("primary")
	if code := guardWriteTarget(p.WorkingDir, p.Name, primary); code != 0 {
		return code
	}
	count, err := registry.ResolveSplitRoadmapConflicts(p.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("Resolved %d split roadmap file(s).\n", count)
	return 0
}

func cmdRoadmapPort(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem roadmap port <workbench-project> [--onto main]")
		return 2
	}
	p, code := resolveProject(args[0])
	if p == nil {
		return code
	}
	primary, _ := cmd.Flags().GetBool("primary")
	if code := guardWriteTarget(p.WorkingDir, p.Name, primary); code != 0 {
		return code
	}
	onto, _ := cmd.Flags().GetString("onto")
	if err := registry.PortSplitRoadmap(p.WorkingDir, onto); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Println("Ported the old roadmap and staged the merge. Review the staged diff and commit it in the workbench.")
	return 0
}
