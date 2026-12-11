package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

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
	if registry.RoadmapStoreActive(p.WorkingDir) {
		// The live roadmap is outside this repository, so a merge here has no
		// Mission files to conflict; only leftover in-tree files were looked at.
		fmt.Printf("The live roadmap is in the roadmap store (%s); this verb only resolves in-tree conflicts.\n", registry.RoadmapStoreDir(p.WorkingDir))
	}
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
	if registry.RoadmapStoreActive(p.WorkingDir) {
		fmt.Fprintf(os.Stderr, "commandem: roadmap port moves an inline roadmap onto a committed in-tree split roadmap; %s keeps its roadmap in the roadmap store (%s), outside the repository, so there is nothing to port into. Edit the Missions in the store with `commandem roadmap`.\n", p.Name, registry.RoadmapStoreDir(p.WorkingDir))
		return 1
	}
	onto, _ := cmd.Flags().GetString("onto")
	if err := registry.PortSplitRoadmap(p.WorkingDir, onto); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Println("Ported the old roadmap and staged the merge. Review the staged diff and commit it in the workbench.")
	return 0
}

// cmdRoadmapMigrateStore copies a project's in-tree split roadmap into the
// configured roadmap store, keeping file names and bytes. Dry run by default.
func cmdRoadmapMigrateStore(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem roadmap migrate-store <project> --to <dir> [--apply] [--remove-in-tree] [--json]")
		return 2
	}
	to, _ := cmd.Flags().GetString("to")
	if strings.TrimSpace(to) == "" {
		to = registry.RoadmapStoreRoot()
	}
	if strings.TrimSpace(to) == "" {
		fmt.Fprintln(os.Stderr, "commandem: migrate-store needs a store directory: pass --to <dir>, or set COMMANDEM_ROADMAP_STORE or the roadmap_store pref.")
		return 2
	}
	p, code := resolveProject(args[0])
	if p == nil {
		return code
	}
	apply, _ := cmd.Flags().GetBool("apply")
	if restamp, _ := cmd.Flags().GetBool("restamp"); restamp {
		fromKey, _ := cmd.Flags().GetString("from-key")
		if ownerStepsUnattended() {
			fmt.Fprintln(os.Stderr, "commandem: --restamp is refused in an agent run or plugin. Run it yourself.")
			return 1
		}
		if err := registry.RestampRoadmapStore(p.WorkingDir, to, fromKey, apply); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if !apply {
			fmt.Printf("Dry run: the store entry under %s can be restamped for %s. Pass --apply to write.\n", to, p.Name)
			return 0
		}
		fmt.Printf("Restamped the roadmap store entry for %s under %s.\n", p.Name, to)
		return 0
	}
	removeInTree, _ := cmd.Flags().GetBool("remove-in-tree")
	if removeInTree && !apply {
		fmt.Fprintln(os.Stderr, "commandem: --remove-in-tree needs --apply.")
		return 2
	}
	if apply {
		primary, _ := cmd.Flags().GetBool("primary")
		if code := guardWriteTarget(p.WorkingDir, p.Name, primary); code != 0 {
			return code
		}
	}
	res, err := registry.MigrateRoadmapStore(p.WorkingDir, to, apply, removeInTree)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if res.CommitNote != "" {
		fmt.Fprintf(os.Stderr, "commandem: store auto-commit failed (the copy itself succeeded): %s\n", res.CommitNote)
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"roadmap_store": res})
	}
	switch {
	case res.Applied:
		fmt.Printf("Copied %d file(s) (%d Missions, %d Campaigns) for %s into %s; ids and bytes verified equal.\n", res.Files, len(res.Missions), len(res.Campaigns), p.Name, res.To)
		fmt.Printf("Set COMMANDEM_ROADMAP_STORE or `commandem prefs roadmap_store %s` to use it.\n", filepath.Dir(filepath.Dir(res.To)))
	case res.Changed:
		fmt.Printf("Dry run for %s: would copy %d file(s) (%d Missions, %d Campaigns) to %s. Pass --apply to write.\n", p.Name, res.Files, len(res.Missions), len(res.Campaigns), res.To)
	default:
		fmt.Printf("%s already has an identical roadmap in the store (%s).\n", p.Name, res.To)
	}
	return 0
}

// cmdRoadmapStorePath prints the active roadmap store directory for a project
// (or the current directory's repository) and exits 0; it exits 1 with no
// output when the in-tree default is in use. Hooks use it to find Mission files.
func cmdRoadmapStorePath(args []string) int {
	repo := ""
	if len(args) > 0 {
		p, code := resolveProject(args[0])
		if p == nil {
			return code
		}
		repo = p.WorkingDir
	} else {
		wd, err := os.Getwd()
		if err != nil {
			return 1
		}
		repo = wd
	}
	if !registry.RoadmapStoreActive(repo) {
		return 1
	}
	fmt.Println(registry.RoadmapStoreDir(repo))
	return 0
}
